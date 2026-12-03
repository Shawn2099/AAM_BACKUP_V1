//go:build sim

package scenario

import (
	"path/filepath"
	"strings"
	"testing"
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
	for _, want := range []string{"server power_cut", "nas no_wake", "operator.actions[0] run_now"} {
		if !strings.Contains(ni, want) {
			t.Errorf("not reported: %s\n%s", want, ni)
		}
	}
	if strings.Contains(ni, "mass_delete") {
		t.Errorf("office event reported as not implemented:\n%s", ni)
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
