package report

// The I/O driver of the report package (spec 16 s2, s3, s6.10). Run is the scheduled job: the runner calls
// it for weekly_report and monthly_report (spec 07 s6.14). LoadInput is the store read shared by Run and the
// web download handler (h_report_download.go), so both build the same Input from the same rows.

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/core/verify"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/store"
)

// runIDKey carries the sched/queue Run id of the weekly_report or monthly_report row on the context.
type runIDKey struct{}

// WithRunID returns ctx carrying the Run id of the report row that calls Run, so the report mail is stored
// with its own run id (notifications.run_id) instead of 0. The runner sets it; Run reads it.
func WithRunID(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, runIDKey{}, id)
}

// runIDFrom returns the Run id set by WithRunID, or 0 when none is set (a call outside the runner).
func runIDFrom(ctx context.Context) int64 {
	id, _ := ctx.Value(runIDKey{}).(int64)
	return id
}

// ReportSender is the part of *notify.Notifier that Run uses (spec 14 s3, SendReport).
type ReportSender interface {
	SendReport(ctx context.Context, r notify.ReportMail) (notify.ReportResult, error)
}

// Deps holds what Run needs (spec 16 s3). Store, Config, Sender and Now are required. The dashboard
// address is notify.DashboardURL(cfg, Env). Log may be nil (no logging). AppVersion "" means buildinfo.Version.
type Deps struct {
	Store      *store.DB
	Config     func() *config.Config
	Sender     ReportSender
	Env        notify.URLEnv
	Now        func() time.Time
	AppVersion string
	Log        *slog.Logger
}

// Run builds the report of the period that scheduledFor belongs to (Weekly or Monthly, spec 16 s6.1),
// sends it through d.Sender and returns ("SUCCESS", "") or ("FAILED", fault) (spec 16 s6.10, 07 s6.14).
// Every failure before the send fails closed with AAM-SYS-13 and sends nothing.
func Run(ctx context.Context, d Deps, kind Kind, scheduledFor time.Time) (status, faultCode string) {
	status, faultCode, _ = RunNoted(ctx, d, kind, scheduledFor)
	return status, faultCode
}

// NoteNotInstalled is the note RunNoted returns for a report whose period ended before the install (2.1 #78). The
// runner stores it as the row's status reason; core/status prints its label. No mail is sent for such a period.
const NoteNotInstalled = status.ReasonNotInstalled

// RunNoted is Run with a third value: a short note for the row's status reason, "" when there is none (2.1 #78).
func RunNoted(ctx context.Context, d Deps, kind Kind, scheduledFor time.Time) (status, faultCode, note string) {
	status, faultCode = run(ctx, d, kind, scheduledFor, &note)
	return status, faultCode, note
}

func run(ctx context.Context, d Deps, kind Kind, scheduledFor time.Time, note *string) (status, faultCode string) {
	log := d.logger()
	if d.Store == nil || d.Config == nil || d.Sender == nil || d.Now == nil {
		log.Error("report_run", "kind", string(kind), "err", "report deps not wired")
		return "FAILED", faults.CodeSYS13
	}
	var p Period
	switch kind {
	case KindWeekly:
		p = weeklyPeriodFor(scheduledFor)
	case KindMonthly:
		p = Monthly(scheduledFor)
	default:
		log.Error("report_run", "kind", string(kind), "err", "unknown report kind")
		return "FAILED", faults.CodeSYS13
	}
	cfg := d.Config()
	if cfg == nil {
		log.Error("report_run", "kind", string(kind), "period", p.ID(), "err", "no config loaded")
		return "FAILED", faults.CodeSYS13
	}
	appVersion := d.AppVersion
	if appVersion == "" {
		appVersion = buildinfo.Version
	}

	in, rows, err := LoadInput(ctx, d.Store, cfg, p, notify.DashboardURL(cfg, d.Env), d.Now(), appVersion)
	if err != nil {
		log.Error("report_run", "kind", string(kind), "period", p.ID(), "err", err.Error())
		return "FAILED", faults.CodeSYS13
	}
	m := Build(in)
	// UI-M1: a period that ended before the install has nothing to report; the job sends no mail for it (a
	// manual `aam run weekly_report` in the first days of an install picks such a period).
	if m.NotInstalled {
		log.Info("report_not_installed", "kind", string(kind), "period", p.ID(), "installed_at", in.InstalledAt.Format(time.RFC3339))
		*note = NoteNotInstalled
		return "SUCCESS", ""
	}
	html, err := RenderHTML(m)
	if err != nil {
		log.Error("report_run", "kind", string(kind), "period", p.ID(), "err", err.Error())
		return "FAILED", faults.CodeSYS13
	}
	csvBody, err := RenderCSV(m, rows)
	if err != nil {
		log.Error("report_run", "kind", string(kind), "period", p.ID(), "err", err.Error())
		return "FAILED", faults.CodeSYS13
	}
	pdfBody, err := RenderPDF(m)
	if err != nil {
		log.Error("report_run", "kind", string(kind), "period", p.ID(), "err", err.Error())
		return "FAILED", faults.CodeSYS13
	}

	msg := notify.ComposeReportMailWithPDF(string(kind), p.ID(), Subject(m), html, "", csvBody, pdfBody, runIDFrom(ctx))
	res, err := d.Sender.SendReport(ctx, msg)
	if err != nil {
		log.Error("report_run", "event", "report_run", "kind", string(kind), "period", p.ID(), "err", err.Error())
		return "FAILED", faults.CodeMAIL02
	}
	switch {
	case res.Outcome == string(mail.SENT):
		// The dashboard tells how many addresses got this report; the settings can change later.
		if id := runIDFrom(ctx); id != 0 && d.Store != nil {
			if err := d.Store.Write(ctx, func(tx *store.Tx) error {
				return tx.MergeDetail(ctx, id, `{"report_recipients":`+strconv.Itoa(res.Recipients)+`}`)
			}); err != nil {
				log.Warn("report_run", "kind", string(kind), "err", err.Error())
			}
		}
		log.Info("report_run", "event", "report_run", "kind", string(kind), "period", p.ID(), "outcome", "SENT", "recipients", res.Recipients)
		return "SUCCESS", ""
	case res.AuthRejected:
		log.Error("report_run", "event", "report_run", "kind", string(kind), "period", p.ID(), "outcome", res.Outcome, "smtp_code", res.SMTPCode, "err", res.Err)
		return "FAILED", faults.CodeMAIL01
	default:
		log.Error("report_run", "event", "report_run", "kind", string(kind), "period", p.ID(), "outcome", res.Outcome, "smtp_code", res.SMTPCode, "err", res.Err)
		return "FAILED", faults.CodeMAIL02
	}
}

// weeklyPeriodFor returns the weekly period of a scheduled report (spec 16 s6.1, 2.1 #43). The report of a
// week is due Monday 08:00 IST, so the period is the one whose report Monday is the most recent Monday on or
// before scheduledFor: the seven days before it. A late catch-up (Tue, Wed or later, server was off) therefore
// still reports the previous Monday's period.
func weeklyPeriodFor(scheduledFor time.Time) Period {
	return Weekly(scheduledFor)
}

// logger returns d.Log, or a logger that discards everything when none is set.
func (d Deps) logger() *slog.Logger {
	if d.Log != nil {
		return d.Log
	}
	return slog.New(slog.DiscardHandler)
}

// LoadInput loads the report input of period p from the store (16 s6.10 step 2) for every enabled target,
// and returns the run rows of the period that the CSV lists (backup rows, then audit rows, per target).
// dashboardURL is the public base address for the report links (no trailing slash, "" for none). The
// caller picks it: the scheduled Run uses notify.DashboardURL, the web download uses dashboard.public_url.
// Build filters the rows again, so the store reads only need to be right in the period's window.
func LoadInput(ctx context.Context, db *store.DB, cfg *config.Config, p Period, dashboardURL string, now time.Time, appVersion string) (Input, []store.Run, error) {
	in := Input{
		Kind:           p.Kind,
		Period:         p,
		FirmName:       cfg.FirmName,
		GeneratedAt:    now,
		AppVersion:     appVersion,
		DashboardURL:   dashboardURL,
		WholeFolder:    cfg.Source.Mode == fy.ModeWholeDrive,
		WeeklyReportOn: cfg.Jobs.WeeklyReport,
	}
	var rows []store.Run
	currentFY := fy.Of(now).Name()
	installed, err := db.GetTime(ctx, store.KeyInstalledAt)
	if err != nil {
		return Input{}, nil, err
	}
	if in.Audit, err = db.AuditForPeriod(ctx, p.Start, p.End); err != nil {
		return Input{}, nil, err
	}
	// 2.1 #80 L1: an installed_at after now (a clock that was ahead at install) would turn every period into "not
	// installed yet", so it is ignored, as if unknown.
	if installed != nil && !installed.After(now) {
		in.InstalledAt = *installed
	}
	for _, target := range TargetNames(cfg) {
		mode, _ := cfg.DestMode(target)
		if !mode.Runs() {
			off := OffTargetInput{Target: target}
			ms, ok, err := db.GetDestModeSince(ctx, target)
			if err != nil {
				return Input{}, nil, err
			}
			if ok && ms.Mode == string(schedule.ModeOff) && !ms.Since.IsZero() {
				since := ms.Since
				off.Since = &since
			}
			in.OffTargets = append(in.OffTargets, off)
			continue
		}
		backup, err := db.RowsInPeriod(ctx, "backup", target, p.Start, p.End)
		if err != nil {
			return Input{}, nil, err
		}
		// A gap row dated before the period can stand for nights inside it (R8): load it, and fit every gap row
		// to the period's nights.
		earlier, err := db.GapRowsReaching(ctx, "backup", target, p.Start)
		if err != nil {
			return Input{}, nil, err
		}
		spec, specErr := schedule.Parse(backupSchedule(cfg, target))
		backup = clipGaps(append(earlier, backup...), spec, specErr == nil, p)
		audits, err := db.RowsInPeriod(ctx, "weekly_audit", target, p.Start, p.End)
		if err != nil {
			return Input{}, nil, err
		}
		ti := TargetInput{Target: target, BackupRows: backup, AuditRows: audits, ManualOnly: mode == schedule.ModeManual}

		baseline, err := db.GetTime(ctx, store.KeyBaselineSince(target))
		if err != nil {
			return Input{}, nil, err
		}
		if baseline != nil {
			ti.BaselineSince = *baseline
			good, err := db.HasGoodSince(ctx, target, *baseline)
			if err != nil {
				return Input{}, nil, err
			}
			ti.FirstUpload = !good
		}

		if ti.CheckRows, err = lastChecks(ctx, db, target, fysOf(append(append([]store.Run(nil), backup...), audits...), currentFY)); err != nil {
			return Input{}, nil, err
		}
		// "Last good backup" and the data per year are bounded by the period's end (UI-M1): a report of an
		// earlier period does not show a backup made after it.
		if ti.LastGood, err = db.LastGoodForTargetBefore(ctx, target, p.End); err != nil {
			return Input{}, nil, err
		}
		for _, name := range fysOf(backup, currentFY) {
			g, err := db.LastGoodForFYBefore(ctx, target, name, p.End)
			if err != nil {
				return Input{}, nil, err
			}
			if g != nil {
				ti.NewestGoodPerFY = append(ti.NewestGoodPerFY, *g)
			}
		}

		in.Targets = append(in.Targets, ti)
		rows = append(rows, backup...)
		rows = append(rows, audits...)
	}

	incidents, err := db.OpenIncidents(ctx, nil)
	if err != nil {
		return Input{}, nil, err
	}
	notes, err := db.NotificationsBetween(ctx, p.Start, p.End)
	if err != nil {
		return Input{}, nil, err
	}
	in.OpenIncidents = incidents
	in.Notifications = notes
	return in, rows, nil
}

// checkHistoryRows is how many of a year's newest backup rows lastChecks reads to find the last check night: a
// week of nights with up to three passes and retries, with room to spare.
const checkHistoryRows = 60

// lastChecks returns, per year, the candidates for the last full check (TargetInput.CheckRows): the newest
// terminal weekly_audit row ("Verify Now") and the newest backup row whose detail.full_check says the check ran.
func lastChecks(ctx context.Context, db *store.DB, target string, fys []string) ([]store.Run, error) {
	var out []store.Run
	for _, name := range fys {
		a, err := db.NewestTerminal(ctx, "weekly_audit", target, name)
		if err != nil {
			return nil, err
		}
		if a != nil {
			out = append(out, *a)
		}
		rows, err := db.BackupRowsNewestFirst(ctx, target, name, checkHistoryRows)
		if err != nil {
			return nil, err
		}
		// The newest row whose check ran (the report's last check), and the newest whose check finished when
		// that is an older row (the 14-day warning of P165 counts finished checks only).
		ran := false
		for _, r := range rows {
			rec, ok := verify.ParseFullCheckRecord(r.ScheduledFor, r.DetailJSON)
			if !ok || !rec.Ran {
				continue
			}
			if !ran {
				out = append(out, r)
				ran = true
				if verify.CheckFinished(rec.Result) {
					break
				}
				continue
			}
			if verify.CheckFinished(rec.Result) {
				out = append(out, r)
				break
			}
		}
	}
	return out, nil
}

// TargetNames lists the configured backup targets in job-table order: cloud, then nas when configured.
func TargetNames(cfg *config.Config) []string {
	out := []string{"cloud"}
	if cfg.NAS != nil {
		out = append(out, "nas")
	}
	return out
}

// fysOf returns the distinct FY names of the rows, in first-seen order, plus the current FY (16 s3:
// LastGoodForFY for each FY seen in BackupRows plus the current FY).
func fysOf(rows []store.Run, current string) []string {
	seen := map[string]bool{current: true}
	out := []string{current}
	for _, r := range rows {
		if !seen[r.FY] {
			seen[r.FY] = true
			out = append(out, r.FY)
		}
	}
	return out
}
