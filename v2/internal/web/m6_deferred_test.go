package web

// ---------------------------------------------------------------------------
// M6-C16 tests for the three rows that the M5 test files left for M6: WEB-425 (P6 / P6b prompts),
// WEB-522 (extend_final on a retired FY, H18) and WEB-605 (run-now of weekly_audit on nas), plus the
// audit button of the status page that 17 s6.10 names for the same run-now row. Written by the M6-C16
// test writer; the code writer makes them pass and must not change them.
//
// WEB-425 is a unit test over BuildPrompts (the same style as WEB-420..426 in view_attention_test.go).
// WEB-522 and WEB-605 are component tests over routeTable(d) with real SQLite, the real runner and the
// production gate (the same fixtures as h_decisions_test.go and h_trigger_test.go).
//
// Notes for the code writer:
//   - WEB-425 has no t.Skip in the tree. view_attention_test.go only names it in its header comment.
//   - WEB-522 expects the fy rule of 05 s6.8 (OnExtend from retired): the deadline is today + 7 days when
//     no deadline is stored, and the clock is srvNow (2027-01-15 13:30 IST), so the deadline is 2027-01-22.
//   - WEB-605 expects one QUEUED weekly_audit row for nas, written by the runner (07) with trigger manual.
//
// The file uses no production symbol that does not exist yet, so it has no STUB block.
// ---------------------------------------------------------------------------

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/store"
)

// ---- WEB-425: P6 and P6b (17 s6.7.3) ---------------------------------------

// TestWEB425_P6Prompt is spec WEB-425. An open retired_changed incident on the previous FY gives P6: the
// button "Back up this FY for 7 more days" (extend_final, from_run_id 0). The same incident on an FY older
// than the previous one gives P6b: the support sentence and no button.
func TestWEB425_P6Prompt(t *testing.T) {
	t.Run("previous FY gives P6 with the extend button", func(t *testing.T) {
		env := vwSetup(t, vwNow)
		attIncident(t, env, attInc("retired_changed", "WARNING", faults.CodeFY02, "cloud", attFY25, ""))
		p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P6", "cloud", attFY25)
		attWantButtons(t, p.Buttons,
			Button{Text: "Back up this FY for 7 more days", Kind: "extend_final", Target: "cloud", FY: attFY25})
		if !strings.Contains(attText(p), "changed after") {
			t.Errorf("P6 lines = %q, want the sentence \"Files in ... changed after ...\"", p.Lines)
		}
	})

	t.Run("older FY gives P6b with no button", func(t *testing.T) {
		const older = "FY24-25"
		env := vwSetup(t, vwNow)
		attIncident(t, env, attInc("retired_changed", "WARNING", faults.CodeFY02, "cloud", older, ""))
		p := attPrompt(t, BuildPrompts(attPromptIn(t, env, vwNow)), "P6b", "cloud", older)
		attNoButtons(t, p)
		if !strings.Contains(attText(p), "This year is older than last year") || !strings.Contains(attText(p), "Contact support.") {
			t.Errorf("P6b lines = %q, want the support sentence of 17 s6.7.3", p.Lines)
		}
	})
}

// ---- WEB-522: extend_final on a retired FY (H18, 17 s6.9 and 07 s6.18) ------

// TestWEB522_ExtendFinalRetired is spec WEB-522. The previous FY is retired and its retired_changed
// incident is open. POST /decisions extend_final answers 303 done=extend_final, the FY becomes active
// again with a final deadline of today + 7 days, fy_active_since is set, and the incident closes with
// the note "decision" (no RESOLVED mail is part of this test).
func TestWEB522_ExtendFinalRetired(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	attSet(t, e.env, store.KeyFYState("cloud", hdPrev), "retired")
	attSet(t, e.env, store.KeyFYRetiredAt("cloud", hdPrev), "2026-08-03T10:00:00+05:30")
	inc := hdIncident(t, e, "retired_changed", "WARNING", faults.CodeFY02, "cloud", hdPrev, "")

	rec := hdPost(t, e, hdAdmin, hdForm("extend_final", "cloud", hdPrev, "", "false"))
	hdWantDone(t, rec, "extend_final")

	if got := hdStateOf(t, e, "cloud", hdPrev); got != "active" {
		t.Errorf("fy_state = %q, want active", got)
	}
	if got, _ := hstSetting(t, e.env, store.KeyFinalDeadline("cloud", hdPrev)); got != "2027-01-22" {
		t.Errorf("final deadline = %q, want 2027-01-22 (today 2027-01-15 IST + 7 days)", got)
	}
	if got, _ := hstSetting(t, e.env, store.KeyFYActiveSince("cloud", hdPrev)); got == "" {
		t.Errorf("fy_active_since not set")
	}
	if closed, note := hdClosed(t, e, inc.Key); !closed || note != "decision" {
		t.Errorf("retired_changed incident closed = %v note %q, want closed with note decision", closed, note)
	}
}

// ---- WEB-605: run-now of weekly_audit on nas (17 s6.10, 17 s13.7) -----------

// TestWEB605_TriggerWeeklyAudit is spec WEB-605: POST /trigger/weekly_audit with target nas calls the
// runner once for weekly_audit on nas (actor web:admin), answers 303 done=run_now, logs the enqueue, and
// leaves one QUEUED manual row. The second subtest is the audit button of 17 s6.10: the status page
// offers "Run safety audit now" for each target that has a weekly_audit row, and nas has one here.
func TestWEB605_TriggerWeeklyAudit(t *testing.T) {
	t.Run("nas enqueues one weekly_audit row", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", true)
		e := htEnv(t, cfg, srvNow)
		rec := htPost(t, e, hdAdmin, "/trigger/weekly_audit", url.Values{"target": {"nas"}})
		hdWantDone(t, rec, "run_now")
		htWantCall(t, e, runner.ManualRequest{Job: "weekly_audit", Target: "nas", Actor: "web:admin"})
		htWantEnqueueLog(t, e, "weekly_audit", "nas")
		// One QUEUED manual row per pass the runner returned (D-124, the same contract as WEB-601).
		htRunRows(t, e, "weekly_audit", "nas")
	})

	t.Run("status page offers Run safety audit now for nas", func(t *testing.T) {
		cfg, _ := hstConfig(t, "fy", true)
		e := htEnv(t, cfg, srvNow)
		rec := hdDo(t, e.hdE, hdAdmin, http.MethodGet, "/status", nil, "")
		shWantCode(t, rec, http.StatusOK)
		body := rec.Body.String()
		for _, want := range []string{"Run safety audit now", "/trigger/weekly_audit"} {
			if !strings.Contains(body, want) {
				t.Errorf("status page lacks %q", want)
			}
		}
	})
}
