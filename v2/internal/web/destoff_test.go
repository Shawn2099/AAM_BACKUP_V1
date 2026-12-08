package web

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/store"
)

// destOffEnv is the dashboard with the NAS switched off since offSince (as the scheduler records it) and one
// open fault of the NAS.
func destOffEnv(t *testing.T, offSince time.Time) (*hdE, store.Incident) {
	t.Helper()
	cfg, _ := hstConfig(t, "fy", true)
	cfg = strings.Replace(cfg, `schedule = "daily 20:00"`, `schedule = "off"`, 1)
	e := hdEnv(t, cfg, srvNow)
	ctx := context.Background()
	if !offSince.IsZero() {
		if err := e.env.DB.Write(ctx, func(tx *store.Tx) error {
			return tx.SetJSON(ctx, store.KeyDestModeSince("nas"), store.DestModeSince{Mode: "off", Since: offSince})
		}); err != nil {
			t.Fatal(err)
		}
	}
	inc := hdIncident(t, e, "run_failed", "ACTION", "AAM-NAS-01", "nas", "FY26-27", "")
	return e, inc
}

// P183: a switched-off destination stays on the dashboard, grey, "Off since <date>", out of the overall answer;
// its open faults get a prompt to approve closing them, and they stay open until then.
func TestStatusShowsOffDestinationAndClosePrompt(t *testing.T) {
	since := time.Date(2026, 12, 2, 9, 30, 0, 0, srvNow.Location())
	e, inc := destOffEnv(t, since)
	user := hdDo(t, e, hdViewer, http.MethodGet, "/status", nil, "").Body.String()
	if !strings.Contains(user, `value="close_off_faults"`) || !strings.Contains(user, `action="/decisions/confirm"`) {
		t.Error("a User must see the prompt with the decision button, which opens the confirm page (P281)")
	}
	if strings.Contains(user, "Only an Admin") || strings.Contains(user, `method="post" action="/decisions"`) {
		t.Error("the status page must not refuse a User, and must not post a decision without the confirm page")
	}
	rec := hdDo(t, e, hdAdmin, http.MethodGet, "/status", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<div class="group off">`,
		`<li class="row off">`,
		"Off since " + since.In(srvNow.Location()).Format("2 Jan 2006") + ": AAM Backup makes no backups and no checks",
		"is turned off. Close its open problems?",
		"AAM-NAS-01 NAS not reachable",
		`value="close_off_faults"`,
		"Close These Problems",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("status page lacks %q", want)
		}
	}
	if closed, _ := hdClosed(t, e, inc.Key); closed {
		t.Fatal("the fault closed without approval")
	}
}

// P183: the off row reads "Off" until the scheduler has recorded since when.
func TestStatusOffDestinationWithoutDate(t *testing.T) {
	e, _ := destOffEnv(t, time.Time{})
	body := hdDo(t, e, hdViewer, http.MethodGet, "/status", nil, "").Body.String()
	if !strings.Contains(body, "Off: AAM Backup makes no backups and no checks") {
		t.Fatal("status page lacks the undated off row")
	}
}

// P183: approving closes the faults with the recorded reason and a USED decision row; the prompt is gone.
// The same button for a destination that is on is refused (422) and closes nothing.
func TestDecisionCloseOffFaultsFromDashboard(t *testing.T) {
	e, inc := destOffEnv(t, srvNow.Add(-time.Hour))
	cloudInc := hdIncident(t, e, "run_failed", "ACTION", "AAM-CLD-03", "cloud", "FY26-27", "")

	rec := hdPost(t, e, hdAdmin, hdForm(runner.KindCloseOffFaults, "cloud", "", "", "false"))
	hdWantCode(t, rec, http.StatusUnprocessableEntity)
	if closed, _ := hdClosed(t, e, cloudInc.Key); closed {
		t.Fatal("a refused decision closed the cloud fault")
	}
	hdWantCode(t, hdPost(t, e, hdAdmin, hdForm(runner.KindCloseOffFaults, "nas", "FY26-27", "", "false")), http.StatusBadRequest)

	rec = hdPost(t, e, hdAdmin, hdForm(runner.KindCloseOffFaults, "nas", "", "", "false"))
	hdWantDone(t, rec, runner.KindCloseOffFaults)
	if closed, note := hdClosed(t, e, inc.Key); !closed || note != runner.CloseNoteDestOff {
		t.Fatalf("closed=%v note=%q", closed, note)
	}
	if closed, _ := hdClosed(t, e, cloudInc.Key); closed {
		t.Fatal("the cloud fault was closed")
	}
	hist, err := e.env.DB.ListDecisionsSince(context.Background(), time.Time{})
	if err != nil || len(hist) != 1 || hist[0].Kind != runner.KindCloseOffFaults || hist[0].State != "USED" || hist[0].CreatedBy != "web:Admin" {
		t.Fatalf("decisions = %+v %v", hist, err)
	}
	body := hdDo(t, e, hdViewer, http.MethodGet, "/status?done="+runner.KindCloseOffFaults, nil, "").Body.String()
	if strings.Contains(body, "Close These Problems") {
		t.Fatal("the prompt is still shown after approval")
	}
	if !strings.Contains(body, DoneMessage(runner.KindCloseOffFaults)) {
		t.Fatal("no done message")
	}
}

// P183: a run skipped because the destination was switched off (MISSED dest_off) is no failure: once the
// destination is on again, the hero row stays green from the earlier good run and the strip shows that night as
// the good run, not red. A plain MISSED row on the same day is red (control).
func TestSkippedDestOffRowIsNoFailure(t *testing.T) {
	ist := srvNow.Location()
	now := srvNow
	started := now.Add(-20 * time.Hour)
	good := store.Run{ID: 1, Job: "backup", Target: "cloud", FY: "FY26-27", Status: "SUCCESS",
		ScheduledFor: started, StartedAt: &started, DetailJSON: "{}"}
	reason := "dest_off"
	ended := now.Add(-time.Hour)
	skipped := store.Run{ID: 2, Job: "backup", Target: "cloud", FY: "FY26-27", Status: "MISSED", StatusReason: &reason,
		ScheduledFor: now.Add(-2 * time.Hour), EndedAt: &ended, DetailJSON: "{}"}
	plain := skipped
	plain.StatusReason = nil

	sc := scope{target: "cloud", fy: "FY26-27"}
	if res := evalRow(now, sc, []store.Run{good, skipped}, false, false, 24*time.Hour, 6*time.Hour, rowOpts{}); res.colour != ColourGreen {
		t.Fatalf("hero with a dest_off row = %s %q, want green", res.colour, res.text)
	}
	if res := evalRow(now, sc, []store.Run{good, plain}, false, false, 24*time.Hour, 6*time.Hour, rowOpts{}); res.colour != ColourRed {
		t.Fatalf("control: hero with a plain MISSED row = %s, want red", res.colour)
	}

	day := skipped.ScheduledFor.In(ist).Format("2006-01-02")
	boxOf := func(runs []store.Run) BoxState {
		for _, b := range BuildStrip(StripInput{Now: now, Targets: []string{"cloud"}, Runs: runs})[0].Boxes {
			if b.Date == day {
				return b.State
			}
		}
		t.Fatalf("no box for %s", day)
		return ""
	}
	if got := boxOf([]store.Run{skipped}); got != BoxNone {
		t.Fatalf("strip box of a dest_off row alone = %s, want none", got)
	}
	if got := boxOf([]store.Run{plain}); got != BoxAction {
		t.Fatalf("control: strip box of a plain MISSED row = %s, want action", got)
	}
}

// P183: every destination off: the overall answer says so and the off rows do not count as protected.
func TestHeroAllDestinationsOff(t *testing.T) {
	r := buildHeroFY(heroFYInput{HeroInput: HeroInput{Now: srvNow, Targets: []HeroTarget{
		{Name: "cloud", SourcePath: `D:\Data`, Off: true},
	}}})
	if r.Overall != overallAllOff || len(r.Rows) != 1 || r.Rows[0].Colour != ColourOff || r.Rows[0].Kind != "off" {
		t.Fatalf("hero = %+v", r.Hero)
	}
}
