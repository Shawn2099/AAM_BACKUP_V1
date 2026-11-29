package runner_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"aam/internal/core/guard"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

const decActor = "cli:HOST\\admin"

type decEnv struct {
	db  *store.DB
	r   *runner.Runner
	now time.Time
}

func newDecEnv(t *testing.T) decEnv {
	t.Helper()
	te := tempenv.New(t, tempenv.Options{})
	now := te.Clock.Now()
	r, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake,
		Store:    te.DB,
		Targets:  map[string]target.Target{"cloud": nil},
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	return decEnv{db: te.DB, r: r, now: now}
}

// seedRun inserts a backup row and finishes it with the given terminal status, reason, planned deletes and detail.
func (e decEnv) seedRun(t *testing.T, st, reason, fyName, tgt string, planned *int64, detail string) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	if err := e.db.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: tgt, FY: fyName, Trigger: "scheduled",
			ScheduledFor: e.now, Status: "QUEUED", AppVersion: "test",
		})
		return err
	}); err != nil {
		t.Fatalf("insert run: %v", err)
	}
	var sr string
	if reason != "" {
		sr = reason
	}
	if err := e.db.Write(ctx, func(tx *store.Tx) error {
		return tx.Finish(ctx, id, store.Terminal{
			Status: st, StatusReason: sr, EndedAt: e.now,
			PlannedDeletes: planned, DetailPatch: detail,
		})
	}); err != nil {
		t.Fatalf("finish run %d: %v", id, err)
	}
	return id
}

func i64p(v int64) *int64 { return &v }

func (e decEnv) openDecisions(t *testing.T) []store.Decision {
	t.Helper()
	open, err := e.db.ListOpenDecisions(context.Background())
	if err != nil {
		t.Fatalf("ListOpenDecisions: %v", err)
	}
	return open
}

const copyOnlyDetail = `{"plan":{"planned_deletes_raw":105}}`

func TestDecisionAllowDeletesCapAndExpiry(t *testing.T) {
	e := newDecEnv(t)
	runID := e.seedRun(t, "COPY_ONLY", "g3", "FY26-27", "cloud", i64p(100), copyOnlyDetail)

	res, err := e.r.ApplyDecision(context.Background(), runner.DecisionRequest{
		Kind: "allow_deletes", Target: "cloud", FY: "FY26-27", Actor: decActor,
	})
	if err != nil {
		t.Fatalf("ApplyDecision: %v", err)
	}
	dec, err := e.db.GetDecision(context.Background(), res.DecisionID)
	if err != nil {
		t.Fatalf("GetDecision: %v", err)
	}
	if dec.State != "OPEN" || dec.Kind != "allow_deletes" || dec.CreatedBy != decActor || dec.FY != "FY26-27" {
		t.Fatalf("decision row = %+v", dec)
	}
	if dec.ExpiresAt == nil || !dec.ExpiresAt.Equal(guard.ExpiresAt(e.now)) {
		t.Fatalf("expires_at = %v, want %v (48 h after creation)", dec.ExpiresAt, guard.ExpiresAt(e.now))
	}
	if got := e.now.Add(48 * time.Hour); !dec.ExpiresAt.Equal(got) {
		t.Fatalf("expires_at = %v, want %v", dec.ExpiresAt, got)
	}
	var p struct {
		PlannedReal int64 `json:"planned_real"`
		PlannedRaw  int64 `json:"planned_raw"`
		Cap         int64 `json:"cap"`
		FromRunID   int64 `json:"from_run_id"`
		RunNow      bool  `json:"run_now"`
	}
	if err := json.Unmarshal([]byte(dec.ParamsJSON), &p); err != nil {
		t.Fatalf("params: %v", err)
	}
	if p.PlannedReal != 100 || p.PlannedRaw != 105 || p.Cap != 120 || p.FromRunID != runID || p.RunNow {
		t.Fatalf("params = %+v, want planned_real 100, planned_raw 105, cap 120, from_run_id %d", p, runID)
	}

	// Lapses after the TTL: expiry marks it EXPIRED (the tick does this in production).
	if n, err := e.db.ExpireDecisions(context.Background(), e.now.Add(48*time.Hour)); err != nil || n != 1 {
		t.Fatalf("ExpireDecisions = %d, %v; want 1", n, err)
	}
	dec, _ = e.db.GetDecision(context.Background(), res.DecisionID)
	if dec.State != "EXPIRED" {
		t.Fatalf("state after expiry = %s, want EXPIRED", dec.State)
	}
}

func TestDecisionAllowDeletesCancelsOlderOpen(t *testing.T) {
	e := newDecEnv(t)
	e.seedRun(t, "COPY_ONLY", "g3", "FY26-27", "cloud", i64p(10), copyOnlyDetail)
	req := runner.DecisionRequest{Kind: "allow_deletes", Target: "cloud", FY: "FY26-27", Actor: decActor}

	first, err := e.r.ApplyDecision(context.Background(), req)
	if err != nil {
		t.Fatalf("first ApplyDecision: %v", err)
	}
	second, err := e.r.ApplyDecision(context.Background(), req)
	if err != nil {
		t.Fatalf("second ApplyDecision: %v", err)
	}
	a, _ := e.db.GetDecision(context.Background(), first.DecisionID)
	b, _ := e.db.GetDecision(context.Background(), second.DecisionID)
	if a.State != "CANCELLED" || b.State != "OPEN" {
		t.Fatalf("states first=%s second=%s, want CANCELLED / OPEN", a.State, b.State)
	}
	if open := e.openDecisions(t); len(open) != 1 || open[0].ID != second.DecisionID {
		t.Fatalf("OPEN decisions = %+v, want only %d", open, second.DecisionID)
	}
}

func TestDecisionAllowDeletesStale(t *testing.T) {
	e := newDecEnv(t)
	copyID := e.seedRun(t, "COPY_ONLY", "g3", "FY26-27", "cloud", i64p(10), copyOnlyDetail)
	// A newer terminal row makes the COPY_ONLY row no longer the newest.
	e.seedRun(t, "SUCCESS", "", "FY26-27", "cloud", nil, "{}")
	ctx := context.Background()

	for _, from := range []int64{copyID, 0} {
		_, err := e.r.ApplyDecision(ctx, runner.DecisionRequest{
			Kind: "allow_deletes", Target: "cloud", FY: "FY26-27", FromRunID: from, Actor: decActor,
		})
		if !errors.Is(err, runner.ErrStale) {
			t.Fatalf("from=%d: err=%v, want ErrStale", from, err)
		}
	}
	if n := len(e.openDecisions(t)); n != 0 {
		t.Fatalf("OPEN decisions = %d after stale attempts, want 0", n)
	}
}

func TestDecisionAllowDeletesNoCopyOnlyRowIsStale(t *testing.T) {
	e := newDecEnv(t)
	_, err := e.r.ApplyDecision(context.Background(), runner.DecisionRequest{
		Kind: "allow_deletes", Target: "cloud", FY: "FY26-27", Actor: decActor,
	})
	if !errors.Is(err, runner.ErrStale) {
		t.Fatalf("err=%v, want ErrStale", err)
	}
}

func TestDecisionAllowDeletesSkewedClockRefused(t *testing.T) {
	e := newDecEnv(t)
	e.seedRun(t, "COPY_ONLY", "g3", "FY26-27", "cloud", i64p(10), copyOnlyDetail)
	if err := e.db.SetSetting(context.Background(), store.KeyClockLast, `{"result":"SKEWED","at":"x","skew_s":9000}`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	_, err := e.r.ApplyDecision(context.Background(), runner.DecisionRequest{
		Kind: "allow_deletes", Target: "cloud", FY: "FY26-27", Actor: decActor,
	})
	if !errors.Is(err, runner.ErrClockWrong) {
		t.Fatalf("err=%v, want ErrClockWrong", err)
	}
	if n := len(e.openDecisions(t)); n != 0 {
		t.Fatalf("OPEN decisions = %d, want 0", n)
	}
}

func TestDecisionBadRequestAndNotAllowed(t *testing.T) {
	e := newDecEnv(t)
	ctx := context.Background()
	cases := []struct {
		name string
		req  runner.DecisionRequest
		want error
	}{
		{"unknown target", runner.DecisionRequest{Kind: "allow_deletes", Target: "nas", Actor: decActor}, runner.ErrBadRequest},
		{"unknown kind", runner.DecisionRequest{Kind: "bogus", Target: "cloud", Actor: decActor}, runner.ErrBadRequest},
		{"bad fy", runner.DecisionRequest{Kind: "allow_deletes", Target: "cloud", FY: "2026", Actor: decActor}, runner.ErrBadRequest},
		{"no actor", runner.DecisionRequest{Kind: "allow_deletes", Target: "cloud", FY: "FY26-27"}, runner.ErrBadRequest},
		{"retire without a G1 row is stale", runner.DecisionRequest{Kind: "retire_folder", Target: "cloud", FY: "FY25-26", Actor: decActor}, runner.ErrStale},
		{"extend of the current FY", runner.DecisionRequest{Kind: "extend_final", Target: "cloud", FY: "FY26-27", Actor: decActor}, runner.ErrNotAllowed},
		{"retire of an older FY", runner.DecisionRequest{Kind: "retire_folder", Target: "cloud", FY: "FY24-25", Actor: decActor}, runner.ErrNotAllowed},
		{"adopt with fy", runner.DecisionRequest{Kind: "adopt_target", Target: "cloud", FY: "FY26-27", Actor: decActor}, runner.ErrBadRequest},
	}
	for _, c := range cases {
		if _, err := e.r.ApplyDecision(ctx, c.req); !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v, want %v", c.name, err, c.want)
		}
	}
	if n := len(e.openDecisions(t)); n != 0 {
		t.Fatalf("OPEN decisions = %d after refused requests, want 0", n)
	}
}

func targetBlock(code, markerID string) string {
	metrics := `{}`
	if markerID != "" {
		metrics = `{"marker_id":"` + markerID + `"}`
	}
	return `{"verdicts":[{"guard":"TARGET","verdict":"BLOCK","code":"` + code + `","metrics":` + metrics + `}]}`
}

func TestDecisionAdoptWrite(t *testing.T) {
	e := newDecEnv(t)
	blockID := e.seedRun(t, "BLOCKED", "target", "FY26-27", "cloud", nil, targetBlock("AAM-DST-09", ""))
	res, err := e.r.ApplyDecision(context.Background(), runner.DecisionRequest{
		Kind: "adopt_target", Target: "cloud", Actor: decActor,
	})
	if err != nil {
		t.Fatalf("ApplyDecision: %v", err)
	}
	dec, _ := e.db.GetDecision(context.Background(), res.DecisionID)
	if dec.State != "OPEN" || dec.FY != "" || dec.ExpiresAt != nil {
		t.Fatalf("decision row = %+v, want OPEN, fy \"\", no expiry", dec)
	}
	var p struct {
		Action       string `json:"action"`
		SeenMarkerID string `json:"seen_marker_id"`
		FromRunID    int64  `json:"from_run_id"`
	}
	if err := json.Unmarshal([]byte(dec.ParamsJSON), &p); err != nil {
		t.Fatalf("params: %v", err)
	}
	if p.Action != "write" || p.SeenMarkerID != "" || p.FromRunID != blockID {
		t.Fatalf("params = %+v, want write, no seen id, from_run_id %d", p, blockID)
	}
}

func TestDecisionAdoptReadAndSupersede(t *testing.T) {
	e := newDecEnv(t)
	const marker = "3f1c2b4a-0000-4000-8000-000000000001"
	e.seedRun(t, "BLOCKED", "target", "FY26-27", "cloud", nil, targetBlock("AAM-DST-08", marker))
	req := runner.DecisionRequest{Kind: "adopt_target", Target: "cloud", Actor: decActor}

	first, err := e.r.ApplyDecision(context.Background(), req)
	if err != nil {
		t.Fatalf("first ApplyDecision: %v", err)
	}
	dec, _ := e.db.GetDecision(context.Background(), first.DecisionID)
	var p struct {
		Action       string `json:"action"`
		SeenMarkerID string `json:"seen_marker_id"`
	}
	if err := json.Unmarshal([]byte(dec.ParamsJSON), &p); err != nil {
		t.Fatalf("params: %v", err)
	}
	if p.Action != "read" || p.SeenMarkerID != marker {
		t.Fatalf("params = %+v, want read with marker %s", p, marker)
	}

	second, err := e.r.ApplyDecision(context.Background(), req)
	if err != nil {
		t.Fatalf("second ApplyDecision: %v", err)
	}
	a, _ := e.db.GetDecision(context.Background(), first.DecisionID)
	if a.State != "CANCELLED" {
		t.Fatalf("older adopt state = %s, want CANCELLED", a.State)
	}
	if open := e.openDecisions(t); len(open) != 1 || open[0].ID != second.DecisionID {
		t.Fatalf("OPEN decisions = %+v, want only %d", open, second.DecisionID)
	}
}

func TestDecisionAdoptRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("local target has no button", func(t *testing.T) {
		e := newDecEnv(t)
		e.seedRun(t, "BLOCKED", "target", "FY26-27", "cloud", nil, targetBlock("AAM-DST-07", ""))
		_, err := e.r.ApplyDecision(ctx, runner.DecisionRequest{Kind: "adopt_target", Target: "cloud", Actor: decActor})
		if !errors.Is(err, runner.ErrNotAllowed) {
			t.Fatalf("err=%v, want ErrNotAllowed", err)
		}
	})
	t.Run("block for another reason is stale", func(t *testing.T) {
		e := newDecEnv(t)
		e.seedRun(t, "BLOCKED", "g1", "FY26-27", "cloud", nil, targetBlock("AAM-DST-09", ""))
		_, err := e.r.ApplyDecision(ctx, runner.DecisionRequest{Kind: "adopt_target", Target: "cloud", Actor: decActor})
		if !errors.Is(err, runner.ErrStale) {
			t.Fatalf("err=%v, want ErrStale", err)
		}
	})
	t.Run("newer success makes the block stale", func(t *testing.T) {
		e := newDecEnv(t)
		blockID := e.seedRun(t, "BLOCKED", "target", "FY26-27", "cloud", nil, targetBlock("AAM-DST-09", ""))
		e.seedRun(t, "SUCCESS", "", "FY26-27", "cloud", nil, "{}")
		_, err := e.r.ApplyDecision(ctx, runner.DecisionRequest{Kind: "adopt_target", Target: "cloud", FromRunID: blockID, Actor: decActor})
		if !errors.Is(err, runner.ErrStale) {
			t.Fatalf("err=%v, want ErrStale", err)
		}
	})
	t.Run("run_now is refused for adopt", func(t *testing.T) {
		e := newDecEnv(t)
		e.seedRun(t, "BLOCKED", "target", "FY26-27", "cloud", nil, targetBlock("AAM-DST-09", ""))
		_, err := e.r.ApplyDecision(ctx, runner.DecisionRequest{Kind: "adopt_target", Target: "cloud", RunNow: true, Actor: decActor})
		if !errors.Is(err, runner.ErrBadRequest) {
			t.Fatalf("err=%v, want ErrBadRequest", err)
		}
	})
}
