//go:build livebox

package livebox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/watchdog"
)

// oraStatPage is a healthy /status body built from the anchors of web/templates/status.html: the strip
// title, a green hero with rows hero rows, and strips strips of 30 day boxes each.
func oraStatPage(rows, strips int) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><body>`)
	b.WriteString(`<section class="hero green" aria-labelledby="hero-title"><h1 id="hero-title">Status</h1><ul>`)
	for i := 0; i < rows; i++ {
		fmt.Fprintf(&b, `<li class="row green"><span class="row-label">Target %d</span>: <span class="row-text">OK</span></li>`, i)
	}
	b.WriteString(`</ul></section>`)
	b.WriteString(`<h2 id="strip-title">Last 30 nights</h2>`)
	for s := 0; s < strips; s++ {
		b.WriteString(`<div class="strip"><div class="boxes">`)
		for d := 0; d < 30; d++ {
			fmt.Fprintf(&b, `<a class="box ok" href="/run?day=%d" title="day %d"><span class="sr-only">day %d</span></a>`, d, d, d)
		}
		b.WriteString(`</div></div>`)
	}
	b.WriteString(`</body></html>`)
	return b.String()
}

// TestLBORA23StatusPage covers GO-STAT-01 on fixtures built from the template anchors.
func TestLBORA23StatusPage(t *testing.T) {
	const rows, strips = 3, 2
	healthy := oraStatPage(rows, strips)

	t.Run("pass_healthy_page", func(t *testing.T) {
		oraWantVerdict(t, CheckStatusPage(200, healthy, rows, strips), Pass)
	})

	t.Run("fail_http_500", func(t *testing.T) {
		c := CheckStatusPage(500, healthy, rows, strips)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "HTTP 500, want 200")
	})

	t.Run("fail_banner_shown", func(t *testing.T) {
		body := strings.Replace(healthy, `<h2 id="strip-title">`,
			`<div class="banner amber" role="status">Clock check failed</div><h2 id="strip-title">`, 1)
		c := CheckStatusPage(200, body, rows, strips)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "1 banner(s) shown")
	})

	t.Run("fail_decision_prompt_shown", func(t *testing.T) {
		body := strings.Replace(healthy, `<h2 id="strip-title">`,
			`<article class="prompt">Decide the restore</article><h2 id="strip-title">`, 1)
		c := CheckStatusPage(200, body, rows, strips)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "1 decision prompt(s) shown")
	})

	t.Run("fail_hero_not_green", func(t *testing.T) {
		body := strings.Replace(healthy, `<section class="hero green"`, `<section class="hero red"`, 1)
		c := CheckStatusPage(200, body, rows, strips)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "hero is not green")
	})

	t.Run("fail_row_count", func(t *testing.T) {
		c := CheckStatusPage(200, healthy, rows+1, strips)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "3 hero rows, want 4")
	})

	t.Run("fail_strip_count", func(t *testing.T) {
		c := CheckStatusPage(200, healthy, rows, strips+1)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "2 strips, want 3")
	})

	t.Run("fail_strip_box_count", func(t *testing.T) {
		// One strip with a box missing: 59 boxes where 60 are expected.
		body := strings.Replace(healthy, `<a class="box ok" href="/run?day=29" title="day 29"><span class="sr-only">day 29</span></a>`, "", 1)
		c := CheckStatusPage(200, body, rows, strips)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "59 strip boxes, want 60")
	})

	t.Run("fail_not_the_status_page", func(t *testing.T) {
		body := strings.Replace(healthy, `<h2 id="strip-title">Last 30 nights</h2>`, "", 1)
		c := CheckStatusPage(200, body, rows, strips)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "no strip section")
	})
}

// TestLBORA23TemplateAnchors checks that the markup anchors the oracle reads still exist in
// web/templates/status.html, so a template change fails here and not silently in the oracle.
func TestLBORA23TemplateAnchors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "web", "templates", "status.html"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	for _, anchor := range []string{statAnchorStrip, statAnchorRow, statAnchorStripRow, statAnchorStripBox, statAnchorBanner, statAnchorPrompt} {
		if !strings.Contains(src, anchor) {
			t.Errorf("status.html has no %q", anchor)
		}
	}
	// The hero class is templated ({{.HeroClass}}), so only the prefix is fixed.
	if !strings.Contains(src, `<section class="hero `) {
		t.Errorf("status.html has no hero section prefix")
	}
}

// TestLBORA24StatusFetch covers GO-STAT-02: below 500 and no program-error page.
func TestLBORA24StatusFetch(t *testing.T) {
	t.Run("pass_200_healthy_body", func(t *testing.T) {
		oraWantVerdict(t, CheckStatusFetch(200, oraStatPage(1, 1)), Pass)
	})

	t.Run("pass_redirect_below_500", func(t *testing.T) {
		oraWantVerdict(t, CheckStatusFetch(302, ""), Pass)
	})

	t.Run("fail_503", func(t *testing.T) {
		c := CheckStatusFetch(503, "")
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "HTTP 503")
	})

	t.Run("fail_no_response_code", func(t *testing.T) {
		oraWantVerdict(t, CheckStatusFetch(0, ""), Fail)
	})

	t.Run("fail_program_error_title", func(t *testing.T) {
		body := `<html><h1>AAM Backup cannot read the backup database</h1></html>`
		c := CheckStatusFetch(500, body)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "program-error page")
	})

	t.Run("fail_program_error_code_only", func(t *testing.T) {
		body := `<html><p>Error AAM-SYS-14</p></html>`
		c := CheckStatusFetch(200, body)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "program-error page")
	})
}

// TestLBORA25Watchdog covers GO-STAT-03 with watchdog.EvaluateDest at a fixed IST time. The schedule is
// "daily 02:00", so at 10:00 on 1 Dec the last due time is 02:00 the same day.
func TestLBORA25Watchdog(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, buildinfo.IST())
	good := func(started time.Time) []watchdog.RunRow {
		return []watchdog.RunRow{{Status: "SUCCESS", StartedAt: started}}
	}
	dest := func(name string, rows []watchdog.RunRow) watchdog.DestInput {
		return watchdog.DestInput{Name: name, Schedule: "daily 02:00", Rows: rows}
	}
	var zero time.Time

	t.Run("pass_good_run_since_due", func(t *testing.T) {
		c := CheckWatchdog([]watchdog.DestInput{dest("nas", good(now.Add(-7*time.Hour)))}, now, zero, true)
		oraWantVerdict(t, c, Pass)
		if c.Observed != "nas=false" {
			t.Fatalf("observed %v", c.Observed)
		}
	})

	t.Run("fail_good_run_before_due", func(t *testing.T) {
		c := CheckWatchdog([]watchdog.DestInput{dest("nas", good(now.Add(-9*time.Hour)))}, now, zero, true)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "nas missed: no good run since")
	})

	t.Run("fail_no_rows", func(t *testing.T) {
		oraWantVerdict(t, CheckWatchdog([]watchdog.DestInput{dest("cloud", nil)}, now, zero, true), Fail)
	})

	t.Run("pass_installed_after_due", func(t *testing.T) {
		oraWantVerdict(t, CheckWatchdog([]watchdog.DestInput{dest("cloud", nil)}, now, now.Add(-time.Hour), true), Pass)
	})

	t.Run("running_counts_only_with_live_service", func(t *testing.T) {
		rows := []watchdog.RunRow{{Status: "RUNNING", StartedAt: now.Add(-time.Hour)}}
		oraWantVerdict(t, CheckWatchdog([]watchdog.DestInput{dest("cloud", rows)}, now, zero, true), Pass)
		oraWantVerdict(t, CheckWatchdog([]watchdog.DestInput{dest("cloud", rows)}, now, zero, false), Fail)
	})

	t.Run("fail_lists_only_the_missed_destination", func(t *testing.T) {
		dests := []watchdog.DestInput{
			dest("fresh", good(now.Add(-1*time.Hour))),
			dest("late", good(now.Add(-40*time.Hour))),
		}
		c := CheckWatchdog(dests, now, zero, true)
		oraWantVerdict(t, c, Fail)
		if len(c.Evidence) != 1 {
			t.Fatalf("want one evidence line, got %v", c.Evidence)
		}
		oraWantEvidence(t, c, "late missed")
		if c.Observed != "fresh=false late=true" {
			t.Fatalf("observed %v", c.Observed)
		}
	})

	t.Run("not_run_no_targets", func(t *testing.T) {
		oraWantVerdict(t, CheckWatchdog(nil, now, zero, true), NotRun)
	})
}
