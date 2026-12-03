package runner_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/notify"
	"aam/internal/store"
)

// P183: a backup occurrence queued while the destination was on, and a queued Verify now, do not run once the
// destination is switched off: every QUEUED row ends MISSED dest_off, rclone is never called, nothing is mailed
// and no incident opens.
func TestPipe_QueuedRunSkippedWhenSwitchedOff(t *testing.T) {
	g := newPipeRig(t, pipeOpts{clockOK: true, realNotify: true, years: []string{"FY25-26", "FY26-27"}})
	ctx := context.Background()
	rows := g.occurrence("cloud", nil)
	if len(rows) != 2 {
		t.Fatalf("occurrence rows = %d, want 2", len(rows))
	}
	if _, err := g.r.Enqueue(ctx, runner.ManualRequest{Job: "weekly_audit", Target: "cloud", Actor: "web:admin"}); err != nil {
		t.Fatal(err)
	}

	g.cfg.Cloud.Schedule = "off"
	g.run(ctx, rows[0])
	for _, rw := range rows {
		g.wantStatus(rw.ID, "MISSED", "dest_off", "")
		if g.row(rw.ID).EndedAt == nil {
			t.Fatalf("row %d has no ended_at", rw.ID)
		}
	}
	audit, err := g.env.DB.NextRunnable(ctx, []string{"weekly_audit"}, g.env.Clock.Now())
	if err != nil || audit == nil {
		t.Fatalf("queued Verify now: %v %v", audit, err)
	}
	g.run(ctx, *audit)
	g.wantStatus(audit.ID, "MISSED", "dest_off", "")

	g.tool.mu.Lock()
	calls := len(g.tool.calls)
	g.tool.mu.Unlock()
	if calls != 0 {
		t.Fatalf("rclone was called %d times for a switched-off destination", calls)
	}
	if *g.sends != 0 {
		t.Fatalf("%d mails sent for a skipped run, want 0", *g.sends)
	}
	open, err := g.env.DB.OpenIncidents(ctx, nil)
	if err != nil || len(open) != 0 {
		t.Fatalf("open incidents = %v %v, want none", open, err)
	}
	if next, _ := g.env.DB.NextRunnable(ctx, []string{"backup", "weekly_audit"}, g.env.Clock.Now()); next != nil {
		t.Fatalf("row %d still runnable", next.ID)
	}
}

// A destination that is on runs its queued row as before (the skip is only for "off").
func TestPipe_QueuedRunOfManualDestinationStillRuns(t *testing.T) {
	g := newPipeRig(t, pipeOpts{clockOK: true})
	rows := g.occurrence("cloud", nil)
	g.cfg.Cloud.Schedule = "manual"
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
}

// offIncident seeds an open, already mailed fault of target.
func offIncident(t *testing.T, g *pipeRig, class, code, target string, critical bool) store.Incident {
	t.Helper()
	at := g.env.Clock.Now().Add(-48 * time.Hour)
	inc := store.Incident{
		Key: notify.IncidentKey(class, target, "FY26-27", code, ""), Class: class, Kind: "ACTION", Critical: critical,
		FaultCode: code, Target: target, FY: "FY26-27", Job: "backup", OpenedAt: at,
		FirstMailedAt: &at, LastSentAt: &at, Sends: 1, DetailJSON: "{}",
	}
	if err := g.env.DB.PutIncident(context.Background(), inc); err != nil {
		t.Fatal(err)
	}
	return inc
}

func closedNote(t *testing.T, g *pipeRig, key string) (bool, string) {
	t.Helper()
	inc, err := g.env.DB.GetIncident(context.Background(), key)
	if err != nil || inc == nil {
		t.Fatalf("incident %s: %v", key, err)
	}
	if inc.ClosedAt == nil {
		return false, ""
	}
	return true, deref(inc.CloseNote)
}

// P183: approving close_off_faults closes every open fault of the switched-off destination with the recorded
// reason, writes one USED decision row naming them, and sends no RESOLVED mail. Faults of the other destination
// stay open.
func TestDecisionCloseOffFaultsApproved(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true})
	ctx := context.Background()
	a := offIncident(t, g, "run_failed", "AAM-CLD-03", "cloud", false)
	b := offIncident(t, g, "deletion", "AAM-DEL-01", "cloud", true)
	other := offIncident(t, g, "run_failed", "AAM-NAS-01", "nas", false)
	g.cfg.Cloud.Schedule = "off"

	res, err := g.r.ApplyDecision(ctx, runner.DecisionRequest{Kind: runner.KindCloseOffFaults, Target: "cloud", Actor: "web:admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, inc := range []store.Incident{a, b} {
		if closed, note := closedNote(t, g, inc.Key); !closed || note != runner.CloseNoteDestOff {
			t.Fatalf("%s closed=%v note=%q, want closed with %q", inc.Key, closed, note, runner.CloseNoteDestOff)
		}
	}
	if closed, _ := closedNote(t, g, other.Key); closed {
		t.Fatal("the other destination's fault was closed")
	}
	d, err := g.env.DB.GetDecision(ctx, res.DecisionID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != runner.KindCloseOffFaults || d.State != "USED" || d.Target != "cloud" || d.CreatedBy != "web:admin" {
		t.Fatalf("decision = %+v", d)
	}
	var params struct {
		Reason string   `json:"reason"`
		Closed []string `json:"closed"`
	}
	if err := json.Unmarshal([]byte(d.ParamsJSON), &params); err != nil || params.Reason != runner.CloseNoteDestOff || len(params.Closed) != 2 {
		t.Fatalf("params = %s (%v)", d.ParamsJSON, err)
	}
	if *g.sends != 0 {
		t.Fatalf("%d mails sent on approval, want 0 (no RESOLVED for a fault that was not resolved)", *g.sends)
	}

	// Nothing left to close: stale.
	if _, err := g.r.ApplyDecision(ctx, runner.DecisionRequest{Kind: runner.KindCloseOffFaults, Target: "cloud", Actor: "web:admin"}); !errors.Is(err, runner.ErrStale) {
		t.Fatalf("second approval: %v, want ErrStale", err)
	}
}

// P183: without the destination switched off (or with a malformed request) nothing is closed.
func TestDecisionCloseOffFaultsRefused(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true})
	ctx := context.Background()
	a := offIncident(t, g, "run_failed", "AAM-CLD-03", "cloud", false)

	if _, err := g.r.ApplyDecision(ctx, runner.DecisionRequest{Kind: runner.KindCloseOffFaults, Target: "cloud", Actor: "web:admin"}); !errors.Is(err, runner.ErrNotAllowed) {
		t.Fatalf("destination on: %v, want ErrNotAllowed", err)
	}
	g.cfg.Cloud.Schedule = "manual"
	if _, err := g.r.ApplyDecision(ctx, runner.DecisionRequest{Kind: runner.KindCloseOffFaults, Target: "cloud", Actor: "web:admin"}); !errors.Is(err, runner.ErrNotAllowed) {
		t.Fatalf("manual-only: %v, want ErrNotAllowed", err)
	}
	g.cfg.Cloud.Schedule = "off"
	if _, err := g.r.ApplyDecision(ctx, runner.DecisionRequest{Kind: runner.KindCloseOffFaults, Target: "cloud", FY: "FY26-27", Actor: "web:admin"}); !errors.Is(err, runner.ErrBadRequest) {
		t.Fatalf("with fy: %v, want ErrBadRequest", err)
	}
	if closed, _ := closedNote(t, g, a.Key); closed {
		t.Fatal("a refused decision closed the fault")
	}
	open, err := g.env.DB.ListDecisionsSince(ctx, time.Time{})
	if err != nil || len(open) != 0 {
		t.Fatalf("decision rows = %v %v, want none", open, err)
	}
}
