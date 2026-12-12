package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"aam/internal/store"
)

func TestActionListOrderAndOpen(t *testing.T) {
	prompts := []promptView{
		{Key: "p2b", Done: true},
		{Key: "p7", Note: true},
		{Key: "p5", Buttons: []buttonView{{Text: "Try For 7 More Days"}}},
	}
	problems := []problemView{{Key: "warn", Tone: "warn"}, {Key: "fail", Tone: "bad"}}

	keys := func(items []actionItem) (order []string, open string) {
		for _, it := range items {
			order = append(order, it.Key)
			if it.Open {
				open += it.Key
			}
		}
		return order, open
	}
	order, open := keys(actionList(prompts, problems, ""))
	want := []string{"fail", "p5", "p7", "warn", "p2b"}
	for i := range want {
		if i >= len(order) || order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
	if open != "fail" {
		t.Errorf("open = %q, want the most urgent only", open)
	}
	if _, open = keys(actionList(prompts, problems, "p5")); open != "p5" {
		t.Errorf("open = %q, want the chosen item only", open)
	}
	if _, open = keys(actionList(prompts, problems, "gone")); open != "fail" {
		t.Errorf("open = %q for an unknown key, want the first item", open)
	}
	if got := actionList(nil, nil, "x"); len(got) != 0 {
		t.Errorf("no problem gives %d items", len(got))
	}
}

func TestClosedHiddenUntilNextBackup(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	closed := now.Add(-time.Hour)
	settings := map[string]string{closedPrefix + "k": closed.Format(time.RFC3339Nano)}
	run := func(job, target, status string, at time.Time) []store.Run {
		return []store.Run{{Job: job, Target: target, Status: status, EnqueuedAt: at}}
	}
	for _, c := range []struct {
		name   string
		runs   []store.Run
		now    time.Time
		hidden bool
	}{
		{"just closed", nil, now, true},
		{"older backup", run("backup", "nas", "SUCCESS", closed.Add(-time.Hour)), now, true},
		{"backup of the other destination", run("backup", "cloud", "SUCCESS", now), now, true},
		{"backup still runs", run("backup", "nas", "RUNNING", now), now, true},
		{"backup was missed", run("backup", "nas", "MISSED", now), now, true},
		{"next backup ran", run("backup", "nas", "FAILED", now), now, false},
		{"one day passed", nil, closed.Add(closeHides), false},
	} {
		if got := closedHidden(settings, c.runs, "k", "nas", c.now); got != c.hidden {
			t.Errorf("%s: hidden = %v, want %v", c.name, got, c.hidden)
		}
	}
	if closedHidden(settings, nil, "other", "nas", now) {
		t.Error("an item that nobody closed is hidden")
	}
}

func TestCloseItem(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	e := hdEnv(t, cfg, srvNow)
	hdAdoptReady(t, e)
	get := func() string { return hdDo(t, e, hdAdmin, http.MethodGet, "/status", nil, "").Body.String() }
	hstWantContains(t, get(), "Use This Destination", `action="/actions/close"`)

	rec := hdDo(t, e, hdAdmin, http.MethodPost, "/actions/close", hdFormHdr, "key=p2-cloud-")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("close: status %d", rec.Code)
	}
	body := get()
	hstWantContains(t, body, "Closed items: 1.")
	if strings.Contains(body, "Use This Destination") {
		t.Error("the closed item is still on the dashboard")
	}
}

// Restore shows no folder for an old year that has the state "retired" but was never backed up.
func TestRestoreHidesYearNeverBackedUp(t *testing.T) {
	e := hdEnv(t, pgConfig(t, "fy", `\\nas\b\Data`, 45), srvNow)
	attSet(t, e.env, store.KeyFYState("nas", "FY23-24"), "retired")
	hstWantAbsent(t, pgRestore(t, e), `\\nas\b\Data\FY23-24`)
	attAddRun(t, e.env, attRun{vwRun: vwRun{Target: "nas", FY: "FY23-24", Status: "SUCCESS", Started: srvNow.Add(-24 * time.Hour)}})
	hstWantContains(t, pgRestore(t, e), `\\nas\b\Data\FY23-24`)
}
