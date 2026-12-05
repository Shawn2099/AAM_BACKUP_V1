// Package audit tests the weekly_audit job driver (spec 13 s6.4, s6.6) for M6-C03-T.
//
// The driver runs against real SQLite (tempenv) and the fake rclone (testsupport/fakerclone).
// The runner side (RowWriter) is a recording fake: core/audit is L3 and may not import core/runner
// (paths/imports_test.go). Source stats and the notifier are fakes behind the SourceFS and Notifier
// interfaces, so times are deterministic.
//
// The STUB block at the bottom declares the NEW symbols of core/audit (audit.go does not exist yet).
// The code writer deletes exactly that block and writes audit.go.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/target"
	"aam/internal/core/verify"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/tempenv"
)

const (
	auditFY    = "FY26-27" // the FY the audit checks (current)
	retiredFY  = "FY25-26" // a retired FY folder (retired-FY watch tests)
	baselineFY = "FY24-25" // an older FY that holds the good baseline row (exits first-upload state)

	// headBudgetMin mirrors the runner's BudgetMinRemaining (spec 07 s6.4, 60 s): less budget left
	// than this means MISSED/budget.
	headBudgetMin = 60 * time.Second

	cleanDiff = "= a.txt\n"
)

// ---------------------------------------------------------------------------
// fixture: real SQLite + fake rclone + recording fakes
// ---------------------------------------------------------------------------

type fixtureOpt struct {
	noCloudBaseline bool          // cloud has no good backup row ever: first-upload state (P-3)
	sourceMode      string        // "" = "fy"
	exe             string        // "" = fakerclone built by testsupport
	stopGrace       time.Duration // rclone Tool stop grace (0 = immediate kill on ctx cancel)
}

type fixture struct {
	t         *testing.T
	env       *tempenv.Env
	cfg       config.Config
	base      string
	exe       string
	stopGrace time.Duration
	callsPath string
	rules     []testsupport.Rule
	rw        *fakeRW
	notify    *fakeNotify
	src       *fakeSource
	cloud     *fakeTarget
	nas       *fakeTarget
	snaps     Snapshotter            // nil reads the drive
	odd       []rclone.SkipCandidate // source names ending in a dot or a space (P184)
	oddNAS    []bool                 // the nas flag of each OddNames call (#97)
}

func newFixture(t *testing.T, o fixtureOpt) *fixture {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	fx := &fixture{
		t:         t,
		env:       env,
		cfg:       config.Default(),
		base:      t.TempDir(),
		exe:       o.exe,
		stopGrace: o.stopGrace,
	}
	fx.cfg.Source.Mode = "fy"
	if o.sourceMode != "" {
		fx.cfg.Source.Mode = o.sourceMode
	}
	fx.cfg.Source.Path = env.SourceDir
	// The year's folder exists at the source: a year backed up before whose folder is missing stops the audit
	// with AAM-FY-04 (P78), as it stops the backup.
	if err := os.MkdirAll(filepath.Join(env.SourceDir, auditFY), 0o750); err != nil {
		t.Fatal(err)
	}
	if fx.exe == "" {
		fx.exe = testsupport.BuildFakerclone(t)
	}
	fx.callsPath = filepath.Join(fx.base, "calls.jsonl")
	fx.cloud = &fakeTarget{name: "cloud", kind: "gcs", root: "aam-v2-test", remote: ":gcs:aam-v2-test/" + auditFY}
	fx.nas = &fakeTarget{name: "nas", kind: "smb", root: `\\nas.invalid\aam`, remote: `\\nas.invalid\aam\` + auditFY}
	fx.src = &fakeSource{
		times:  map[string]verify.TimeInfo{},
		dest:   map[string]verify.TimeInfo{},
		newest: map[string]verify.TimeInfo{},
	}
	fx.notify = &fakeNotify{}
	fx.rw = &fakeRW{fx: fx}

	if !o.noCloudBaseline {
		fx.seedBackup("cloud", baselineFY, goodSync)
	}
	fx.seedBackup("nas", baselineFY, goodSync)
	return fx
}

// goodSync is a healthy transferred SYNC backup row with deletes_held false (two-way audit).
var goodSync = backupSeed{status: "SUCCESS", mode: "SYNC", transferred: true, detail: `{"deletes_held": false}`}

type backupSeed struct {
	status       string
	statusReason string
	mode         string // "" = no mode recorded
	transferred  bool   // sets sync_started_at (the row reached the transfer step)
	detail       string // JSON object merged into detail_json; "" = {}
}

func (fx *fixture) now() time.Time { return fx.env.Clock.Now() }

func (fx *fixture) deadline(d time.Duration) time.Time { return fx.now().Add(d) }

func (fx *fixture) runDir(id int64) string {
	return filepath.Join(fx.base, tokenOf(id))
}

func tokenOf(id int64) string { return fmt.Sprintf("aud-%d", id) }

// seedBackup inserts one job=backup row of (tgt, fy) through the real store and returns its id.
func (fx *fixture) seedBackup(tgt, fy string, s backupSeed) int64 {
	fx.t.Helper()
	ctx := context.Background()
	now := fx.now()
	var id int64
	err := fx.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: tgt, FY: fy, Trigger: "schedule",
			ScheduledFor: now, Status: "QUEUED", AppVersion: "test", DetailJSON: "{}",
		})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: now, BootID: "boot-test", PID: 1, RunDir: ""}); err != nil {
			return err
		}
		if s.transferred {
			if err := tx.StartTransfer(ctx, id, now); err != nil {
				return err
			}
		}
		if s.mode != "" {
			if err := tx.SetMode(ctx, id, s.mode, nil); err != nil {
				return err
			}
		}
		patch := s.detail
		if patch == "" {
			patch = "{}"
		}
		return tx.Finish(ctx, id, store.Terminal{Status: s.status, StatusReason: s.statusReason, EndedAt: now, DetailPatch: patch})
	})
	if err != nil {
		fx.t.Fatalf("seedBackup(%s,%s): %v", tgt, fy, err)
	}
	return id
}

// addAuditRow inserts one QUEUED weekly_audit row and returns it as the store reads it back.
func (fx *fixture) addAuditRow(tgt, fy string, pass int, deadline time.Time) store.Run {
	fx.t.Helper()
	ctx := context.Background()
	var id int64
	err := fx.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: "weekly_audit", Target: tgt, FY: fy, PassOrder: pass, Trigger: "schedule",
			ScheduledFor: fx.now(), DeadlineAt: &deadline, Status: "QUEUED", AppVersion: "test", DetailJSON: "{}",
		})
		return err
	})
	if err != nil {
		fx.t.Fatalf("addAuditRow: %v", err)
	}
	row, err := fx.env.DB.GetRun(ctx, id)
	if err != nil {
		fx.t.Fatalf("GetRun(%d): %v", id, err)
	}
	return row
}

func (fx *fixture) setSetting(key, value string) {
	fx.t.Helper()
	if err := fx.env.DB.SetSetting(context.Background(), key, value); err != nil {
		fx.t.Fatalf("SetSetting(%s): %v", key, err)
	}
}

func (fx *fixture) setTime(key string, at time.Time) {
	fx.t.Helper()
	err := fx.env.DB.Write(context.Background(), func(tx *store.Tx) error {
		return tx.SetTime(context.Background(), key, at)
	})
	if err != nil {
		fx.t.Fatalf("SetTime(%s): %v", key, err)
	}
}

// checkRule makes fakerclone answer the check of row with exit and writes diff.txt into the run dir.
func (fx *fixture) checkRule(row store.Run, exit int, diff string) {
	fx.rules = append(fx.rules, testsupport.Rule{
		Cmd:         "check",
		ArgsContain: []string{tokenOf(row.ID)},
		Exit:        exit,
		WriteFiles:  []testsupport.FileSpec{{Path: filepath.Join(fx.runDir(row.ID), "diff.txt"), Body: diff}},
	})
}

// hangRule makes the check of row hang until the Tool kills it.
func (fx *fixture) hangRule(row store.Run) {
	fx.rules = append(fx.rules, testsupport.Rule{
		Cmd:         "check",
		ArgsContain: []string{tokenOf(row.ID)},
		Hang:        true,
	})
}

func (fx *fixture) run(rows ...store.Run) error {
	fx.t.Helper()
	return fx.runCtx(context.Background(), rows...)
}

func (fx *fixture) runCtx(ctx context.Context, rows ...store.Run) error {
	fx.t.Helper()
	script := testsupport.Script{Rules: fx.rules}.Write(fx.t, fx.base)
	fx.t.Setenv("AAM_FAKERCLONE_SCRIPT", script)
	fx.t.Setenv("AAM_FAKERCLONE_CALLS", fx.callsPath)
	tool := rclone.NewTool(fx.exe, fx.env.Clock.Now, fx.stopGrace, nil)
	job := New(Deps{
		Store:     fx.env.DB,
		Tool:      *tool,
		Targets:   map[string]target.Target{"cloud": fx.cloud, "nas": fx.nas},
		Notify:    fx.notify,
		Source:    fx.src,
		Config:    func() *config.Config { return &fx.cfg },
		Now:       fx.env.Clock.Now,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Snapshots: fx.snaps,
		OddNames: func(_ context.Context, _ string, nas bool) ([]rclone.SkipCandidate, error) {
			fx.oddNAS = append(fx.oddNAS, nas)
			return fx.odd, nil
		},
	})
	return job.Run(ctx, rows, fx.rw)
}

// mustRun runs rows and fails the test on a driver error.
func (fx *fixture) mustRun(rows ...store.Run) {
	fx.t.Helper()
	if err := fx.run(rows...); err != nil {
		fx.t.Fatalf("Job.Run: %v", err)
	}
}

// eventsOf returns the recorded RowWriter events of kind for row id (id 0 = any row).
func (fx *fixture) eventsOf(kind string, id int64) []rwEvent {
	var out []rwEvent
	for _, e := range fx.rw.events {
		if e.Kind == kind && (id == 0 || e.ID == id) {
			out = append(out, e)
		}
	}
	return out
}

// finalOf returns the last Finish recorded for row id; the test fails if there is none.
func (fx *fixture) finalOf(id int64) rwEvent {
	fx.t.Helper()
	fins := fx.eventsOf("finish", id)
	if len(fins) == 0 {
		fx.t.Fatalf("no Finish for row %d; events=%+v", id, fx.rw.events)
	}
	return fins[len(fins)-1]
}

// checksFor returns the recorded rclone check calls whose argv names row id.
func (fx *fixture) checksFor(id int64) []testsupport.Call {
	fx.t.Helper()
	var out []testsupport.Call
	for _, c := range testsupport.Calls(fx.t, fx.callsPath) {
		if len(c.Argv) > 0 && c.Argv[0] == "check" && strings.Contains(strings.Join(c.Argv, " "), tokenOf(id)) {
			out = append(out, c)
		}
	}
	return out
}

func argvHas(c testsupport.Call, arg string) bool {
	for _, a := range c.Argv {
		if a == arg {
			return true
		}
	}
	return false
}

// jsonMap round-trips v through JSON so tests compare plain JSON values (float64, []any, map[string]any).
func jsonMap(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal detail: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal detail: %v", err)
	}
	return out
}

// section returns detail[key] as a JSON object, failing the test when it is missing.
func section(t *testing.T, detail map[string]any, key string) map[string]any {
	t.Helper()
	sec, ok := detail[key].(map[string]any)
	if !ok {
		t.Fatalf("detail.%s missing or not an object: %v", key, detail)
	}
	return sec
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// ---------------------------------------------------------------------------
// fakes: RowWriter (runner stand-in), target, source, notifier
// ---------------------------------------------------------------------------

// rwEvent is one recorded RowWriter call (or a Finish written by the fake head check).
type rwEvent struct {
	Kind     string // headcheck | start | prepare | phase | finish | abandon | finish_target
	ID       int64
	Phase    string
	Status   string
	Reason   string
	Fault    string
	Detail   map[string]any // JSON round-trip of Outcome.Detail (finish only)
	Shutdown bool           // finish_target only
	RowIDs   []int64        // finish_target only
	Target   string         // prepare only
}

type fakeRW struct {
	fx             *fixture
	events         []rwEvent
	headAlwaysOK   bool // true: HeadCheck never refuses, so only the driver's step e can refuse
	forwardSuspect bool // true: PrepareOutcome.FYActionsAllowed = false (ForwardSuspect clock)
	onPhase        func(id int64, phase string)
	phaseCtxErr    bool // true: SetPhase fails with ctx.Err() once the context is cancelled (a real store write does)
	prepare        func(row store.Run, tg target.Target) (PrepareOutcome, error)
}

func (w *fakeRW) record(e rwEvent) { w.events = append(w.events, e) }

func (w *fakeRW) finish(id int64, o Outcome) {
	w.record(rwEvent{Kind: "finish", ID: id, Status: o.Status, Reason: o.Reason, Fault: o.Fault, Detail: jsonMap(w.fx.t, o.Detail)})
}

func (w *fakeRW) HeadCheck(_ context.Context, row store.Run) (bool, error) {
	w.record(rwEvent{Kind: "headcheck", ID: row.ID})
	if w.headAlwaysOK {
		return true, nil
	}
	if row.DeadlineAt != nil && row.DeadlineAt.Sub(w.fx.now()) <= headBudgetMin {
		// Runner semantics: the head check writes MISSED/budget itself and returns false.
		w.finish(row.ID, Outcome{Status: "MISSED", Reason: "budget", Fault: "AAM-RUN-03"})
		return false, nil
	}
	return true, nil
}

func (w *fakeRW) Start(_ context.Context, row store.Run) (store.Run, error) {
	w.record(rwEvent{Kind: "start", ID: row.ID})
	dir := w.fx.runDir(row.ID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return store.Run{}, err
	}
	row.Status = "RUNNING"
	row.Phase = "prepare"
	row.RunDir = &dir
	return row, nil
}

// Prepare mimics the runner's prepare: it calls Target.Prepare and maps a *target.FaultError to Fault.
func (w *fakeRW) Prepare(ctx context.Context, row store.Run, tg target.Target) (PrepareOutcome, error) {
	w.record(rwEvent{Kind: "prepare", ID: row.ID, Target: tg.Name()})
	if w.prepare != nil {
		return w.prepare(row, tg)
	}
	err := tg.Prepare(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), target.PrepareOptions{})
	var fe *target.FaultError
	if errors.As(err, &fe) {
		return PrepareOutcome{OK: false, Fault: fe.Code, FYActionsAllowed: !w.forwardSuspect}, nil
	}
	if err != nil {
		return PrepareOutcome{}, err
	}
	return PrepareOutcome{OK: true, FYActionsAllowed: !w.forwardSuspect}, nil
}

func (w *fakeRW) SetPhase(ctx context.Context, id int64, phase string) error {
	w.record(rwEvent{Kind: "phase", ID: id, Phase: phase})
	if w.onPhase != nil {
		w.onPhase(id, phase)
	}
	if w.phaseCtxErr {
		return ctx.Err()
	}
	return nil
}

func (w *fakeRW) Finish(_ context.Context, row store.Run, o Outcome) error {
	w.finish(row.ID, o)
	return nil
}

func (w *fakeRW) Abandon(_ context.Context, row store.Run) error {
	w.record(rwEvent{Kind: "abandon", ID: row.ID})
	return nil
}

func (w *fakeRW) FinishTarget(_ context.Context, _ target.Target, rows []store.Run, shutdownAllowed bool) error {
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	w.record(rwEvent{Kind: "finish_target", Shutdown: shutdownAllowed, RowIDs: ids})
	return nil
}

// fakeTarget implements target.Target. Prepare wakes the NAS once (awake stays true) and returns prepErr.
type fakeTarget struct {
	name, kind, root, remote string
	prepErr                  error
	prepCalls                int
	wakes                    int
	awake                    bool
}

func (f *fakeTarget) Name() string              { return f.name }
func (f *fakeTarget) Kind() string              { return f.kind }
func (f *fakeTarget) Root() string              { return f.root }
func (f *fakeTarget) Remote(target.Pass) string { return f.remote }
func (f *fakeTarget) Env() []string             { return nil }
func (f *fakeTarget) RedactValues() []string    { return nil }
func (f *fakeTarget) FreeBytes(context.Context) (int64, error) {
	return 1 << 40, nil
}
func (f *fakeTarget) DestIsLocal(context.Context, string) (bool, error) { return false, nil }
func (f *fakeTarget) Finish(context.Context, target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{}, nil
}
func (f *fakeTarget) Prepare(context.Context, *slog.Logger, target.PrepareOptions) error {
	f.prepCalls++
	if !f.awake {
		f.awake = true
		f.wakes++
	}
	return f.prepErr
}

// fakeSource answers time lookups from maps keyed by verify.NormPath (bulk lookups) or by folder path.
type fakeSource struct {
	times       map[string]verify.TimeInfo // '+', '*' source times and '-' ancestor times
	dest        map[string]verify.TimeInfo // NAS '*' destination times
	newest      map[string]verify.TimeInfo // retired-FY folder path -> newest time
	newestCalls []string
}

func pickTimes(m map[string]verify.TimeInfo, rel []string) map[string]verify.TimeInfo {
	out := map[string]verify.TimeInfo{}
	for _, r := range rel {
		k := verify.NormPath(r)
		if ti, ok := m[k]; ok {
			out[k] = ti
		}
	}
	return out
}

func (s *fakeSource) SourceTimes(_ string, rel []string) map[string]verify.TimeInfo {
	return pickTimes(s.times, rel)
}

func (s *fakeSource) AncestorTimes(_ string, rel []string) map[string]verify.TimeInfo {
	return pickTimes(s.times, rel)
}

func (s *fakeSource) DestTimes(_ string, rel []string) map[string]verify.TimeInfo {
	return pickTimes(s.dest, rel)
}

func (s *fakeSource) NewestTime(_ context.Context, folder string, _ []string) (verify.TimeInfo, error) {
	s.newestCalls = append(s.newestCalls, folder)
	if ti, ok := s.newest[folder]; ok {
		return ti, nil
	}
	return verify.TimeInfo{}, nil
}

// fakeNotify records Raise and AuditEnd calls.
type fakeNotify struct {
	raises []notify.Event
	ends   []auditEndCall
}

type auditEndCall struct {
	Target    string
	AllOK     bool
	LastRunID int64
}

func (n *fakeNotify) Raise(_ context.Context, ev notify.Event) error {
	n.raises = append(n.raises, ev)
	return nil
}

func (n *fakeNotify) AuditEnd(_ context.Context, tgt string, allOK bool, lastRunID int64) error {
	n.ends = append(n.ends, auditEndCall{Target: tgt, AllOK: allOK, LastRunID: lastRunID})
	return nil
}

// ---------------------------------------------------------------------------
// VER-100..117, VER-102a, INT-VER-001
// ---------------------------------------------------------------------------

// TestVER100_CloudAuditClean: a clean cloud check (exit 0, only '=' entries) gives VERIFIED.
func TestVER100_CloudAuditClean(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status != "VERIFIED" || final.Fault != "" {
		t.Fatalf("final = (%s, %q), want (VERIFIED, \"\")", final.Status, final.Fault)
	}
	audit := section(t, final.Detail, "audit")
	if audit["verdict"] != "VERIFIED" {
		t.Fatalf("detail.audit.verdict = %v, want VERIFIED", audit["verdict"])
	}
	if n := len(fx.checksFor(row.ID)); n != 1 {
		t.Fatalf("check calls = %d, want 1", n)
	}
}

// TestVER101_OneWayAfterSkippedFiles: the newest transferred row ended SKIPPED_FILES, so rclone skipped
// every deletion (any read error does) and --one-way is passed.
func TestVER101_OneWayAfterSkippedFiles(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	fx.seedBackup("cloud", auditFY, backupSeed{status: "SKIPPED_FILES", mode: "SYNC", transferred: true, detail: `{}`})
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	calls := fx.checksFor(row.ID)
	if len(calls) != 1 || !argvHas(calls[0], "--one-way") {
		t.Fatalf("check argv = %v, want one check with --one-way", calls)
	}
	if got := section(t, fx.finalOf(row.ID).Detail, "audit")["one_way"]; got != true {
		t.Fatalf("detail.audit.one_way = %v, want true", got)
	}
}

// TestVER102_TwoWayHealthySync: newest transferred row is SUCCESS, so no --one-way.
func TestVER102_TwoWayHealthySync(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	fx.seedBackup("cloud", auditFY, goodSync)
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	calls := fx.checksFor(row.ID)
	if len(calls) != 1 || argvHas(calls[0], "--one-way") {
		t.Fatalf("check argv = %v, want one check without --one-way", calls)
	}
	if got := section(t, fx.finalOf(row.ID).Detail, "audit")["one_way"]; got != false {
		t.Fatalf("detail.audit.one_way = %v, want false", got)
	}
}

// TestVER102a_OneWayUnlessHealthySync: a newest transferred row that did not end SUCCESS is one-way,
// whatever an old detail.deletes_held says (P43 removed it; the status alone decides).
func TestVER102a_OneWayUnlessHealthySync(t *testing.T) {
	cases := []struct {
		name string
		seed backupSeed
	}{
		{"newest_transferred_FAILED", backupSeed{status: "FAILED", statusReason: "fault", mode: "SYNC", transferred: true, detail: `{"deletes_held": false}`}},
		{"newest_transferred_PARTIAL", backupSeed{status: "PARTIAL", statusReason: "errors", mode: "SYNC", transferred: true, detail: `{"deletes_held": false}`}},
		{"newest_transferred_SKIPPED_FILES", backupSeed{status: "SKIPPED_FILES", mode: "SYNC", transferred: true, detail: `{"deletes_held": false}`}},
		{"newest_transferred_CHECK_FAILED", backupSeed{status: "CHECK_FAILED", statusReason: "differences", mode: "SYNC", transferred: true, detail: `{}`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t, fixtureOpt{})
			fx.seedBackup("cloud", auditFY, tc.seed)
			row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
			fx.checkRule(row, 0, cleanDiff)
			fx.mustRun(row)

			calls := fx.checksFor(row.ID)
			if len(calls) != 1 || !argvHas(calls[0], "--one-way") {
				t.Fatalf("check argv = %v, want --one-way", calls)
			}
			if got := section(t, fx.finalOf(row.ID).Detail, "audit")["one_way"]; got != true {
				t.Fatalf("detail.audit.one_way = %v, want true", got)
			}
		})
	}
}

// TestVER103_NoTransferredRowOneWay: no backup row of (cloud, FY) at all, so --one-way.
func TestVER103_NoTransferredRowOneWay(t *testing.T) {
	fx := newFixture(t, fixtureOpt{}) // baseline row is in an older FY, not in auditFY
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	calls := fx.checksFor(row.ID)
	if len(calls) != 1 || !argvHas(calls[0], "--one-way") {
		t.Fatalf("check argv = %v, want --one-way", calls)
	}
}

// TestVER104_NewestNotTransferredSkipped: a newer FAILED row that never transferred is skipped; the
// older healthy SYNC row decides, so the audit is two-way.
func TestVER104_NewestNotTransferredSkipped(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	fx.seedBackup("cloud", auditFY, goodSync)
	fx.seedBackup("cloud", auditFY, backupSeed{status: "FAILED", statusReason: "fault", transferred: false, detail: `{}`})
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	calls := fx.checksFor(row.ID)
	if len(calls) != 1 || argvHas(calls[0], "--one-way") {
		t.Fatalf("check argv = %v, want two-way (no --one-way)", calls)
	}
}

// TestVER105_NASOneWake: three NAS passes wake the NAS once; FinishTarget runs once, after the last row.
func TestVER105_NASOneWake(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	var rows []store.Run
	for pass := 1; pass <= 3; pass++ {
		row := fx.addAuditRow("nas", auditFY, pass, fx.deadline(6*time.Hour))
		fx.checkRule(row, 0, cleanDiff)
		rows = append(rows, row)
	}
	fx.mustRun(rows...)

	if fx.nas.wakes != 1 {
		t.Fatalf("NAS wakes = %d, want 1 (Target.Prepare is idempotent)", fx.nas.wakes)
	}
	for _, r := range rows {
		if s := fx.finalOf(r.ID).Status; s != "VERIFIED" {
			t.Fatalf("row %d status = %s, want VERIFIED", r.ID, s)
		}
	}
	lastFinish, finishTarget := -1, -1
	finishTargets := 0
	for i, e := range fx.rw.events {
		switch e.Kind {
		case "finish":
			lastFinish = i
		case "finish_target":
			finishTargets++
			finishTarget = i
		}
	}
	if finishTargets != 1 || finishTarget < lastFinish {
		t.Fatalf("FinishTarget count = %d, index %d vs last Finish index %d; want once, after the last row", finishTargets, finishTarget, lastFinish)
	}
	if len(fx.notify.ends) != 1 || !fx.notify.ends[0].AllOK {
		t.Fatalf("AuditEnd calls = %+v, want one with allOK", fx.notify.ends)
	}
}

// TestVER106_NASShutdownAfterAudit: a woken NAS gets FinishTarget with shutdownAllowed, whatever the verdict.
func TestVER106_NASShutdownAfterAudit(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	row := fx.addAuditRow("nas", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 1, "+ new.txt\n") // no source time for new.txt: not pending, so AUDIT_FAILED
	fx.mustRun(row)

	if s := fx.finalOf(row.ID).Status; s != "AUDIT_FAILED" {
		t.Fatalf("row status = %s, want AUDIT_FAILED", s)
	}
	ft := fx.eventsOf("finish_target", 0)
	if len(ft) != 1 || !ft[0].Shutdown {
		t.Fatalf("FinishTarget = %+v, want one call with shutdownAllowed=true", ft)
	}
}

// TestVER107_PrepareTransportFault: a NAS prepare fault gives AUDIT_INCOMPLETE and no check runs.
func TestVER107_PrepareTransportFault(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	fx.nas.prepErr = &target.FaultError{Code: "NAS-02", Retryable: true, Detail: "share unreachable"}
	row := fx.addAuditRow("nas", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status != "AUDIT_INCOMPLETE" || final.Fault != "AAM-AUD-02" {
		t.Fatalf("final = (%s, %s), want (AUDIT_INCOMPLETE, AAM-AUD-02)", final.Status, final.Fault)
	}
	if got := section(t, final.Detail, "transport")["fault"]; got != "NAS-02" {
		t.Fatalf("detail.transport.fault = %v, want NAS-02", got)
	}
	if n := len(fx.checksFor(row.ID)); n != 0 {
		t.Fatalf("check calls = %d, want 0", n)
	}
}

// TestVER108_PrepareLocalFault: a local prepare fault (version mismatch) gives FAILED AAM-TOOL-01.
func TestVER108_PrepareLocalFault(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	fx.rw.prepare = func(row store.Run, _ target.Target) (PrepareOutcome, error) {
		return PrepareOutcome{OK: false, Status: "FAILED", Fault: "AAM-TOOL-01"}, nil
	}
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status != "FAILED" || final.Fault != "AAM-TOOL-01" {
		t.Fatalf("final = (%s, %s), want (FAILED, AAM-TOOL-01)", final.Status, final.Fault)
	}
	if n := len(fx.checksFor(row.ID)); n != 0 {
		t.Fatalf("check calls = %d, want 0", n)
	}
}

// TestAuditClockGate: "Verify now" uses the backup run's clock rule (guard.DecideClockGate). A wrong clock ends
// FAILED AAM-CLK-03 and an unreadable record FAILED AAM-CLK-02; the detail says it did not run because of the
// clock, no snapshot is made and no check runs. Since P166 (7) a clock without internet time (UNVERIFIED) runs
// the check like a backup, and so does a clock 5 minutes to 1 hour off (OFF, P188). No clock record (no
// clock wired) runs.
func TestAuditClockGate(t *testing.T) {
	cases := []struct {
		name       string
		clock      string // "" = no record
		prepOK     bool
		prepFault  string
		wantStatus string
		wantFault  string
		wantReason string
		wantChecks int // when wantReason is ""
	}{
		{"wrong clock", `{"result":"SKEWED","skew_s":900,"source":"google"}`, false, "AAM-CLK-03", "FAILED", "AAM-CLK-03", "clock_wrong", 0},
		{"no internet time, prepare went on", `{"result":"UNVERIFIED","skew_s":0,"source":"none","plausible":true}`, true, "", "VERIFIED", "", "", 1},
		{"no internet time, target fault after", `{"result":"UNVERIFIED","skew_s":0,"source":"none"}`, false, "NAS-02", "AUDIT_INCOMPLETE", "AAM-AUD-02", "", 0},
		{"off below 1 h", `{"result":"OFF","skew_s":900,"source":"google"}`, true, "", "VERIFIED", "", "", 1},
		{"unreadable record", `{"skew_s":0}`, true, "", "FAILED", "AAM-CLK-02", "clock_cannot_check", 0},
		{"confirmed", `{"result":"OK","skew_s":1,"source":"google"}`, true, "", "VERIFIED", "", "", 1},
		{"not wired", "", true, "", "VERIFIED", "", "", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t, fixtureOpt{})
			fx.rw.prepare = func(row store.Run, _ target.Target) (PrepareOutcome, error) {
				po := PrepareOutcome{OK: tc.prepOK, Fault: tc.prepFault, FYActionsAllowed: true}
				if tc.clock != "" {
					po.Clock = json.RawMessage(tc.clock)
				}
				return po, nil
			}
			row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
			fx.checkRule(row, 0, cleanDiff)
			fx.mustRun(row)

			final := fx.finalOf(row.ID)
			if final.Status != tc.wantStatus || final.Fault != tc.wantFault {
				t.Fatalf("final = (%s, %s), want (%s, %s)", final.Status, final.Fault, tc.wantStatus, tc.wantFault)
			}
			checks := len(fx.checksFor(row.ID))
			if tc.wantReason == "" {
				if checks != tc.wantChecks {
					t.Fatalf("check calls = %d, want %d", checks, tc.wantChecks)
				}
				return
			}
			if checks != 0 {
				t.Fatalf("check calls = %d, want 0 (the check must not run on an unconfirmed clock)", checks)
			}
			a := section(t, final.Detail, "audit")
			if a["not_run"] != NotRunClock || a["reason"] != tc.wantReason {
				t.Fatalf("detail.audit = %v, want not_run %s, reason %s", a, NotRunClock, tc.wantReason)
			}
			if _, ok := final.Detail["snapshot"]; ok {
				t.Fatalf("a snapshot was taken for a refused check: %v", final.Detail["snapshot"])
			}
			if _, ok := final.Detail["clock"]; !ok {
				t.Fatal("the clock record is not in the detail")
			}
			if ft := fx.eventsOf("finish_target", 0); len(ft) != 1 {
				t.Fatalf("FinishTarget calls = %d, want 1 (the NAS must still be shut down)", len(ft))
			}
		})
	}
}

// TestVER109_BudgetMissed: a row with 30 s of budget left is MISSED/budget and its check never runs.
// Both paths are covered: the head check refuses, or the head check passes and step e refuses.
func TestVER109_BudgetMissed(t *testing.T) {
	cases := []struct {
		name         string
		headAlwaysOK bool
	}{
		{"head_check_refuses", false},
		{"step_e_refuses", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t, fixtureOpt{})
			fx.rw.headAlwaysOK = tc.headAlwaysOK
			row1 := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
			row2 := fx.addAuditRow("cloud", auditFY, 2, fx.deadline(30*time.Second))
			fx.checkRule(row1, 0, cleanDiff)
			fx.checkRule(row2, 0, cleanDiff)
			fx.mustRun(row1, row2)

			if s := fx.finalOf(row1.ID).Status; s != "VERIFIED" {
				t.Fatalf("row1 status = %s, want VERIFIED", s)
			}
			m := fx.finalOf(row2.ID)
			if m.Status != "MISSED" || m.Reason != "budget" || m.Fault != "AAM-RUN-03" {
				t.Fatalf("row2 final = (%s, %s, %s), want (MISSED, budget, AAM-RUN-03)", m.Status, m.Reason, m.Fault)
			}
			if n := len(fx.checksFor(row2.ID)); n != 0 {
				t.Fatalf("row2 check calls = %d, want 0", n)
			}
		})
	}
}

// TestVER110_StopAbandons: a stop during check abandons the row; later rows stay QUEUED (never
// started), and there is no Finish, FinishTarget or AuditEnd.
func TestVER110_StopAbandons(t *testing.T) {
	fx := newFixture(t, fixtureOpt{stopGrace: 0})
	row1 := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	row2 := fx.addAuditRow("cloud", auditFY, 2, fx.deadline(6*time.Hour))
	fx.hangRule(row1)
	fx.checkRule(row2, 0, cleanDiff)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fx.rw.onPhase = func(id int64, phase string) {
		if id == row1.ID && phase == "check" {
			cancel()
		}
	}
	_ = fx.runCtx(ctx, row1, row2) // the stop result is checked through the recorded events

	if n := len(fx.eventsOf("abandon", row1.ID)); n != 1 {
		t.Fatalf("Abandon(row1) calls = %d, want 1", n)
	}
	if n := len(fx.eventsOf("start", row2.ID)); n != 0 {
		t.Fatalf("row2 was started %d times, want 0 (stays QUEUED)", n)
	}
	if n := len(fx.eventsOf("finish", 0)); n != 0 {
		t.Fatalf("Finish calls = %d, want 0 on stop", n)
	}
	if n := len(fx.eventsOf("finish_target", 0)); n != 0 {
		t.Fatalf("FinishTarget calls = %d, want 0 on stop", n)
	}
	if n := len(fx.notify.ends); n != 0 {
		t.Fatalf("AuditEnd calls = %d, want 0 on stop", n)
	}
}

// TestVER111_NoRetiredWatch: retired FY folders are not watched any more (P13). A retired folder with
// content newer than fy_retired_at raises nothing, the source is not read for it, and the audit detail
// has no retired_changed key. (VER-112 and VER-113 tested the removed watch and are gone.)
func TestVER111_NoRetiredWatch(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	now := fx.now()
	fx.setSetting(store.KeyFYState("cloud", retiredFY), "retired")
	fx.setTime(store.KeyFYRetiredAt("cloud", retiredFY), now.AddDate(0, 0, -10))
	fx.src.newest[filepath.Join(fx.env.SourceDir, retiredFY)] = verify.TimeInfo{T: now.Add(-24 * time.Hour), Known: true}
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	if len(fx.notify.raises) != 0 || len(fx.src.newestCalls) != 0 {
		t.Fatalf("raises %+v, NewestTime calls %v, want none", fx.notify.raises, fx.src.newestCalls)
	}
	if _, ok := section(t, fx.finalOf(row.ID).Detail, "audit")["retired_changed"]; ok {
		t.Fatalf("detail.audit carries retired_changed, want none")
	}
}

// TestVER114_AuditEndOnce: two rows (VERIFIED, AUDIT_FAILED) give one AuditEnd with allOK=false after the last row.
func TestVER114_AuditEndOnce(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	row1 := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	row2 := fx.addAuditRow("cloud", auditFY, 2, fx.deadline(6*time.Hour))
	fx.checkRule(row1, 0, cleanDiff)
	fx.checkRule(row2, 1, "+ new.txt\n")
	fx.mustRun(row1, row2)

	if s := fx.finalOf(row1.ID).Status; s != "VERIFIED" {
		t.Fatalf("row1 status = %s, want VERIFIED", s)
	}
	if s := fx.finalOf(row2.ID).Status; s != "AUDIT_FAILED" {
		t.Fatalf("row2 status = %s, want AUDIT_FAILED", s)
	}
	want := []auditEndCall{{Target: "cloud", AllOK: false, LastRunID: row2.ID}}
	if len(fx.notify.ends) != 1 || fx.notify.ends[0] != want[0] {
		t.Fatalf("AuditEnd calls = %+v, want %+v", fx.notify.ends, want)
	}
}

// TestVER115_FirstUploadGuard: a target in first-upload state gets AUDIT_INCOMPLETE first_upload and no check.
func TestVER115_FirstUploadGuard(t *testing.T) {
	fx := newFixture(t, fixtureOpt{noCloudBaseline: true})
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status != "AUDIT_INCOMPLETE" || final.Fault != "AAM-AUD-02" {
		t.Fatalf("final = (%s, %s), want (AUDIT_INCOMPLETE, AAM-AUD-02)", final.Status, final.Fault)
	}
	if v := section(t, final.Detail, "audit")["verdict"]; v != "first_upload" {
		t.Fatalf("detail.audit.verdict = %v, want first_upload", v)
	}
	if n := len(fx.checksFor(row.ID)); n != 0 {
		t.Fatalf("check calls = %d, want 0", n)
	}
}

// R4: the last good backup had nothing to copy (a new year folder with only the product's note). The audit
// still runs the check (no shortcut), without the note; it compares nothing, so the row is SUCCESS with reason
// nothing_to_compare, never VERIFIED.
func TestAuditNothingToDoNeverVerified(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	fx.seedBackup("cloud", auditFY, backupSeed{status: "SUCCESS", statusReason: "nothing_to_do"})
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, "")
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status == "VERIFIED" {
		t.Fatalf("an audit that compared nothing ended VERIFIED")
	}
	if final.Status != "SUCCESS" || final.Reason != "nothing_to_compare" || final.Fault != "" {
		t.Fatalf("final = (%s, %s, %s), want (SUCCESS, nothing_to_compare, no fault)", final.Status, final.Reason, final.Fault)
	}
	calls := fx.checksFor(row.ID)
	if len(calls) != 1 {
		t.Fatalf("check calls = %d, want 1 (the check must run)", len(calls))
	}
	file := excludeFileOf(calls[0].Argv)
	if file == "" {
		t.Fatalf("check argv has no --exclude-from for the note: %v", calls[0].Argv)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "/README_FY.txt\n" {
		t.Fatalf("exclude file %q (%v), want the README_FY.txt rule", got, err)
	}
}

// R4: a check that lists nothing is not VERIFIED either.
func TestAuditEmptyListNotVerified(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, "")
	fx.mustRun(row)
	if got := fx.finalOf(row.ID).Status; got == "VERIFIED" {
		t.Fatalf("empty check ended VERIFIED")
	}
}

// TestVER116_ReadOnly: a full audit with every kind of entry calls only rclone check (no write commands).
func TestVER116_ReadOnly(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 1, "= a.txt\n+ new.txt\n- gone.txt\n* changed.txt\n")
	fx.mustRun(row)

	calls := testsupport.Calls(t, fx.callsPath)
	if len(calls) == 0 {
		t.Fatalf("no rclone calls recorded")
	}
	forbidden := map[string]bool{"sync": true, "copy": true, "move": true, "delete": true, "purge": true}
	for _, c := range calls {
		if len(c.Argv) == 0 || c.Argv[0] != "check" {
			t.Fatalf("call %v is not rclone check", c.Argv)
		}
		for _, a := range c.Argv {
			if forbidden[a] {
				t.Fatalf("call %v contains write verb %q", c.Argv, a)
			}
		}
	}
}

// TestVER117_WholeDriveNoWatch: whole_drive runs one pass with no retired-FY watch.
func TestVER117_WholeDriveNoWatch(t *testing.T) {
	fx := newFixture(t, fixtureOpt{sourceMode: "whole_drive"})
	now := fx.now()
	fx.setSetting(store.KeyFYState("cloud", retiredFY), "retired")
	fx.setTime(store.KeyFYRetiredAt("cloud", retiredFY), now.AddDate(0, 0, -10))
	fx.src.newest[filepath.Join(fx.env.SourceDir, retiredFY)] = verify.TimeInfo{T: now.Add(-time.Hour), Known: true}
	row := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 0, cleanDiff)
	fx.mustRun(row)

	if n := len(fx.checksFor(row.ID)); n != 1 {
		t.Fatalf("check calls = %d, want 1", n)
	}
	if len(fx.src.newestCalls) != 0 || len(fx.notify.raises) != 0 {
		t.Fatalf("watch ran in whole_drive: NewestTime calls %v, raises %+v", fx.src.newestCalls, fx.notify.raises)
	}
}

// TestINTVER001_RealRcloneDestOnlyFile runs the real rclone v1.76.0 (local to local) two-way: a file that
// exists only on the destination gives a '-' entry, which is never pending, so AUDIT_FAILED.
// Gated by AAM_TEST_RCLONE (path to rclone.exe v1.76.0). The '!' (unreadable file) case is covered in int_ver001_lock_windows_test.go (SPK-06 closed, D-240).
func TestINTVER001_RealRcloneDestOnlyFile(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("INT-VER-001 needs real rclone v1.76.0: set AAM_TEST_RCLONE to its rclone.exe path")
	}
	fx := newFixture(t, fixtureOpt{sourceMode: "whole_drive", exe: exe, stopGrace: time.Second})
	dst := t.TempDir()
	writeFile(t, filepath.Join(fx.env.SourceDir, "a.txt"), "same")
	writeFile(t, filepath.Join(dst, "a.txt"), "same")
	writeFile(t, filepath.Join(dst, "extra.txt"), "only on destination")
	fx.nas.remote = dst
	fx.nas.root = fx.env.SourceDir

	fx.seedBackup("nas", auditFY, goodSync) // healthy newest SYNC row: two-way check, so '-' is reported
	row := fx.addAuditRow("nas", auditFY, 1, fx.deadline(6*time.Hour))
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status != "AUDIT_FAILED" {
		t.Fatalf("final status = %s, want AUDIT_FAILED", final.Status)
	}
	audit := section(t, final.Detail, "audit")
	if audit["differences"] != float64(1) || audit["one_way"] != false {
		t.Fatalf("detail.audit = %v, want differences 1, one_way false", audit)
	}
}

// F-1: a stop that lands after the row started but before rclone starts must end the row ABANDONED, like a
// stop during the check. Before the fix the row stayed RUNNING until the next service start.
func TestF1_StopBeforeRcloneAbandons(t *testing.T) {
	t.Run("phase write fails on the cancelled context", func(t *testing.T) {
		fx := newFixture(t, fixtureOpt{stopGrace: 0})
		row1 := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		fx.rw.phaseCtxErr = true
		fx.rw.onPhase = func(id int64, phase string) {
			if id == row1.ID && phase == "check" {
				cancel()
			}
		}
		_ = fx.runCtx(ctx, row1)
		if n := len(fx.eventsOf("abandon", row1.ID)); n != 1 {
			t.Fatalf("Abandon(row1) calls = %d, want 1", n)
		}
		if n := len(fx.eventsOf("finish", 0)); n != 0 {
			t.Fatalf("Finish calls = %d, want 0 on stop", n)
		}
	})
	t.Run("prepare reports a fault because the stop cut it", func(t *testing.T) {
		fx := newFixture(t, fixtureOpt{stopGrace: 0})
		row1 := fx.addAuditRow("cloud", auditFY, 1, fx.deadline(6*time.Hour))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		fx.rw.prepare = func(store.Run, target.Target) (PrepareOutcome, error) {
			cancel()
			return PrepareOutcome{OK: false, Fault: "AAM-SYS-13"}, nil
		}
		_ = fx.runCtx(ctx, row1)
		if n := len(fx.eventsOf("abandon", row1.ID)); n != 1 {
			t.Fatalf("Abandon(row1) calls = %d, want 1", n)
		}
		if n := len(fx.eventsOf("finish", 0)); n != 0 {
			t.Fatalf("Finish calls = %d, want 0 on stop", n)
		}
	})
}
