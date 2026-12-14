package runner_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/core/target"
)

// P164, P166, P171 through the run pipeline and the real notifier: a clock 2 hours off pauses the run (the
// runner's own watcher has no role reader, so the domain controller rule applies: no resync); the rows wait in
// the queue; later checks of the same episode mail nothing, also when the internet drops in between; when
// internet time agrees again the run goes on, and the incident closes with its one resolve mail.
func TestPipe_ClockPauseResumeOneMail(t *testing.T) {
	nas := nasTarget()
	chk := fcChecker(t, bdT0.Add(2*time.Hour))
	g := newPipeRig(t, pipeOpts{years: []string{"FY26-27"}, targets: []target.Target{nas}, realNotify: true, clock: chk})
	rows := g.occurrence("nas", ptrT(bdT0.Add(7*time.Hour)))
	ctx := context.Background()

	g.run(ctx, rows[0])
	if got := g.row(rows[0].ID); got.Status != "QUEUED" || got.NotBefore == nil {
		t.Fatalf("row = %s not_before %v, want QUEUED (paused)", got.Status, got.NotBefore)
	}
	open, err := g.env.DB.OpenIncidents(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].FaultCode != faults.CodeCLK03 || open[0].DetailJSON == "" || open[0].DetailJSON == "null" {
		t.Fatalf("incidents = %+v, want one CLK-03 with its skew", open)
	}
	if n := clockMails(t, g); n != 1 {
		t.Fatalf("clock mails at the start of the pause = %d, want 1", n)
	}

	// Still wrong at the recheck: still paused, no mail.
	g.env.Clock.Advance(guard.ClockRecheck)
	g.run(ctx, g.row(rows[0].ID))
	if got := g.row(rows[0].ID); got.Status != "QUEUED" {
		t.Fatalf("second check: %s", got.Status)
	}
	// The internet drops: no evidence the clock is right, so still paused, still no mail.
	chk.URL = fcOfflineChecker(t).URL
	g.env.Clock.Advance(guard.ClockRecheck)
	g.run(ctx, g.row(rows[0].ID))
	if got := g.row(rows[0].ID); got.Status != "QUEUED" {
		t.Fatalf("offline while paused: %s, want still QUEUED", got.Status)
	}
	if n := clockMails(t, g); n != 1 {
		t.Fatalf("clock mails during the pause = %d, want 1", n)
	}

	// Internet time agrees again: the run goes on, the incident closes with one resolve mail.
	g.env.Clock.Advance(guard.ClockRecheck)
	chk.URL = fcChecker(t, g.env.Clock.Now()).URL
	g.run(ctx, g.row(rows[0].ID))
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
	inc, err := g.env.DB.GetIncident(ctx, open[0].Key)
	if err != nil || inc == nil || inc.ClosedAt == nil {
		t.Fatalf("incident after the clock is right = %+v (%v), want closed", inc, err)
	}
	if n := clockMails(t, g); n != 2 {
		t.Fatalf("clock mails after the pause = %d, want 2 (the pause and its resolve mail)", n)
	}
	checkTrace(t, g.traceRecs())
}

// clockMails counts the clock incident mails that went out.
func clockMails(t *testing.T, g *pipeRig) int {
	t.Helper()
	ns, err := g.env.DB.ListNotifications(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, x := range ns {
		if x.Outcome == "SENT" && strings.HasPrefix(bdPtr(x.IncidentKey), "clock:") {
			n++
		}
	}
	return n
}
