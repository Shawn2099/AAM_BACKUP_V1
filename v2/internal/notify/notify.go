package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/core/verify"
	"aam/internal/mail"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
)

const (
	// RetryAfter mirrors the runner's retry delay (spec 03 s9); runner.RetryAfter aliases it.
	RetryAfter      = 30 * time.Minute
	FollowupGrace   = 2 * time.Hour
	MailResendAfter = 30 * time.Minute
	// CriticalReminder: an open critical incident is mailed again this long after its last mail (P164). Nothing
	// else repeats: one mail when a fault starts, one when it is resolved.
	CriticalReminder = 7 * 24 * time.Hour
)

// ErrNotSent means a mail was tried and did not go out: no settings, the stored password could not be read,
// no recipients, or SMTP refused or failed. An incident stays stored and unmailed and is retried later. Only
// RaiseAndMail and OneOff return it; the watchdog then falls back to its direct mail (review finding D).
var ErrNotSent = errors.New("notify: mail not sent")

// ignoreNotSent drops ErrNotSent for callers whose contract is "stored; mailed now or later".
func ignoreNotSent(err error) error {
	if errors.Is(err, ErrNotSent) {
		return nil
	}
	return err
}

// EventLogWriter writes entries to the Windows Application Event Log.
type EventLogWriter interface {
	Info(id int, msg string) error
	Warning(id int, msg string) error
	Error(id int, msg string) error
}

// Deps holds dependencies for Notifier.
type Deps struct {
	DB       *store.DB
	Config   func() *config.Config
	Secrets  func() (secrets.Secrets, error)
	Send     func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result
	EventLog EventLogWriter
	HTTP     *http.Client
	Protect  func([]byte) ([]byte, error)
	Paths    paths.Paths
	Now      func() time.Time
	Log      *slog.Logger
	Env      URLEnv
}

// Notifier is the single alert/notification coordinator.
type Notifier struct {
	d Deps
	// sendMu keeps the "is it due?" decision (read and write of the incident row) one step: workers raise while
	// the tick flushes. It is never held across SMTP (R4-7): the database send claim (ClaimIncidentSend)
	// already lets only one sender mail an incident, so a slow mail server delays only its own sender.
	sendMu sync.Mutex
}

// New constructs a Notifier.
func New(d Deps) *Notifier {
	if d.Send == nil {
		d.Send = mail.Send
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Notifier{d: d}
}

func (n *Notifier) now() time.Time {
	return n.d.Now().In(buildinfo.IST())
}

func (n *Notifier) cfg() *config.Config {
	if n.d.Config == nil {
		return nil
	}
	return n.d.Config()
}

// RunEndInfo provides extra context for OnRunEnd.
type RunEndInfo struct {
	Followup        *store.Run
	CrashLoop       bool
	FirstUploadDone bool
	RetiredFY       string
	Verdicts        []Verdict
}

// Verdict is a guard verdict from detail_json.verdicts.
type Verdict struct {
	Guard   string `json:"guard"`
	Verdict string `json:"verdict"`
}

// Event is a non-run raise.
type Event struct {
	Code   string
	Target string
	FY     string
	Guard  string
	Extra  string
	RunID  *int64
	Vars   map[string]string
}

// ReportMail is a report email payload.
type ReportMail struct {
	Subject     string
	HTML        string
	Text        string
	Attachments []mail.Attachment
	RunID       int64
}

// ReportResult carries the SMTP outcome of SendReport.
type ReportResult struct {
	Recipients   int // the number of addresses the email was for
	Outcome      string
	SMTPCode     int
	AuthRejected bool
	Quota        bool
	Err          string
	MessageID    string
}

// IncidentKey builds the canonical incident key per 03 s7.2.
func IncidentKey(class, target, fy, code, extra string) string {
	t := target
	if t == "" {
		t = "-"
	}
	f := fy
	if f == "" {
		f = "-"
	}
	base := fmt.Sprintf("%s:%s:%s:%s", class, t, f, code)
	if extra != "" {
		return base + ":" + extra
	}
	return base
}

// NextRepeatAt is the time of the next reminder mail for an open, already mailed incident. P164: one mail when
// a fault starts, one when it is resolved, open faults are listed in the weekly report; only a critical incident
// gets a reminder, CriticalReminder after its last mail, for as long as it stays open. The large-deletion notice
// (class "deletion") is a one-off event, not a lasting state, and is never repeated (this replaces P45's once a
// day for 3 days). kind, firstMailed and sends are unused; the signature is kept for the callers.
func NextRepeatAt(class, _ string, critical bool, _, lastSent time.Time, _ int) (time.Time, bool) {
	if !critical || class == "deletion" {
		return time.Time{}, false
	}
	return lastSent.Add(CriticalReminder), true
}

// Deferrable reports whether a run failure with a follow-up should be held instead of mailed immediately.
func Deferrable(st, reason string, f faults.Fault, followup *store.Run) bool {
	if followup == nil || f.Critical {
		return false
	}
	switch status.Status(st) {
	case status.Failed, status.Abandoned:
		return true
	case status.Missed:
		return reason == "gap" || reason == "superseded"
	default:
		return false
	}
}

// HeldUntil computes when a deferred incident expires.
func HeldUntil(followup store.Run) time.Time {
	base := followup.EnqueuedAt.Add(RetryAfter)
	if followup.NotBefore != nil {
		base = *followup.NotBefore
	}
	return base.Add(FollowupGrace)
}

// HeldFutureLimit is the latest held_until that can be true at now (PB2). A hold is made up to
// RetryAfter + FollowupGrace ahead (HeldUntil of a retry queued RetryAfter after the run end), so the usual
// schedule.FutureTolerance is added to that, not to now: a fresh hold is never released early.
func HeldFutureLimit(now time.Time) time.Time {
	return schedule.FutureLimit(now.Add(RetryAfter + FollowupGrace))
}

// OnRunEnd handles Event Log, incident closing, follow-up release, and raising for a terminal run row. When it
// returns nil for a FAILED or BLOCKED row, the row is marked notified (#57), so SweepUnnotified leaves it alone.
func (n *Notifier) OnRunEnd(ctx context.Context, run store.Run, info RunEndInfo) error {
	return n.onRunEnd(ctx, run, info, false)
}

// onRunEnd is OnRunEnd. replay is the sweep of a row whose end may never have been handled (#57): it raises but
// closes no incident (step 2, step 3 and the closes of the run facts), because a replayed row may be older than
// the rows that opened those incidents since (an incident without a year or destination, such as the destination
// guard's, the changed source volume's or the snapshot's, is shared by several rows).
func (n *Notifier) onRunEnd(ctx context.Context, run store.Run, info RunEndInfo, replay bool) error {
	if n.d.DB == nil {
		return nil
	}
	if err := n.handleRunEnd(ctx, run, info, replay); err != nil {
		return err
	}
	if NeedsAlertRecord(run.Status) {
		if err := n.d.DB.MarkRunNotified(ctx, run.ID); err != nil && n.d.Log != nil {
			// Not an error of the run end: the sweep replays the row, and its incident key keeps that to one mail.
			n.d.Log.Warn("run end handled but not marked", applog.KeyEvent, applog.EvIncident, applog.KeyRunID, run.ID, "err", err.Error())
		}
	}
	return nil
}

func (n *Notifier) handleRunEnd(ctx context.Context, run store.Run, info RunEndInfo, replay bool) error {
	// 1. Event Log marker (idempotent per run.ID).
	hasEL, err := n.d.DB.HasEventLogMarker(ctx, run.ID)
	if err != nil {
		return err
	}
	if !hasEL {
		code := ""
		if run.FaultCode != nil {
			code = *run.FaultCode
		}
		if elID, elLevel, elMsg := eventLogForRun(run.ID, run.Job, run.Target, run.FY, run.Status, code); elID > 0 {
			outcome := "WRITTEN"
			var errStr *string
			if err := n.writeEventLog(elID, elLevel, elMsg); err != nil {
				outcome = "WRITE_ERROR"
				s := err.Error()
				errStr = &s
			}
			if _, ierr := n.d.DB.InsertNotification(ctx, store.Notification{
				Kind:      "EVENTLOG",
				Audience:  "alerts",
				Subject:   "eventlog",
				Outcome:   outcome,
				Error:     errStr,
				RunID:     &run.ID,
				CreatedAt: n.now(),
			}); ierr != nil {
				n.logStepErr("event log record", ierr, applog.KeyRunID, run.ID)
			}
		}
	}

	// 2. Closing open incidents for this target.
	if !replay {
		if err := n.closeMatchingForRun(ctx, run, info); err != nil {
			return err
		}
	}

	// 3. RetiredFY close.
	if info.RetiredFY != "" && !replay {
		rkey := IncidentKey("final", run.Target, info.RetiredFY, faults.CodeFY01, "")
		n.logStepErr("retired year incident close", n.CloseKey(ctx, rkey, "good_run"), "key", rkey, applog.KeyRunID, run.ID)
	}

	// 4. Follow-up release.
	if err := n.releaseFollowups(ctx, run, info); err != nil {
		return err
	}

	// 5. Raise for outcome.
	if err := n.raiseForRun(ctx, run, info); err != nil {
		return err
	}

	// 6. The run facts of a backup row: large deletion, changed source volume, without a snapshot, and the
	// skipped files at 3 nights (one incident listing the paths, A6). Runs after the raise, as in 14 s6.1; a
	// failure here is logged and never stops the rest of OnRunEnd.
	if err := n.runFactsRunEnd(ctx, run, replay); err != nil && n.d.Log != nil {
		n.d.Log.Warn("run facts check failed", "run_id", run.ID, "error", err.Error())
	}

	// 7. FirstUploadDone: AAM-RUN-07 is not mailed (P201); the flag stays in RunEndInfo as the runner's record.
	return nil
}

// SweepWindow and SweepSettle bound the rows SweepUnnotified replays (#57): rows that ended in the last
// SweepWindow, and only SweepSettle after their end, so the sweep never meets an OnRunEnd still running on the
// other worker.
const (
	SweepWindow = 48 * time.Hour
	SweepSettle = 10 * time.Minute
)

// UnnotifiedSweeper is the sweep of finished rows whose end never reached notify (#57). *Notifier implements it;
// the runner calls it at service start and in the light worker's loop next to Flush.
type UnnotifiedSweeper interface {
	SweepUnnotified(ctx context.Context, now time.Time) (int, error)
}

// NeedsAlertRecord reports whether a finished row of status st is marked notified once OnRunEnd handled it, and
// so may be replayed by SweepUnnotified when it is not (#57): FAILED and BLOCKED, the ends that raise an alert.
// ABANDONED rows have their own start-up sweep (core/runner sweep.go).
func NeedsAlertRecord(st string) bool {
	switch status.Status(st) {
	case status.Failed, status.Blocked:
		return true
	default:
		return false
	}
}

// SweepDue reports whether SweepUnnotified replays run at now (#57): a FAILED or BLOCKED row that ended within
// SweepWindow, at least SweepSettle ago, and is not marked notified. The store has already left out rows with a
// later row of their (job, target, fy) and rows an incident names.
func SweepDue(run store.Run, now time.Time) bool {
	if !NeedsAlertRecord(run.Status) || run.EndedAt == nil {
		return false
	}
	age := now.Sub(*run.EndedAt)
	if age < SweepSettle || age > SweepWindow {
		return false
	}
	var d struct {
		Notified bool `json:"notified"`
	}
	if run.DetailJSON != "" && json.Unmarshal([]byte(run.DetailJSON), &d) == nil && d.Notified {
		return false
	}
	return true
}

// SweepUnnotified replays the end of each finished FAILED or BLOCKED row whose OnRunEnd never completed (#57):
// the process stopped between the row's commit and OnRunEnd, or OnRunEnd failed (for example the database was
// busy at the raise). Each such row gets its incident now; a row raised before (an incident names it) or followed
// by a later row is left alone, and the incident key keeps any replay to one mail. It returns how many rows it
// replayed. A row that fails again is tried at the next sweep.
func (n *Notifier) SweepUnnotified(ctx context.Context, now time.Time) (int, error) {
	if n.d.DB == nil {
		return 0, nil
	}
	rows, err := n.d.DB.UnalertedFailures(ctx, now.Add(-SweepWindow), faults.CodeSYS13)
	if err != nil {
		return 0, err
	}
	done := 0
	var errs []error
	for _, row := range rows {
		if ctx.Err() != nil {
			return done, ctx.Err()
		}
		if !SweepDue(row, now) {
			continue
		}
		if err := n.onRunEnd(ctx, row, RunEndInfo{}, true); err != nil {
			errs = append(errs, fmt.Errorf("run %d: %w", row.ID, err))
			continue
		}
		done++
		if n.d.Log != nil {
			n.d.Log.Info("run end replayed: its alert was never raised", applog.KeyEvent, applog.EvIncident, applog.KeyRunID, row.ID)
		}
	}
	return done, errors.Join(errs...)
}

func (n *Notifier) closeMatchingForRun(ctx context.Context, run store.Run, info RunEndInfo) error {
	var targetPtr *string
	if run.Target != "" {
		t := run.Target
		targetPtr = &t
	}
	open, err := n.d.DB.OpenIncidents(ctx, targetPtr)
	if err != nil {
		return err
	}
	if targetPtr != nil && run.Job == "backup" && (run.FY != "" || WholeDriveRow(run, n.cfg())) {
		// The year-folder incidents have no target (one per year for every destination, P192): a pass of either
		// destination may close them.
		all, err := n.d.DB.OpenIncidents(ctx, nil)
		if err != nil {
			return err
		}
		for _, inc := range all {
			if inc.Class == "yearfolder" && inc.Target == "" {
				open = append(open, inc)
			}
		}
	}
	// The runner does not pass the verdicts; they are in the row it just finished. Without them
	// no guard block would ever close.
	passed := info.Verdicts
	if len(passed) == 0 && run.DetailJSON != "" {
		var detail struct {
			Verdicts []Verdict `json:"verdicts"`
		}
		if err := json.Unmarshal([]byte(run.DetailJSON), &detail); err == nil {
			passed = detail.Verdicts
		}
	}
	verdicts := make([]status.Verdict, len(passed))
	for i, v := range passed {
		verdicts[i] = status.Verdict{Guard: v.Guard, Verdict: v.Verdict}
	}
	mode := ""
	if run.Mode != nil {
		mode = *run.Mode
	}
	out := status.Outcome{
		Job:      run.Job,
		Target:   run.Target,
		FY:       run.FY,
		Status:   status.Status(run.Status),
		Mode:     mode,
		Verdicts: verdicts,
		// #114: a whole-folder row has no year; an incident keyed by a year before the switch must still close.
		WholeFolder: WholeDriveRow(run, n.cfg()),
	}
	// A backup pass on a check night carries the weekly full check in detail.full_check (P118, P120); a clean
	// one closes the audit incident of its destination and year.
	if run.Job == "backup" {
		if rec, ok := verify.ParseFullCheckRecord(run.ScheduledFor, run.DetailJSON); ok {
			out.FullCheckClean = rec.Clean()
		}
	}
	for _, inc := range open {
		if run.Target == "" && (inc.Target != "" || inc.Job != run.Job) {
			continue
		}
		isTargetGuard := inc.Class == "blocked" && inc.Guard != nil && *inc.Guard == "TARGET"
		if inc.FY != "" && !status.SameYear(inc.FY, run.FY, out.WholeFolder) && !isTargetGuard {
			continue
		}
		// weekly_audit rows ("Verify Now") close audit incidents per occurrence (AuditEnd); a backup row closes
		// them per pass through ClosesIncident.
		if inc.Class == "audit" && run.Job != "backup" {
			continue
		}
		guard := ""
		if inc.Guard != nil {
			guard = *inc.Guard
		}
		closes, note := status.ClosesIncident(status.Incident{
			Class:  inc.Class,
			Guard:  guard,
			Target: inc.Target,
			FY:     inc.FY,
			Job:    inc.Job,
			Fault:  inc.FaultCode,
		}, out)
		if closes {
			n.logStepErr("incident close", n.closeIncident(ctx, inc, note, &run.ID), "key", inc.Key, applog.KeyRunID, run.ID)
		}
	}
	return nil
}

func (n *Notifier) releaseFollowups(ctx context.Context, run store.Run, info RunEndInfo) error {
	held, err := n.d.DB.IncidentsByFollowup(ctx, run.ID)
	if err != nil {
		return err
	}
	for _, inc := range held {
		if inc.ClosedAt != nil || inc.HeldUntil == nil {
			continue
		}
		// Clear hold and send now.
		n.logStepErr("incident hold release", n.d.DB.Write(ctx, func(tx *store.Tx) error {
			cur, err := tx.GetIncident(ctx, inc.Key)
			if err != nil || cur == nil || cur.ClosedAt != nil {
				return err
			}
			cur.HeldUntil = nil
			return tx.PutIncident(ctx, *cur)
		}), "key", inc.Key)
		inc.HeldUntil = nil
		n.logIncident("held_released", inc, &run.ID, "")
		n.logStepErr("incident mail after hold", n.sendIncident(ctx, inc, inc.Kind, "", &run.ID), "key", inc.Key, applog.KeyRunID, run.ID)
	}
	if info.CrashLoop {
		// Release any held incidents on the same target/fy.
		var targetPtr *string
		if run.Target != "" {
			t := run.Target
			targetPtr = &t
		}
		all, err := n.d.DB.OpenIncidents(ctx, targetPtr)
		if err == nil {
			for _, inc := range all {
				if inc.HeldUntil == nil || !status.SameYear(inc.FY, run.FY, WholeDriveRow(run, n.cfg())) {
					continue
				}
				n.logStepErr("incident hold release", n.d.DB.Write(ctx, func(tx *store.Tx) error {
					cur, err := tx.GetIncident(ctx, inc.Key)
					if err != nil || cur == nil || cur.ClosedAt != nil {
						return err
					}
					cur.HeldUntil = nil
					return tx.PutIncident(ctx, *cur)
				}), "key", inc.Key)
				inc.HeldUntil = nil
				n.logIncident("held_released", inc, &run.ID, "crash loop")
				n.logStepErr("incident mail after hold", n.sendIncident(ctx, inc, inc.Kind, "", &run.ID), "key", inc.Key, applog.KeyRunID, run.ID)
			}
		}
	}
	return nil
}

func (n *Notifier) raiseForRun(ctx context.Context, run store.Run, info RunEndInfo) error {
	code, guard, ok := faultCodeForRun(run, info)
	if !ok {
		return nil
	}
	if code == "" {
		code = faults.CodeSYS13
		if n.d.Log != nil {
			n.d.Log.Error("fault code missing on run", applog.KeyEvent, applog.EvIncident, applog.KeyRunID, run.ID)
		}
	}
	f, found := faults.Lookup(code)
	if !found || (f.Class == "mail" && !ReportMailIncident(run.Job, code)) {
		return nil
	}
	// #56: a report whose mail failed is tried again by the runner; the incident is raised only when no retry
	// follows (the follow-up row is the retry).
	if f.Class == "mail" && info.Followup != nil {
		return nil
	}
	// P201: a night with no time left (MISSED budget) is on the dashboard only. It is mailed after
	// notifications.time_limit_nights nights in a row without a full night (default 3, 2.1 B5), counted together
	// with the time-limit nights.
	if code == faults.CodeRUN03 {
		nights, err := n.timeLimitNights(ctx, run)
		if err != nil {
			return err
		}
		if nights < n.cfg().TimeLimitMailNights() {
			return nil
		}
	}
	// The audit skips a target whose first upload is still running. Nothing is wrong: no mail (13 s6.4 step 2c).
	if run.Job == "weekly_audit" && strings.Contains(run.DetailJSON, `"verdict":"first_upload"`) {
		return nil
	}
	switch run.Job {
	case "backup", "weekly_audit", "weekly_report", "monthly_report", "maintenance":
	default:
		return nil
	}
	vars := map[string]string{
		"target": faults.TargetPhrase(run.Target),
		"fy":     FactsYearText(run.FY, wholeDriveRunOrAudit(run, n.cfg())), // #88: "the source folder" in whole-drive mode
		"job":    run.Job,
	}
	if f.Class == "yearfolder" {
		yearFolderVars(vars, run.DetailJSON, n.cfg())
	}
	runCountVars(vars, run, code, n.cfg())
	ev := Event{
		Code:   code,
		Target: run.Target,
		FY:     incidentFY(run.FY, n.cfg()),
		Guard:  guard,
		RunID:  &run.ID,
		Vars:   vars,
	}
	return ignoreNotSent(n.raiseWithFollowup(ctx, ev, run.Job, run.Status, stringOrEmpty(run.StatusReason), info.Followup))
}

// incidentFY is the year a run's incident is keyed by: the row's year, or none in whole-folder mode (#96). That mode
// has no year rows, and a good whole-folder row (no year) closes only incidents with no year: a year row left over
// from before the switch (#44, FAILED AAM-SYS-13) would otherwise leave an incident that never closes.
func incidentFY(rowFY string, cfg *config.Config) string {
	if cfg != nil && cfg.Source.Mode == fy.ModeWholeDrive {
		return ""
	}
	return rowFY
}

func faultCodeForRun(run store.Run, info RunEndInfo) (code string, guard string, shouldRaise bool) {
	reason := stringOrEmpty(run.StatusReason)
	switch status.Status(run.Status) {
	case status.Success, status.SkippedFiles, status.Retired, status.Verified, status.PendingBackup:
		return "", "", false
	case status.Partial:
		switch reason {
		case "first_upload":
			return "", "", false
		case "time_limit":
			// P190, C1: one night at the limit is on the dashboard only. The mail comes from runFactsRunEnd
			// after notifications.time_limit_nights nights in a row.
			return "", "", false
		default:
			return faults.CodeRUN02, "", true
		}
	case status.Blocked:
		g := ""
		switch reason {
		case "g1":
			g = "G1"
		case "target":
			g = "TARGET"
		}
		return stringOrEmpty(run.FaultCode), g, true
	case status.Failed, status.CheckFailed:
		return stringOrEmpty(run.FaultCode), "", true
	case status.Missed:
		if reason == "budget" {
			return faults.CodeRUN03, "", true
		}
		return faults.CodeRUN06, "", true
	case status.Abandoned:
		if info.CrashLoop {
			return faults.CodeRUN05, "", true
		}
		return faults.CodeRUN04, "", true
	case status.AuditIncomplete:
		return faults.CodeAUD02, "", true
	case status.AuditFailed:
		return faults.CodeAUD01, "", true
	default:
		return "", "", false
	}
}

// Raise opens or updates an incident for a non-run event. A mail that could not go out now is not an error:
// the incident stays stored and is retried by Flush.
func (n *Notifier) Raise(ctx context.Context, ev Event) error {
	return ignoreNotSent(n.raiseWithFollowup(ctx, ev, "", "", "", nil))
}

// ReportMailIncident reports whether a mail fault (class "mail") of a finished row becomes an incident (#56):
// only AAM-MAIL-01 and AAM-MAIL-02 of a weekly or monthly report row, the report that could not be sent. It is
// a dashboard incident (faults.Mailed is false for both codes) and closes when a later report of the same kind
// is sent (status.ClosesIncident). Every other mail fault stays banner and Event Log only.
func ReportMailIncident(job, code string) bool {
	switch job {
	case "weekly_report", "monthly_report":
		return code == faults.CodeMAIL01 || code == faults.CodeMAIL02
	default:
		return false
	}
}

// RaiseAndMail is Raise for a caller that has another way to deliver the alert (the watchdog's direct mail).
// It returns an error wrapping ErrNotSent when this call tried to mail the incident and the mail did not go
// out. It returns nil when the mail was sent, when none was due (already mailed, held), and when another
// process holds the send claim, because that process is mailing it.
func (n *Notifier) RaiseAndMail(ctx context.Context, ev Event) error {
	return n.raiseWithFollowup(ctx, ev, "", "", "", nil)
}

func (n *Notifier) raiseWithFollowup(ctx context.Context, ev Event, job, runStatus, runReason string, followup *store.Run) error {
	if n.d.DB == nil {
		return nil
	}
	f, ok := faults.Lookup(ev.Code)
	if !ok {
		return fmt.Errorf("notify: unknown fault code %q", ev.Code)
	}
	if f.Class == "mail" && !ReportMailIncident(job, ev.Code) {
		return nil
	}
	// C1: a dashboard-only fault is stored as an incident (dashboard, reports) and never mailed.
	mailed := faults.Mailed(ev.Code)

	keyTarget := ev.Target
	keyFY := ev.FY
	if ev.Guard == "TARGET" {
		keyFY = ""
	}
	if f.Class == "clock" {
		// One PC clock, one incident for all targets and years (04 F-CLOCK): the key is clock:-:-.
		keyTarget, keyFY = "", ""
	}
	if f.Class == "yearfolder" {
		// AAM-FY-05, AAM-FY-06: the NAS and the cloud read the same source folder, so one incident and one mail
		// per year (P164, P192).
		keyTarget = ""
	}
	key := IncidentKey(f.Class, keyTarget, keyFY, ev.Code, ev.Extra)

	vars := maps.Clone(ev.Vars)
	if vars == nil {
		vars = map[string]string{}
	}
	var rows []store.Run
	if ev.Target != "" {
		t := ev.Target
		var err error
		if rows, err = n.d.DB.ListRuns(ctx, store.RunFilter{Target: &t, Limit: 200}); err != nil {
			return err
		}
	}
	if ev.RunID != nil {
		if run, err := n.d.DB.GetRun(ctx, *ev.RunID); err == nil {
			for k, v := range RunVars(run, ev.Code, n.cfg()) {
				if vars[k] == "" && k == "free" {
					vars[k] = v
				}
			}
		}
	}
	FillVars(vars, ev.Code, n.cfg(), ev.Target, ev.FY, rows)
	ev.Vars = vars
	varsJSON, _ := json.Marshal(ev.Vars)
	now := n.now()

	var (
		toSend   *store.Incident
		sendKind string
		// action and logInc describe the transition for the log line written after the commit (F14).
		action string
		logInc store.Incident
	)

	n.sendMu.Lock()
	err := n.d.DB.Write(ctx, func(tx *store.Tx) error {
		inc, err := tx.GetIncident(ctx, key)
		if err != nil {
			return err
		}
		if inc == nil || inc.ClosedAt != nil {
			var guardPtr *string
			if ev.Guard != "" {
				g := ev.Guard
				guardPtr = &g
			}
			fresh := store.Incident{
				Key:        key,
				Class:      f.Class,
				Kind:       string(f.Kind),
				Critical:   f.Critical,
				FaultCode:  ev.Code,
				Target:     keyTarget,
				FY:         keyFY,
				Job:        job,
				Guard:      guardPtr,
				OpenedAt:   now,
				LastRunID:  ev.RunID,
				DetailJSON: string(varsJSON),
			}
			if !mailed {
				// C1: recorded for the dashboard and the reports, never mailed, so never held either.
				if n.d.Log != nil {
					n.d.Log.Info("incident recorded, dashboard only", applog.KeyEvent, applog.EvIncident, applog.KeyCode, ev.Code)
				}
				action, logInc = "opened_dashboard_only", fresh
				return tx.PutIncident(ctx, fresh)
			}
			if runStatus != "" && Deferrable(runStatus, runReason, f, followup) {
				hu := HeldUntil(*followup)
				fid := followup.ID
				fresh.HeldUntil = &hu
				fresh.FollowupRunID = &fid
				if err := tx.PutIncident(ctx, fresh); err != nil {
					return err
				}
				cfg := n.cfg()
				subj := ev.Code
				if cfg != nil {
					subj = Subject(cfg.FirmName, fresh.Kind, fresh.Critical, faults.Render(ev.Code, ev.Vars).Title)
				}
				_, err := tx.InsertNotification(ctx, store.Notification{
					IncidentKey: &key,
					Kind:        fresh.Kind,
					Audience:    "alerts",
					Subject:     subj,
					Outcome:     "HELD",
					RunID:       ev.RunID,
					CreatedAt:   now,
				})
				action, logInc = "held", fresh
				return err
			}
			if err := tx.PutIncident(ctx, fresh); err != nil {
				return err
			}
			toSend = &fresh
			sendKind = fresh.Kind
			action, logInc = "opened", fresh
			return nil
		}

		// Existing open incident.
		if ev.RunID != nil && inc.LastRunID != nil && *ev.RunID == *inc.LastRunID {
			return nil
		}
		inc.LastRunID = ev.RunID
		inc.DetailJSON = mergeVarsJSON(inc.DetailJSON, ev.Vars)
		inc.Critical = inc.Critical || f.Critical

		if !mailed {
			// C1: a dashboard-only incident only takes the new facts.
			action, logInc = "updated", *inc
			return tx.PutIncident(ctx, *inc)
		}

		escalated := false
		if inc.Kind == "WARNING" && string(f.Kind) == "ACTION" {
			inc.Kind = "ACTION"
			escalated = true
		}

		if inc.HeldUntil != nil {
			if followup != nil && (inc.FollowupRunID == nil || followup.ID != *inc.FollowupRunID) {
				inc.HeldUntil = nil
				if err := tx.PutIncident(ctx, *inc); err != nil {
					return err
				}
				cp := *inc
				toSend = &cp
				sendKind = cp.Kind
				action, logInc = "held_released", cp
				return nil
			}
			action, logInc = "updated_held", *inc
			return tx.PutIncident(ctx, *inc)
		}

		if inc.FirstMailedAt == nil || escalated {
			if err := tx.PutIncident(ctx, *inc); err != nil {
				return err
			}
			cp := *inc
			toSend = &cp
			sendKind = cp.Kind
			action, logInc = "updated", cp
			if escalated {
				action = "escalated"
			}
			return nil
		}

		// Already mailed, no upgrade -> SUPPRESSED.
		if err := tx.PutIncident(ctx, *inc); err != nil {
			return err
		}
		action, logInc = "suppressed", *inc
		nextStr := "never"
		if inc.FirstMailedAt != nil && inc.LastSentAt != nil {
			if nt, ok := NextRepeatAt(inc.Class, inc.Kind, inc.Critical, *inc.FirstMailedAt, *inc.LastSentAt, inc.Sends); ok {
				nextStr = buildinfo.TS(nt)
			}
		}
		msg := fmt.Sprintf("already reported at %s; next reminder %s", buildinfo.TS(*inc.FirstMailedAt), nextStr)
		cfg := n.cfg()
		subj := ev.Code
		if cfg != nil {
			subj = Subject(cfg.FirmName, inc.Kind, inc.Critical, faults.Render(ev.Code, ev.Vars).Title)
		}
		_, err = tx.InsertNotification(ctx, store.Notification{
			IncidentKey: &key,
			Kind:        inc.Kind,
			Audience:    "alerts",
			Subject:     subj,
			Outcome:     "SUPPRESSED",
			Error:       &msg,
			RunID:       ev.RunID,
			CreatedAt:   now,
		})
		return err
	})
	n.sendMu.Unlock()
	if err != nil {
		return err
	}
	if action != "" {
		n.logIncident(action, logInc, ev.RunID, "")
	}
	if toSend != nil {
		return n.sendIncident(ctx, *toSend, sendKind, "", ev.RunID)
	}
	return nil
}

// sendIncident mails inc once. Except for RESOLVED (sent only by the caller that closed the incident), it first
// claims the incident in the database (A3, review finding C): if another process holds the claim or has mailed
// it since inc was read, nothing is sent and the result is nil. A mail that did not go out returns an error
// wrapping ErrNotSent.
func (n *Notifier) sendIncident(ctx context.Context, inc store.Incident, kind, reminder string, runID *int64) error {
	if !faults.Mailed(inc.FaultCode) {
		// C1: no first mail, reminder or resolve mail for a dashboard-only fault, also for an incident stored
		// (and perhaps mailed) before this rule.
		return nil
	}
	cfg := n.cfg()
	if cfg == nil {
		return fmt.Errorf("%w: no settings", ErrNotSent)
	}
	if kind != "RESOLVED" {
		ok, token, err := n.d.DB.ClaimIncidentSend(ctx, inc.Key, inc.Sends, n.now(), store.IncidentClaimTTL)
		if err != nil {
			// Not claimed and not sent; the stored incident is retried by a later Flush.
			if n.d.Log != nil {
				n.d.Log.Warn("incident send claim failed", applog.KeyEvent, applog.EvIncident, "key", inc.Key, applog.KeyCode, inc.FaultCode, "err", err.Error())
			}
			return fmt.Errorf("%w: send claim failed: %v", ErrNotSent, err)
		}
		if !ok {
			if n.d.Log != nil {
				n.d.Log.Info("incident mail skipped: another process is sending it or has sent it",
					applog.KeyEvent, applog.EvIncident, applog.KeyCode, inc.FaultCode)
			}
			return nil
		}
		defer func() {
			if err := n.d.DB.ReleaseIncidentSend(context.WithoutCancel(ctx), inc.Key, token); err != nil && n.d.Log != nil {
				n.d.Log.Warn("incident send claim not released (it expires by itself)", applog.KeyEvent, applog.EvIncident, "err", err.Error())
			}
		}()
	}
	var vars map[string]string
	_ = json.Unmarshal([]byte(inc.DetailJSON), &vars)

	var inReplyTo string
	var refs []string
	if inc.RootMessageID != nil && *inc.RootMessageID != "" {
		inReplyTo = *inc.RootMessageID
		refs = []string{*inc.RootMessageID}
	}
	firstReported := ""
	if inc.FirstMailedAt != nil {
		firstReported = inc.FirstMailedAt.Format(time.RFC3339) // composeAlertMail makes it readable
	}
	openFor := ""
	if kind == "RESOLVED" && inc.FirstMailedAt != nil {
		if d := n.now().Sub(*inc.FirstMailedAt); d >= 0 {
			openFor = humanDuration(d)
		}
	}
	m := composeAlertMail(cfg, n.d.Env, "alerts", kind, inc.Critical, inc.FaultCode, vars, inc.Target, inc.FY, runID, reminder, firstReported, inReplyTo, refs, alertExtra{OpenFor: openFor})

	if len(m.To) == 0 {
		_, err := n.d.DB.InsertNotification(ctx, store.Notification{
			IncidentKey: &inc.Key,
			Kind:        kind,
			Audience:    "alerts",
			Subject:     m.Subject,
			Outcome:     string(mail.NO_RECIPIENTS),
			RunID:       runID,
			CreatedAt:   n.now(),
		})
		if n.d.Log != nil {
			n.d.Log.Warn("mail not sent", applog.KeyEvent, applog.EvMail, "outcome", string(mail.NO_RECIPIENTS), "why", "no recipients are set",
				"kind", kind, "audience", "alerts", "incident", inc.Key, applog.KeyCode, inc.FaultCode, applog.KeyRunID, derefInt64(runID))
			if err != nil {
				n.d.Log.Error("mail record not written", applog.KeyEvent, applog.EvMail, "kind", kind, "subject", m.Subject, "err", err.Error())
			}
		}
		return errors.Join(fmt.Errorf("%w: no recipients", ErrNotSent), err)
	}

	var password string
	if n.d.Secrets == nil {
		err := n.recordSecretsFailure(ctx, &inc.Key, kind, "alerts", m.Subject, runID, "secrets provider not configured")
		return errors.Join(fmt.Errorf("%w: secrets provider not configured", ErrNotSent), err)
	}
	sec, err := n.d.Secrets()
	if err != nil {
		rerr := n.recordSecretsFailure(ctx, &inc.Key, kind, "alerts", m.Subject, runID, fmt.Sprintf("%s: %v", faults.CodeSYS14, err))
		return errors.Join(fmt.Errorf("%w: stored password unreadable: %v", ErrNotSent, err), rerr)
	}
	password = sec.SMTPPassword

	res := n.d.Send(ctx, mailSettings(cfg), password, m)
	n.recordMailResult(ctx, &inc.Key, kind, "alerts", m.Subject, runID, len(m.To), inc.FaultCode, res)
	n.updateBannerFromResult(ctx, res)
	if res.Outcome == mail.SENT {
		now := n.now()
		uerr := n.d.DB.Write(ctx, func(tx *store.Tx) error {
			cur, err := tx.GetIncident(ctx, inc.Key)
			if err != nil || cur == nil {
				return err
			}
			if cur.FirstMailedAt == nil {
				cur.FirstMailedAt = &now
			}
			if (cur.RootMessageID == nil || *cur.RootMessageID == "") && res.MessageID != "" {
				mid := res.MessageID
				cur.RootMessageID = &mid
			}
			cur.LastSentAt = &now
			cur.Sends++
			return tx.PutIncident(ctx, *cur)
		})
		if uerr != nil && n.d.Log != nil {
			// The mail went out but the incident was not updated: the same mail may be sent again.
			n.d.Log.Error("incident not updated after mail sent", applog.KeyEvent, applog.EvIncident, "key", inc.Key, applog.KeyCode, inc.FaultCode, "err", uerr.Error())
		}
		return nil
	}
	if res.Outcome == mail.FAILED_PERM || res.Outcome == mail.FAILED_TEMP {
		n.writeMailFailureEventLog(res, m.Subject)
	}
	return fmt.Errorf("%w: %s (code %d): %s", ErrNotSent, res.Outcome, res.SMTPCode, res.Err)
}

func (n *Notifier) recordSecretsFailure(ctx context.Context, key *string, kind, audience, subject string, runID *int64, errText string) error {
	n.setBanner(ctx, BannerCodeOther)
	_, err := n.d.DB.InsertNotification(ctx, store.Notification{
		IncidentKey: key,
		Kind:        kind,
		Audience:    audience,
		Subject:     subject,
		Outcome:     string(mail.FAILED_PERM),
		Error:       &errText,
		RunID:       runID,
		CreatedAt:   n.now(),
	})
	if n.d.Log != nil {
		n.d.Log.Warn("mail not sent", applog.KeyEvent, applog.EvMail, "outcome", string(mail.FAILED_PERM), "why", errText,
			"kind", kind, "audience", audience, "incident", derefStr(key), applog.KeyRunID, derefInt64(runID))
		if err != nil {
			n.d.Log.Error("mail record not written", applog.KeyEvent, applog.EvMail, "kind", kind, "subject", subject, "err", err.Error())
		}
	}
	return err
}

func (n *Notifier) recordMailResult(ctx context.Context, key *string, kind, audience, subject string, runID *int64, recipients int, code string, res mail.Result) {
	var errPtr, midPtr *string
	var codePtr *int
	if res.Err != "" {
		e := res.Err
		errPtr = &e
	}
	if res.MessageID != "" {
		mid := res.MessageID
		midPtr = &mid
	}
	if res.SMTPCode != 0 {
		c := res.SMTPCode
		codePtr = &c
	}
	if n.d.DB != nil {
		if _, ierr := n.d.DB.InsertNotification(ctx, store.Notification{
			IncidentKey: key,
			Kind:        kind,
			Audience:    audience,
			Subject:     subject,
			Outcome:     string(res.Outcome),
			Error:       errPtr,
			SMTPCode:    codePtr,
			MessageID:   midPtr,
			RunID:       runID,
			CreatedAt:   n.now(),
		}); ierr != nil && n.d.Log != nil {
			n.d.Log.Error("mail record not written", applog.KeyEvent, applog.EvMail, "kind", kind, "subject", subject, "err", ierr.Error())
		}
	}
	if n.d.Log != nil {
		lvl := slog.LevelInfo
		if res.Outcome != mail.SENT {
			lvl = slog.LevelWarn
		}
		n.d.Log.Log(ctx, lvl, "mail send", applog.KeyEvent, applog.EvMail, "kind", kind, "audience", audience,
			"incident", derefStr(key), applog.KeyCode, code, applog.KeyRunID, derefInt64(runID),
			"outcome", string(res.Outcome), "smtp_code", res.SMTPCode, "attempts", res.Attempts,
			"auth_rejected", res.AuthRejected, "recipients", recipients, "err", res.Err)
	}
}

func (n *Notifier) writeMailFailureEventLog(res mail.Result, subject string) {
	code := BannerCodeOther
	if res.AuthRejected || res.SMTPCode == 535 || res.SMTPCode == 534 {
		code = BannerCodeAuth
	}
	_ = n.writeEventLog(210, "ERROR", fmt.Sprintf("%s: %s - %s", code, subject, res.Err))
}

func (n *Notifier) writeEventLog(id int, level, msg string) error {
	if n.d.EventLog == nil {
		return nil
	}
	var err error
	switch level {
	case "INFO":
		err = n.d.EventLog.Info(id, msg)
	case "WARN":
		err = n.d.EventLog.Warning(id, msg)
	default:
		err = n.d.EventLog.Error(id, msg)
	}
	if err != nil && n.d.Log != nil {
		n.d.Log.Warn("eventlog write failed", applog.KeyEvent, applog.EvEventlog, "id", id, "err", err.Error())
	}
	return err
}

// CloseKey closes an open incident by exact key and sends RESOLVED if applicable.
func (n *Notifier) CloseKey(ctx context.Context, key, note string) error {
	if n.d.DB == nil {
		return nil
	}
	inc, err := n.d.DB.GetIncident(ctx, key)
	if err != nil || inc == nil || inc.ClosedAt != nil {
		return err
	}
	return n.closeIncident(ctx, *inc, note, nil)
}

// CloseFor closes open incidents matching target, fy, and classes.
func (n *Notifier) CloseFor(ctx context.Context, target, fy string, classes []string, note string) ([]string, error) {
	if n.d.DB == nil {
		return nil, nil
	}
	var tPtr *string
	if target != "" {
		t := target
		tPtr = &t
	}
	open, err := n.d.DB.OpenIncidents(ctx, tPtr)
	if err != nil {
		return nil, err
	}
	classSet := make(map[string]bool, len(classes))
	for _, c := range classes {
		classSet[c] = true
	}
	var closed []string
	for _, inc := range open {
		if fy != "" && inc.FY != "" && inc.FY != fy {
			continue
		}
		if len(classSet) > 0 && !classSet[inc.Class] {
			continue
		}
		if err := n.closeIncident(ctx, inc, note, nil); err == nil {
			closed = append(closed, inc.Key)
		} else {
			n.logStepErr("incident close", err, "key", inc.Key)
		}
	}
	return closed, nil
}

// AuditEnd handles occurrence-level close of class audit.
func (n *Notifier) AuditEnd(ctx context.Context, target string, allOK bool, lastRunID int64) error {
	if !allOK || n.d.DB == nil {
		return nil
	}
	t := target
	open, err := n.d.DB.OpenIncidents(ctx, &t)
	if err != nil {
		return err
	}
	for _, inc := range open {
		if inc.Class == "audit" {
			n.logStepErr("audit incident close", n.closeIncident(ctx, inc, "audit_ok", &lastRunID), "key", inc.Key, applog.KeyRunID, lastRunID)
		}
	}
	return nil
}

// closeIncident closes inc and mails RESOLVED when it was mailed. Only the caller whose UPDATE closed it sends
// the RESOLVED mail, so the service and the watchdog closing it at once mail it once (review finding C). A
// RESOLVED mail that does not go out is not an error: the incident is closed.
func (n *Notifier) closeIncident(ctx context.Context, inc store.Incident, note string, runID *int64) error {
	closed, err := n.d.DB.CloseOpenIncident(ctx, inc.Key, n.now(), note)
	if err != nil || !closed {
		return err
	}
	n.logIncident("closed", inc, runID, note)
	if inc.FirstMailedAt == nil || !shouldSendResolved(inc.Class, note) {
		return nil
	}
	// The closed incident has no RESOLVED mail yet until this send is recorded, so flushResolved would send the
	// same mail from another goroutine (the light worker) at the same time. One sender at a time: take the same
	// claim flushResolved takes. If it holds the claim, it sends the mail.
	ok, token, err := n.d.DB.ClaimClosedIncidentSend(ctx, inc.Key, inc.Sends, n.now(), store.IncidentClaimTTL)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	defer func() { _ = n.d.DB.ReleaseIncidentSend(context.WithoutCancel(ctx), inc.Key, token) }()
	return ignoreNotSent(n.sendIncident(ctx, inc, "RESOLVED", "", runID))
}

func shouldSendResolved(class, note string) bool {
	switch class {
	case "run_failed", "blocked", "crash_loop", "stale", "audit", "service", "clock", "locked", "snapshot", "names", "yearfolder":
		return true
	case "final":
		return note == "good_run"
	case "deletion":
		// P255(3): one RESOLVED mail when a large-deletion notice closes. Only the note written since 2.1: a
		// notice closed by 2.0.3 ("notice_done", no mail by design then) is not mailed late by flushResolved.
		return note == DeletionClosedNote
	default:
		return false
	}
}

// OneOff sends an INFO or WARNING mail without creating an incident row. It is one attempt with no retry: it
// returns an error wrapping ErrNotSent when the mail did not go out, so a caller that must deliver it (the
// watchdog's kill mails) can try again later or send it directly. A dashboard-only code (C1) is not sent and
// returns nil.
func (n *Notifier) OneOff(ctx context.Context, kind, code string, vars map[string]string, runID *int64) error {
	if !faults.Mailed(code) {
		return nil // C1: dashboard only
	}
	cfg := n.cfg()
	if cfg == nil {
		return fmt.Errorf("%w: no settings", ErrNotSent)
	}
	audience := "alerts"
	if kind == "INFO" {
		audience = "reports"
	}
	m := composeAlertMail(cfg, n.d.Env, audience, kind, false, code, vars, "", "", runID, "", "", "", nil)
	if len(m.To) == 0 {
		if n.d.DB != nil {
			_, err := n.d.DB.InsertNotification(ctx, store.Notification{
				Kind:      kind,
				Audience:  audience,
				Subject:   m.Subject,
				Outcome:   string(mail.NO_RECIPIENTS),
				RunID:     runID,
				CreatedAt: n.now(),
			})
			if n.d.Log != nil {
				n.d.Log.Warn("mail not sent", applog.KeyEvent, applog.EvMail, "outcome", string(mail.NO_RECIPIENTS), "why", "no recipients are set",
					"kind", kind, "audience", audience, applog.KeyCode, code, applog.KeyRunID, derefInt64(runID))
				if err != nil {
					n.d.Log.Error("mail record not written", applog.KeyEvent, applog.EvMail, "kind", kind, "subject", m.Subject, "err", err.Error())
				}
			}
			return errors.Join(fmt.Errorf("%w: no recipients", ErrNotSent), err)
		}
		return fmt.Errorf("%w: no recipients", ErrNotSent)
	}
	if n.d.Secrets == nil {
		err := n.recordSecretsFailure(ctx, nil, kind, audience, m.Subject, runID, "secrets provider not configured")
		return errors.Join(fmt.Errorf("%w: secrets provider not configured", ErrNotSent), err)
	}
	sec, err := n.d.Secrets()
	if err != nil {
		rerr := n.recordSecretsFailure(ctx, nil, kind, audience, m.Subject, runID, fmt.Sprintf("%s: %v", faults.CodeSYS14, err))
		return errors.Join(fmt.Errorf("%w: stored password unreadable: %v", ErrNotSent, err), rerr)
	}
	res := n.d.Send(ctx, mailSettings(cfg), sec.SMTPPassword, m)
	n.recordMailResult(ctx, nil, kind, audience, m.Subject, runID, len(m.To), code, res)
	n.updateBannerFromResult(ctx, res)
	if res.Outcome != mail.SENT {
		return fmt.Errorf("%w: %s (code %d): %s", ErrNotSent, res.Outcome, res.SMTPCode, res.Err)
	}
	return nil
}

// SendReport sends a report email to the reports audience.
func (n *Notifier) SendReport(ctx context.Context, r ReportMail) (ReportResult, error) {
	cfg := n.cfg()
	if cfg == nil {
		return ReportResult{Outcome: string(mail.FAILED_PERM), Err: "nil config"}, nil
	}
	to := Recipients(cfg, "reports")
	recipients := len(to)
	if len(to) == 0 {
		return ReportResult{Outcome: string(mail.NO_RECIPIENTS)}, nil
	}
	if n.d.Secrets == nil {
		_ = n.recordSecretsFailure(ctx, nil, "REPORT", "reports", r.Subject, &r.RunID, "secrets provider not configured")
		return ReportResult{Outcome: string(mail.FAILED_PERM), Err: "secrets provider not configured"}, nil
	}
	sec, err := n.d.Secrets()
	if err != nil {
		_ = n.recordSecretsFailure(ctx, nil, "REPORT", "reports", r.Subject, &r.RunID, err.Error())
		return ReportResult{Outcome: string(mail.FAILED_PERM), Err: err.Error()}, nil
	}
	res := n.d.Send(ctx, mailSettings(cfg), sec.SMTPPassword, mail.Mail{
		To:          to,
		Subject:     r.Subject,
		HTML:        r.HTML,
		Text:        r.Text,
		Attachments: r.Attachments,
	})
	n.recordMailResult(ctx, nil, "REPORT", "reports", r.Subject, &r.RunID, recipients, "", res)
	n.updateBannerFromResult(ctx, res)
	return ReportResult{
		Recipients:   recipients,
		Outcome:      string(res.Outcome),
		SMTPCode:     res.SMTPCode,
		AuthRejected: res.AuthRejected,
		Quota:        res.Quota,
		Err:          res.Err,
		MessageID:    res.MessageID,
	}, nil
}

// ReleaseDueHolds clears expired holds whose follow-up is QUEUED, terminal non-good, or missing (DB only, no network).
func (n *Notifier) ReleaseDueHolds(ctx context.Context, now time.Time) (int, error) {
	_, tolerate := n.clockView(ctx, now)
	released, err := n.releaseDueHolds(ctx, now, tolerate)
	return len(released), err
}

// clockView reads the stored clock state (settings clock_state, written by core/clockwatch) for the mail rules
// of PB2: episodeOpen pauses reminders and RESOLVED retries; tolerate lets a stamp dated more than
// schedule.FutureTolerance ahead be ignored (schedule.ToleratesFutureStamps). A state that cannot be read or
// parsed gives neither, which is the behaviour from before these rules.
func (n *Notifier) clockView(ctx context.Context, now time.Time) (episodeOpen, tolerate bool) {
	if n.d.DB == nil {
		return false, false
	}
	st, err := n.d.DB.ClockState(ctx)
	if err != nil {
		if n.d.Log != nil {
			n.d.Log.Warn("clock state unreadable: mail timing rules for a wrong clock not applied", applog.KeyEvent, applog.EvIncident, "err", err.Error())
		}
		return false, false
	}
	return st.EpisodeOpen(), st.ToleratesFutureStamps(now)
}

// releaseDueHolds is ReleaseDueHolds that also returns the keys it released. With tolerate, a hold dated more
// than schedule.FutureTolerance ahead (written while the clock was ahead) is expired too (PB2): it cannot be
// true. One mail, perhaps early.
func (n *Notifier) releaseDueHolds(ctx context.Context, now time.Time, tolerate bool) (map[string]bool, error) {
	released := map[string]bool{}
	if n.d.DB == nil {
		return released, nil
	}
	expired, err := n.d.DB.HeldExpired(ctx, now)
	if err != nil {
		return nil, err
	}
	if tolerate {
		future, err := n.d.DB.HeldAfter(ctx, HeldFutureLimit(now))
		if err != nil {
			return nil, err
		}
		expired = append(expired, future...)
	}
	for _, inc := range expired {
		if inc.FollowupRunID != nil {
			f, err := n.d.DB.GetRun(ctx, *inc.FollowupRunID)
			if err == nil && f.Status == string(status.Running) {
				continue
			}
		}
		err := n.d.DB.Write(ctx, func(tx *store.Tx) error {
			cur, err := tx.GetIncident(ctx, inc.Key)
			if err != nil || cur == nil || cur.ClosedAt != nil || cur.HeldUntil == nil {
				return err
			}
			cur.HeldUntil = nil
			return tx.PutIncident(ctx, *cur)
		})
		if err == nil {
			released[inc.Key] = true
		}
	}
	return released, nil
}

// Flush releases expired holds and sends due PENDING mails and the reminders of open critical incidents (P164).
// Incidents of a destination that is switched off are skipped: they were mailed one last time at switch-off (P183).
// Dashboard-only incidents (C1, faults.Mailed) are never mailed.
// While the auth banner (535) is set, Flush makes one send attempt; if that attempt fails the
// banner stays set and the rest of the round is skipped (spec 14 s6.11, s6.12 step 4, s10).
//
// The clock (PB2, P231): while a clock episode is open, Flush sends first mails only (the clock mail must go
// out, and so does the clock alert's own 7-day reminder); other reminders and RESOLVED retries wait, because their stamps were written under another clock. Otherwise,
// when the clock is trusted (clockView), a stamp dated more than schedule.FutureTolerance ahead never holds a
// mail back: it was written while the clock was ahead, and the next attempt writes a true one (TIME-5).
func (n *Notifier) Flush(ctx context.Context) error {
	if n.d.DB == nil {
		return nil
	}
	// The lock covers the decision phase only (R4-7); the sends below run outside it, guarded by the
	// database send claim, so a slow SMTP server does not hold up the workers' raises.
	n.sendMu.Lock()
	now := n.now()
	episodeOpen, tolerate := n.clockView(ctx, now)
	released, err := n.releaseDueHolds(ctx, now, tolerate)
	var open []store.Incident
	if err == nil {
		open, err = n.d.DB.OpenIncidents(ctx, nil)
	}
	n.sendMu.Unlock()
	if err != nil {
		return err
	}
	authBlocked := n.authBannerSet(ctx)
	attempted := false
	for _, inc := range open {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if inc.HeldUntil != nil || n.destOff(inc.Target) || !faults.Mailed(inc.FaultCode) {
			continue
		}
		if authBlocked && attempted {
			break
		}
		if inc.FirstMailedAt == nil {
			// A hold released in this round is sent now; the PENDING resend rule does not delay it.
			if !released[inc.Key] {
				last, err := n.d.DB.LastNotificationFor(ctx, inc.Key)
				if err != nil {
					continue
				}
				if last != nil && now.Sub(last.CreatedAt) < MailResendAfter && !schedule.IgnoreFutureStamp(last.CreatedAt, now, tolerate) {
					continue
				}
			}
			failed := n.sendIncident(ctx, inc, inc.Kind, "", inc.LastRunID) != nil
			attempted = true
			authBlocked = n.authBannerSet(ctx)
			if failed {
				return nil // R4-7: one failed attempt per round; the next tick takes the next incident
			}
			continue
		}
		if inc.LastSentAt != nil && (!episodeOpen || inc.Class == "clock") {
			if nextAt, ok := NextRepeatAt(inc.Class, inc.Kind, inc.Critical, *inc.FirstMailedAt, *inc.LastSentAt, inc.Sends); ok {
				// A last mail dated in the future (clock was ahead) does not put the reminder off (PB2).
				if !now.Before(nextAt) || schedule.IgnoreFutureStamp(*inc.LastSentAt, now, tolerate) {
					// A2: a reminder that did not go out is tried again only MailResendAfter after the failed
					// attempt, as a first mail is, not on every flush.
					if n.reminderCoolingDown(ctx, inc, now, tolerate) {
						continue
					}
					rem := fmt.Sprintf("First reported: %s. This is reminder %d.", faults.FormatDateTime(*inc.FirstMailedAt), inc.Sends)
					failed := n.sendIncident(ctx, inc, inc.Kind, rem, inc.LastRunID) != nil
					attempted = true
					authBlocked = n.authBannerSet(ctx)
					if failed {
						return nil // R4-7
					}
				}
			}
		}
	}
	if (authBlocked && attempted) || episodeOpen {
		return nil
	}
	return n.flushResolved(ctx, now, tolerate)
}

// resolvedRetryWindow is how long after it closed an incident's unsent RESOLVED mail is still retried.
const resolvedRetryWindow = 7 * 24 * time.Hour

// flushResolved sends the RESOLVED mail of a mailed incident that closed while its first RESOLVED attempt
// failed (R4-6): the row is closed, so the open-incident loop never sees it. It uses the same resend rule as a
// first mail (MailResendAfter after the last failed attempt) and makes at most one attempt per round. With
// tolerate (PB2), an attempt dated in the future does not cool, and a close dated in the future cannot order the
// attempts: then a RESOLVED mail sent after the close is recognised by being the newest attempt.
func (n *Notifier) flushResolved(ctx context.Context, now time.Time, tolerate bool) error {
	list, err := n.d.DB.ClosedWithoutResolved(ctx, now.Add(-resolvedRetryWindow))
	if err != nil {
		return err
	}
	for _, inc := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		note := ""
		if inc.CloseNote != nil {
			note = *inc.CloseNote
		}
		// Closes made outside closeIncident never meant a RESOLVED mail (destination switched off, install check).
		if note == "dest_off_approved" || note == "install_check_ok" {
			continue
		}
		if n.destOff(inc.Target) || !faults.Mailed(inc.FaultCode) || !shouldSendResolved(inc.Class, note) {
			continue
		}
		closedFuture := inc.ClosedAt != nil && schedule.IgnoreFutureStamp(*inc.ClosedAt, now, tolerate)
		cooling := func() bool {
			last, err := n.d.DB.LastSendAttemptFor(ctx, inc.Key)
			if err != nil || last == nil || inc.ClosedAt == nil {
				return false
			}
			if last.Kind == "RESOLVED" && last.Outcome == string(mail.SENT) {
				return true // sent after the close; the query cannot see it because closed_at is in the future
			}
			if schedule.IgnoreFutureStamp(last.CreatedAt, now, tolerate) {
				return false
			}
			return (closedFuture || !last.CreatedAt.Before(*inc.ClosedAt)) && now.Sub(last.CreatedAt) < MailResendAfter
		}
		if cooling() {
			continue
		}
		// One sender at a time across the service and the watchdog; the check is repeated under the claim.
		ok, token, err := n.d.DB.ClaimClosedIncidentSend(ctx, inc.Key, inc.Sends, now, store.IncidentClaimTTL)
		if err != nil || !ok {
			continue
		}
		if !cooling() {
			n.logStepErr("resolved mail resend", n.sendIncident(ctx, inc, "RESOLVED", "", inc.LastRunID), "key", inc.Key)
		}
		_ = n.d.DB.ReleaseIncidentSend(context.WithoutCancel(ctx), inc.Key, token)
		return nil
	}
	return nil
}

// reminderCoolingDown reports whether the newest send attempt of inc failed after its last sent mail and less
// than MailResendAfter ago (A2). An unreadable history does not block the reminder. With tolerate (PB2), a stamp
// dated in the future is ignored: an attempt so dated does not cool, and a last mail so dated does not hide the
// true attempts made since (they would otherwise never count as "after" it, and the reminder would be tried on
// every flush).
func (n *Notifier) reminderCoolingDown(ctx context.Context, inc store.Incident, now time.Time, tolerate bool) bool {
	last, err := n.d.DB.LastSendAttemptFor(ctx, inc.Key)
	if err != nil || last == nil || last.Outcome == string(mail.SENT) {
		return false
	}
	if schedule.IgnoreFutureStamp(last.CreatedAt, now, tolerate) {
		return false
	}
	if inc.LastSentAt != nil && !schedule.IgnoreFutureStamp(*inc.LastSentAt, now, tolerate) && !last.CreatedAt.After(*inc.LastSentAt) {
		return false
	}
	return now.Sub(last.CreatedAt) < MailResendAfter
}

// authBannerSet reports whether the auth (535) banner is currently set.
func (n *Notifier) authBannerSet(ctx context.Context) bool {
	code, _, ok := n.GetBanner(ctx)
	return ok && code == BannerCodeAuth
}

// TestMail is the outcome of one mail of SendTest (L5): which list it went to, its recipients, the sample kind (empty
// for the plain test mail) and the mail outcome (SENT, FAILED, ...).
type TestMail struct {
	List    string // "alerts", "reports", or "alerts+reports" when the two lists are the same
	To      []string
	Sample  string // "", or ACTION, CRITICAL, WARNING, RESOLVED, INFO
	Outcome string
}

// SendTest sends test mail(s) to alerts (and reports if different).
func (n *Notifier) SendTest(ctx context.Context, samples bool) ([]TestMail, error) {
	cfg := n.cfg()
	if cfg == nil {
		return nil, fmt.Errorf("notify: nil config")
	}
	if n.d.Secrets == nil {
		return nil, fmt.Errorf("notify: secrets provider not configured")
	}
	sec, err := n.d.Secrets()
	if err != nil {
		return nil, err
	}

	alertsTo := Recipients(cfg, "alerts")
	reportsTo := Recipients(cfg, "reports")
	subj := Subject(cfg.FirmName, "INFO", false, "Test email")

	var outcomes []TestMail
	sendOne := func(list, sample string, to []string, s, html, text string) {
		res := n.d.Send(ctx, mailSettings(cfg), sec.SMTPPassword, mail.Mail{
			To:      to,
			Subject: s,
			HTML:    html,
			Text:    text,
		})
		n.recordMailResult(ctx, nil, "INFO", "alerts", s, nil, len(to), "", res)
		n.updateBannerFromResult(ctx, res)
		outcomes = append(outcomes, TestMail{List: list, To: to, Sample: sample, Outcome: string(res.Outcome)})
	}

	if equalStringSetsFold(alertsTo, reportsTo) {
		sendOne("alerts+reports", "", alertsTo, subj, testMailHTML, testMailText)
	} else {
		sendOne("alerts", "", alertsTo, subj, testMailHTML, testMailText)
		sendOne("reports", "", reportsTo, subj, testMailHTML, testMailText)
	}

	if samples {
		// One sample per kind (03 s7.1): ACTION, its CRITICAL form (ACTION with critical=true, subject [AAM Backup CRITICAL]),
		// WARNING, RESOLVED and INFO. Each goes to the alerts list only.
		vars := map[string]string{"target": "cloud", "fy": "FY26-27"}
		samplesOf := []struct {
			kind     string
			critical bool
		}{
			{"ACTION", false},
			{"ACTION", true},
			{"WARNING", false},
			{"RESOLVED", false},
			{"INFO", false},
		}
		for _, k := range samplesOf {
			m := composeAlertMail(cfg, n.d.Env, "alerts", k.kind, k.critical, faults.CodeCLD01, vars, "cloud", "FY26-27", nil, "", buildinfo.TS(n.now()), "", nil)
			sample := k.kind
			if k.critical {
				sample = "CRITICAL"
			}
			sendOne("alerts", sample, alertsTo, m.Subject, m.HTML, m.Text)
		}
	}
	return outcomes, nil
}

func equalStringSetsFold(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]bool, len(a))
	for _, x := range a {
		set[strings.ToLower(x)] = true
	}
	for _, y := range b {
		if !set[strings.ToLower(y)] {
			return false
		}
	}
	return true
}

func mailSettings(cfg *config.Config) mail.Settings {
	return mail.Settings{
		Host:     cfg.Notifications.SMTPHost,
		Port:     cfg.Notifications.SMTPPort,
		Username: cfg.Notifications.SMTPUsername,
		Sender:   cfg.Notifications.Sender,
	}
}

func stringOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// mergeVarsJSON is the detail of an open incident raised again: the new event's variables over the stored ones.
// A variable the new event does not carry keeps its stored value, so a later raise of the same fault from another
// path (for example a run row ending with the clock fault the clock watcher raised with {skew}) does not erase
// it. A stored detail that is not a JSON object is replaced.
func mergeVarsJSON(stored string, vars map[string]string) string {
	merged := map[string]any{}
	if stored != "" {
		if err := json.Unmarshal([]byte(stored), &merged); err != nil || merged == nil {
			merged = map[string]any{}
		}
	}
	for k, v := range vars {
		merged[k] = v
	}
	if len(merged) == 0 && vars == nil {
		return "null"
	}
	bs, err := json.Marshal(merged)
	if err != nil {
		return stored
	}
	return string(bs)
}

// logStepErr logs an error that a caller used to drop (F4). A mail that did not go out (ErrNotSent) is already
// recorded in notifications, so it is INFO; anything else is WARN. Nothing else changes: the caller still ignores it.
func (n *Notifier) logStepErr(site string, err error, attrs ...any) {
	if err == nil || n.d.Log == nil {
		return
	}
	base := append([]any{applog.KeyEvent, applog.EvIncident, "err", err.Error()}, attrs...)
	if errors.Is(err, ErrNotSent) {
		n.d.Log.Info(site+" (mail not sent, recorded in notifications)", base...)
		return
	}
	n.d.Log.Warn(site+" failed", base...)
}

func derefInt64(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// logIncident writes one line per incident transition (F14). Call it after the transaction has committed.
func (n *Notifier) logIncident(action string, inc store.Incident, runID *int64, note string) {
	if n.d.Log == nil {
		return
	}
	attrs := []any{applog.KeyEvent, applog.EvIncident, "action", action, "key", inc.Key, applog.KeyCode, inc.FaultCode,
		applog.KeyTarget, inc.Target, applog.KeyFY, inc.FY, applog.KeyRunID, derefInt64(runID),
		"kind", inc.Kind, "critical", inc.Critical, "note", note}
	if inc.HeldUntil != nil {
		attrs = append(attrs, "held_until", buildinfo.TS(*inc.HeldUntil))
	}
	n.d.Log.Info("incident", attrs...)
}

// The body of the plain test email.
const (
	testMailText = "This is a test email from AAM Backup. Email works. You do not need to do anything."
	testMailHTML = `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Test email</title></head>` +
		`<body style="margin:0;padding:0;background:#f1f4f8;font-family:'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#1c2b3f;" bgcolor="#f1f4f8">` +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" bgcolor="#f1f4f8"><tr><td align="center" style="padding:16px 8px;">` +
		`<table role="presentation" width="640" cellpadding="0" cellspacing="0" bgcolor="#ffffff" style="width:640px;max-width:100%;background:#ffffff;border:1px solid #d5dde8;border-radius:12px;">` +
		`<tr><td bgcolor="#1d4ed8" style="background:#1d4ed8;padding:20px 24px;border-radius:12px 12px 0 0;color:#ffffff;">` +
		`<div style="font-size:13px;line-height:18px;color:#d6e2fb;">AAM Backup</div>` +
		`<div style="font-size:13px;font-weight:bold;letter-spacing:1px;text-transform:uppercase;margin-top:8px;">Test</div>` +
		`<div style="font-size:22px;font-weight:bold;line-height:29px;margin-top:2px;">Email works</div></td></tr>` +
		`<tr><td style="padding:16px 24px 20px 24px;"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" bgcolor="#e5f6ee" style="background:#e5f6ee;border:1px solid #a3dec2;border-left:6px solid #0d6e45;border-radius:10px;">` +
		`<tr><td style="padding:14px 16px;font-size:17px;line-height:25px;font-weight:bold;color:#0d6e45;">&#10003; ` + testMailText + `</td></tr></table></td></tr>` +
		`</table></td></tr></table></body></html>`
)
