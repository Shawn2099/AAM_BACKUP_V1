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
		body := `<html><h1>The backup database cannot be read</h1></html>`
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

// TestLBORA25Watchdog covers GO-STAT-03 with watchdog.Overdue at a fixed IST time.
// Limit = Period + MaxHours + grace. With Period 24h, MaxHours 2h and grace 2h the limit is 28h.
func TestLBORA25Watchdog(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, buildinfo.IST())
	const grace = 2 * time.Hour
	base := watchdog.OverdueTarget{Period: 24 * time.Hour, MaxHours: 2 * time.Hour}
	with := func(name string, lastGood time.Time) watchdog.OverdueTarget {
		tg := base
		tg.Name = name
		tg.LastGood = lastGood
		return tg
	}

	t.Run("pass_fresh_target", func(t *testing.T) {
		c := CheckWatchdog([]watchdog.OverdueTarget{with("nas", now.Add(-20*time.Hour))}, now, grace)
		oraWantVerdict(t, c, Pass)
		if c.Observed != "nas=false" {
			t.Fatalf("observed %v", c.Observed)
		}
	})

	t.Run("pass_one_second_before_limit", func(t *testing.T) {
		c := CheckWatchdog([]watchdog.OverdueTarget{with("nas", now.Add(-28*time.Hour+time.Second))}, now, grace)
		oraWantVerdict(t, c, Pass)
	})

	t.Run("fail_exactly_at_limit", func(t *testing.T) {
		c := CheckWatchdog([]watchdog.OverdueTarget{with("nas", now.Add(-28*time.Hour))}, now, grace)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "nas overdue since "+now.Format(time.RFC3339))
	})

	t.Run("fail_long_overdue", func(t *testing.T) {
		c := CheckWatchdog([]watchdog.OverdueTarget{with("nas", now.Add(-30*time.Hour))}, now, grace)
		oraWantVerdict(t, c, Fail)
	})

	t.Run("pass_open_incident_suppresses", func(t *testing.T) {
		tg := with("nas", now.Add(-100*time.Hour))
		tg.OpenIncident = true
		oraWantVerdict(t, CheckWatchdog([]watchdog.OverdueTarget{tg}, now, grace), Pass)
	})

	t.Run("fail_never_good_uses_installed_at", func(t *testing.T) {
		tg := base
		tg.Name = "cloud"
		tg.InstalledAt = now.Add(-30 * time.Hour)
		oraWantVerdict(t, CheckWatchdog([]watchdog.OverdueTarget{tg}, now, grace), Fail)
	})

	t.Run("default_period_is_24h_when_unset", func(t *testing.T) {
		tg := watchdog.OverdueTarget{Name: "cloud", LastGood: now.Add(-25 * time.Hour)}
		// Limit 24h + 0 + 2h grace = 26h: 25h old is not late.
		oraWantVerdict(t, CheckWatchdog([]watchdog.OverdueTarget{tg}, now, grace), Pass)
		tg.LastGood = now.Add(-27 * time.Hour)
		oraWantVerdict(t, CheckWatchdog([]watchdog.OverdueTarget{tg}, now, grace), Fail)
	})

	t.Run("fail_lists_only_the_late_target", func(t *testing.T) {
		targets := []watchdog.OverdueTarget{
			with("fresh", now.Add(-1*time.Hour)),
			with("late", now.Add(-40*time.Hour)),
		}
		c := CheckWatchdog(targets, now, grace)
		oraWantVerdict(t, c, Fail)
		if len(c.Evidence) != 1 {
			t.Fatalf("want one evidence line, got %v", c.Evidence)
		}
		oraWantEvidence(t, c, "late overdue since")
		if c.Observed != "fresh=false late=true" {
			t.Fatalf("observed %v", c.Observed)
		}
	})

	t.Run("not_run_no_targets", func(t *testing.T) {
		c := CheckWatchdog(nil, now, grace)
		oraWantVerdict(t, c, NotRun)
	})
}
