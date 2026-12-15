package web

// P286: the settings page has a control for every key a person can customise, and each control is one that cannot
// hold a wrong value: a pick list for every bounded value, loose browser checks for free text. A page that is
// saved without a change must change nothing, also when the file holds a legal value that is not in a list.

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"aam/internal/config"
)

// p286OffPage are the keys with no control on purpose (see settingsIgnoredKeys).
var p286OffPage = map[string]bool{"schema_version": true, "source.mode": true, "jobs.weekly_audit": true}

// p286Keys is every dotted leaf key of the config structs, from the toml tags.
func p286Keys(t reflect.Type, prefix string, out *[]string) {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := strings.Split(f.Tag.Get("toml"), ",")[0]
		if tag == "" || tag == "-" {
			continue
		}
		key := prefix + tag
		ft := f.Type
		for ft.Kind() == reflect.Ptr {
			ft = ft.Elem()
		}
		// MMDD and Hundredths are leaf values that are structs or numbers with their own text form.
		if ft.Kind() == reflect.Struct && ft != reflect.TypeOf(config.MMDD{}) {
			p286Keys(ft, key+".", out)
			continue
		}
		*out = append(*out, key)
	}
}

func TestP286_EveryConfigKeyHasAControl(t *testing.T) {
	var keys []string
	p286Keys(reflect.TypeOf(config.Config{}), "", &keys)
	if len(keys) < 40 {
		t.Fatalf("only %d keys found by reflection: %v", len(keys), keys)
	}
	seen := map[string]bool{}
	for _, k := range keys {
		seen[k] = true
		if p286OffPage[k] {
			if settingFieldKeys[k] {
				t.Errorf("%s is meant to have no control, but the page has one", k)
			}
			continue
		}
		if !settingFieldKeys[k] {
			t.Errorf("config key %s has no control on the settings page. Add one, or add it to the off-page list with a reason", k)
		}
	}
	for k := range settingFieldKeys {
		if !seen[k] {
			t.Errorf("the settings page has a control for %s, which is not a config key", k)
		}
	}
	for _, k := range []string{"guards.max_delete_files", "guards.max_delete_percent", "guards.min_delete_floor_files", "rclone.no_output_minutes", "notifications.support"} {
		if !settingFieldKeys[k] {
			t.Errorf("%s is missing from the page", k)
		}
	}
}

var (
	p286FormRe    = regexp.MustCompile(`(?s)<form method="post" action="/settings">(.*?)</form>`)
	p286ControlRe = regexp.MustCompile(`(?s)<input\b([^>]*)>|<select\b([^>]*)>(.*?)</select>|<textarea\b([^>]*)>(.*?)</textarea>`)
	p286AttrRe    = regexp.MustCompile(`([a-zA-Z-]+)(?:="([^"]*)")?`)
	p286OptionRe  = regexp.MustCompile(`(?s)<option\b([^>]*)>`)
	p286CheckedRe = regexp.MustCompile(`(^|\s)checked(\s|$)`)
)

func p286Attrs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range p286AttrRe.FindAllStringSubmatch(s, -1) {
		out[m[1]] = html.UnescapeString(m[2])
	}
	return out
}

// p286Post reads the settings form of body the way a browser posts it: inputs with a value, checked boxes, the
// selected option of each select, the text of each textarea. A control that names another form (form=) is
// skipped, and so are file and password inputs.
func p286Post(t *testing.T, body string) url.Values {
	t.Helper()
	m := p286FormRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no settings form on the page")
	}
	v := url.Values{}
	for _, c := range p286ControlRe.FindAllStringSubmatch(m[1], -1) {
		switch {
		case c[1] != "":
			a := p286Attrs(c[1])
			if a["form"] != "" || a["name"] == "" || a["disabled"] != "" {
				continue
			}
			switch a["type"] {
			case "file", "password", "submit", "button":
				continue
			case "checkbox", "radio":
				if p286CheckedRe.MatchString(c[1]) {
					val := a["value"]
					if val == "" {
						val = "on"
					}
					v.Add(a["name"], val)
				}
				continue
			}
			v.Add(a["name"], a["value"])
		case c[2] != "" || c[3] != "":
			a := p286Attrs(c[2])
			if a["form"] != "" || a["name"] == "" {
				continue
			}
			chosen := false
			opts := p286OptionRe.FindAllStringSubmatch(c[3], -1)
			for _, o := range opts {
				oa := p286Attrs(o[1])
				if _, sel := oa["selected"]; sel {
					v.Add(a["name"], oa["value"])
					chosen = true
					break
				}
			}
			if !chosen && len(opts) > 0 { // a browser posts the first entry
				v.Add(a["name"], p286Attrs(opts[0][1])["value"])
			}
		default:
			a := p286Attrs(c[4])
			if a["name"] == "" || a["form"] != "" {
				continue
			}
			v.Add(a["name"], strings.TrimPrefix(html.UnescapeString(c[5]), "\n"))
		}
	}
	return v
}

const p286OddTOML = `schema_version = 1
firm_name = "Odd Values Firm"

[source]
mode = "fy"
path = %q

[fy]
overlap_activate_on = "03-31"
old_year_deadline = "06-30"

[cloud]
bucket = "test-bucket"
prefix = "archive/odd"
schedule = "daily 21:13"
max_hours = 9
bwlimit = "3M"

[nas]
path = '\\nas-test\backups\aam'
username = "OFFICE\\aam"
schedule = "weekly sat 21:46"
max_hours = 8
bwlimit = "08:00,512K 19:00,off"
versions_retention_days = 45
shutdown_after_backup = true

[nas.wol]
enabled = true
mac = "00-11-22-33-44-55"
broadcast = "192.168.1.255"

[guards]
max_delete_files = 750
max_delete_percent = 15.5
min_delete_floor_files = 33

[rclone]
no_output_minutes = 50

[jobs]
audit_max_hours = 5
weekly_report = true

[notifications]
smtp_host = "mail.example.test"
smtp_port = 2525
smtp_username = "login name"
sender = "a@example.test"
alerts = ["ops@example.test"]
support = ["help@example.test", "help2@example.test"]
time_limit_nights = 4
healthcheck_url = "https://hc.example.test/ping/abc"

[window]
start = "22:15"
end = "05:45"

[network]
proxy = "http://proxy.example.test:3128"

[dashboard]
listen = "0.0.0.0:8443"
public_url = "https://server.example.test:8443"
`

// A page that is saved as it is changes nothing, also when the file holds legal values that no list offers.
func TestP286_RoundTripKeepsOddValues(t *testing.T) {
	e := shEnv(t, fmt.Sprintf(p286OddTOML, t.TempDir()), srvNow, nil)
	for _, p := range config.Validate(e.cur, config.DefaultEnv()) {
		if p.Severity == config.SevError {
			t.Fatalf("fixture is not valid: %s: %s", p.Key, p.Msg)
		}
	}
	before := shFile(t, e)
	body := u1Page(t, e)
	form := p286Post(t, body)
	for _, k := range []string{"cloud.schedule.hour", "nas.bwlimit", "guards.max_delete_percent", "notifications.support", "window.start"} {
		if !form.Has(k) {
			t.Fatalf("the parsed form has no %s: %v", k, form)
		}
	}
	// The page must hold the odd values as selected entries.
	for k, want := range map[string]string{
		"cloud.schedule.hour": "21", "cloud.schedule.minute": "13", "nas.schedule.weekday": "sat", "nas.schedule.minute": "46",
		"notifications.smtp_port": "2525", "nas.bwlimit": "08:00,512K 19:00,off", "cloud.bwlimit": "3M",
		"guards.max_delete_percent": "15.5", "guards.max_delete_files": "750", "nas.versions_retention_days": "45",
		"rclone.no_output_minutes": "50", "window.start": "22:15", "fy.overlap_activate_on": "03-31", "fy.old_year_deadline": "06-30",
		"cloud.max_hours": "9",
	} {
		if got := form.Get(k); got != want {
			t.Errorf("the page posts %s = %q, want %q", k, got, want)
		}
	}
	if got := form.Get("notifications.support"); got != "help@example.test\nhelp2@example.test" {
		t.Errorf("support list posts %q", got)
	}
	rec := shSave(t, e, form)
	shWantLoc(t, rec, "/settings?done=nochange")
	if string(before) != string(shFile(t, e)) {
		t.Errorf("the config file changed after saving the page with no edit")
	}
	if e.sets != 0 {
		t.Errorf("SetConfig called %d times", e.sets)
	}
}

// The same round trip for the default fixture and for the new schedule names, with real edits.
func TestP286_NewScheduleControlsSave(t *testing.T) {
	e := c14Env(t)
	f := p286Post(t, u1Page(t, e))
	shWantLoc(t, shSave(t, e, f), "/settings?done=nochange")

	f.Set("cloud.schedule.kind", "weekly")
	f.Set("cloud.schedule.weekday", "sat")
	f.Set("cloud.schedule.hour", "21")
	f.Set("cloud.schedule.minute", "13")
	f.Set("nas.schedule.kind", "monthly")
	f.Set("nas.schedule.monthday", "5")
	f.Set("nas.schedule.hour", "02")
	f.Set("nas.schedule.minute", "07")
	shWantLoc(t, shSave(t, e, f), "/settings?done=saved")
	c := shLoad(t, e)
	if c.Cloud.Schedule != "weekly sat 21:13" || c.NAS.Schedule != "monthly 5 02:07" {
		t.Errorf("schedules = %q and %q, want \"weekly sat 21:13\" and \"monthly 5 02:07\"", c.Cloud.Schedule, c.NAS.Schedule)
	}
	// An unused part is ignored: a daily schedule with a weekday and a month day posted.
	f.Set("cloud.schedule.kind", "daily")
	shWantLoc(t, shSave(t, e, f), "/settings?done=saved")
	if got := shLoad(t, e).Cloud.Schedule; got != "daily 21:13" {
		t.Errorf("cloud schedule = %q, want daily 21:13", got)
	}
	// The old controls of a page that was open during an upgrade still work, and win.
	old := shWith(f, "cloud.schedule.kind", "weekly", "cloud.schedule.day", "tue", "cloud.schedule.time", "20:30")
	shWantLoc(t, shSave(t, e, old), "/settings?done=saved")
	if got := shLoad(t, e).Cloud.Schedule; got != "weekly tue 20:30" {
		t.Errorf("cloud schedule from the old controls = %q, want weekly tue 20:30", got)
	}
}

// A schedule that is manual or off still shows 23:00 as the time to pick, and the weekday and month day show
// their defaults.
func TestP286_ScheduleViewDefaults(t *testing.T) {
	sv := scheduleView("k", "manual", map[string]string{})
	sel := func(o []settingOptionView) string {
		for _, x := range o {
			if x.Selected {
				return x.Value
			}
		}
		return ""
	}
	if sel(sv.Hours) != "23" || sel(sv.Minutes) != "00" || sel(sv.Weekdays) != "mon" || sel(sv.MonthDays) != "1" || sel(sv.Kinds) != "manual" {
		t.Errorf("manual view: hour %s minute %s weekday %s monthday %s kind %s", sel(sv.Hours), sel(sv.Minutes), sel(sv.Weekdays), sel(sv.MonthDays), sel(sv.Kinds))
	}
	sv = scheduleView("k", "nonsense", nil)
	if !sv.NoKind || sel(sv.Hours) != "23" {
		t.Errorf("unreadable schedule: NoKind %v hour %s", sv.NoKind, sel(sv.Hours))
	}
	if len(sv.Hours) != 24 || len(sv.Minutes) != 60 || len(sv.MonthDays) != 28 || len(sv.Weekdays) != 7 {
		t.Errorf("list sizes %d/%d/%d/%d", len(sv.Hours), len(sv.Minutes), len(sv.MonthDays), len(sv.Weekdays))
	}
}

// The Send Test Email button sits in the Email section and posts to its own form outside the settings form.
func TestP286_TestMailButtonInEmailSection(t *testing.T) {
	e := c14Env(t)
	body := u1Page(t, e)
	sec := regexp.MustCompile(`(?s)<section id="g-mail".*?</section>`).FindString(body)
	if sec == "" {
		t.Fatalf("no Email section")
	}
	if !regexp.MustCompile(`<button type="submit" form="testmail-form"[^>]*>Send Test Email</button>`).MatchString(sec) {
		t.Errorf("the Email section has no Send Test Email button for testmail-form")
	}
	main := p286FormRe.FindStringSubmatch(body)
	if main == nil || !strings.Contains(main[1], `form="testmail-form"`) {
		t.Errorf("the button is not inside the settings form")
	}
	if strings.Contains(main[1], `<form`) {
		t.Errorf("a form sits inside the settings form")
	}
	if !strings.Contains(body, `<form id="testmail-form" method="post" action="/settings/testmail"></form>`) {
		t.Errorf("no testmail-form outside the settings form")
	}
	// The old place of the button is gone.
	check := regexp.MustCompile(`(?s)<section id="checks".*?</section>`).FindString(body)
	if strings.Contains(check, "Send Test Email") || !strings.Contains(check, "Check Now") {
		t.Errorf("the Check section must hold Check Now and no Send Test Email button: %s", check)
	}
	// The secrets are in their sections, with forms outside the settings form.
	for id, want := range map[string][]string{
		"g-mail":  {`form="secret-smtp-form"`, `name="value"`},
		"g-nas":   {`form="secret-nas-form"`},
		"g-cloud": {`form="secret-gcs-form"`, `type="file"`},
	} {
		sec := regexp.MustCompile(`(?s)<section id="` + id + `".*?</section>`).FindString(body)
		for _, w := range want {
			if !strings.Contains(sec, w) {
				t.Errorf("section %s lacks %s", id, w)
			}
		}
	}
	for _, f := range []string{`<form id="secret-smtp-form" method="post" action="/settings/secret"></form>`,
		`<form id="secret-nas-form" method="post" action="/settings/secret"></form>`,
		`<form id="secret-gcs-form" method="post" action="/settings/secret" enctype="multipart/form-data"></form>`} {
		if !strings.Contains(body, f) {
			t.Errorf("missing %s", f)
		}
	}
	for _, k := range []string{`name="smtp_password"`, "Passwords And Key"} {
		if strings.Contains(body, k) {
			t.Errorf("page holds %s", k)
		}
	}
}

// The Safety Limits section: a guard change while a backup runs is refused (409), as before.
func TestP286_GuardChangeWhileRunningIs409(t *testing.T) {
	e := c14Env(t)
	c14Running(t, e, "backup", "cloud")
	before := shFile(t, e)
	rec := shSave(t, e, shWith(shForm(e.cur), "guards.max_delete_percent", "20"))
	shWantCode(t, rec, http.StatusConflict)
	if string(before) != string(shFile(t, e)) || e.sets != 0 {
		t.Errorf("a refused guard change was saved")
	}
	if !strings.Contains(u1Page(t, e), `id="g-safety"`) {
		t.Errorf("no Safety Limits section")
	}
}

// Each pattern on the page compiles, and the stored values of the default fixture match their own pattern.
func TestP286_PatternsMatchStoredValues(t *testing.T) {
	e := c14Env(t)
	body := u1Page(t, e)
	withPattern := map[string]bool{}
	for _, c := range p286ControlRe.FindAllStringSubmatch(body, -1) {
		if c[1] == "" {
			continue
		}
		a := p286Attrs(c[1])
		pat, ok := a["pattern"]
		if !ok {
			continue
		}
		re, err := regexp.Compile(`^(?:` + pat + `)$`)
		if err != nil {
			t.Errorf("pattern of %s does not compile: %v", a["name"], err)
			continue
		}
		withPattern[a["name"]] = true
		if a["value"] != "" && !re.MatchString(a["value"]) {
			t.Errorf("stored value %q of %s does not match its own pattern %q", a["value"], a["name"], pat)
		}
	}
	for _, k := range []string{"source.path", "cloud.bucket", "nas.path", "dashboard.listen"} {
		if !withPattern[k] {
			t.Errorf("%s has no pattern on the page", k)
		}
	}
	// Spot values that the server accepts and the browser must accept too.
	for _, tc := range []struct{ pat, val string }{
		{patSourcePath, `D:\`}, {patSourcePath, `C:\Data\Sub Folder`}, {patBucket, "my.bucket-1_x"}, {patUNC, `\\nas\share\sub`},
		// P314: what the server cleans must reach the server.
		{patSourcePath, `D:`}, {patSourcePath, `D:/Data/`}, {patSourcePath, `"D:\Data\"`}, {patSourcePath, ` D:\Data `},
		{patUNC, `//nas/share/`}, {patUNC, `nas\share`}, {patUNC, `\nas\share`}, {patUNC, `"\\nas\share\"`}, {patUNC, ` \\nas\share `},
		{patMAC, "00-11-22-aa-BB-ff"}, {patMAC, "00:11:22:33:44:55"}, {patIPv4, "10.0.0.255"},
		{patHTTPS, "HTTPS://x.example.test/p?q=1"}, {patHTTP, "http://proxy:3128"}, {patListen, ":8443"}, {patListen, "[::1]:8443"}, {patListen, "0.0.0.0:8443"},
	} {
		if !matchesWhole(tc.pat, tc.val) {
			t.Errorf("pattern %q refuses %q", tc.pat, tc.val)
		}
	}
}

// A stored value that config.Validate accepts but the loose pattern refuses must not block the form: the
// pattern is left off for that value. A value that the person types is still checked.
func TestP286_PatternNeverBlocksStoredValue(t *testing.T) {
	e := c14Env(t)
	e.cur.NAS.WOL.MAC = "not a mac" // WOL is off: config.Validate does not look at it
	body := u1Page(t, e)
	for _, c := range p286ControlRe.FindAllStringSubmatch(body, -1) {
		if c[1] == "" {
			continue
		}
		a := p286Attrs(c[1])
		if a["name"] == "nas.wol.mac" {
			if _, has := a["pattern"]; has {
				t.Errorf("the MAC pattern blocks the stored value %q", a["value"])
			}
			return
		}
	}
	t.Errorf("no nas.wol.mac input")
}

// The check result page shows words and names, not the program's codes.
func TestP286_CheckPageWords(t *testing.T) {
	for _, tc := range []struct{ in, word, chip string }{
		{"PASS", "Passed", "ok"}, {"WARN", "Warning", "warn"}, {"FAIL", "Failed", "bad"}, {"NOT_TESTED", "Not Tested", "idle"}, {"X", "X", "idle"},
	} {
		if w, c := checkWord(tc.in); w != tc.word || c != tc.chip {
			t.Errorf("checkWord(%q) = %q, %q; want %q, %q", tc.in, w, c, tc.word, tc.chip)
		}
	}
	if checkNames["mail"] != "Email" || checkNames["nas"] != "NAS" || checkNames["gcs"] != "Cloud" {
		t.Errorf("checkNames = %v", checkNames)
	}
}
