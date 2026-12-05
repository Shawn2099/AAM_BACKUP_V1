//go:build sim

package scenario

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const minimal = `
[lane]
name = "t"
seed = 1
start = "2026-12-07"
days = 3
time = "lapse"
[program]
mode = "whole"
[data]
size = "demo"
[staff]
count = 2
actions_per_hour = 3
`

func TestLaneFilesParse(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "scenarios", "*.toml"))
	if err != nil || len(files) < 3 {
		t.Fatalf("scenario files: %v %v", files, err)
	}
	for _, f := range files {
		s, err := Load(f)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if _, err := s.Profile(); err != nil {
			t.Errorf("%s profile: %v", f, err)
		}
	}
}

func TestDemoSize(t *testing.T) {
	s, err := Parse([]byte(minimal))
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Profile()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Years) != 2 || d.Years[0] != "FY25-26" || d.Years[1] != "FY26-27" {
		t.Fatalf("default years = %v", d.Years)
	}
	total := 0
	for _, y := range d.Years {
		total += d.FilesByYear[y]
	}
	if total != 500 || d.MinFileSize != 1<<20 || d.MaxFileSize != 5<<20 {
		t.Fatalf("demo = %d files, %d..%d", total, d.MinFileSize, d.MaxFileSize)
	}
	// Plain inputs override the size.
	s2, err := Parse([]byte(strings.Replace(minimal, `size = "demo"`, "size = \"demo\"\nfiles_total = 40\nmin_file_size = \"2KB\"\nmax_file_size = \"3KB\"\nyears = [\"FY24-25\",\"FY25-26\",\"FY26-27\"]", 1)))
	if err != nil {
		t.Fatal(err)
	}
	d2, _ := s2.Profile()
	if got := d2.FilesByYear["FY24-25"] + d2.FilesByYear["FY25-26"] + d2.FilesByYear["FY26-27"]; got != 40 || d2.MinFileSize != 2048 || d2.MaxFileSize != 3072 {
		t.Fatalf("override = %v %d..%d", d2.FilesByYear, d2.MinFileSize, d2.MaxFileSize)
	}
}

func TestStrictAndValidation(t *testing.T) {
	cases := []struct {
		name, edit, want string
	}{
		{"unknown key", "[lane]\nname = \"t\"\nbogus = 1", "bogus"},
		{"unknown key in event", "[[events]]\nday = 1\nactor = \"office\"\nevent = \"mass_delete\"\nwhen = \"x\"", "when"},
		{"bad time", "[[events]]\nday = 1\nat = \"25:00\"\nactor = \"office\"\nevent = \"mass_delete\"", `at must be "HH:MM"`},
		{"unknown actor", "[[events]]\nday = 1\nactor = \"dragon\"\nevent = \"x\"", `unknown actor "dragon"`},
		{"unknown event", "[[events]]\nday = 1\nactor = \"server\"\nevent = \"explode\"", "unknown event for server"},
		{"day after lane", "[[events]]\nday = 9\nactor = \"server\"\nevent = \"power_cut\"", "after the lane's last day"},
		{"bad range", "[[events]]\ndays = \"5..2\"\nactor = \"server\"\nevent = \"off\"", "ends before it starts"},
		{"bad param type", "[[events]]\nday = 1\nactor = \"office\"\nevent = \"mass_delete\"\nparams = { files = \"many\" }", `parameter "files" must be int`},
		{"unknown param", "[[events]]\nday = 1\nactor = \"office\"\nevent = \"mass_delete\"\nparams = { colour = 1 }", `unknown parameter "colour"`},
		{"bad size", "", ""},
		{"years: bad key", "[[expectations]]\nday = 2\nyears = { \"FY27-28\" = \"folder\" }", `must look like "FY26-27/nas"`},
		{"years: bad word", "[[expectations]]\nday = 2\nyears = { \"FY26-27/nas\" = \"final\" }", `unknown word "final"`},
		{"years: source state", "[[expectations]]\nday = 2\nyears = { \"FY26-27/source\" = \"retired\" }", "the source has no year state"},
		{"years: two states", "[[expectations]]\nday = 2\nyears = { \"FY26-27/nas\" = \"held retired\" }", "more than one state"},
	}
	for _, c := range cases {
		if c.edit == "" {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			src := minimal + "\n" + c.edit + "\n"
			if strings.HasPrefix(c.edit, "[lane]") {
				src = strings.Replace(minimal, "[lane]\nname = \"t\"", "[lane]\nname = \"t\"\nbogus = 1", 1)
			}
			_, err := Parse([]byte(src))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error with %q, got %v", c.want, err)
			}
		})
	}
	bad := strings.Replace(minimal, `size = "demo"`, `size = "huge"`, 1)
	bad = strings.Replace(bad, `mode = "whole"`, `mode = "weekly"`, 1)
	_, err := Parse([]byte(bad))
	if err == nil || !strings.Contains(err.Error(), "program.mode") || !strings.Contains(err.Error(), "size must be one of") {
		t.Fatalf("want both problems reported, got %v", err)
	}
}

func TestNotImplementedReported(t *testing.T) {
	src := minimal + `
[[events]]
day = 2
at = "02:10"
actor = "server"
event = "power_cut"
[[events]]
days = "1..2"
actor = "nas"
event = "no_wake"
[[events]]
day = 1
actor = "office"
event = "mass_delete"
[[operator.actions]]
day = 2
action = "run_now"
`
	s, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	ni := strings.Join(s.NotImplemented(), "\n")
	np := strings.Join(s.NeedsProduct(), "\n")
	// H3: every actor exists; the power cut and Run now act on the product, the NAS no_wake does not.
	for _, want := range []string{"server power_cut", "operator.actions[0] run_now"} {
		if !strings.Contains(np, want) {
			t.Errorf("not listed as needing the product: %s\n%s", want, np)
		}
	}
	if strings.Contains(ni+np, "no_wake") || strings.Contains(ni+np, "mass_delete") {
		t.Errorf("harness-only event listed:\n%s\n%s", ni, np)
	}
	s2, err := Parse([]byte(minimal + `
[[events]]
day = 1
actor = "server"
event = "crash_loop"
[[operator.actions]]
day = 1
action = "add_login"
`))
	if err != nil {
		t.Fatal(err)
	}
	ni = strings.Join(s2.NotImplemented(), "\n")
	for _, want := range []string{"crash_loop", "add_login"} {
		if !strings.Contains(ni, want) {
			t.Errorf("not reported as not available: %s\n%s", want, ni)
		}
	}
	// The bucket key cannot be removed from the product's secrets store: key_removed is not available.
	s3, err := Parse([]byte(minimal + `
[[events]]
day = 1
actor = "cloud"
event = "key_removed"
[[events]]
day = 2
actor = "cloud"
event = "key_restored"
`))
	if err != nil {
		t.Fatal(err)
	}
	ni = strings.Join(s3.NotImplemented(), "\n")
	for _, want := range []string{"cloud key_removed", "cloud key_restored"} {
		if !strings.Contains(ni, want) {
			t.Errorf("not reported as not available: %s\n%s", want, ni)
		}
	}
}

func TestForbiddenAndParams(t *testing.T) {
	for _, ev := range []string{
		"[[events]]\nday = 1\nactor = \"server\"\nevent = \"reboot\"\n",
		"[[events]]\nday = 1\nactor = \"clock\"\nevent = \"jump\"\nparams = { by = \"lots\" }\n",
		"[[events]]\nday = 1\nactor = \"server\"\nevent = \"power_cut\"\nparams = { after_step = \"S99\" }\n",
		"[[events]]\nday = 1\nactor = \"nas\"\nevent = \"no_wake\"\nparams = { color = \"red\" }\n",
		"[lab]\nnas = \"remote\"\n",
	} {
		src := minimal + ev
		if strings.Contains(ev, "remote") {
			src = strings.Replace(src, "[program]\n", "[program]\nwake = true\n", 1)
		}
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("accepted:\n%s", ev)
		}
	}
	if d, err := ParseSpan("+30d"); err != nil || d != 30*24*time.Hour {
		t.Fatalf("span: %v %v", d, err)
	}
	if d, err := ParseSpan("-2d"); err != nil || d != -48*time.Hour {
		t.Fatalf("span: %v %v", d, err)
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"300": 300, "1KB": 1024, "1.5MB": 1572864, "2gb": 2 << 30} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := ParseSize("lots"); err == nil {
		t.Error("ParseSize(lots) accepted")
	}
}

// L02: the three-day outage is ONE off state that starts after the 02:10 power cut and ends at 10:00 on day 7;
// there is no explicit `on` and nothing acts on a stopped service (lane triage 2026-12-05: the old window of
// days 4..6 from 00:00 made the power cut and the `on` fail). Every night has the expectation its events imply.
func TestL02OutageWindows(t *testing.T) {
	s, err := Load(filepath.Join("..", "scenarios", "L02_three_day_outage.toml"))
	if err != nil {
		t.Fatal(err)
	}
	spans := s.ServerOffSpans()
	if len(spans) != 1 {
		t.Fatalf("off spans = %v, want one", spans)
	}
	if !spans[0].From.Equal(s.DayDate(4).Add(2*time.Hour+30*time.Minute)) || !spans[0].To.Equal(s.DayDate(7).Add(10*time.Hour)) {
		t.Errorf("off span %v..%v: want day 4 02:30 to day 7 10:00", spans[0].From, spans[0].To)
	}
	cuts := 0
	for _, e := range s.Events {
		if e.Actor == "server" && e.Event == "on" {
			t.Errorf("explicit `server on` found: the off state's end is the on")
		}
		if e.Actor == "server" && e.Event == "power_cut" {
			cuts++
			// A timed cut hits no running backup (runs end in minutes); the cut must wait for the NAS transfer.
			if e.Day != 3 || e.ParamString("after_step", "") != "S7a" || e.ParamString("target", "") != "nas" {
				t.Errorf("power_cut %+v: want day 3 triggered by the start of the NAS transfer (S7a)", e)
			}
		}
	}
	if cuts != 1 {
		t.Errorf("power cuts = %d, want 1", cuts)
	}
	for _, x := range s.Expectations {
		if x.Day == 4 && (x.Statuses["nas"] != "ABANDONED" || x.Statuses["cloud"] != "SUCCESS") {
			t.Errorf("day 4 statuses = %v, want nas ABANDONED, cloud SUCCESS", x.Statuses)
		}
	}
	for day := 4; day <= 7; day++ {
		got := map[string]string{}
		for _, x := range s.Expectations {
			if f, l, err := s.EventDays(x.Day, x.Days); err == nil && day >= f && day <= l {
				for k, v := range x.Statuses {
					got[k] = v
				}
			}
		}
		if got["nas"] == "" || got["cloud"] == "" {
			t.Errorf("day %d: expected statuses %v, want both targets named", day, got)
		}
	}
}
