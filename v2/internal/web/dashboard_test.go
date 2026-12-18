package web

// The dashboard in the states D1-D26 of docs/ui/SCENARIOS.md section 1, rendered by the real status page
// builder and template from a temp database, against golden files. Not covered: D16 (a phone is a stylesheet
// matter; open any preview narrow) and D25 (with broken records or settings the program serves no dashboard).
//
// AAM_UI_PREVIEW=<dir> also writes each page there with app.css beside it, to open in a browser.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/sched"
	"aam/internal/store"
	"aam/internal/testsupport/goldens"
	"aam/internal/testsupport/tempenv"
)

type dsEnv struct {
	t   *testing.T
	env *tempenv.Env
	now time.Time
}

// at is a time of day (IST) daysAgo days before now.
func (d dsEnv) at(daysAgo, hour int) time.Time {
	n := d.now.In(buildinfo.IST())
	return time.Date(n.Year(), n.Month(), n.Day()-daysAgo, hour, 0, 0, 0, buildinfo.IST())
}

func (d dsEnv) run(target, year, st, reason, code string, started time.Time, detail string) {
	d.t.Helper()
	attAddRun(d.t, d.env, attRun{vwRun: vwRun{
		Target: target, FY: year, Status: st, Reason: reason, Fault: code, Started: started, Detail: detail,
	}})
}

// good adds a good backup per destination and day, daysAgo from..to.
func (d dsEnv) good(from, to int, years []string, targets ...string) {
	d.t.Helper()
	for day := from; day >= to; day-- {
		for _, tg := range targets {
			for _, y := range years {
				hour := 18
				if tg == "nas" {
					hour = 20
				}
				d.run(tg, y, "SUCCESS", "", "", d.at(day, hour), "")
			}
		}
	}
}

func (d dsEnv) incident(code, target, year, guardName, detail string) {
	d.t.Helper()
	f, ok := faults.Lookup(code)
	if !ok {
		d.t.Fatalf("unknown fault %s", code)
	}
	inc := attInc(f.Class, string(f.Kind), code, target, year, guardName)
	inc.Critical = f.Critical
	inc.OpenedAt = d.at(1, 20)
	inc.DetailJSON = detail
	attIncident(d.t, d.env, inc)
}

type dsState struct {
	name     string
	now      time.Time
	mode     string // "" is fy
	nas      string // NAS schedule override ("off", "manual")
	noNAS    bool
	headline string
	want     []string
	seed     func(d dsEnv)
}

var (
	dsNov   = time.Date(2026, 11, 18, 4, 0, 0, 0, time.UTC) // Wednesday 09:30 IST
	dsJan   = time.Date(2027, 1, 13, 4, 0, 0, 0, time.UTC)
	dsApril = time.Date(2027, 4, 1, 4, 0, 0, 0, time.UTC)
)

func dsStates() []dsState {
	y := []string{"FY26-27"}
	two := []string{"FY26-27", "FY27-28"}
	both := []string{"nas", "cloud"}
	allGood := func(d dsEnv) { d.good(3, 1, y, both...) }
	// failed is a good cloud and a NAS whose last backup failed with code.
	failed := func(code, st, reason, guardName string) func(dsEnv) {
		return func(d dsEnv) {
			d.good(3, 2, y, both...)
			d.good(1, 1, y, "cloud")
			d.run("nas", "FY26-27", st, reason, code, d.at(1, 20), "")
			d.incident(code, "nas", "FY26-27", guardName, "")
		}
	}
	return []dsState{
		{name: "d01_all_good", headline: headSafeTwo, seed: allGood,
			want: []string{`<section class="hero green"`, "Run Backup Now", "Verify Now"}},
		{name: "d02_two_fy_folders", now: dsJan, headline: headSafeTwo, want: []string{"FY27-28", "dash-n2"},
			seed: func(d dsEnv) { d.good(3, 1, two, both...) }},
		{name: "d03_nas_failed", headline: headSomeNot, want: []string{"AAM-NAS-02", "Needs Your Action"},
			seed: failed("AAM-NAS-02", "FAILED", "fault", "")},
		{name: "d04_cloud_solved", headline: headSafeTwo, seed: func(d dsEnv) {
			d.good(3, 2, y, both...)
			d.run("cloud", "FY26-27", "FAILED", "fault", "AAM-CLD-01", d.at(2, 21), "")
			d.good(1, 1, y, both...)
		}},
		{name: "d05_server_was_off", headline: headSafeTwo, seed: func(d dsEnv) {
			d.good(3, 3, y, both...)
			for _, tg := range both {
				d.run(tg, "FY26-27", "MISSED", "gap", "", d.at(2, 20), "")
			}
			d.good(1, 1, y, both...)
		}},
		{name: "d06_clock", headline: headPaused, want: []string{"The clock of the main server is wrong"}, seed: func(d dsEnv) {
			allGood(d)
			attSet(d.t, d.env, store.KeyClockPause,
				`{"paused":true,"since":"2026-11-18T02:00:00Z","kind":"SKEWED","last_check":"2026-11-18T03:00:00Z"}`)
			attSet(d.t, d.env, store.KeyClockLast, `{"result":"SKEWED","skew_s":7200}`)
		}},
		{name: "d07_first_april", now: dsApril, headline: headSomeNot, want: []string{"FY26-27"}, seed: allGood},
		// Several things wait at once: the list at the top of the dashboard.
		{name: "d27_many_pending", headline: headNoCopy, want: []string{"Needs Your Action (4)", "The NAS did not start", "Your Decision", "Show"},
			seed: func(d dsEnv) {
				d.good(3, 2, y, "nas", "cloud")
				d.good(1, 1, y, "cloud")
				d.run("nas", "FY26-27", "FAILED", "fault", "AAM-NAS-02", d.at(1, 20), "")
				d.incident("AAM-NAS-02", "nas", "FY26-27", "", "")
				d.incident("AAM-LCK-01", "nas", "FY26-27", "", `{"count":"1","days":"3","paths":"D:\\Accounts\\FY26-27\\books.dat"}`)
				d.run("cloud", "", "BLOCKED", "target", "AAM-DST-09", d.at(1, 18),
					`{"verdicts":[{"guard":"TARGET","code":"AAM-DST-09","metrics":{}}]}`)
				attIncident(d.t, d.env, attInc("blocked", "ACTION", "AAM-DST-09", "cloud", "", "TARGET"))
				attSet(d.t, d.env, store.KeyFYState("nas", "FY25-26"), string(fy.StateHeld))
				attSet(d.t, d.env, store.KeyFinalDeadline("nas", "FY25-26"), "2026-12-31")
			}},
		{name: "d08_old_year_held", now: dsApril, want: []string{"Try For 7 More Days", "Stop Backing Up This Folder (Keep The Backup)"},
			headline: headSomeNot, seed: func(d dsEnv) {
				d.good(3, 1, []string{"FY27-28"}, both...)
				d.run("nas", "FY26-27", "FAILED", "fault", "AAM-NAS-01", d.at(1, 20), "")
				attSet(d.t, d.env, store.KeyFYState("nas", "FY26-27"), string(fy.StateHeld))
			}},
		{name: "d09_backup_runs", headline: headRuns, want: []string{"Running Now", "Do not turn off"},
			seed: func(d dsEnv) {
				allGood(d)
				attAddRun(d.t, d.env, attRun{Phase: "transfer", vwRun: vwRun{
					Target: "nas", FY: "FY26-27", Status: "RUNNING", Started: d.now.Add(-10 * time.Minute),
					Detail: `{"progress":{"bytes":1073741824,"total_bytes":4294967296,"transfers":12,"total_transfers":40,"updated_at":"2026-11-18T03:59:00Z"}}`,
				}})
				d.run("cloud", "FY26-27", "QUEUED", "", "", d.now, "")
			}},
		{name: "d10_first_copy", headline: headFirstRuns, seed: func(d dsEnv) {
			attAddRun(d.t, d.env, attRun{Phase: "transfer", vwRun: vwRun{
				Target: "cloud", FY: "FY26-27", Status: "RUNNING", Started: d.now.Add(-time.Hour),
				Detail: `{"first_upload":{"bytes_done":1073741824,"bytes_total":4294967296}}`,
			}})
		}},
		{name: "d11_nas_off", nas: "off", headline: headSafeOne, want: []string{`<div class="group off">`, `dash-wire none`, "The NAS backup is turned off in Settings."},
			seed: allGood},
		{name: "x1_no_nas", noNAS: true, headline: headSafeOne, want: []string{"The NAS is not set up."},
			seed: func(d dsEnv) { d.good(3, 1, y, "cloud") }},
		// W3 item 11: a weekly check ran on the NAS last night, so Backup History shows a Weekly Check line.
		{name: "x3_weekly_check", headline: headSafeTwo, seed: func(d dsEnv) {
			d.good(3, 1, y, both...)
			attAddRun(d.t, d.env, attRun{vwRun: vwRun{Job: "weekly_audit", Target: "nas", FY: "FY26-27", Status: "SUCCESS", Started: d.at(1, 23)}})
		}},
		{name: "x2_nas_manual", nas: "manual", headline: headSafeTwo,
			want: []string{"Manual Only", "Not Planned", "dash-wire manual"}, seed: allGood},
		{name: "d12_whole_folder", mode: "whole_drive", headline: headSafeTwo, want: []string{"Whole Folder", "dash-n1"},
			seed: func(d dsEnv) { d.good(3, 1, []string{""}, both...) }},
		{name: "d13_files_skipped", headline: headSomeNot, want: []string{"Needs Action", "Some Files Skipped",
			"could not read the files in the list below on 3 or more nights in a row", "Files were skipped on 3 or more nights in a row.", `<p class="dash-eyebrow" aria-hidden="true">Needs Your Action</p>`}, seed: func(d dsEnv) {
			d.good(3, 2, y, both...)
			d.good(1, 1, y, "cloud")
			d.run("nas", "FY26-27", "SKIPPED_FILES", "", "", d.at(1, 20), `{"locked_count":2,"locked_paths":["D:\\Accounts\\FY26-27\\books.dat","D:\\Accounts\\FY26-27\\tally.tsf"]}`)
			d.incident("AAM-LCK-01", "nas", "FY26-27", "", `{"count":"1","days":"3","paths":"D:\\Accounts\\FY26-27\\books.dat"}`)
		}},
		{name: "d14_email_broken", headline: headSafeTwo, want: []string{"could not send email", "nobody gets the alert and report emails", "Your backups work. Read the message above."}, seed: func(d dsEnv) {
			allGood(d)
			attSet(d.t, d.env, store.KeyMailBanner, `{"code":"AAM-MAIL-02","since":"2026-11-17T08:00:00Z"}`)
		}},
		{name: "d15_first_run", headline: headNothing, want: []string{"Not Backed Up Yet", "No backups yet."},
			seed: func(dsEnv) {}},
		{name: "d17_source_missing", headline: headNoCopy, want: []string{"AAM-SRC-01"}, seed: func(d dsEnv) {
			d.good(3, 2, y, both...)
			for _, tg := range both {
				d.run(tg, "FY26-27", "FAILED", "fault", "AAM-SRC-01", d.at(1, 20), "")
				d.incident("AAM-SRC-01", tg, "FY26-27", "", "")
			}
		}},
		{name: "d18_new_destination", headline: headSomeNot, want: []string{"Use This Destination"}, seed: func(d dsEnv) {
			d.good(3, 2, y, both...)
			d.good(1, 1, y, "cloud")
			d.run("nas", "", "BLOCKED", "target", "AAM-DST-09", d.at(1, 20),
				`{"verdicts":[{"guard":"TARGET","code":"AAM-DST-09","metrics":{}}]}`)
			inc := attInc("blocked", "ACTION", "AAM-DST-09", "nas", "", "TARGET")
			attIncident(d.t, d.env, inc)
		}},
		// In year-folder mode the blocked row names the year folder of the pass that was blocked; the button must
		// show for it too (found by the manual-resolution check, 2026-12-14).
		{name: "d18b_new_destination_year_row", headline: headSomeNot, want: []string{"Use This Destination"}, seed: func(d dsEnv) {
			d.good(3, 2, y, both...)
			d.good(1, 1, y, "cloud")
			d.run("nas", "FY26-27", "BLOCKED", "target", "AAM-DST-09", d.at(1, 20),
				`{"verdicts":[{"guard":"TARGET","code":"AAM-DST-09","metrics":{}}]}`)
			inc := attInc("blocked", "ACTION", "AAM-DST-09", "nas", "", "TARGET")
			attIncident(d.t, d.env, inc)
		}},
		{name: "d19_nas_full", headline: headSomeNot, want: []string{"AAM-DST-11"},
			seed: func(d dsEnv) {
				d.good(3, 2, y, both...)
				d.good(1, 1, y, "cloud")
				d.run("nas", "FY26-27", "FAILED", "fault", "AAM-DST-11", d.at(1, 20), `{"free_bytes":2147483648}`)
				d.incident("AAM-DST-11", "nas", "FY26-27", "",
					`{"free":"2.0 GiB","needed":"5.0 GiB","fy":"FY26-27"}`)
			}},
		{name: "d20_check_differences", headline: headAttention, want: []string{"Needs Attention", "Last good backup",
			"Copied. The daily check found differences. The weekly check corrects them."}, seed: func(d dsEnv) {
			d.good(3, 2, y, both...)
			d.good(1, 1, y, "cloud")
			d.run("nas", "FY26-27", "CHECK_FAILED", "differences", "", d.at(1, 20), "")
		}},
		{name: "d21_fy_folder_missing", now: dsApril, headline: headNoCopy, seed: func(d dsEnv) {
			d.good(3, 2, []string{"FY27-28"}, both...)
			for _, tg := range both {
				d.run(tg, "FY27-28", "FAILED", "fault", "AAM-FY-05", d.at(1, 20), "")
				d.incident("AAM-FY-05", tg, "FY27-28", "", "")
			}
		}},
		{name: "d22_partial", headline: headSomeNot, seed: func(d dsEnv) {
			d.good(3, 2, y, both...)
			d.good(1, 1, y, "cloud")
			d.run("nas", "FY26-27", "PARTIAL", "time_limit", "", d.at(1, 20), "")
		}},
		{name: "d23_overdue", headline: headNoCopy, want: []string{"Not backed up for"},
			seed: func(d dsEnv) { d.good(10, 8, y, both...) }},
		{name: "d24_program_problem", headline: headSomeNot, want: []string{"AAM-SYS-05"},
			seed: failed("AAM-SYS-05", "FAILED", "fault", "")},
		// A large deletion is a notice (P43, P306): the backups copy, so the headline asks for attention only.
		{name: "d26_many_deleted", headline: headAttention, seed: func(d dsEnv) {
			allGood(d)
			d.incident("AAM-DEL-01", "nas", "FY26-27", "",
				`{"count":"1,250","allowance":"500","top_folders":"Invoices (900), Scans (350)","fy":"FY26-27"}`)
		}},
		// The final tests of 2026-12-14: DEL-01 open on both destinations while every later backup is SUCCESS.
		// It read "AAM Backup does not copy your new files" (P306).
		{name: "d26b_many_deleted_both", headline: headAttention,
			want: []string{"Many files were deleted from the backup (NAS)", "Many files were deleted from the backup (cloud)", "Needs Your Action (2)"},
			seed: func(d dsEnv) {
				allGood(d)
				for _, tg := range both {
					d.incident("AAM-DEL-01", tg, "FY26-27", "",
						`{"count":"20,317","allowance":"500","top_folders":"ScaleTest (20,120)","fy":"FY26-27"}`)
				}
			}},
	}
}

var dsInline = regexp.MustCompile(`(?i)\sstyle\s*=|<script|<style|\son[a-z]+\s*=`)

func TestDashboardStates(t *testing.T) {
	SetCertNotice("")
	preview := os.Getenv("AAM_UI_PREVIEW")
	if preview != "" {
		css, err := os.ReadFile(filepath.Join("static", "app.css"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(preview, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(preview, "app.css"), css, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range dsStates() {
		t.Run(s.name, func(t *testing.T) {
			mode, now := s.mode, s.now
			if mode == "" {
				mode = "fy"
			}
			if now.IsZero() {
				now = dsNov
			}
			toml, _ := hstConfig(t, mode, !s.noNAS)
			env := tempenv.New(t, tempenv.Options{Now: now, ConfigTOML: toml})
			for _, tg := range targetNames(env.Config) {
				attBaseline(t, env, tg, now)
			}
			installed := now.Add(-30 * 24 * time.Hour)
			if s.name == "d15_first_run" {
				installed = now.Add(-time.Hour)
			}
			hstSetTime(t, env, store.KeyInstalledAt, installed)
			s.seed(dsEnv{t: t, env: env, now: now})

			// Fixed paths, so the page does not depend on the temp folder.
			cfg := *env.Config
			cfg.Source.Path = `D:\Accounts`
			if cfg.NAS != nil {
				nas := *cfg.NAS
				nas.Path = `\\NAS\backup`
				if s.nas != "" {
					nas.Schedule = s.nas
				}
				cfg.NAS = &nas
			}

			page, err := statusPageFor(context.Background(), ServerDeps{Store: env.DB, Jobs: sched.Jobs}, &cfg, now,
				slog.New(slog.NewTextHandler(io.Discard, nil)), roleAdmin, "")
			if err != nil {
				t.Fatal(err)
			}
			page.Version = "test"
			body, err := renderPage("status", page)
			if err != nil {
				t.Fatal(err)
			}
			html := string(body)
			if preview != "" {
				out := strings.ReplaceAll(html, `href="/static/app.css`, `href="app.css`)
				if err := os.WriteFile(filepath.Join(preview, s.name+".html"), []byte(out), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			hstWantContains(t, html, append([]string{`<h1 id="hero-title">` + s.headline + `</h1>`}, s.want...)...)
			if m := dsInline.FindString(html); m != "" {
				t.Errorf("page has %q: the content security policy forbids it", m)
			}
			// Only the page's own part: layout.html is shared with the other pages.
			_, inner, ok := strings.Cut(html, "<main")
			inner, _, ok2 := strings.Cut(inner, "</main>")
			if !ok || !ok2 {
				t.Fatal("page has no main element")
			}
			goldens.Compare(t, "dashboard/"+s.name+".html", []byte("<main"+inner+"</main>\n"))
		})
	}
}

// Nothing on the dashboard is smaller than 15px (root 17px).
func TestDashboardFontSizes(t *testing.T) {
	css, err := os.ReadFile(filepath.Join("static", "app.css"))
	if err != nil {
		t.Fatal(err)
	}
	_, block, ok := strings.Cut(string(css), "/* dashboard */")
	if !ok {
		t.Fatal("no dashboard block")
	}
	for _, m := range regexp.MustCompile(`font-size:\s*([^;}]+)`).FindAllStringSubmatch(block, -1) {
		v := strings.TrimSpace(m[1])
		if strings.HasPrefix(v, "max(15px") {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSuffix(v, "rem"), 64)
		if err != nil || n*17 < 15 {
			t.Errorf("font-size %q can be under 15px", v)
		}
	}
}

func TestHeadlineFor(t *testing.T) {
	good := destFacts{HasGood: true, GetsNew: true}
	off := destFacts{Off: true}
	red := destFacts{HasGood: true, CurrentRed: true}
	cases := []struct {
		overall string
		dests   []destFacts
		paused  bool
		want    string
	}{
		{overallAllGreen, []destFacts{good, good}, false, headSafeTwo},
		{overallAllGreen, []destFacts{good, off}, false, headSafeOne},
		{overallAllOff, []destFacts{off, off}, false, headAllOff},
		{overallRed, []destFacts{good, red}, false, headSomeNot},
		{overallRed, []destFacts{red, red}, false, headNoCopy},
		{overallRed, []destFacts{off, red}, false, headNoCopy},
		{overallAmber, []destFacts{good, good}, false, headAttention},
		// The other destination has not tried the new year, so no destination gets the new files.
		{overallRed, []destFacts{{HasGood: true, Untried: true}, red}, false, headNoCopy},
		{overallAllGreen, []destFacts{good, good}, true, headPaused},
		{overallRed, []destFacts{{CurrentRed: true}}, false, headNothing},
		{overallFirstUpload, []destFacts{good}, false, headFirstOpen},
	}
	for i, c := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			if got := headlineFor(c.overall, c.dests, c.paused, true).Title; got != c.want {
				t.Errorf("headline = %q, want %q", got, c.want)
			}
		})
	}
}

// D2 (user review 2026-12-14): red from an open incident while the backups completed says "Needs Action";
// a red from a failed run says "Failed".
func TestDashboardChipWordForIncidentRed(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("testdata", "dashboard", name+".html"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	d13, d03 := read("d13_files_skipped"), read("d03_nas_failed")
	if !strings.Contains(d13, ">Needs Action</span>") || strings.Contains(d13, "</svg>Failed</span>") {
		t.Error("d13: the incident-red NAS card and wire must say Needs Action, not Failed")
	}
	if !strings.Contains(d03, "</svg>Failed</span>") || strings.Contains(d03, "Needs Action") {
		t.Error("d03: a failed run must stay Failed")
	}
}
