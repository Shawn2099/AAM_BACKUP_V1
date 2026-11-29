package web

// GET /settings and POST /settings (17 s6.11). The page is one form over the editable keys of the table
// settingGroupTable; the secret forms (h_secrets.go) and the password forms (h_password.go) are separate
// forms on the same page. The save follows 17 s6.11 POST steps 1-3 and 5-9. The risky-key 409 (step 4)
// and the config_changes record of config.Save (step 5) are C14 and are marked where they go.

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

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
	Risky   bool // 03 s8.1 risky key; the risky-key 409 of C14 reads it
	Restart bool // a change needs a dashboard restart (only dashboard.listen)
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

// risky marks a field as a risky key (03 s8.1).
func risky(f settingField) settingField {
	f.Risky = true
	return f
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
	hintSchedule = "daily HH:MM, weekly <day> HH:MM or monthly <1..28> HH:MM."
	hintListen   = "host:port. A change needs a dashboard restart."
)

// settingGroupTable is the editable table of 17 s6.11, in page order.
var settingGroupTable = []settingGroup{
	{ID: "firm", Title: "Firm", Fields: []settingField{
		textField("firm_name", "Firm name",
			func(c *config.Config) string { return c.FirmName },
			func(c *config.Config, v string) { c.FirmName = v }),
	}},
	{ID: "source", Title: "Source", Fields: []settingField{
		risky(textField("source.path", "Source folder",
			func(c *config.Config) string { return c.Source.Path },
			func(c *config.Config, v string) { c.Source.Path = v })),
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
		risky(textField("cloud.bucket", "Bucket",
			func(c *config.Config) string { return c.Cloud.Bucket },
			func(c *config.Config, v string) { c.Cloud.Bucket = v })),
		risky(textField("cloud.prefix", "Prefix",
			func(c *config.Config) string { return c.Cloud.Prefix },
			func(c *config.Config, v string) { c.Cloud.Prefix = v })),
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
		when(risky(textField("nas.path", "Share path",
			func(c *config.Config) string { return c.NAS.Path },
			func(c *config.Config, v string) { c.NAS.Path = v })), inNAS),
		when(risky(textField("nas.username", "Username",
			func(c *config.Config) string { return c.NAS.Username },
			func(c *config.Config, v string) { c.NAS.Username = v })), inNAS),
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
		risky(intField("guards.max_delete_files", "Max files to delete", "",
			func(c *config.Config) int64 { return c.Guards.MaxDeleteFiles },
			func(c *config.Config, v int64) { c.Guards.MaxDeleteFiles = v })),
		risky(percentField("guards.max_delete_percent", "Max percent to delete",
			func(c *config.Config) config.Hundredths { return c.Guards.MaxDeletePercent },
			func(c *config.Config, v config.Hundredths) { c.Guards.MaxDeletePercent = v })),
		risky(intField("guards.min_delete_floor_files", "Minimum delete floor (files)", "",
			func(c *config.Config) int64 { return c.Guards.MinDeleteFloorFiles },
			func(c *config.Config, v int64) { c.Guards.MinDeleteFloorFiles = v })),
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
	Groups   []settingsGroupView
	Notice   string
	Errors   []string
	Warnings []string
	NASShown bool
	SMTPSet  bool
	NASSet   bool
	GCSSet   bool
}

// settingsNotices maps the done parameter of the redirects to the notice text (17 s6.11 POST steps 2, 9).
var settingsNotices = map[string]string{
	"saved":          "Settings saved.",
	"nochange":       "No changes to save.",
	"restart_needed": "Saved. The new dashboard address works after a restart.",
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

// settingsSaveHandler is POST /settings (17 s6.11). The changed keys are found by comparing the canonical
// values of the form with the live config. A Problem (parse or validation) answers 422 and saves nothing.
func settingsSaveHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		ps := collectProblems(all)
		if ps.errorCount > 0 {
			renderSettings(w, d, http.StatusUnprocessableEntity, cfg, settingsView{
				vals: vals, problems: ps.byKey, errors: ps.page, warnings: ps.warnings,
			})
			return
		}

		// C14: step 4, the risky-key 409. config.RiskyKeys(changed) and store.HeavyBusy(ctx, backup and
		// weekly_audit) decide it. The Risky flag of each changed field is already there for that check.

		// Step 5: the atomic config write. C14 replaces config.Save(path, cfg) with the recorder form
		// config.Save(ctx, path, old, new, actor, rec, now) for config_changes and schedule_changed_at.
		if err := config.Save(d.Paths.Config(), next); err != nil {
			log.Error("config_save_failed", "actor", settingsActor, "err", err.Error())
			renderSettings(w, d, http.StatusInternalServerError, cfg, settingsView{
				vals:     vals,
				errors:   []string{"Could not save the settings file: " + err.Error()},
				warnings: ps.warnings,
			})
			return
		}

		// Steps 6-8: the live config, the restored-database banner, the log line.
		d.SetConfig(next)
		if err := d.Store.SetSetting(r.Context(), store.KeyDBRestoredFrom, ""); err != nil {
			log.Error("settings_banner_clear_failed", "actor", settingsActor, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		keys := make([]string, 0, len(changed))
		restart := false
		for _, f := range changed {
			keys = append(keys, f.Key)
			if f.Restart {
				restart = true
			}
		}
		log.Info("config_saved", "keys", strings.Join(keys, ","), "actor", settingsActor)

		// Step 9.
		if restart {
			redirect(w, "/settings?done=restart_needed", http.StatusSeeOther)
			return
		}
		redirect(w, "/settings?done=saved", http.StatusSeeOther)
	})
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

// collectProblems splits ps. A Problem with a key of the table is shown next to that field.
func collectProblems(ps []config.Problem) problemSet {
	out := problemSet{byKey: map[string][]string{}}
	for _, p := range ps {
		if p.Severity == config.SevWarning {
			out.warnings = append(out.warnings, p.Msg)
			continue
		}
		out.errorCount++
		if settingFieldKeys[p.Key] {
			out.byKey[p.Key] = append(out.byKey[p.Key], p.Msg)
		} else {
			out.page = append(out.page, p.Msg)
		}
	}
	return out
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
		layoutData: layoutData{Title: "Settings", Nav: navFor(roleAdmin)},
		Notice:     v.notice,
		Errors:     v.errors,
		Warnings:   v.warnings,
		NASShown:   cfg.NAS != nil,
		SMTPSet:    smtp,
		NASSet:     nas,
		GCSSet:     gcs,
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
