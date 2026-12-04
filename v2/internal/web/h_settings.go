package web

// GET /settings and POST /settings (17 s6.11). The page is one form over the editable keys of the table
// settingGroupTable; the secret forms (h_secrets.go) and the password forms (h_password.go) are separate
// forms on the same page. The save follows all steps of 17 s6.11 POST: the risky-key 409 (step 4) reads
// config.RiskyKeys(config.Diff(...)) and store.HeavyBusy; config.Save (step 5) writes the change record.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/secrets"
	"aam/internal/store"
)

// settingsActor is the actor of every settings save the dashboard makes (17 s6.11 step 5).
const settingsActor = "web:admin"

// nasInstallerNote is the read-only line of the NAS table (17 s6.11).
const nasInstallerNote = "To add or remove the office NAS backup or change the backup mode, run the installer again."

// settingsIgnoredKeys are the keys the web never saves (17 s6.11 POST step 1). A submitted one is logged WARN.
var settingsIgnoredKeys = []string{"source.mode", "schema_version"}

// settingsRecorder is the config.Recorder of a settings save (01 s3.2): it writes the change through
// store.RecordConfigChange in one transaction. config and store are both L1 and config may not import
// store, so the adapter lives here (L4, which may import both).
type settingsRecorder struct {
	db *store.DB
}

// RecordConfigChange maps the config record to the store record (Change key/old/new, job/target pairs).
func (r settingsRecorder) RecordConfigChange(ctx context.Context, rc config.ConfigChangeRecord) error {
	changes := make([]store.Change, 0, len(rc.Diff))
	for _, c := range rc.Diff {
		changes = append(changes, store.Change{Key: c.Key, OldValue: c.Old, NewValue: c.New})
	}
	jobs := make([]store.JobTarget, 0, len(rc.ScheduleJobs))
	for _, jt := range rc.ScheduleJobs {
		jobs = append(jobs, store.JobTarget{Job: jt.Job, Target: jt.Target})
	}
	return r.db.RecordConfigChange(ctx, store.ConfigChangeRecord{
		At:              rc.At,
		Actor:           rc.Actor,
		Changes:         changes,
		ScheduleJobs:    jobs,
		ClearDBRestored: rc.ClearDBRestored,
	})
}

// Parse errors of a submitted value. The label is put in front of them in the Problem text.
var (
	errWholeNumber = errors.New("must be a whole number")
	errNumber      = errors.New("must be a number")
	errDate        = errors.New("must be a date as MM-DD")
)

// settingField is one editable key of the settings form (17 s6.11 table). Kind is "text", "check" or
// "lines". Show is nil when the key is always shown; the getter and setter may then assume the table
// that Show checks is present (for example c.NAS for the nas.* keys).
type settingField struct {
	Key     string
	Label   string
	Hint    string
	Kind    string
	Restart bool // a change takes effect only after a service restart (P227)
	show    func(*config.Config) bool
	get     func(*config.Config) string
	set     func(*config.Config, string) error
}

// visible reports whether the field is on the page for c.
func (f settingField) visible(c *config.Config) bool {
	return f.show == nil || f.show(c)
}

// settingGroup is one section of the settings form. A group with no visible field is left out unless it
// has a Note (the NAS section always shows its installer note).
type settingGroup struct {
	ID     string
	Title  string
	Note   string
	Fields []settingField
}

func textField(key, label string, get func(*config.Config) string, set func(*config.Config, string)) settingField {
	return settingField{
		Key: key, Label: label, Kind: "text", get: get,
		set: func(c *config.Config, raw string) error {
			set(c, strings.TrimSpace(raw))
			return nil
		},
	}
}

func intField[T int | int64](key, label, hint string, get func(*config.Config) T, set func(*config.Config, T)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "text",
		get: func(c *config.Config) string { return strconv.FormatInt(int64(get(c)), 10) },
		set: func(c *config.Config, raw string) error {
			n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if err != nil {
				return errWholeNumber
			}
			set(c, T(n))
			return nil
		},
	}
}

func percentField(key, label string, get func(*config.Config) config.Hundredths, set func(*config.Config, config.Hundredths)) settingField {
	return settingField{
		Key: key, Label: label, Kind: "text",
		get: func(c *config.Config) string { return get(c).String() },
		set: func(c *config.Config, raw string) error {
			f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 1e6 {
				return errNumber
			}
			set(c, config.Hundredths(math.Round(f*100)))
			return nil
		},
	}
}

func dateField(key, label string, get func(*config.Config) config.MMDD, set func(*config.Config, config.MMDD)) settingField {
	return settingField{
		Key: key, Label: label, Kind: "text",
		get: func(c *config.Config) string { return get(c).String() },
		set: func(c *config.Config, raw string) error {
			t, err := time.Parse("01-02", strings.TrimSpace(raw))
			if err != nil {
				return errDate
			}
			set(c, config.MMDD{Month: int(t.Month()), Day: t.Day()})
			return nil
		},
	}
}

func checkField(key, label string, get func(*config.Config) bool, set func(*config.Config, bool)) settingField {
	return settingField{
		Key: key, Label: label, Kind: "check",
		get: func(c *config.Config) string {
			if get(c) {
				return "on"
			}
			return ""
		},
		set: func(c *config.Config, raw string) error {
			set(c, raw == "on")
			return nil
		},
	}
}

func linesField(key, label string, get func(*config.Config) []string, set func(*config.Config, []string)) settingField {
	return settingField{
		Key: key, Label: label, Kind: "lines",
		get: func(c *config.Config) string { return strings.Join(get(c), "\n") },
		set: func(c *config.Config, raw string) error {
			var out []string
			for _, line := range strings.Split(raw, "\n") {
				if s := strings.TrimSpace(line); s != "" {
					out = append(out, s)
				}
			}
			set(c, out)
			return nil
		},
	}
}

func restartKey(f settingField) settingField {
	f.Restart = true
	return f
}

func hint(f settingField, text string) settingField {
	f.Hint = text
	return f
}

func when(f settingField, show func(*config.Config) bool) settingField {
	f.show = show
	return f
}

// inFY is true in fy mode, the only mode with the fy.* keys on the page (17 s6.11 table).
func inFY(c *config.Config) bool { return c.Source.Mode == "fy" }

// inNAS is true when the [nas] table exists (17 s6.11: NAS keys are shown only then).
func inNAS(c *config.Config) bool { return c.NAS != nil }

const (
	hintHours    = "Whole hours, 1 to 23."
	hintSchedule = "daily HH:MM, weekly <day> HH:MM or monthly <1..28> HH:MM; manual (Run now only) or off (no backups, no checks)."
	hintListen   = "host:port. A change needs a dashboard restart."
	hintRestart  = "A change takes effect after a service restart."
)

// settingGroupTable is the editable table of 17 s6.11, in page order.
var settingGroupTable = []settingGroup{
	{ID: "firm", Title: "Firm", Fields: []settingField{
		textField("firm_name", "Firm name",
			func(c *config.Config) string { return c.FirmName },
			func(c *config.Config, v string) { c.FirmName = v }),
	}},
	{ID: "source", Title: "Source", Fields: []settingField{
		textField("source.path", "Source folder",
			func(c *config.Config) string { return c.Source.Path },
			func(c *config.Config, v string) { c.Source.Path = v }),
	}},
	{ID: "fy", Title: "Financial year", Fields: []settingField{
		when(dateField("fy.overlap_activate_on", "Overlap starts (MM-DD)",
			func(c *config.Config) config.MMDD { return c.FY.OverlapActivateOn },
			func(c *config.Config, v config.MMDD) { c.FY.OverlapActivateOn = v }), inFY),
		when(dateField("fy.old_year_deadline", "Old year deadline (MM-DD)",
			func(c *config.Config) config.MMDD { return c.FY.OldYearDeadline },
			func(c *config.Config, v config.MMDD) { c.FY.OldYearDeadline = v }), inFY),
	}},
	{ID: "cloud", Title: "Cloud backup", Fields: []settingField{
		textField("cloud.bucket", "Bucket",
			func(c *config.Config) string { return c.Cloud.Bucket },
			func(c *config.Config, v string) { c.Cloud.Bucket = v }),
		textField("cloud.prefix", "Prefix",
			func(c *config.Config) string { return c.Cloud.Prefix },
			func(c *config.Config, v string) { c.Cloud.Prefix = v }),
		hint(textField("cloud.schedule", "Schedule",
			func(c *config.Config) string { return c.Cloud.Schedule },
			func(c *config.Config, v string) { c.Cloud.Schedule = v }), hintSchedule),
		intField("cloud.max_hours", "Max hours", hintHours,
			func(c *config.Config) int { return c.Cloud.MaxHours },
			func(c *config.Config, v int) { c.Cloud.MaxHours = v }),
		textField("cloud.bwlimit", "Bandwidth limit",
			func(c *config.Config) string { return c.Cloud.BWLimit },
			func(c *config.Config, v string) { c.Cloud.BWLimit = v }),
	}},
	{ID: "nas", Title: "Office NAS backup", Note: nasInstallerNote, Fields: []settingField{
		when(textField("nas.path", "Share path",
			func(c *config.Config) string { return c.NAS.Path },
			func(c *config.Config, v string) { c.NAS.Path = v }), inNAS),
		when(textField("nas.username", "Username",
			func(c *config.Config) string { return c.NAS.Username },
			func(c *config.Config, v string) { c.NAS.Username = v }), inNAS),
		when(hint(textField("nas.schedule", "Schedule",
			func(c *config.Config) string { return c.NAS.Schedule },
			func(c *config.Config, v string) { c.NAS.Schedule = v }), hintSchedule), inNAS),
		when(intField("nas.max_hours", "Max hours", hintHours,
			func(c *config.Config) int { return c.NAS.MaxHours },
			func(c *config.Config, v int) { c.NAS.MaxHours = v }), inNAS),
		when(textField("nas.bwlimit", "Bandwidth limit",
			func(c *config.Config) string { return c.NAS.BWLimit },
			func(c *config.Config, v string) { c.NAS.BWLimit = v }), inNAS),
		when(intField("nas.versions_retention_days", "Keep old versions (days)", "",
			func(c *config.Config) int { return c.NAS.VersionsRetentionDays },
			func(c *config.Config, v int) { c.NAS.VersionsRetentionDays = v }), inNAS),
		when(checkField("nas.wol.enabled", "Wake the NAS before the backup",
			func(c *config.Config) bool { return c.NAS.WOL.Enabled },
			func(c *config.Config, v bool) { c.NAS.WOL.Enabled = v }), inNAS),
		when(textField("nas.wol.mac", "Wake-on-LAN MAC address",
			func(c *config.Config) string { return c.NAS.WOL.MAC },
			func(c *config.Config, v string) { c.NAS.WOL.MAC = v }), inNAS),
		when(textField("nas.wol.broadcast", "Wake-on-LAN broadcast address",
			func(c *config.Config) string { return c.NAS.WOL.Broadcast },
			func(c *config.Config, v string) { c.NAS.WOL.Broadcast = v }), inNAS),
		when(checkField("nas.shutdown_after_backup", "Shut the NAS down after the backup",
			func(c *config.Config) bool { return c.NAS.ShutdownAfterBackup },
			func(c *config.Config, v bool) { c.NAS.ShutdownAfterBackup = v }), inNAS),
	}},
	{ID: "safety", Title: "Safety limits", Fields: []settingField{
		intField("guards.max_delete_files", "Max files to delete",
			"Not in use yet: deletions are never held or capped. These three limits will decide when a large deletion is mailed.",
			func(c *config.Config) int64 { return c.Guards.MaxDeleteFiles },
			func(c *config.Config, v int64) { c.Guards.MaxDeleteFiles = v }),
		percentField("guards.max_delete_percent", "Max percent to delete",
			func(c *config.Config) config.Hundredths { return c.Guards.MaxDeletePercent },
			func(c *config.Config, v config.Hundredths) { c.Guards.MaxDeletePercent = v }),
		intField("guards.min_delete_floor_files", "Minimum delete floor (files)", "",
			func(c *config.Config) int64 { return c.Guards.MinDeleteFloorFiles },
			func(c *config.Config, v int64) { c.Guards.MinDeleteFloorFiles = v }),
	}},
	{ID: "jobs", Title: "Jobs", Fields: []settingField{
		textField("jobs.weekly_audit", "Weekly audit schedule",
			func(c *config.Config) string { return c.Jobs.WeeklyAudit },
			func(c *config.Config, v string) { c.Jobs.WeeklyAudit = v }),
		intField("jobs.audit_max_hours", "Audit max hours", hintHours,
			func(c *config.Config) int { return c.Jobs.AuditMaxHours },
			func(c *config.Config, v int) { c.Jobs.AuditMaxHours = v }),
		checkField("jobs.weekly_report", "Send the weekly report",
			func(c *config.Config) bool { return c.Jobs.WeeklyReport },
			func(c *config.Config, v bool) { c.Jobs.WeeklyReport = v }),
		checkField("jobs.monthly_report", "Send the monthly report",
			func(c *config.Config) bool { return c.Jobs.MonthlyReport },
			func(c *config.Config, v bool) { c.Jobs.MonthlyReport = v }),
	}},
	{ID: "mail", Title: "Mail", Fields: []settingField{
		textField("notifications.smtp_host", "SMTP host",
			func(c *config.Config) string { return c.Notifications.SMTPHost },
			func(c *config.Config, v string) { c.Notifications.SMTPHost = v }),
		intField("notifications.smtp_port", "SMTP port", "",
			func(c *config.Config) int { return c.Notifications.SMTPPort },
			func(c *config.Config, v int) { c.Notifications.SMTPPort = v }),
		textField("notifications.smtp_username", "SMTP user name",
			func(c *config.Config) string { return c.Notifications.SMTPUsername },
			func(c *config.Config, v string) { c.Notifications.SMTPUsername = v }),
		textField("notifications.sender", "Sender address",
			func(c *config.Config) string { return c.Notifications.Sender },
			func(c *config.Config, v string) { c.Notifications.Sender = v }),
		linesField("notifications.alerts", "Alert recipients (one address per line)",
			func(c *config.Config) []string { return c.Notifications.Alerts },
			func(c *config.Config, v []string) { c.Notifications.Alerts = v }),
		linesField("notifications.reports", "Report recipients (one address per line)",
			func(c *config.Config) []string { return c.Notifications.Reports },
			func(c *config.Config, v []string) { c.Notifications.Reports = v }),
		textField("notifications.healthcheck_url", "Healthcheck URL",
			func(c *config.Config) string { return c.Notifications.HealthcheckURL },
			func(c *config.Config, v string) { c.Notifications.HealthcheckURL = v }),
	}},
	{ID: "dashboard", Title: "Dashboard", Fields: []settingField{
		restartKey(hint(textField("dashboard.listen", "Listen address",
			func(c *config.Config) string { return c.Dashboard.Listen },
			func(c *config.Config, v string) { c.Dashboard.Listen = v }), hintListen)),
		textField("dashboard.public_url", "Public address (shown on the restart page)",
			func(c *config.Config) string { return c.Dashboard.PublicURL },
			func(c *config.Config, v string) { c.Dashboard.PublicURL = v }),
	}},
}

// settingsRestartKeys are the keys the running service reads once at start (P227, R4-3): the cloud and
// NAS targets are built from them in app.compose and never again. Every other key is read live from
// Config() (schedules, max hours, bandwidth limits, source path, guards, jobs, mail, healthcheck).
var settingsRestartKeys = map[string]bool{
	"cloud.bucket": true, "cloud.prefix": true,
	"nas.path": true, "nas.username": true,
	"nas.wol.enabled": true, "nas.wol.mac": true, "nas.wol.broadcast": true,
	"nas.shutdown_after_backup": true, "nas.versions_retention_days": true,
}

func init() {
	for gi := range settingGroupTable {
		for fi := range settingGroupTable[gi].Fields {
			f := &settingGroupTable[gi].Fields[fi]
			if settingsRestartKeys[f.Key] {
				f.Restart = true
				if f.Hint == "" {
					f.Hint = hintRestart
				} else {
					f.Hint += " " + hintRestart
				}
			}
		}
	}
}

// settingFieldKeys is every key of the table, so a problem for another key is shown at page level.
var settingFieldKeys = func() map[string]bool {
	out := map[string]bool{}
	for _, g := range settingGroupTable {
		for _, f := range g.Fields {
			out[f.Key] = true
		}
	}
	return out
}()

// settingsValues is the canonical value of every visible key of c (the string the form shows).
func settingsValues(c *config.Config) map[string]string {
	out := make(map[string]string)
	for _, g := range settingGroupTable {
		for _, f := range g.Fields {
			if f.visible(c) {
				out[f.Key] = f.get(c)
			}
		}
	}
	return out
}

// cloneConfig is a deep copy of c: the live config must not change before the save succeeds.
func cloneConfig(c *config.Config) *config.Config {
	out := *c
	if c.NAS != nil {
		n := *c.NAS
		out.NAS = &n
	}
	out.Notifications.Alerts = append([]string(nil), c.Notifications.Alerts...)
	out.Notifications.Reports = append([]string(nil), c.Notifications.Reports...)
	out.Notifications.Support = append([]string(nil), c.Notifications.Support...)
	return &out
}

// settingsView is what one render of the settings page shows beside the saved config: the values of the
// form, the problems per key, page-level errors, a notice and the warnings.
type settingsView struct {
	vals     map[string]string
	problems map[string][]string
	errors   []string
	notice   string
	warnings []string
}

// settingsFieldView is one input of the page.
type settingsFieldView struct {
	Key      string
	Label    string
	Hint     string
	Kind     string
	Value    string
	Checked  bool
	Problems []string
}

// settingsGroupView is one section of the page.
type settingsGroupView struct {
	ID     string
	Title  string
	Note   string
	Fields []settingsFieldView
}

// settingsPage is the data of settings.html.
type settingsPage struct {
	layoutData
	Groups        []settingsGroupView
	Notice        string
	NoticeRestart bool // the notice is a restart notice: link to #restart
	Errors        []string
	Warnings      []string
	NASShown      bool
	SMTPSet       bool
	NASSet        bool
	GCSSet        bool
}

// settingsNotices maps the done parameter of the redirects to the notice text (17 s6.11 POST steps 2, 9).
var settingsNotices = map[string]string{
	"saved":          "Settings saved.",
	"nochange":       "No changes to save.",
	"restart_needed": "Saved. The new dashboard address works after a restart.",
	// "restart_settings" and "restart_both" (P227): a destination key changed. They point at the Restart
	// section of this page (#restart).
	"restart_settings": "Saved. Takes effect after a restart: use Restart below (Settings → Restart).",
	"restart_both":     "Saved. Takes effect after a restart: use Restart below (Settings → Restart). The new dashboard address also works only after the restart.",
}

// settingsPageHandler is GET /settings (17 s6.11). No refresh tag.
func settingsPageHandler(d ServerDeps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if cfg == nil || d.Secrets == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		ps := collectProblems(config.Validate(cfg, config.DefaultEnv()))
		renderSettings(w, d, http.StatusOK, cfg, settingsView{
			vals:     settingsValues(cfg),
			notice:   settingsNotices[r.URL.Query().Get("done")],
			warnings: ps.warnings,
		})
	})
}

// settingsSaveMu serialises POST /settings (R4-11). The dashboard is one server per process.
var settingsSaveMu sync.Mutex

// settingsSaveHandler is POST /settings (17 s6.11). The changed keys are found by comparing the canonical
// values of the form with the live config. A Problem (parse or validation) answers 422 and saves nothing.
func settingsSaveHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// One save at a time (R4-11): read the live config, diff, write and swap are one step, so two saves
		// cannot both diff against the same config and lose one update.
		settingsSaveMu.Lock()
		defer settingsSaveMu.Unlock()
		cfg := configOf(d)
		if cfg == nil || d.Store == nil || d.SetConfig == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		if err := r.ParseForm(); err != nil {
			writeMessage(w, message{
				Code:     http.StatusBadRequest,
				Title:    "The form could not be read",
				Lines:    []string{"Reload the settings page and try again."},
				LinkHref: "/settings",
				LinkText: "Back to settings",
			})
			return
		}

		// Step 1: apply every submitted editable field to a copy of the config.
		cur := settingsValues(cfg)
		next := cloneConfig(cfg)
		vals := make(map[string]string, len(cur))
		var parseErrs []config.Problem
		for _, g := range settingGroupTable {
			for _, f := range g.Fields {
				if !f.visible(cfg) {
					continue
				}
				raw, submitted := submittedValue(r, f)
				if !submitted {
					vals[f.Key] = cur[f.Key]
					continue
				}
				vals[f.Key] = raw
				if err := f.set(next, raw); err != nil {
					parseErrs = append(parseErrs, config.Problem{
						Key: f.Key, Severity: config.SevError, Msg: f.Label + ": " + err.Error(),
					})
				}
			}
		}
		for _, k := range settingsIgnoredKeys {
			if r.PostForm.Has(k) {
				log.Warn("config_field_ignored", "key", k, "actor", settingsActor)
			}
		}

		// Step 2: the changed keys, by canonical value. None (and no parse problem) is a no-change answer.
		var changed []settingField
		for _, g := range settingGroupTable {
			for _, f := range g.Fields {
				if f.visible(cfg) && f.get(cfg) != f.get(next) {
					changed = append(changed, f)
				}
			}
		}
		if len(parseErrs) == 0 && len(changed) == 0 {
			redirect(w, "/settings?done=nochange", http.StatusSeeOther)
			return
		}

		// Step 3: config.Validate of the new config. Any error-level Problem answers 422.
		all := append(parseErrs, config.Validate(next, config.DefaultEnv())...)
		// P251: a source folder chosen in the dashboard must exist now. Validate only warns (the folder may be on
		// a drive that is not mounted at service start), but a save of a changed path that is not there is a typo.
		// A path that exists but is a file is refused the same way (UI-H1): the live config would point the
		// next backup at a file.
		if cfg.Source.Path != next.Source.Path {
			env := config.DefaultEnv()
			if ok, err := env.PathExists(next.Source.Path); err == nil && !ok {
				all = append(all, config.Problem{Key: "source.path", Severity: config.SevError,
					Msg: "Source folder: this folder does not exist. Check the path or create the folder first."})
			} else if err == nil {
				if dir, err := env.IsDir(next.Source.Path); err == nil && !dir {
					all = append(all, config.Problem{Key: "source.path", Severity: config.SevError,
						Msg: "Source folder: this is a file, not a folder."})
				}
			}
		}
		ps := collectProblems(all)
		if ps.errorCount > 0 {
			renderSettings(w, d, http.StatusUnprocessableEntity, cfg, settingsView{
				vals: vals, problems: ps.byKey, errors: ps.page, warnings: ps.warnings,
			})
			return
		}

		// Step 4: a risky key may not change while a heavy job runs (backup or weekly_audit, 02 s6.8). The
		// check is all-or-nothing: the 409 saves none of the form's keys. A busy row with no deadline_at gives
		// the sentence without a time (D-145).
		if risky := config.RiskyKeys(config.Diff(cfg, next)); len(risky) > 0 {
			busy, until, err := d.Store.HeavyBusy(r.Context(), []string{"backup", "weekly_audit"})
			if err != nil {
				log.Error("settings_busy_check", "actor", settingsActor, "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
			if busy {
				renderSettings(w, d, http.StatusConflict, cfg, settingsView{
					vals:     vals,
					errors:   []string{settingsBusyLine(until, risky)},
					warnings: ps.warnings,
				})
				return
			}
		}

		// Step 5: the atomic config write with the change record (config_changes row and
		// schedule_changed_at floors in one store transaction, before the replace; db_restored_from cleared).
		now := time.Now()
		if d.Now != nil {
			now = d.Now()
		}
		if err := config.Save(r.Context(), d.Paths.Config(), cfg, next, settingsActor, settingsRecorder{db: d.Store}, now); err != nil {
			log.Error("config_save_failed", "actor", settingsActor, "err", err.Error())
			renderSettings(w, d, http.StatusInternalServerError, cfg, settingsView{
				vals:     vals,
				errors:   []string{"Could not save the settings file: " + err.Error()},
				warnings: ps.warnings,
			})
			return
		}

		// Steps 6-8: the live config (the restored-database banner was cleared by Save in step 5), the log line.
		d.SetConfig(next)
		keys := make([]string, 0, len(changed))
		listenChanged, otherRestart := false, false
		for _, f := range changed {
			keys = append(keys, f.Key)
			if f.Restart {
				if f.Key == "dashboard.listen" {
					listenChanged = true
				} else {
					otherRestart = true
				}
			}
		}
		log.Info("config_saved", "keys", strings.Join(keys, ","), "actor", settingsActor)

		// Step 9.
		switch {
		case listenChanged && otherRestart:
			redirect(w, "/settings?done=restart_both", http.StatusSeeOther)
			return
		case otherRestart:
			redirect(w, "/settings?done=restart_settings", http.StatusSeeOther)
			return
		case listenChanged:
			redirect(w, "/settings?done=restart_needed", http.StatusSeeOther)
			return
		}
		redirect(w, "/settings?done=saved", http.StatusSeeOther)
	})
}

// settingsBusyLine is the 409 sentence of step 4 (17 s6.11). The time is the IST HH:MM of until, the latest
// deadline_at of the busy occurrences; keys are the risky keys of the change.
func settingsBusyLine(until *time.Time, keys []string) string {
	list := strings.Join(keys, ", ")
	if until == nil {
		return fmt.Sprintf("A backup is running. Safety-related settings (%s) can be changed after it ends.", list)
	}
	return fmt.Sprintf("A backup is running until about %s. Safety-related settings (%s) can be changed after it ends.",
		until.In(buildinfo.IST()).Format("15:04"), list)
}

// submittedValue is the form value of f: a check is "on" or "" (absent is false, 17 s6.11); any other
// key is present or not. A key that is not in the form is left as it is.
func submittedValue(r *http.Request, f settingField) (string, bool) {
	if f.Kind == "check" {
		if r.PostForm.Get(f.Key) == "on" {
			return "on", true
		}
		return "", true
	}
	if !r.PostForm.Has(f.Key) {
		return "", false
	}
	return r.PostForm.Get(f.Key), true
}

// problemSet is a list of config Problems split for the page: errors per field key, errors that belong to
// no field, the number of errors, and the warnings.
type problemSet struct {
	byKey      map[string][]string
	page       []string
	warnings   []string
	errorCount int
}

// collectProblems splits ps. A Problem with a key of the table is shown next to that field. Each problem is
// listed once and in the page's words (UI-L6): a config key in a message becomes the field label (next to the
// field) or "<section> > <label>" (at the top of the page); a warning about a field that already shows an
// error is left out (the bad source folder showed "source.path does not exist now" above the field's own
// error); the same text is not repeated. config keeps its key-based messages for the CLI and doctor.
func collectProblems(ps []config.Problem) problemSet {
	out := problemSet{byKey: map[string][]string{}}
	errKeys := map[string]bool{}
	for _, p := range ps {
		if p.Severity != config.SevWarning && settingFieldKeys[p.Key] {
			errKeys[p.Key] = true
		}
	}
	seen := map[string]bool{}
	for _, p := range ps {
		if p.Severity == config.SevWarning {
			if errKeys[p.Key] {
				continue
			}
			msg := settingsPageWords(p.Msg)
			if !seen["w|"+msg] {
				seen["w|"+msg] = true
				out.warnings = append(out.warnings, msg)
			}
			continue
		}
		out.errorCount++
		if settingFieldKeys[p.Key] {
			msg := settingsFieldWords(p.Key, p.Msg)
			if !seen[p.Key+"|"+msg] {
				seen[p.Key+"|"+msg] = true
				out.byKey[p.Key] = append(out.byKey[p.Key], msg)
			}
		} else {
			msg := settingsPageWords(p.Msg)
			if !seen["p|"+msg] {
				seen["p|"+msg] = true
				out.page = append(out.page, msg)
			}
		}
	}
	return out
}

// settingsKeyNames are the config keys of the settings table, longest first (so that no key is replaced inside
// a longer one), with the field label and the "<section> > <label>" page name.
var settingsKeyNames = func() []struct{ key, label, page string } {
	var out []struct{ key, label, page string }
	for _, g := range settingGroupTable {
		for _, f := range g.Fields {
			out = append(out, struct{ key, label, page string }{f.Key, f.Label, g.Title + " > " + f.Label})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].key) > len(out[j].key) })
	return out
}()

// settingsFieldWords is a message shown under the field key: its own key is the field label, other keys are
// page names.
func settingsFieldWords(key, msg string) string {
	for _, n := range settingsKeyNames {
		if n.key == key {
			msg = strings.ReplaceAll(msg, n.key, n.label)
		}
	}
	return settingsPageWords(msg)
}

// settingsPageWords replaces every config key of the table in msg by its page name.
func settingsPageWords(msg string) string {
	for _, n := range settingsKeyNames {
		msg = strings.ReplaceAll(msg, n.key, n.page)
	}
	return msg
}

// renderSettings writes the settings page with status. The secret states come from the secrets file; an
// unreadable file is the AAM-SYS-14 gate case and answers the program-error page.
func renderSettings(w http.ResponseWriter, d ServerDeps, status int, cfg *config.Config, v settingsView) {
	smtp, nas, gcs, err := settingsSecretStates(d.Secrets)
	if err != nil {
		logOf(d).Error("settings", "err", err.Error())
		writeMessage(w, programErrorMessage())
		return
	}
	page := settingsPage{
		layoutData:    layoutData{Title: "Settings", Nav: navFor(roleAdmin)},
		Notice:        v.notice,
		NoticeRestart: strings.Contains(v.notice, "Restart below"),
		Errors:        v.errors,
		Warnings:      v.warnings,
		NASShown:      cfg.NAS != nil,
		SMTPSet:       smtp,
		NASSet:        nas,
		GCSSet:        gcs,
	}
	for _, g := range settingGroupTable {
		gv := settingsGroupView{ID: g.ID, Title: g.Title, Note: g.Note}
		for _, f := range g.Fields {
			if !f.visible(cfg) {
				continue
			}
			fv := settingsFieldView{Key: f.Key, Label: f.Label, Hint: f.Hint, Kind: f.Kind, Problems: v.problems[f.Key]}
			if f.Kind == "check" {
				fv.Checked = v.vals[f.Key] == "on"
			} else {
				fv.Value = v.vals[f.Key]
			}
			gv.Fields = append(gv.Fields, fv)
		}
		if len(gv.Fields) == 0 && gv.Note == "" {
			continue
		}
		page.Groups = append(page.Groups, gv)
	}
	body, err := renderPage("settings", page)
	if err != nil {
		logOf(d).Error("render", "page", "settings", "err", err.Error())
		writeMessage(w, programErrorMessage())
		return
	}
	writeHTMLPage(w, status, body)
}

// settingsSecretStates reports whether each secret the page offers is set (17 s6.11: "set" or "not set").
func settingsSecretStates(st *secrets.Store) (smtp, nas, gcs bool, err error) {
	if smtp, err = st.IsSet(secrets.NameSMTPPassword); err != nil {
		return false, false, false, err
	}
	if nas, err = st.IsSet(secrets.NameNASPassword); err != nil {
		return false, false, false, err
	}
	if gcs, err = st.IsSet(secrets.NameGCSKeyJSON); err != nil {
		return false, false, false, err
	}
	return smtp, nas, gcs, nil
}
