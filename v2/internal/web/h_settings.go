package web

// GET /settings and POST /settings (17 s6.11). The page is one form over the editable keys of the table
// settingGroupTable; the secret forms (h_secrets.go) are separate
// forms on the same page. The save follows all steps of 17 s6.11 POST: the risky-key 409 (step 4) reads
// config.RiskyKeys(config.Diff(...)) and store.HeavyBusy; config.Save (step 5) writes the change record.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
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
const nasInstallerNote = "To add or remove the NAS backup, or to change the backup mode, run the AAM Backup installer again. AAM Backup runs the backup to the NAS in the night window (Advanced > Night Window)."

// settingsIgnoredKeys are the keys the web never saves (17 s6.11 POST step 1). A submitted one is logged WARN.
// Every other config key has a control on the page (P286). source.mode cannot change in place (P266: a new,
// empty destination is needed), schema_version is the file format, and jobs.weekly_audit is ignored by the
// program (P118, P120).
var settingsIgnoredKeys = []string{"source.mode", "schema_version", "jobs.weekly_audit"}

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
		changes = append(changes, store.Change{Key: c.Key, OldValue: config.ReduceForLog(c.Key, c.Old), NewValue: config.ReduceForLog(c.Key, c.New)})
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
	errDate        = errors.New("must be a date. Choose one from the list")
	errTime        = errors.New("must be a time. Choose one from the list")
	errNumber      = errors.New("must be a number")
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
	// Browser checks of a free-text field (P286). They only help the person: each must accept every value that
	// config.Validate accepts, or a saved value could block the form. The server checks every value again.
	InputType   string // the inputmode of a text box: "email" or "url"; empty for none
	Pattern     string // HTML pattern attribute (JavaScript regular expression, whole value)
	MaxLen      int
	Required    bool
	Placeholder string
	show        func(*config.Config) bool
	get         func(*config.Config) string
	set         func(*config.Config, string) error
	// normalize, when set, maps a posted value to the pick-list value before the list is shown (a date posted as
	// YYYY-MM-DD is shown as MM-DD).
	normalize func(string) string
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

// cleanedBy makes a text field clean its posted value with clean before it is set (P314: a typed or pasted
// path with or without a closing slash, with forward slashes or with quotes is taken in its one valid form).
// A value that is valid already is not changed, so an unchanged page still saves as "no change".
func cleanedBy(f settingField, clean func(string) string) settingField {
	set := f.set
	f.set = func(c *config.Config, raw string) error { return set(c, clean(raw)) }
	return f
}

// intPick is a whole number chosen from a pick list (P286): the person cannot type a wrong value. A value the
// file holds that is not in the list stays on the page as an extra entry (optionViews), so a save never changes
// it unasked. The server reads any whole number; config.Validate checks the range and says so at the field.
func intPick[T int | int64](key, label, hint string, opts []settingOption, get func(*config.Config) T, set func(*config.Config, T)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "select", Options: opts,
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

// percentPick is a percentage chosen from a pick list. The file keeps hundredths of a percent (15.5 is legal);
// such a value stays as an extra entry.
func percentPick(key, label, hint string, opts []settingOption, get func(*config.Config) config.Hundredths, set func(*config.Config, config.Hundredths)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "select", Options: opts,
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

// textPick is a text value chosen from a pick list (bandwidth limits). A value the file holds that is not in the
// list (for example a timetable) stays as an extra entry. config.Validate checks the value.
func textPick(key, label, hint string, opts []settingOption, get func(*config.Config) string, set func(*config.Config, string)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "select", Options: opts, get: get,
		set: func(c *config.Config, raw string) error { set(c, strings.TrimSpace(raw)); return nil },
	}
}

// dateField is a pick list of every allowed month and day (P286), so no wrong date can be chosen and no year
// is shown (the server keeps only month and day). A plain MM-DD or a YYYY-MM-DD is read too.
func dateField(key, label, hint string, opts []settingOption, get func(*config.Config) config.MMDD, set func(*config.Config, config.MMDD)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "select", Options: opts,
		get:       func(c *config.Config) string { return get(c).String() },
		normalize: mmddOf,
		set: func(c *config.Config, raw string) error {
			t, ok := parseMonthDay(raw)
			if !ok {
				return errDate
			}
			set(c, config.MMDD{Month: int(t.Month()), Day: t.Day()})
			return nil
		},
	}
}

// parseMonthDay reads "MM-DD" or "YYYY-MM-DD".
func parseMonthDay(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		t, err = time.Parse("01-02", raw)
	}
	return t, err == nil
}

// mmddOf is the "MM-DD" of a posted date value, so the pick list shows it selected after a refused save. A value
// that is not a date is returned as it is.
func mmddOf(raw string) string {
	if t, ok := parseMonthDay(raw); ok {
		return t.Format("01-02")
	}
	return raw
}

// dateOptions lists every day from the month and day first to last, crossing the new year when last is earlier
// in the year. A year without 29 February is used: the file format refuses that day.
func dateOptions(firstMonth, firstDay, lastMonth, lastDay int) []settingOption {
	const year = 2025
	d := time.Date(year, time.Month(firstMonth), firstDay, 0, 0, 0, 0, time.UTC)
	end := time.Date(year, time.Month(lastMonth), lastDay, 0, 0, 0, 0, time.UTC)
	if end.Before(d) {
		end = end.AddDate(1, 0, 0)
	}
	var out []settingOption
	for ; !d.After(end); d = d.AddDate(0, 0, 1) {
		out = append(out, settingOption{Value: d.Format("01-02"), Label: d.Format("2 January")})
	}
	return out
}

// timeField is a pick list of times (HH:MM, 24 hours) from first to last in steps of step minutes (P286). A time
// the file holds that is not on a step stays as an extra entry.
func timeField(key, label, hint string, opts []settingOption, get func(*config.Config) string, set func(*config.Config, string)) settingField {
	return settingField{
		Key: key, Label: label, Hint: hint, Kind: "select", Options: opts, get: get,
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

// timeOptions lists the times from first to last (minutes of the day) in steps of step minutes.
func timeOptions(first, last, step int) []settingOption {
	var out []settingOption
	for m := first; m <= last; m += step {
		s := fmt.Sprintf("%02d:%02d", m/60, m%60)
		out = append(out, settingOption{Value: s, Label: s})
	}
	return out
}

// countOptions lists whole numbers with a unit word: "1 Hour", "2 Hours".
func countOptions(one, many string, values ...int) []settingOption {
	out := make([]settingOption, 0, len(values))
	for _, n := range values {
		w := many
		if n == 1 {
			w = one
		}
		out = append(out, settingOption{Value: strconv.Itoa(n), Label: strconv.Itoa(n) + " " + w})
	}
	return out
}

// rangeInts is lo..hi.
func rangeInts(lo, hi int) []int {
	out := make([]int, 0, hi-lo+1)
	for n := lo; n <= hi; n++ {
		out = append(out, n)
	}
	return out
}

// The pick lists of the settings page (P286). Each list holds only values that config.Validate accepts.
var (
	hourOptions      = countOptions("Hour", "Hours", rangeInts(1, 23)...)
	nightOptions     = countOptions("Night", "Nights", rangeInts(1, 14)...)
	retentionOptions = []settingOption{
		{"7", "7 Days"}, {"14", "14 Days"}, {"30", "30 Days"}, {"60", "60 Days"}, {"90", "90 Days"},
		{"180", "180 Days"}, {"365", "365 Days (1 Year)"}, {"730", "730 Days (2 Years)"},
		{"1095", "1095 Days (3 Years)"}, {"1825", "1825 Days (5 Years)"}, {"3650", "3650 Days (10 Years)"},
	}
	bwLimitOptions = []settingOption{
		{"", "No Limit"}, {"512K", "0.5 MB Each Second"}, {"1M", "1 MB Each Second"}, {"2M", "2 MB Each Second"},
		{"5M", "5 MB Each Second"}, {"10M", "10 MB Each Second"}, {"20M", "20 MB Each Second"},
		{"50M", "50 MB Each Second"}, {"100M", "100 MB Each Second"},
	}
	maxDeleteOptions = append([]settingOption{{"0", "No Maximum"}},
		countOptions("File", "Files", 100, 200, 500, 1000, 2000, 5000, 10000, 50000)...)
	percentOptions = func() []settingOption {
		var out []settingOption
		for _, p := range []int{1, 2, 5, 10, 15, 20, 25, 30, 50} {
			out = append(out, settingOption{Value: config.Hundredths(p * 100).String(), Label: strconv.Itoa(p) + "%"})
		}
		return out
	}()
	floorOptions    = append([]settingOption{{"0", "No Minimum"}}, countOptions("File", "Files", 10, 20, 50, 100, 200, 500)...)
	noOutputOptions = countOptions("Minute", "Minutes", 10, 15, 20, 30, 45, 60, 90, 120, 180, 240)
	// fy.overlap_activate_on: 1 October to 31 March; fy.old_year_deadline: 2 April to 30 June (config.Validate).
	overlapDateOptions  = dateOptions(10, 1, 3, 31)
	deadlineDateOptions = dateOptions(4, 2, 6, 30)
	// window.start: 18:00 to 23:30; window.end: 03:00 to 07:00 (config.Validate), every 30 minutes.
	windowStartOptions = timeOptions(18*60, 23*60+30, 30)
	windowEndOptions   = timeOptions(3*60, 7*60, 30)
)

// withInput sets the browser checks of a free-text field (see settingField).
func withInput(f settingField, inputType, pattern string, maxLen int, required bool, placeholder string) settingField {
	f.InputType, f.Pattern, f.MaxLen, f.Required, f.Placeholder = inputType, pattern, maxLen, required, placeholder
	return f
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
	schedKind     = ".kind"
	schedWeekday  = ".weekday"
	schedMonthday = ".monthday"
	schedHour     = ".hour"
	schedMinute   = ".minute"
	// schedDay and schedTime are the controls of the page before P286 (one day list, one time box). A post with
	// them is still read, and they win, so a page that was open during an upgrade still saves.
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

// scheduleField is a backup schedule shown as pick lists (how often, which day, hour and minute).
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
	hintHours    = "Choose from 1 to 23 hours. AAM Backup stops the backup when this time ends."
	hintSchedule = "Choose how often. For \"Every Week\", also choose a day of the week. For \"Every Month\", also choose a day from 1 to 28. Then choose the start time (India time)."
	hintListen   = "Type host:port."
	hintBWLimit  = "Choose the fastest speed that AAM Backup may use to send data. \"No Limit\" means no speed limit. A value that you set in the file by hand stays in the list."
)

// smtpPortOptions are the two ports the mail client supports (B11): 587 starts plain and upgrades to TLS
// (STARTTLS), 465 is TLS from the first byte. A saved port that is neither is still offered, so the page
// never hides what the file holds.
var smtpPortOptions = []settingOption{
	{"587", "587 (STARTTLS)"},
	{"465", "465 (TLS from the start)"},
}

// Whole-value patterns of the free-text fields (P286). They are loose on purpose: each must accept every value
// that config.Validate accepts. They are JavaScript patterns, so inside a character class a dash is escaped.
const (
	// The path patterns also let through what the server cleans (P314): quotes, spaces, forward slashes, a
	// closing slash, a bare drive (D:) and a NAS path without its two backslashes. "/" is escaped inside a class
	// for the browsers' v flag.
	patSourcePath = `\s*"?\s*[A-Za-z]:([\\\/].*)?`
	patBucket     = `[a-z0-9._\-]{3,63}`
	patUNC        = `\s*"?\s*[\\\/]{0,3}[^\\\/\s"].*`
	patMAC        = `([0-9A-Fa-f]{2}[:\-]){5}[0-9A-Fa-f]{2}`
	patIPv4       = `\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}`
	patHTTPS      = `[Hh][Tt][Tt][Pp][Ss]://.*`
	patHTTP       = `[Hh][Tt][Tt][Pp]://.+`
	patListen     = `.*:\d+`
)

// settingGroupTable is the editable table of 17 s6.11, in page order.
var settingGroupTable = []settingGroup{
	{ID: "firm", Title: "Files To Back Up", Fields: []settingField{
		withInput(hint(textField("firm_name", "Firm Name",
			func(c *config.Config) string { return c.FirmName },
			func(c *config.Config, v string) { c.FirmName = v }), "AAM Backup uses this name in emails and reports."), "", "", 80, true, ""),
	}},
	{ID: "source", Title: "Files To Back Up", Fields: []settingField{
		withInput(hint(cleanedBy(textField("source.path", "Source Folder",
			func(c *config.Config) string { return c.Source.Path },
			func(c *config.Config, v string) { c.Source.Path = v }), config.CleanSourcePath), "The folder that AAM Backup backs up. Type or paste the full path on the main server, for example D:\\Data. The folder must exist."), "", patSourcePath, 0, true, `D:\Data`),
	}},
	{ID: "fy", Title: "Financial Year", Fields: []settingField{
		when(dateField("fy.overlap_activate_on", "Back Up The Next FY Folder From",
			"From this day AAM Backup also backs up the next financial-year folder. Choose a day from 1 October to 31 March. AAM Backup uses only the month and the day.", overlapDateOptions,
			func(c *config.Config) config.MMDD { return c.FY.OverlapActivateOn },
			func(c *config.Config, v config.MMDD) { c.FY.OverlapActivateOn = v }), inFY),
		when(dateField("fy.old_year_deadline", "Last Day For The Old FY Folder",
			"After this day AAM Backup no longer backs up the old financial-year folder. Choose a day from 2 April to 30 June. AAM Backup uses only the month and the day.", deadlineDateOptions,
			func(c *config.Config) config.MMDD { return c.FY.OldYearDeadline },
			func(c *config.Config, v config.MMDD) { c.FY.OldYearDeadline = v }), inFY),
	}},
	{ID: "cloud", Title: "Cloud", Fields: []settingField{
		withInput(hint(textField("cloud.bucket", "Cloud Storage Name",
			func(c *config.Config) string { return c.Cloud.Bucket },
			func(c *config.Config, v string) { c.Cloud.Bucket = v }), "The name of your cloud storage in Google Cloud (Google calls it a bucket). Use 3 to 63 small letters, numbers, dashes or dots."), "", patBucket, 63, true, ""),
		withInput(hint(cleanedBy(textField("cloud.prefix", "Folder In The Cloud Storage",
			func(c *config.Config) string { return c.Cloud.Prefix },
			func(c *config.Config, v string) { c.Cloud.Prefix = v }), config.CleanCloudPrefix), "The name of a folder inside the cloud storage. Leave this empty to use the top of the cloud storage."), "", "", 200, false, ""),
		scheduleField("cloud.schedule", "Backup Schedule",
			func(c *config.Config) string { return c.Cloud.Schedule },
			func(c *config.Config, v string) { c.Cloud.Schedule = v }),
		intPick("cloud.max_hours", "Time Limit", hintHours, hourOptions,
			func(c *config.Config) int { return c.Cloud.MaxHours },
			func(c *config.Config, v int) { c.Cloud.MaxHours = v }),
		textPick("cloud.bwlimit", "Bandwidth Limit", hintBWLimit, bwLimitOptions,
			func(c *config.Config) string { return c.Cloud.BWLimit },
			func(c *config.Config, v string) { c.Cloud.BWLimit = v }),
		// The Google Cloud key upload sits here (the form is outside the settings form: see settings.html).
	}},
	{ID: "nas", Title: "NAS", Note: nasInstallerNote, Fields: []settingField{
		when(withInput(hint(cleanedBy(textField("nas.path", "NAS Folder Path",
			func(c *config.Config) string { return c.NAS.Path },
			func(c *config.Config, v string) { c.NAS.Path = v }), config.CleanNASPath), "The network folder on the NAS, for example \\\\nas\\backups."), "", patUNC, 0, true, `\\nas\backups`), inNAS),
		when(withInput(hint(textField("nas.username", "NAS User Name",
			func(c *config.Config) string { return c.NAS.Username },
			func(c *config.Config, v string) { c.NAS.Username = v }), "The user name for the NAS folder. Type the password in the \"NAS Password\" part of this section."), "", "", 104, false, ""), inNAS),
		when(scheduleField("nas.schedule", "Backup Schedule",
			func(c *config.Config) string { return c.NAS.Schedule },
			func(c *config.Config, v string) { c.NAS.Schedule = v }), inNAS),
		when(intPick("nas.max_hours", "Time Limit", hintHours, hourOptions,
			func(c *config.Config) int { return c.NAS.MaxHours },
			func(c *config.Config, v int) { c.NAS.MaxHours = v }), inNAS),
		when(textPick("nas.bwlimit", "Bandwidth Limit", hintBWLimit, bwLimitOptions,
			func(c *config.Config) string { return c.NAS.BWLimit },
			func(c *config.Config, v string) { c.NAS.BWLimit = v }), inNAS),
		when(intPick("nas.versions_retention_days", "Keep Old Versions",
			"How long the NAS keeps the old versions of files that changed or that AAM Backup deleted.", retentionOptions,
			func(c *config.Config) int { return c.NAS.VersionsRetentionDays },
			func(c *config.Config, v int) { c.NAS.VersionsRetentionDays = v }), inNAS),
		when(checkField("nas.wol.enabled", "Turn On The NAS Before The Backup (Wake-On-LAN)",
			func(c *config.Config) bool { return c.NAS.WOL.Enabled },
			func(c *config.Config, v bool) { c.NAS.WOL.Enabled = v }), inNAS),
		when(withInput(hint(textField("nas.wol.mac", "Wake-On-LAN MAC Address",
			func(c *config.Config) string { return c.NAS.WOL.MAC },
			func(c *config.Config, v string) { c.NAS.WOL.MAC = v }), "Six pairs of letters or numbers, for example 00:11:22:33:44:55. AAM Backup needs this only to turn on the NAS."), "", patMAC, 0, false, "00:11:22:33:44:55"), inNAS),
		when(withInput(hint(textField("nas.wol.broadcast", "Wake-On-LAN Broadcast Address",
			func(c *config.Config) string { return c.NAS.WOL.Broadcast },
			func(c *config.Config, v string) { c.NAS.WOL.Broadcast = v }), "Usually the network address that ends in .255, for example 192.168.1.255."), "", patIPv4, 0, false, "192.168.1.255"), inNAS),
		when(checkField("nas.shutdown_after_backup", "Turn Off The NAS After The Backup",
			func(c *config.Config) bool { return c.NAS.ShutdownAfterBackup },
			func(c *config.Config, v bool) { c.NAS.ShutdownAfterBackup = v }), inNAS),
	}},
	{ID: "window", Title: "Night Window", Note: "AAM Backup runs backups in the night window. AAM Backup stops a backup when the window ends. The daily cleanup (05:00) and the reports (08:00) always run at these times.", Fields: []settingField{
		timeField("window.start", "Night Window Starts",
			"Choose a time from 18:00 to 23:30. Set the backup schedules to start inside the window.", windowStartOptions,
			func(c *config.Config) string { return c.NightWindow.Start },
			func(c *config.Config, v string) { c.NightWindow.Start = v }),
		timeField("window.end", "Night Window Ends",
			"Choose a time from 03:00 to 07:00, in the next morning.", windowEndOptions,
			func(c *config.Config) string { return c.NightWindow.End },
			func(c *config.Config, v string) { c.NightWindow.End = v }),
	}},
	{ID: "jobs", Title: "Reports And Weekly Check", Fields: []settingField{
		intPick("jobs.audit_max_hours", "Weekly Check: Time Limit", "Choose from 1 to 23 hours. AAM Backup stops the weekly check when this time ends.", hourOptions,
			func(c *config.Config) int { return c.Jobs.AuditMaxHours },
			func(c *config.Config, v int) { c.Jobs.AuditMaxHours = v }),
		hint(checkField("jobs.weekly_report", "Send The Weekly Report",
			func(c *config.Config) bool { return c.Jobs.WeeklyReport },
			func(c *config.Config, v bool) { c.Jobs.WeeklyReport = v }), "AAM Backup sends the weekly report by email to the report recipients."),
		hint(checkField("jobs.monthly_report", "Send The Monthly Report",
			func(c *config.Config) bool { return c.Jobs.MonthlyReport },
			func(c *config.Config, v bool) { c.Jobs.MonthlyReport = v }), "AAM Backup sends the monthly report by email to the report recipients."),
	}},
	{ID: "safety", Title: "Large Deletion Alert", Note: "AAM Backup never stops a backup because of deletions. When one backup deletes more files than the limit, AAM Backup sends an alert email. The limit is a percent of the files in the backup. It is never less than the minimum and never more than the maximum.", Fields: []settingField{
		percentPick("guards.max_delete_percent", "Large Deletion: Percent Of Files",
			"AAM Backup sends the alert when one backup deletes more than this percent of the files in the backup.", percentOptions,
			func(c *config.Config) config.Hundredths { return c.Guards.MaxDeletePercent },
			func(c *config.Config, v config.Hundredths) { c.Guards.MaxDeletePercent = v }),
		intPick("guards.min_delete_floor_files", "Large Deletion: Minimum Files",
			"The limit is never less than this number of files. This stops alerts for a few deleted files in a small backup.", floorOptions,
			func(c *config.Config) int64 { return c.Guards.MinDeleteFloorFiles },
			func(c *config.Config, v int64) { c.Guards.MinDeleteFloorFiles = v }),
		intPick("guards.max_delete_files", "Large Deletion: Maximum Files",
			"The limit is never more than this number of files. \"No Maximum\" means that only the percent counts.", maxDeleteOptions,
			func(c *config.Config) int64 { return c.Guards.MaxDeleteFiles },
			func(c *config.Config, v int64) { c.Guards.MaxDeleteFiles = v }),
	}},
	{ID: "stall", Title: "Stuck Copy", Fields: []settingField{
		intPick("rclone.no_output_minutes", "Stop A Copy With No Progress After",
			"If a copy shows no progress for this time, AAM Backup stops it.", noOutputOptions,
			func(c *config.Config) int { return c.Rclone.NoOutputMinutes },
			func(c *config.Config, v int) { c.Rclone.NoOutputMinutes = v }),
	}},
	{ID: "mail", Title: "Email", Fields: []settingField{
		withInput(hint(textField("notifications.smtp_host", "Email Server (SMTP Host)",
			func(c *config.Config) string { return c.Notifications.SMTPHost },
			func(c *config.Config, v string) { c.Notifications.SMTPHost = v }), "The name of the email server, for example smtp.gmail.com."), "", "", 253, true, "smtp.gmail.com"),
		portSelectField("notifications.smtp_port", "Email Server Port (SMTP Port)",
			"Port 587 starts a plain connection and then makes it secure. Port 465 is secure from the start. AAM Backup never sends email without TLS.", smtpPortOptions,
			func(c *config.Config) string { return strconv.Itoa(c.Notifications.SMTPPort) },
			func(c *config.Config, v string) { c.Notifications.SMTPPort, _ = strconv.Atoi(v) }),
		withInput(hint(textField("notifications.smtp_username", "Email Server User Name",
			func(c *config.Config) string { return c.Notifications.SMTPUsername },
			func(c *config.Config, v string) { c.Notifications.SMTPUsername = v }), "The user name for the email server. Type the password in the \"Email Password\" part of this section."), "", "", 254, true, ""),
		withInput(hint(textField("notifications.sender", "Sender Address",
			func(c *config.Config) string { return c.Notifications.Sender },
			func(c *config.Config, v string) { c.Notifications.Sender = v }), "The From address of the emails. With smtp.gmail.com, use the Gmail account itself."), "email", "", 254, true, ""),
		hint(linesField("notifications.alerts", "Alert Recipients (One Email Address On Each Line)",
			func(c *config.Config) []string { return c.Notifications.Alerts },
			func(c *config.Config, v []string) { c.Notifications.Alerts = v }), "These people get an email when a backup needs attention."),
		hint(linesField("notifications.reports", "Report Recipients (One Email Address On Each Line)",
			func(c *config.Config) []string { return c.Notifications.Reports },
			func(c *config.Config, v []string) { c.Notifications.Reports = v }), "These people get the weekly and monthly reports."),
		hint(linesField("notifications.support", "Support Recipients (One Email Address On Each Line)",
			func(c *config.Config) []string { return c.Notifications.Support },
			func(c *config.Config, v []string) { c.Notifications.Support = v }), "These people also get the emails when the AAM Backup service itself stops working. Leave this empty if you do not need it."),
		intPick("notifications.time_limit_nights", "Nights At The Time Limit Before An Email",
			"If a backup stops at its time limit, AAM Backup sends an email only after this number of nights in a row.", nightOptions,
			func(c *config.Config) int { return c.Notifications.TimeLimitNights },
			func(c *config.Config, v int) { c.Notifications.TimeLimitNights = v }),
		withInput(hint(textField("notifications.healthcheck_url", "Healthcheck URL",
			func(c *config.Config) string { return c.Notifications.HealthcheckURL },
			func(c *config.Config, v string) { c.Notifications.HealthcheckURL = v }), "Optional. A web address that AAM Backup calls after each backup. A monitoring service can use it to see that the main server is on."), "url", patHTTPS, 0, false, "https://"),
	}},
	{ID: "network", Title: "Network", Fields: []settingField{
		withInput(hint(textField("network.proxy", "Proxy",
			func(c *config.Config) string { return c.Network.Proxy },
			func(c *config.Config, v string) { c.Network.Proxy = v }),
			"Leave empty for no proxy. Or type http://host:port, with no user name or password. The cloud backup, the clock check and the healthcheck use it. Email does not use it."), "", patHTTP, 0, false, "http://proxy:3128"),
	}},
	{ID: "dashboard", Title: "Dashboard", Fields: []settingField{
		withInput(restartKey(hint(textField("dashboard.listen", "Dashboard Address (Host:Port)",
			func(c *config.Config) string { return c.Dashboard.Listen },
			func(c *config.Config, v string) { c.Dashboard.Listen = v }), hintListen)), "", patListen, 0, true, "0.0.0.0:8443"),
		withInput(hint(textField("dashboard.public_url", "Public Address (AAM Backup Shows It On The Restart Page)",
			func(c *config.Config) string { return c.Dashboard.PublicURL },
			func(c *config.Config, v string) { c.Dashboard.PublicURL = v }), "How other computers open this dashboard, for example https://server:8443."), "url", patHTTPS, 0, false, "https://server:8443"),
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
				f.Restart = true // the page shows a small "Restart" mark by the label, not a sentence under every field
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
	fieldWarn map[string]bool // a warning is about this field: the field shows a small marker
	errors    []string
	notice    string
	warnings  []settingsLook // every warning as a sentence, listed in "Look At These Settings"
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
	Restart  bool // a change works only after a restart: the page marks the label
	Flag     bool // a warning is about this field: a small marker, the sentence is in the list at the top
	Min      string
	Max      string
	Step     string
	Options  []settingOptionView  // select: the pick list
	Sched    *settingScheduleView // schedule: the controls
	// Browser checks of a text input (see settingField).
	InputType   string
	Pattern     string
	MaxLen      int
	Required    bool
	Placeholder string
}

// settingOptionView is one entry of a pick list on the page.
type settingOptionView struct {
	Value, Label string
	Selected     bool
}

// settingScheduleView is the controls of a schedule: how often, the weekday and the day of the month (each is
// shown only for its kind), and the hour and minute.
type settingScheduleView struct {
	Kinds     []settingOptionView
	Weekdays  []settingOptionView
	MonthDays []settingOptionView
	Hours     []settingOptionView
	Minutes   []settingOptionView
	NoKind    bool
}

// settingsAdvancedKeys are the keys the page shows inside the closed "Advanced settings" fold-out of their
// section (2.1.1, S1). It changes the layout only: a field in a closed fold-out is posted like any other.
var settingsAdvancedKeys = map[string]bool{
	"cloud.max_hours": true, "cloud.bwlimit": true,
	"nas.max_hours": true, "nas.bwlimit": true,
	"notifications.time_limit_nights": true, "notifications.healthcheck_url": true, "notifications.support": true,
	"jobs.audit_max_hours": true,
}

// settingsGroupView is one section of the page.
type settingsGroupView struct {
	ID        string
	Title     string
	Note      string
	Facts     []kv   // read-only facts of the section
	FactsNote string // a muted line under the facts
	Fields    []settingsFieldView
	Advanced  []settingsFieldView // inside the fold-out
	Open      bool                // the fold-out holds a field with a problem or a warning
	Marked    bool                // a field of the group has a problem or a warning
}

// settingsFacts are the read-only facts of the section id: the source mode, and the night of the weekly check
// for each destination that has a timed schedule.
func settingsFacts(id string, c *config.Config, now time.Time) []kv {
	switch id {
	case "source":
		switch c.Source.Mode {
		case fy.ModeFY:
			return []kv{{Label: "Backup Mode", Value: "Financial-Year Folders"}}
		case fy.ModeWholeDrive:
			return []kv{{Label: "Backup Mode", Value: "Whole Drive"}}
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
			return []kv{{Label: "Weekly Check Nights", Value: strings.Join(nights, " · ")}}
		}
	}
	return nil
}

// settingsPage is the data of settings.html.
type settingsPage struct {
	layoutData
	Groups        []settingsGroupView
	Sections      []settingsSection // the seven sections of the page (W3 item 7)
	Look          []settingsLook    // errors and warnings, as sentences with a link to their field
	Notice        string
	NoticeRestart bool // the notice is a restart notice: link to #restart
	Errors        []string
	NASShown      bool
	SMTPSet       bool
	NASSet        bool
	GCSSet        bool
}

// settingsSection is one of the seven sections of the page. It holds one or more groups of the table.
type settingsSection struct {
	ID     string
	Title  string
	Groups []settingsGroupView
	Fold   bool // the whole section is one closed fold-out (Advanced)
	Open   bool // the fold-out holds a field with a problem or a warning
}

// settingsLook is one line of "Look At These Settings": a full sentence and the link to its field. Href is empty
// when the problem has no field on the page.
type settingsLook struct {
	Text, Href string
	Err        bool // an error that blocks the save (a warning does not)
}

// settingsSectionTable puts the groups of settingGroupTable into the sections of the page, in page order. The
// last section (Check And Restart) is not made from groups: the template writes it.
var settingsSectionTable = []struct {
	ID, Title string
	Groups    []string
}{
	{"files", "Files To Back Up", []string{"firm", "source"}},
	{"nas", "NAS", []string{"nas"}},
	{"cloud", "Cloud", []string{"cloud"}},
	{"mail", "Email", []string{"mail"}},
	{"reports", "Reports And Weekly Check", []string{"jobs"}},
	{"advanced", "Advanced", []string{"fy", "window", "safety", "stall", "network", "dashboard"}},
}

// settingsSections groups the group views by settingsSectionTable. A section with no group is left out.
func settingsSections(groups []settingsGroupView) []settingsSection {
	var out []settingsSection
	for _, st := range settingsSectionTable {
		sec := settingsSection{ID: st.ID, Title: st.Title}
		for _, id := range st.Groups {
			for _, g := range groups {
				if g.ID == id {
					sec.Groups = append(sec.Groups, g)
				}
			}
		}
		sec.Fold = st.ID == "advanced"
		for _, g := range sec.Groups {
			sec.Open = sec.Open || g.Marked
		}
		if len(sec.Groups) > 0 {
			out = append(out, sec)
		}
	}
	return out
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
					// The page shows the controls as the person left them, also when a part is wrong.
					for _, sfx := range []string{schedKind, schedWeekday, schedMonthday, schedHour, schedMinute, schedDay, schedTime} {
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
				errors:   []string{"AAM Backup could not save the settings file. Nothing changed. Try again. If it fails again, contact support."},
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
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = k
		for _, n := range settingsKeyNames {
			if n.key == k {
				names[i] = n.label
				break
			}
		}
	}
	list := strings.Join(names, ", ")
	if until == nil {
		return fmt.Sprintf("A backup is running. You can change the safety settings (%s) after it ends.", list)
	}
	return fmt.Sprintf("A backup is running until about %s. You can change the safety settings (%s) after it ends.",
		until.In(buildinfo.IST()).Format("15:04"), list)
}

// postedScheduleParts is the day and the time of a posted schedule. The day is the weekday of a weekly kind and
// the day of the month of a monthly kind; the time is hour:minute. The controls of the page before P286 (key.day,
// key.time) win when they are present.
func postedScheduleParts(form url.Values, key, kind string) (day, tm string) {
	switch {
	case form.Has(key + schedDay):
		day = form.Get(key + schedDay)
	case kind == string(schedule.KindWeekly):
		day = form.Get(key + schedWeekday)
	case kind == string(schedule.KindMonthly):
		day = form.Get(key + schedMonthday)
	}
	switch {
	case form.Has(key + schedTime):
		tm = form.Get(key + schedTime)
	case form.Get(key+schedHour) != "" || form.Get(key+schedMinute) != "":
		tm = form.Get(key+schedHour) + ":" + form.Get(key+schedMinute)
	}
	return day, tm
}

// submittedValue is the form value of f: a check is "on" or "" (absent is false, 17 s6.11); a schedule is
// composed from its controls (the error is the plain sentence for the field); any other key is present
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
		kind := r.PostForm.Get(f.Key + schedKind)
		day, tm := postedScheduleParts(r.PostForm, f.Key, kind)
		raw, err := composeSchedule(kind, day, tm)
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
	fieldWarn  map[string]bool // a warning is about this field (a marker next to it)
	page       []string
	warnings   []settingsLook // the warnings as full sentences with a link to the field
	errorCount int
}

// plainProblem rewords the config messages that carry an error of Windows or the notation of programmers.
func plainProblem(p config.Problem) string {
	switch {
	case p.Code == "path_missing" && p.Key == "source.path" && strings.Contains(p.Msg, "check failed"):
		return "source.path: AAM Backup cannot open this folder now. Make sure that its drive is on."
	case p.Code == "cross" && p.Key == "nas.path" && strings.Contains(p.Msg, "whole_drive"):
		return `Add a folder name to nas.path, for example \\nas\backup\aam.`
	case p.Code == "format" && p.Key == "nas.path":
		return `nas.path must be a network folder such as \\nas\backups. Do not use ".." and do not end with a backslash.`
	case p.Code == "outside_window":
		return strings.Replace(p.Msg, "; the backup", ". The backup", 1)
	case p.Code == "format" && strings.Contains(p.Msg, " contains invalid email address "):
		return "This is not an email address: " + p.Msg[strings.Index(p.Msg, " contains invalid email address ")+len(" contains invalid email address "):] + "."
	}
	if msg, ok := plainConfigMsgs[p.Key+"|"+p.Code]; ok {
		return msg
	}
	return p.Msg
}

// plainConfigMsgs are the messages of config/validate.go in the words of the page: one plain sentence that names
// the field (its key becomes the field label) and says what to type. validate.go keeps its programmer text for
// the CLI, the doctor and the log. A message that is not here shows as validate.go wrote it.
var plainConfigMsgs = map[string]string{
	"schema_version|bound":                  "The settings file has a version that this AAM Backup does not know. Ask support.",
	"firm_name|bound":                       "firm_name must have 1 to 80 characters.",
	"firm_name|format":                      "firm_name must not have special control characters. Type letters, numbers and spaces.",
	"source.mode|format":                    "source.mode must be one of two choices: year folders, or the whole folder. Choose one.",
	"source.path|format":                    `Type the source.path as a full path that starts with a drive letter, for example D:\Data. Do not use "/" or "..", and do not end it with a backslash.`,
	"fy.overlap_activate_on|bound":          "Type a date from 1 Oct to 31 Dec, or from 1 Jan to 31 Mar.",
	"fy.old_year_deadline|bound":            "Type a date from 2 Apr to 30 Jun.",
	"cloud.bucket|format":                   "The cloud storage name must be 3 to 63 small letters, numbers, dots, dashes or underscores. It must not look like an IP address.",
	"cloud.prefix|format":                   `Type the cloud.prefix with at most 200 characters. Do not start or end it with "/", and do not use "\" or "..".`,
	"cloud.schedule|format":                 "cloud.schedule must be a choice from the list.",
	"cloud.max_hours|bound":                 "Choose from 1 to 23 hours for cloud.max_hours.",
	"nas.username|format":                   `Type the nas.username as a user name, DOMAIN\user or HOST\user, with at most 104 characters. Or leave it empty.`,
	"nas.schedule|format":                   "nas.schedule must be a choice from the list.",
	"nas.max_hours|bound":                   "Choose from 1 to 23 hours for nas.max_hours.",
	"nas.versions_retention_days|bound":     "Type a number of days from 7 to 3650 for nas.versions_retention_days.",
	"nas.wol.mac|format":                    "Type the MAC address of the NAS as 6 pairs of letters and numbers, for example 00:11:22:33:44:55.",
	"nas.wol.broadcast|format":              "Type the broadcast address as 4 numbers with dots, for example 192.168.1.255.",
	"guards.max_delete_files|bound":         "Type a number from 0 to 100,000,000 for guards.max_delete_files.",
	"guards.max_delete_percent|bound":       "Type a number from 0 to 100 for guards.max_delete_percent.",
	"guards.min_delete_floor_files|bound":   "Type a number from 0 to 100,000 for guards.min_delete_floor_files.",
	"rclone.no_output_minutes|bound":        "Type a number of minutes from 10 to 240 for rclone.no_output_minutes.",
	"jobs.audit_max_hours|bound":            "Choose from 1 to 23 hours for jobs.audit_max_hours.",
	"notifications.smtp_host|format":        "Type the name of the email server, for example smtp.gmail.com.",
	"notifications.smtp_port|bound":         "Type a port number from 1 to 65535 for notifications.smtp_port, for example 587.",
	"notifications.smtp_username|format":    "Type the user name of the email server without spaces at the start or the end. Gmail uses the full email address.",
	"notifications.sender|format":           "Type one email address, for example backup@yourfirm.com.",
	"notifications.sender|cross":            "The Sender Address must be the same as the Email Server User Name. Gmail sends only from the account that logs in.",
	"notifications.alerts|cross":            "Type at least one email address in Alert Recipients or Report Recipients.",
	"notifications.healthcheck_url|format":  "Type the address that starts with https://, without a user name, a password or a # part. Or leave it empty.",
	"dashboard.listen|format":               "Type the dashboard address as name:port, for example 0.0.0.0:8443. The port is a number from 1 to 65535.",
	"dashboard.public_url|format":           "Type the address that starts with https://, for example https://server:8443. Do not add a folder, a ? part or a # part. Or leave it empty.",
	"window.start|bound":                    "Choose a time from 18:00 to 23:30 for window.start.",
	"window.end|bound":                      "Choose a time from 03:00 to 07:00 for window.end.",
	"notifications.time_limit_nights|bound": "Type a number of nights from 1 to 14 for notifications.time_limit_nights.",
	"network.proxy|format":                  "Type the proxy as http://name:port, for example http://proxy:3128. Do not add a user name, a password or a folder. Or leave it empty.",
	"nas.path|cross":                        "nas.path points to this server. Type the path of a folder on the NAS.",
}

// collectProblems splits ps. A Problem with a key of the table is shown next to that field. Each problem is
// listed once and in the page's words (UI-L6): a config key in a message becomes the field label (next to the
// field) or "<section> > <label>" (at the top of the page); a warning about a field that already shows an
// error is left out (the bad source folder showed "source.path does not exist now" above the field's own
// error); the same text is not repeated. config keeps its key-based messages for the CLI and doctor.
func collectProblems(ps []config.Problem) problemSet {
	out := problemSet{byKey: map[string][]string{}, fieldWarn: map[string]bool{}}
	errKeys := map[string]bool{}
	for _, p := range ps {
		if p.Severity != config.SevWarning && settingFieldKeys[p.Key] {
			errKeys[p.Key] = true
		}
	}
	seen := map[string]bool{}
	for _, p := range ps {
		orig := p
		p.Msg = plainProblem(p)
		if p.Severity == config.SevWarning {
			if errKeys[p.Key] {
				continue
			}
			text := lookLine(p.Key, warningSentence(orig))
			if !seen["w|"+p.Key+"|"+text] {
				seen["w|"+p.Key+"|"+text] = true
				look := settingsLook{Text: text}
				if settingFieldKeys[p.Key] {
					look.Href = "#field-" + p.Key
					out.fieldWarn[p.Key] = true
				}
				out.warnings = append(out.warnings, look)
			}
			continue
		}
		out.errorCount++
		if settingFieldKeys[p.Key] {
			msg := fullStop(settingsFieldWords(p.Key, p.Msg))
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

var windowTimesRe = regexp.MustCompile(`\((\d\d:\d\d) to (\d\d:\d\d)\)`)

// warningSentence is the sentence of a config warning in the words of the page (STE, with a full stop). The
// config text is for the log and the CLI and stays as it is; the web layer maps the problem code to its own text.
func warningSentence(p config.Problem) string {
	switch p.Code {
	case "schedule_overlap":
		return "The cloud backup and the NAS backup can run at the same time. Change the start time of one of them."
	case "outside_window":
		who := "The cloud backup"
		if strings.HasPrefix(p.Key, "nas.") {
			who = "The NAS backup"
		}
		window := ""
		if m := windowTimesRe.FindStringSubmatch(p.Msg); m != nil {
			window = " (" + m[1] + " to " + m[2] + ")"
		}
		return who + " starts outside the night window" + window + ". It can run only until the night window ends."
	case "path_missing":
		if strings.Contains(p.Msg, "check failed") {
			return "AAM Backup cannot open the source folder now. Make sure that its drive is on."
		}
		return "The source folder does not exist now. Check the path, or turn on its drive."
	case "path_not_folder":
		return "The source path is a file, not a folder. Choose a folder."
	case "wol_shutdown":
		return "AAM Backup turns off the NAS only when it turned the NAS on. With Wake-On-LAN off, the NAS stays on."
	case "ignored":
		return "The settings file has the old key jobs.weekly_audit. AAM Backup ignores it. Ask Support to remove it."
	}
	msg := strings.TrimSpace(settingsPageWords(p.Msg))
	if msg != "" && !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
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
	if len(v.problems) == 0 {
		return v.errors
	}
	return append([]string{"AAM Backup saved nothing. Correct the settings in the list below."}, v.errors...)
}

// settingsLooks is "Look At These Settings": first the errors, then the warnings, each a full sentence with a
// link to its field. The fields come in page order (secs), the error text is the text under the field.
func settingsLooks(v settingsView, secs []settingsSection) []settingsLook {
	var out []settingsLook
	for _, sec := range secs {
		for _, g := range sec.Groups {
			for _, fv := range append(append([]settingsFieldView{}, g.Fields...), g.Advanced...) {
				if ps := v.problems[fv.Key]; len(ps) > 0 {
					out = append(out, settingsLook{Text: lookLine(fv.Key, ps[0]), Href: "#field-" + fv.Key, Err: true})
				}
			}
		}
	}
	return append(out, v.warnings...)
}

// lookLine is one line of "Look At These Settings": the sentence, named by its section ("NAS > Backup Schedule:
// choose a time."). A sentence that starts with the field label gets the section in front of that label. The
// line always ends with a full stop.
func lookLine(key, msg string) string {
	msg = strings.TrimSpace(msg)
	page := ""
	for _, n := range settingsKeyNames {
		if n.key != key {
			continue
		}
		if strings.HasPrefix(msg, n.label+" ") {
			return fullStop(n.page + strings.TrimPrefix(msg, n.label))
		}
		// "Source folder: this folder does not exist.": the label with a colon, in any letter case, is not said twice.
		if len(msg) > len(n.label)+2 && strings.EqualFold(msg[:len(n.label)+2], n.label+": ") {
			return fullStop(n.page + ": " + msg[len(n.label)+2:])
		}
		page = n.page
		break
	}
	if page == "" && strings.HasPrefix(key, "jobs.") {
		page = "Reports And Weekly Check"
	}
	if page == "" || strings.HasPrefix(msg, page) {
		return fullStop(msg)
	}
	return fullStop(page + ": " + msg)
}

// fullStop ends a sentence with a full stop when it has none.
func fullStop(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, ".") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, "?") {
		return s
	}
	return s + "."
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
	stored := settingsValues(cfg)
	for _, g := range settingGroupTable {
		gv := settingsGroupView{ID: g.ID, Title: g.Title, Note: g.Note, Facts: settingsFacts(g.ID, cfg, now)}
		if g.ID == "source" && len(gv.Facts) > 0 {
			gv.FactsNote = "To change this, run the AAM Backup installer again."
		}
		for _, f := range g.Fields {
			if !f.visible(cfg) {
				continue
			}
			fv := settingsFieldView{Key: f.Key, Label: f.Label, Hint: f.Hint, Kind: f.Kind,
				Problems: v.problems[f.Key], Restart: f.Restart, Flag: v.fieldWarn[f.Key], Min: f.Min, Max: f.Max, Step: f.Step,
				InputType: f.InputType, Pattern: f.Pattern, MaxLen: f.MaxLen, Required: f.Required, Placeholder: f.Placeholder}
			val := v.vals[f.Key]
			switch f.Kind {
			case "check":
				fv.Checked = val == "on"
			case "select":
				if f.normalize != nil {
					val = f.normalize(val)
				}
				fv.Options = optionViews(f.Options, val, true)
			case "schedule":
				fv.Sched = scheduleView(f.Key, val, v.vals)
			default:
				fv.Value = val
				// A pattern must never block a value that the file already holds (config.Validate may accept more than
				// the loose browser check). Only a value that the person has just typed is checked.
				if fv.Pattern != "" && val != "" && val == stored[f.Key] && !matchesWhole(fv.Pattern, val) {
					fv.Pattern = ""
				}
			}
			if settingsAdvancedKeys[f.Key] {
				gv.Advanced = append(gv.Advanced, fv)
				gv.Open = gv.Open || len(fv.Problems) > 0 || fv.Flag
				gv.Marked = gv.Marked || len(fv.Problems) > 0 || fv.Flag
				continue
			}
			gv.Marked = gv.Marked || len(fv.Problems) > 0 || fv.Flag
			gv.Fields = append(gv.Fields, fv)
		}
		if len(gv.Fields) == 0 && len(gv.Advanced) == 0 && gv.Note == "" {
			continue
		}
		page.Groups = append(page.Groups, gv)
	}
	page.Sections = settingsSections(page.Groups)
	page.Look = settingsLooks(v, page.Sections)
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

// matchesWhole reports whether the whole of val matches the pattern. A pattern that Go cannot compile counts as
// a match, so it stays on the page.
func matchesWhole(pattern, val string) bool {
	re, err := regexp.Compile(`^(?:` + pattern + `)$`)
	return err != nil || re.MatchString(val)
}

// scheduleView is the controls of a schedule field. After a refused save the posted parts (in vals, under
// key.kind, key.weekday, key.monthday, key.hour, key.minute, or the older key.day and key.time) win over the
// stored text. A schedule that is manual, off or not readable shows 23:00 as the time.
func scheduleView(key, stored string, vals map[string]string) *settingScheduleView {
	kind, day, tm := splitSchedule(stored)
	weekday, monthday := "mon", "1"
	switch kind {
	case string(schedule.KindWeekly):
		weekday = day
	case string(schedule.KindMonthly):
		monthday = day
	}
	if k, ok := vals[key+schedKind]; ok {
		kind = k
		posted := func(sfx string) (string, bool) { s, ok := vals[key+sfx]; return s, ok && s != "" }
		if s, ok := posted(schedWeekday); ok {
			weekday = s
		}
		if s, ok := posted(schedMonthday); ok {
			monthday = s
		}
		if s, ok := posted(schedDay); ok {
			if kind == string(schedule.KindMonthly) {
				monthday = s
			} else {
				weekday = s
			}
		}
		tm = ""
		if s, ok := posted(schedTime); ok {
			tm = s
		} else if h, ok := posted(schedHour); ok {
			tm = h + ":" + vals[key+schedMinute]
		}
	}
	hour, minute := "23", "00"
	if t, err := time.Parse("15:04", tm); err == nil {
		hour, minute = fmt.Sprintf("%02d", t.Hour()), fmt.Sprintf("%02d", t.Minute())
	}
	sv := &settingScheduleView{NoKind: true}
	for _, o := range scheduleKinds {
		sel := o.Value == kind
		sv.NoKind = sv.NoKind && !sel
		sv.Kinds = append(sv.Kinds, settingOptionView{Value: o.Value, Label: o.Label, Selected: sel})
	}
	for _, o := range scheduleWeekdays {
		sv.Weekdays = append(sv.Weekdays, settingOptionView{Value: o.Value, Label: o.Label, Selected: o.Value == weekday})
	}
	for i := 1; i <= 28; i++ {
		s := strconv.Itoa(i)
		sv.MonthDays = append(sv.MonthDays, settingOptionView{Value: s, Label: s, Selected: s == monthday})
	}
	for i := 0; i < 24; i++ {
		s := fmt.Sprintf("%02d", i)
		sv.Hours = append(sv.Hours, settingOptionView{Value: s, Label: s, Selected: s == hour})
	}
	for i := 0; i < 60; i++ {
		s := fmt.Sprintf("%02d", i)
		sv.Minutes = append(sv.Minutes, settingOptionView{Value: s, Label: s, Selected: s == minute})
	}
	return sv
}
