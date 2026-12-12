package web

// GET /settings and POST /settings (17 s6.11). The page is one form over the editable keys of the table
// settingGroupTable; the secret forms (h_secrets.go) are separate
// forms on the same page. The save follows all steps of 17 s6.11 POST: the risky-key 409 (step 4) reads
// config.RiskyKeys(config.Diff(...)) and store.HeavyBusy; config.Save (step 5) writes the change record.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/schedule"
	"aam/internal/core/verify"
	"aam/internal/secrets"
	"aam/internal/store"
)

// nasInstallerNote is the read-only line of the NAS table (17 s6.11).
const nasInstallerNote = "To add or remove the NAS backup, or to change the backup mode, run the AAM Backup installer again. AAM Backup runs the backup to the NAS in the night window (see the Night window section)."

// settingsIgnoredKeys are the keys the web never saves (17 s6.11 POST step 1). A submitted one is logged WARN.
var settingsIgnoredKeys = []string{
	"source.mode", "schema_version",
	"guards.max_delete_files", "guards.max_delete_percent", "guards.min_delete_floor_files", "jobs.weekly_audit",
}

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
	errDate        = errors.New("must be a date. Choose one in the calendar")
	errTime        = errors.New("must be a time. Choose one with the time control")
)

// settingOption is one entry of a pick list.
type settingOption struct{ Value, Label string }

// settingField is one editable key of the settings form (17 s6.11 table). Kind is "text", "number", "select",
// "time", "date", "schedule", "check" or "lines" (2.1, B3): the page shows the control that cannot hold a wrong
// kind of value (a number box with a range, a pick list, a time or calendar control). A "schedule" is posted as
// three controls, key.kind, key.day and key.time, and composed into the stored text. Show is nil when the key
// is always shown; the getter and setter may then assume the table that Show checks is present (for example
// c.NAS for the nas.* keys).
type settingField struct {
	Key     string
	Label   string
	Hint    string
	Kind    string
	Restart bool // a change takes effect only after a service restart (P227)
	// Min, Max and Step are the range attributes of a number or time control; Options is the pick list of a
	// "select". They help the person; the server checks every value again.
	Min, Max, Step string
	Options        []settingOption
	show           func(*config.Config) bool
	get            func(*config.Config) string
	set            func(*config.Config, string) error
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

// intField is a whole number in a number control limited to min..max (the config validation checks the same
// range again and says so next to the field).
func intField[T int | int64](key, label, hint string, min, max int, get func(*config.Config) T, set func(*config.Config, T)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "number",
		Min: strconv.Itoa(min), Max: strconv.Itoa(max),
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

// dateField is a calendar control. The page shows the next occurrence of the stored month and day within
// the coming year; the server keeps only month and day. A plain MM-DD is accepted too.
func dateField(key, label, hint string, get func(*config.Config) config.MMDD, set func(*config.Config, config.MMDD)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "date",
		get: func(c *config.Config) string { return get(c).String() },
		set: func(c *config.Config, raw string) error {
			raw = strings.TrimSpace(raw)
			t, err := time.Parse("2006-01-02", raw)
			if err != nil {
				t, err = time.Parse("01-02", raw)
			}
			if err != nil {
				return errDate
			}
			set(c, config.MMDD{Month: int(t.Month()), Day: t.Day()})
			return nil
		},
	}
}

// timeField is a time control (HH:MM, 24 hours). min, max and step narrow what the control offers.
func timeField(key, label, hint, min, max, step string, get func(*config.Config) string, set func(*config.Config, string)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "time", Min: min, Max: max, Step: step, get: get,
		set: func(c *config.Config, raw string) error {
			raw = strings.TrimSpace(raw)
			if _, err := time.Parse("15:04", raw); err != nil {
				return errTime
			}
			set(c, raw)
			return nil
		},
	}
}

// selectField is a pick list of known values. A posted value that is not in the list is refused.
func selectField(key, label, hint string, opts []settingOption, get func(*config.Config) string, set func(*config.Config, string)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "select", Options: opts, get: get,
		set: func(c *config.Config, raw string) error {
			raw = strings.TrimSpace(raw)
			for _, o := range opts {
				if o.Value == raw {
					set(c, raw)
					return nil
				}
			}
			return errNotInList
		},
	}
}

// portSelectField is a selectField that also takes any whole port number, because a saved port outside
// the list (2525, say) is legal: the page shows it as the selected extra option and posts it back.
// The 1-65535 range is config.Validate's job.
func portSelectField(key, label, hint string, opts []settingOption, get func(*config.Config) string, set func(*config.Config, string)) settingField {
	f := selectField(key, label, hint, opts, get, set)
	inList := f.set
	f.set = func(c *config.Config, raw string) error {
		raw = strings.TrimSpace(raw)
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && strconv.Itoa(n) == raw {
			set(c, raw)
			return nil
		}
		return inList(c, raw)
	}
	return f
}

var errNotInList = errors.New("choose one from the list")

// Schedule parts, as posted: key + these suffixes.
const (
	schedKind = ".kind"
	schedDay  = ".day"
	schedTime = ".time"
)

var scheduleKinds = []settingOption{
	{"daily", "Every Day"},
	{"weekly", "Every Week"},
	{"monthly", "Every Month"},
	{schedule.WordManual, "Only When I Press Run Backup Now"},
	{schedule.WordOff, "Off (No Backups, No Checks)"},
}

var scheduleWeekdays = []settingOption{
	{"mon", "Monday"}, {"tue", "Tuesday"}, {"wed", "Wednesday"}, {"thu", "Thursday"},
	{"fri", "Friday"}, {"sat", "Saturday"}, {"sun", "Sunday"},
}

// scheduleField is a backup schedule shown as three controls (how often, which day, what time).
func scheduleField(key, label string, get func(*config.Config) string, set func(*config.Config, string)) settingField {
	return settingField{
		Key: key, Label: label, Kind: "schedule", Hint: hintSchedule, get: get,
		set: func(c *config.Config, raw string) error { set(c, raw); return nil },
	}
}

// composeSchedule is the stored schedule text of the three controls (B3). The file grammar does not change:
// "daily 23:00", "weekly mon 23:00", "monthly 5 23:00", "manual" or "off". The day belongs to weekly and
// monthly only and the time to the three timed kinds; an unused part is ignored. The error is a plain
// sentence for the field.
func composeSchedule(kind, day, tm string) (string, error) {
	kind, day, tm = strings.TrimSpace(kind), strings.TrimSpace(day), strings.TrimSpace(tm)
	switch kind {
	case schedule.WordManual, schedule.WordOff:
		return kind, nil
	case string(schedule.KindDaily), string(schedule.KindWeekly), string(schedule.KindMonthly):
	default:
		return "", errors.New("choose how often from the list")
	}
	t, err := time.Parse("15:04", tm)
	if err != nil {
		return "", errors.New("choose a time")
	}
	sp := schedule.Spec{Kind: schedule.Kind(kind), Hour: t.Hour(), Minute: t.Minute()}
	switch sp.Kind {
	case schedule.KindWeekly:
		found := false
		for _, o := range scheduleWeekdays {
			if o.Value == day {
				found = true
			}
		}
		if !found {
			return "", errors.New("choose a day of the week")
		}
		return "weekly " + day + " " + t.Format("15:04"), nil
	case schedule.KindMonthly:
		n, err := strconv.Atoi(day)
		if err != nil || n < 1 || n > 28 || strconv.Itoa(n) != day {
			return "", errors.New("choose a day of the month, from 1 to 28")
		}
		sp.Day = n
	}
	return sp.String(), nil
}

// splitSchedule is the three controls' values for a stored schedule text; the kind is empty when the text is
// not a schedule (the page then shows "Choose" and the person picks).
func splitSchedule(text string) (kind, day, tm string) {
	switch schedule.DestModeOf(text) {
	case schedule.ModeManual:
		return schedule.WordManual, "", ""
	case schedule.ModeOff:
		return schedule.WordOff, "", ""
	}
	sp, err := schedule.Parse(text)
	if err != nil {
		return "", "", ""
	}
	tm = fmt.Sprintf("%02d:%02d", sp.Hour, sp.Minute)
	switch sp.Kind {
	case schedule.KindWeekly:
		day = strings.ToLower(sp.Weekday.String()[:3])
	case schedule.KindMonthly:
		day = strconv.Itoa(sp.Day)
	}
	return string(sp.Kind), day, tm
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
	hintHours    = "Use a whole number of hours from 1 to 23. AAM Backup stops the backup when this time ends."
	hintSchedule = "Choose how often. For \"Every Week\", choose a day of the week. For \"Every Month\", choose a day from 1 to 28. \"Every Day\" does not use the day. The time is the start time (India time)."
	hintListen   = "Type host:port. After a change, you must restart AAM Backup."
	hintRestart  = "A change starts to work after you restart AAM Backup."
	hintBWLimit  = "Leave empty for no limit. Type a number and a unit, for example 5M (5 megabytes each second)."
)

// smtpPortOptions are the two ports the mail client supports (B11): 587 starts plain and upgrades to TLS
// (STARTTLS), 465 is TLS from the first byte. A saved port that is neither is still offered, so the page
// never hides what the file holds.
var smtpPortOptions = []settingOption{
	{"587", "587 (STARTTLS)"},
	{"465", "465 (TLS from the start)"},
}

// settingGroupTable is the editable table of 17 s6.11, in page order.
var settingGroupTable = []settingGroup{
	{ID: "firm", Title: "Firm", Fields: []settingField{
		hint(textField("firm_name", "Firm Name",
			func(c *config.Config) string { return c.FirmName },
			func(c *config.Config, v string) { c.FirmName = v }), "AAM Backup shows this name at the top of the pages and in emails."),
	}},
	{ID: "source", Title: "Files To Back Up", Fields: []settingField{
		hint(textField("source.path", "Source Folder",
			func(c *config.Config) string { return c.Source.Path },
			func(c *config.Config, v string) { c.Source.Path = v }), "The folder that AAM Backup backs up. Type the full path on the main server, for example D:\\Data. The folder must exist."),
	}},
	{ID: "fy", Title: "Financial Year", Fields: []settingField{
		when(dateField("fy.overlap_activate_on", "Back Up The Next FY Folder From",
			"From this day AAM Backup also backs up the next financial-year folder. Choose a day from 1 October to 31 March. AAM Backup uses only the month and the day.",
			func(c *config.Config) config.MMDD { return c.FY.OverlapActivateOn },
			func(c *config.Config, v config.MMDD) { c.FY.OverlapActivateOn = v }), inFY),
		when(dateField("fy.old_year_deadline", "Last Day For The Old FY Folder",
			"After this day AAM Backup no longer backs up the old financial-year folder. Choose a day from 2 April to 30 June. AAM Backup uses only the month and the day.",
			func(c *config.Config) config.MMDD { return c.FY.OldYearDeadline },
			func(c *config.Config, v config.MMDD) { c.FY.OldYearDeadline = v }), inFY),
	}},
	{ID: "cloud", Title: "Cloud Backup", Fields: []settingField{
		hint(textField("cloud.bucket", "Cloud Bucket Name",
			func(c *config.Config) string { return c.Cloud.Bucket },
			func(c *config.Config, v string) { c.Cloud.Bucket = v }), "The name of the Google Cloud bucket (the storage place in the cloud). Use 3 to 63 small letters, numbers, dashes or dots."),
		hint(textField("cloud.prefix", "Folder In The Bucket (Prefix)",
			func(c *config.Config) string { return c.Cloud.Prefix },
			func(c *config.Config, v string) { c.Cloud.Prefix = v }), "The name of a folder inside the bucket. Leave this empty to use the top of the bucket."),
		scheduleField("cloud.schedule", "Backup Schedule",
			func(c *config.Config) string { return c.Cloud.Schedule },
			func(c *config.Config, v string) { c.Cloud.Schedule = v }),
		intField("cloud.max_hours", "Time Limit (Hours)", hintHours, 1, 23,
			func(c *config.Config) int { return c.Cloud.MaxHours },
			func(c *config.Config, v int) { c.Cloud.MaxHours = v }),
		hint(textField("cloud.bwlimit", "Bandwidth Limit",
			func(c *config.Config) string { return c.Cloud.BWLimit },
			func(c *config.Config, v string) { c.Cloud.BWLimit = v }), hintBWLimit),
	}},
	{ID: "nas", Title: "NAS Backup", Note: nasInstallerNote, Fields: []settingField{
		when(hint(textField("nas.path", "NAS Folder Path",
			func(c *config.Config) string { return c.NAS.Path },
			func(c *config.Config, v string) { c.NAS.Path = v }), "The network folder on the NAS, for example \\\\nas\\backups."), inNAS),
		when(hint(textField("nas.username", "NAS User Name",
			func(c *config.Config) string { return c.NAS.Username },
			func(c *config.Config, v string) { c.NAS.Username = v }), "The user name for the NAS folder. Type the password in the \"NAS Password\" section below."), inNAS),
		when(scheduleField("nas.schedule", "Backup Schedule",
			func(c *config.Config) string { return c.NAS.Schedule },
			func(c *config.Config, v string) { c.NAS.Schedule = v }), inNAS),
		when(intField("nas.max_hours", "Time Limit (Hours)", hintHours, 1, 23,
			func(c *config.Config) int { return c.NAS.MaxHours },
			func(c *config.Config, v int) { c.NAS.MaxHours = v }), inNAS),
		when(hint(textField("nas.bwlimit", "Bandwidth Limit",
			func(c *config.Config) string { return c.NAS.BWLimit },
			func(c *config.Config, v string) { c.NAS.BWLimit = v }), hintBWLimit), inNAS),
		when(intField("nas.versions_retention_days", "Keep Old Versions (Days)",
			"How long the NAS keeps the old versions of files that changed or that AAM Backup deleted. Use 7 to 3650 days.", 7, 3650,
			func(c *config.Config) int { return c.NAS.VersionsRetentionDays },
			func(c *config.Config, v int) { c.NAS.VersionsRetentionDays = v }), inNAS),
		when(checkField("nas.wol.enabled", "Turn On The NAS Before The Backup (Wake-On-LAN)",
			func(c *config.Config) bool { return c.NAS.WOL.Enabled },
			func(c *config.Config, v bool) { c.NAS.WOL.Enabled = v }), inNAS),
		when(hint(textField("nas.wol.mac", "Wake-On-LAN MAC Address",
			func(c *config.Config) string { return c.NAS.WOL.MAC },
			func(c *config.Config, v string) { c.NAS.WOL.MAC = v }), "Six pairs of letters or numbers, for example 00:11:22:33:44:55. AAM Backup needs this only to turn on the NAS."), inNAS),
		when(hint(textField("nas.wol.broadcast", "Wake-On-LAN Broadcast Address",
			func(c *config.Config) string { return c.NAS.WOL.Broadcast },
			func(c *config.Config, v string) { c.NAS.WOL.Broadcast = v }), "Usually the network address that ends in .255, for example 192.168.1.255."), inNAS),
		when(checkField("nas.shutdown_after_backup", "Turn Off The NAS After The Backup",
			func(c *config.Config) bool { return c.NAS.ShutdownAfterBackup },
			func(c *config.Config, v bool) { c.NAS.ShutdownAfterBackup = v }), inNAS),
	}},
	{ID: "window", Title: "Night Window", Note: "AAM Backup runs backups in the night window. AAM Backup stops a backup when the window ends. The daily cleanup (05:00) and the reports (08:00) always run at these times.", Fields: []settingField{
		timeField("window.start", "Night Window Starts",
			"Choose a time from 18:00 to 23:30. Set the backup schedules to start inside the window.", "18:00", "23:30", "1800",
			func(c *config.Config) string { return c.NightWindow.Start },
			func(c *config.Config, v string) { c.NightWindow.Start = v }),
		timeField("window.end", "Night Window Ends",
			"Choose a time from 03:00 to 07:00, in the next morning.", "03:00", "07:00", "1800",
			func(c *config.Config) string { return c.NightWindow.End },
			func(c *config.Config, v string) { c.NightWindow.End = v }),
	}},
	{ID: "jobs", Title: "Weekly Check And Reports", Fields: []settingField{
		intField("jobs.audit_max_hours", "Weekly Check: Time Limit (Hours)", "Use a whole number of hours from 1 to 23. AAM Backup stops the weekly check when this time ends.", 1, 23,
			func(c *config.Config) int { return c.Jobs.AuditMaxHours },
			func(c *config.Config, v int) { c.Jobs.AuditMaxHours = v }),
		hint(checkField("jobs.weekly_report", "Send The Weekly Report",
			func(c *config.Config) bool { return c.Jobs.WeeklyReport },
			func(c *config.Config, v bool) { c.Jobs.WeeklyReport = v }), "AAM Backup sends the weekly report by email to the report recipients."),
		hint(checkField("jobs.monthly_report", "Send The Monthly Report",
			func(c *config.Config) bool { return c.Jobs.MonthlyReport },
			func(c *config.Config, v bool) { c.Jobs.MonthlyReport = v }), "AAM Backup sends the monthly report by email to the report recipients."),
	}},
	{ID: "mail", Title: "Email", Fields: []settingField{
		hint(textField("notifications.smtp_host", "Email Server (SMTP Host)",
			func(c *config.Config) string { return c.Notifications.SMTPHost },
			func(c *config.Config, v string) { c.Notifications.SMTPHost = v }), "The name of the email server, for example smtp.gmail.com."),
		portSelectField("notifications.smtp_port", "Email Server Port (SMTP Port)",
			"Port 587 starts a plain connection and then makes it secure. Port 465 is secure from the start. AAM Backup never sends email without TLS.", smtpPortOptions,
			func(c *config.Config) string { return strconv.Itoa(c.Notifications.SMTPPort) },
			func(c *config.Config, v string) { c.Notifications.SMTPPort, _ = strconv.Atoi(v) }),
		hint(textField("notifications.smtp_username", "Email Server User Name",
			func(c *config.Config) string { return c.Notifications.SMTPUsername },
			func(c *config.Config, v string) { c.Notifications.SMTPUsername = v }), "The user name for the email server. Type the password in the \"Gmail App Password\" section below."),
		hint(textField("notifications.sender", "Sender Address",
			func(c *config.Config) string { return c.Notifications.Sender },
			func(c *config.Config, v string) { c.Notifications.Sender = v }), "The From address of the emails. With smtp.gmail.com, use the Gmail account itself."),
		hint(linesField("notifications.alerts", "Alert Recipients (One Email Address On Each Line)",
			func(c *config.Config) []string { return c.Notifications.Alerts },
			func(c *config.Config, v []string) { c.Notifications.Alerts = v }), "These people get an email when a backup needs attention."),
		hint(linesField("notifications.reports", "Report Recipients (One Email Address On Each Line)",
			func(c *config.Config) []string { return c.Notifications.Reports },
			func(c *config.Config, v []string) { c.Notifications.Reports = v }), "These people get the weekly and monthly reports."),
		intField("notifications.time_limit_nights", "Nights At The Time Limit Before An Email",
			"If a backup stops at its time limit, AAM Backup sends an email only after this number of nights in a row. Use 1 to 14.", 1, 14,
			func(c *config.Config) int { return c.Notifications.TimeLimitNights },
			func(c *config.Config, v int) { c.Notifications.TimeLimitNights = v }),
		hint(textField("notifications.healthcheck_url", "Healthcheck URL",
			func(c *config.Config) string { return c.Notifications.HealthcheckURL },
			func(c *config.Config, v string) { c.Notifications.HealthcheckURL = v }), "Optional. A web address that AAM Backup calls after each backup. A monitoring service can use it to see that the main server is on."),
	}},
	{ID: "network", Title: "Network", Fields: []settingField{
		hint(textField("network.proxy", "Proxy",
			func(c *config.Config) string { return c.Network.Proxy },
			func(c *config.Config, v string) { c.Network.Proxy = v }),
			"Leave empty for no proxy. Or type http://host:port, with no user name or password. The cloud backup, the clock check and the healthcheck use it. Email does not use it."),
	}},
	{ID: "dashboard", Title: "Dashboard", Fields: []settingField{
		restartKey(hint(textField("dashboard.listen", "Dashboard Address (Host:Port)",
			func(c *config.Config) string { return c.Dashboard.Listen },
			func(c *config.Config, v string) { c.Dashboard.Listen = v }), hintListen)),
		hint(textField("dashboard.public_url", "Public Address (AAM Backup Shows It On The Restart Page)",
			func(c *config.Config) string { return c.Dashboard.PublicURL },
			func(c *config.Config, v string) { c.Dashboard.PublicURL = v }), "How other computers open this dashboard, for example https://server:8443."),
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
	"network.proxy": true,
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
	vals      map[string]string
	problems  map[string][]string
	fieldWarn map[string][]string // warnings shown next to their field (outside_window)
	errors    []string
	notice    string
	warnings  []string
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
	Warnings []string
	Min      string
	Max      string
	Step     string
	Options  []settingOptionView  // select: the pick list
	Sched    *settingScheduleView // schedule: the three controls
}

// settingOptionView is one entry of a pick list on the page.
type settingOptionView struct {
	Value, Label string
	Selected     bool
}

// settingScheduleView is the three controls of a schedule: how often, which day (weekdays and days of the
// month in one list) and the time.
type settingScheduleView struct {
	Kinds     []settingOptionView
	Weekdays  []settingOptionView
	MonthDays []settingOptionView
	NoDay     bool // no day is chosen: the blank entry is selected
	NoKind    bool
	Time      string
}

// settingsAdvancedKeys are the keys the page shows inside the closed "Advanced settings" fold-out of their
// section (2.1.1, S1). It changes the layout only: a field in a closed fold-out is posted like any other.
var settingsAdvancedKeys = map[string]bool{
	"fy.overlap_activate_on": true, "fy.old_year_deadline": true,
	"cloud.max_hours": true, "cloud.bwlimit": true,
	"nas.max_hours": true, "nas.bwlimit": true, "nas.versions_retention_days": true,
	"nas.wol.enabled": true, "nas.wol.mac": true, "nas.wol.broadcast": true, "nas.shutdown_after_backup": true,
	"notifications.time_limit_nights": true, "notifications.healthcheck_url": true,
	"network.proxy": true, "dashboard.listen": true, "dashboard.public_url": true,
	"window.start": true, "window.end": true, "jobs.audit_max_hours": true,
}

// settingsGroupView is one section of the page.
type settingsGroupView struct {
	ID       string
	Title    string
	Note     string
	Facts    []kv // read-only facts of the section
	Fields   []settingsFieldView
	Advanced []settingsFieldView // inside the fold-out
	Open     bool                // the fold-out holds a field with a problem or a warning
}

// settingsFacts are the read-only facts of the section id: the source mode, and the night of the weekly check
// for each destination that has a timed schedule.
func settingsFacts(id string, c *config.Config, now time.Time) []kv {
	switch id {
	case "source":
		switch c.Source.Mode {
		case fy.ModeFY:
			return []kv{{Label: "Source Mode (Read Only)", Value: "Financial-Year Folders"}}
		case fy.ModeWholeDrive:
			return []kv{{Label: "Source Mode (Read Only)", Value: "Whole Drive"}}
		}
	case "jobs":
		var nights []string
		add := func(target, name, text string) {
			if m := schedule.DestModeOf(text); m == schedule.ModeOff || m == schedule.ModeManual {
				return
			}
			for i := 0; i < 7; i++ {
				if at := now.AddDate(0, 0, i); verify.IsCheckNight(target, at) {
					nights = append(nights, name+": "+verify.NightWeekday(at).String()+" night")
					return
				}
			}
		}
		if c.NAS != nil {
			add("nas", "NAS", c.NAS.Schedule)
		}
		add("cloud", "Cloud", c.Cloud.Schedule)
		if len(nights) > 0 {
			return []kv{{Label: "Weekly Check Nights (Read Only)", Value: strings.Join(nights, " · ")}}
		}
	}
	return nil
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
	"saved":          "AAM Backup saved the settings.",
	"nochange":       "There is no change to save.",
	"restart_needed": "AAM Backup saved the settings. The new dashboard address works after you restart AAM Backup.",
	// "restart_settings" and "restart_both" (P227): a destination key changed. They point at the Restart
	// section of this page (#restart).
	"restart_settings": "AAM Backup saved the settings. The change starts to work after a restart. Use the Restart section below.",
	"restart_both":     "AAM Backup saved the settings. The change starts to work after a restart. Use the Restart section below. The new dashboard address also works only after the restart.",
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
		v := settingsView{
			vals:     settingsValues(cfg),
			notice:   settingsNotices[r.URL.Query().Get("done")],
			warnings: ps.warnings, fieldWarn: ps.fieldWarn,
		}
		// U2: the folder browser's "Use This Folder" fills the source field. It is only shown, not saved:
		// the normal Save and its validation decide.
		if raw := r.URL.Query().Get("use_source"); raw != "" {
			if p, problem := chosenFolder(raw); problem != "" {
				v.errors = append(v.errors, problem)
			} else {
				v.vals["source.path"] = p
				v.notice = "You chose the folder " + p + ". AAM Backup did not save it yet. Press \"Save Settings\"."
			}
		}
		renderSettings(w, d, http.StatusOK, cfg, v)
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
				Title:    "AAM Backup could not read the form",
				Lines:    []string{"Reload the settings page. Then try again."},
				LinkHref: "/settings",
				LinkText: "Back To Settings",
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
				raw, submitted, err := submittedValue(r, f)
				if !submitted {
					vals[f.Key] = cur[f.Key]
					continue
				}
				vals[f.Key] = raw
				if f.Kind == "schedule" {
					// The page shows the three controls as the person left them, also when a part is wrong.
					for _, sfx := range []string{schedKind, schedDay, schedTime} {
						vals[f.Key+sfx] = r.PostForm.Get(f.Key + sfx)
					}
				}
				if err == nil {
					err = f.set(next, raw)
				}
				if err != nil {
					parseErrs = append(parseErrs, config.Problem{
						Key: f.Key, Severity: config.SevError, Msg: f.Label + ": " + err.Error(),
					})
				}
			}
		}
		for _, k := range settingsIgnoredKeys {
			if r.PostForm.Has(k) {
				log.Warn("config_field_ignored", "key", k, "actor", actorString(r))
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
					Msg: "Source folder: this folder does not exist. Check the path or make the folder."})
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
				vals: vals, problems: ps.byKey, errors: ps.page, warnings: ps.warnings, fieldWarn: ps.fieldWarn,
			})
			return
		}

		// Step 4: a risky key may not change while a heavy job runs (backup or weekly_audit, 02 s6.8). The
		// check is all-or-nothing: the 409 saves none of the form's keys. A busy row with no deadline_at gives
		// the sentence without a time (D-145).
		if risky := config.RiskyKeys(config.Diff(cfg, next)); len(risky) > 0 {
			busy, until, err := d.Store.HeavyBusy(r.Context(), []string{"backup", "weekly_audit"})
			if err != nil {
				log.Error("settings_busy_check", "actor", actorString(r), "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
			if busy {
				renderSettings(w, d, http.StatusConflict, cfg, settingsView{
					vals:     vals,
					errors:   []string{settingsBusyLine(until, risky)},
					warnings: ps.warnings, fieldWarn: ps.fieldWarn,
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
		if err := config.Save(r.Context(), d.Paths.Config(), cfg, next, actorString(r), settingsRecorder{db: d.Store}, now); err != nil {
			log.Error("config_save_failed", "actor", actorString(r), "err", err.Error())
			renderSettings(w, d, http.StatusInternalServerError, cfg, settingsView{
				vals:     vals,
				errors:   []string{"AAM Backup could not save the settings file. Nothing changed. Try again. If it fails again, call support."},
				warnings: ps.warnings, fieldWarn: ps.fieldWarn,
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
		audit(r.Context(), d.Store, log, actorOf(r), auditSettings, "", map[string]any{"keys": keys})
		log.Info("config_saved", "keys", strings.Join(keys, ","), "actor", actorString(r))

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
		return fmt.Sprintf("A backup is running. You can change the safety settings (%s) after it ends.", list)
	}
	return fmt.Sprintf("A backup is running until about %s. You can change the safety settings (%s) after it ends.",
		until.In(buildinfo.IST()).Format("15:04"), list)
}

// submittedValue is the form value of f: a check is "on" or "" (absent is false, 17 s6.11); a schedule is
// composed from its three controls (the error is the plain sentence for the field); any other key is present
// or not. A key that is not in the form is left as it is.
func submittedValue(r *http.Request, f settingField) (string, bool, error) {
	if f.Kind == "check" {
		if r.PostForm.Get(f.Key) == "on" {
			return "on", true, nil
		}
		return "", true, nil
	}
	if f.Kind == "schedule" {
		if !r.PostForm.Has(f.Key + schedKind) {
			return "", false, nil
		}
		raw, err := composeSchedule(r.PostForm.Get(f.Key+schedKind), r.PostForm.Get(f.Key+schedDay), r.PostForm.Get(f.Key+schedTime))
		return raw, true, err
	}
	if !r.PostForm.Has(f.Key) {
		return "", false, nil
	}
	return r.PostForm.Get(f.Key), true, nil
}

// problemSet is a list of config Problems split for the page: errors per field key, errors that belong to
// no field, the number of errors, and the warnings.
type problemSet struct {
	byKey      map[string][]string
	fieldWarn  map[string][]string // an outside_window warning, shown next to its field
	page       []string
	warnings   []string
	errorCount int
}

// plainProblem rewords the config messages that carry an error of Windows or the notation of programmers.
func plainProblem(p config.Problem) string {
	switch {
	case p.Code == "path_missing" && p.Key == "source.path" && strings.Contains(p.Msg, "check failed"):
		return "source.path: AAM Backup cannot open this folder now. Make sure that its drive is on."
	case p.Code == "outside_window":
		return strings.Replace(p.Msg, "; the backup", ". The backup", 1)
	case p.Code == "format" && p.Key == "nas.path":
		return `nas.path must be a network folder such as \\nas\backups. Do not use ".." and do not end with a backslash.`
	}
	return p.Msg
}

// collectProblems splits ps. A Problem with a key of the table is shown next to that field. Each problem is
// listed once and in the page's words (UI-L6): a config key in a message becomes the field label (next to the
// field) or "<section> > <label>" (at the top of the page); a warning about a field that already shows an
// error is left out (the bad source folder showed "source.path does not exist now" above the field's own
// error); the same text is not repeated. config keeps its key-based messages for the CLI and doctor.
func collectProblems(ps []config.Problem) problemSet {
	out := problemSet{byKey: map[string][]string{}, fieldWarn: map[string][]string{}}
	errKeys := map[string]bool{}
	for _, p := range ps {
		if p.Severity != config.SevWarning && settingFieldKeys[p.Key] {
			errKeys[p.Key] = true
		}
	}
	seen := map[string]bool{}
	for _, p := range ps {
		p.Msg = plainProblem(p)
		if p.Severity == config.SevWarning {
			if errKeys[p.Key] {
				continue
			}
			if p.Code == "outside_window" && settingFieldKeys[p.Key] {
				msg := settingsPageWords(p.Msg) // with the section name: two schedule fields would show the same text
				if !seen[p.Key+"|w|"+msg] {
					seen[p.Key+"|w|"+msg] = true
					out.fieldWarn[p.Key] = append(out.fieldWarn[p.Key], msg)
				}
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

// settingsSummary is the errors at the top of the page. When a field is wrong, the first line names every wrong
// field, so that a person sees it without a search (also a field in Advanced Settings, which then opens).
func settingsSummary(v settingsView) []string {
	var names []string
	for _, g := range settingGroupTable {
		for _, f := range g.Fields {
			if len(v.problems[f.Key]) > 0 {
				names = append(names, g.Title+": "+f.Label)
			}
		}
	}
	if len(names) == 0 {
		return v.errors
	}
	return append([]string{"AAM Backup saved nothing. Correct these fields. " + strings.Join(names, ". ") + "."}, v.errors...)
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
		layoutData:    layoutOfWriter(w, "Settings"),
		Notice:        v.notice,
		NoticeRestart: strings.Contains(v.notice, "Restart section below"),
		Errors:        settingsSummary(v),
		Warnings:      v.warnings,
		NASShown:      cfg.NAS != nil,
		SMTPSet:       smtp,
		NASSet:        nas,
		GCSSet:        gcs,
	}
	now := time.Now()
	if d.Now != nil {
		now = d.Now()
	}
	now = now.In(buildinfo.IST())
	for _, g := range settingGroupTable {
		gv := settingsGroupView{ID: g.ID, Title: g.Title, Note: g.Note, Facts: settingsFacts(g.ID, cfg, now)}
		for _, f := range g.Fields {
			if !f.visible(cfg) {
				continue
			}
			fv := settingsFieldView{Key: f.Key, Label: f.Label, Hint: f.Hint, Kind: f.Kind,
				Problems: v.problems[f.Key], Warnings: v.fieldWarn[f.Key], Min: f.Min, Max: f.Max, Step: f.Step}
			val := v.vals[f.Key]
			switch f.Kind {
			case "check":
				fv.Checked = val == "on"
			case "select":
				fv.Options = optionViews(f.Options, val, true)
			case "date":
				fv.Value = calendarValue(val, now)
				fv.Min = now.Format("2006-01-02")
				fv.Max = now.AddDate(1, 0, -1).Format("2006-01-02")
			case "schedule":
				fv.Sched = scheduleView(f.Key, val, v.vals)
			default:
				fv.Value = val
			}
			if settingsAdvancedKeys[f.Key] {
				gv.Advanced = append(gv.Advanced, fv)
				gv.Open = gv.Open || len(fv.Problems) > 0 || len(fv.Warnings) > 0
				continue
			}
			gv.Fields = append(gv.Fields, fv)
		}
		if len(gv.Fields) == 0 && len(gv.Advanced) == 0 && gv.Note == "" {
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

// optionViews is the pick list with the entry for value selected. With keep set, a value that is not in the
// list (a port written by hand in the file) is added at the end, so the page never hides what the file holds.
func optionViews(opts []settingOption, value string, keep bool) []settingOptionView {
	out := make([]settingOptionView, 0, len(opts)+1)
	found := false
	for _, o := range opts {
		sel := o.Value == value
		found = found || sel
		out = append(out, settingOptionView{Value: o.Value, Label: o.Label, Selected: sel})
	}
	if keep && !found && value != "" {
		out = append(out, settingOptionView{Value: value, Label: value, Selected: true})
	}
	return out
}

// calendarValue is the value of a calendar control for a stored month and day ("MM-DD"): its next occurrence
// on or after today, so it lies inside the control's range (today to one year). A value that is not MM-DD is
// shown as it is (a bad value the person typed stays visible next to its message).
func calendarValue(mmdd string, now time.Time) string {
	t, err := time.Parse("01-02", mmdd)
	if err != nil {
		if _, err2 := time.Parse("2006-01-02", mmdd); err2 == nil {
			return mmdd
		}
		return ""
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for y := now.Year(); y <= now.Year()+1; y++ {
		c := time.Date(y, t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		if c.Month() == t.Month() && !c.Before(today) {
			return c.Format("2006-01-02")
		}
	}
	return ""
}

// scheduleView is the three controls of a schedule field. After a refused save the posted parts (in vals,
// under key.kind, key.day, key.time) win over the stored text.
func scheduleView(key, stored string, vals map[string]string) *settingScheduleView {
	kind, day, tm := splitSchedule(stored)
	if k, ok := vals[key+schedKind]; ok {
		kind, day, tm = k, vals[key+schedDay], vals[key+schedTime]
	}
	sv := &settingScheduleView{Time: tm, NoKind: true}
	for _, o := range scheduleKinds {
		sel := o.Value == kind
		sv.NoKind = sv.NoKind && !sel
		sv.Kinds = append(sv.Kinds, settingOptionView{Value: o.Value, Label: o.Label, Selected: sel})
	}
	sv.NoDay = true
	for _, o := range scheduleWeekdays {
		sel := o.Value == day
		sv.NoDay = sv.NoDay && !sel
		sv.Weekdays = append(sv.Weekdays, settingOptionView{Value: o.Value, Label: o.Label, Selected: sel})
	}
	for i := 1; i <= 28; i++ {
		s := strconv.Itoa(i)
		sel := s == day
		sv.NoDay = sv.NoDay && !sel
		sv.MonthDays = append(sv.MonthDays, settingOptionView{Value: s, Label: s, Selected: sel})
	}
	return sv
}
