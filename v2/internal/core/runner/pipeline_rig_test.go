package runner_test

// Test rig of the phase B run pipeline: a scriptable fake rclone that writes real-format JSON logs and
// --combined files, fake destinations, the real snapshot manager over winsys.FakeSnapshots with the real store
// ledger, a source view that maps the fake snapshot device path back to the source folder, and a flow trace
// checker with the product-independent rules of SIMULATION.md s3.2 (the harness's own checker is built with the
// sim tag).

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/audit"
	"aam/internal/core/runner"
	"aam/internal/core/snap"
	"aam/internal/core/target"
	"aam/internal/flowtrace"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/secrets"
	"aam/internal/source"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

// ---- log lines in rclone v1.76.0 format ----

func lnStats(transfers, errors, deletes int64) map[string]any {
	return map[string]any{"level": "notice", "msg": "stats", "stats": map[string]any{
		"transfers": transfers, "errors": errors, "deletes": deletes, "bytes": transfers * 10, "checks": 1, "fatalError": false}}
}
func lnCopied(p string) map[string]any {
	return map[string]any{"level": "info", "msg": "Copied (new)", "object": p, "objectType": "*local.Object"}
}
func lnLocked(p string) map[string]any {
	return map[string]any{"level": "error", "msg": "Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process.", "object": p, "objectType": "*local.Object"}
}
func lnDirDenied(p string) map[string]any {
	return map[string]any{"level": "error", "msg": "error reading source directory: Access is denied.", "object": p, "objectType": "*local.Dir"}
}
func lnNASDeleted(p string) map[string]any {
	return map[string]any{"level": "info", "msg": "Moved into backup dir", "object": p, "objectType": "*local.Object"}
}
func lnNotDeleting() map[string]any {
	return map[string]any{"level": "error", "msg": "not deleting files as there were IO errors"}
}

// ---- scriptable rclone ----

// pStep is one scripted rclone call.
type pStep struct {
	exit    int
	killed  string
	log     []map[string]any // written to <step>.rclone.jsonl
	diff    string           // written to the --combined file
	panic   bool
	hook    func() // runs before the result returns (cancel the run, drop the snapshot, ...)
	noStats bool
}

// pipeTool answers the guard steps like bdGuardTool (marker m1, 5 files at the destination) and plays the
// scripted steps; an unscripted sync is a clean copy of one file, an unscripted check is clean.
type pipeTool struct {
	mu     sync.Mutex
	guard  *stepFakeTool
	script map[string][]pStep
	calls  []rclone.Request
}

func newPipeTool() *pipeTool {
	return &pipeTool{guard: bdGuardTool(), script: map[string][]pStep{}}
}

func (p *pipeTool) on(step string, s ...pStep) *pipeTool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.script[step] = append(p.script[step], s...)
	return p
}

func (p *pipeTool) CheckVersion(context.Context, string) (string, string) { return "v1.76.1", "" }

func (p *pipeTool) steps(name string) []rclone.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []rclone.Request
	for _, c := range p.calls {
		if c.Step == name {
			out = append(out, c)
		}
	}
	return out
}

func (p *pipeTool) Run(ctx context.Context, req rclone.Request) (rclone.Result, error) {
	p.mu.Lock()
	p.calls = append(p.calls, req)
	var s *pStep
	if q := p.script[req.Step]; len(q) > 0 {
		s = &q[0]
		p.script[req.Step] = q[1:]
	}
	p.mu.Unlock()
	switch req.Step {
	case "probe", "marker_read", "marker_write", "size":
		if s == nil {
			return p.guard.Run(ctx, req)
		}
	}
	if s == nil {
		s = &pStep{}
		switch req.Step {
		case "transfer", "rerun", "live_retry":
			s.log = []map[string]any{lnCopied("doc.txt"), lnStats(1, 0, 0)}
		case "check":
			// As real rclone: "= <path>" for every file of the --files-from-raw list (the quick check passes only
			// when every copied file was compared, review R1-5).
			s.diff = "= doc.txt\n"
			if b, err := os.ReadFile(argAfter(req.Args, "--files-from-raw")); err == nil {
				var out strings.Builder
				for _, p := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
					if p != "" {
						out.WriteString("= " + p + "\n")
					}
				}
				if out.Len() > 0 {
					s.diff = out.String()
				}
			}
		case "full_check", "recheck":
			s.diff = "= doc.txt\n"
		}
	}
	if s.panic {
		panic("scripted rclone panic")
	}
	if len(s.log) > 0 {
		writeJSONLines(rclone.LogPath(req.RunDir, req.Step), s.log)
	}
	if s.diff != "" || req.Step == "check" || req.Step == "full_check" || req.Step == "recheck" {
		if f := argAfter(req.Args, "--combined"); f != "" {
			_ = os.WriteFile(f, []byte(s.diff), 0o600)
		}
	}
	if s.hook != nil {
		s.hook()
	}
	return rclone.Result{Step: req.Step, Exit: s.exit, Killed: s.killed, Argv: append([]string{"rclone"}, req.Args...)}, nil
}

func writeJSONLines(path string, lines []map[string]any) {
	var b strings.Builder
	for _, l := range lines {
		j, _ := json.Marshal(l)
		b.Write(j)
		b.WriteByte('\n')
	}
	_ = os.WriteFile(path, []byte(b.String()), 0o600)
}

func argAfter(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// ---- destinations ----

// pipeTarget is a destination: kind "cloud" (gcs) or "nas" (smb, with VersionsDir). root may be a local folder.
type pipeTarget struct {
	name, kind string
	root       string
	prepare    func(ctx context.Context) error
	purges     int
}

func (t *pipeTarget) Name() string { return t.name }
func (t *pipeTarget) Kind() string { return t.kind }
func (t *pipeTarget) Root() string { return t.root }
func (t *pipeTarget) Remote(p target.Pass) string {
	if p.FY == "" {
		return t.root
	}
	if t.kind == "cloud" {
		return t.root + "/" + p.Dir()
	}
	return t.root + `\` + p.Dir()
}
func (t *pipeTarget) Env() []string          { return nil }
func (t *pipeTarget) RedactValues() []string { return []string{"s3cr3t-key"} }
func (t *pipeTarget) Prepare(ctx context.Context, _ *slog.Logger, _ target.PrepareOptions) error {
	if t.prepare != nil {
		return t.prepare(ctx)
	}
	return nil
}
func (t *pipeTarget) FreeBytes(context.Context) (int64, error)          { return 1 << 40, nil }
func (t *pipeTarget) DestIsLocal(context.Context, string) (bool, error) { return false, nil }
func (t *pipeTarget) Finish(context.Context, target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{}, nil
}

// pipeNAS adds the NAS hooks: the night's `_versions` folder and the purge.
type pipeNAS struct{ pipeTarget }

func (t *pipeNAS) VersionsDir(fy string, at time.Time) string {
	stamp := at.UTC().Format("2006-01-02_150405")
	if fy != "" {
		stamp += "_" + fy
	}
	return t.root + `\_versions\` + stamp
}
func (t *pipeNAS) PurgeVersions(context.Context) error { t.purges++; return nil }

// ---- the source view of a fake snapshot ----

// deviceFS reads the fake snapshot device path as the source folder (the fake snapshot holds the same files).
type deviceFS struct{ mount string }

func (d deviceFS) real(p string) string {
	const pre = `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy`
	if !strings.HasPrefix(p, pre) {
		return p
	}
	rest := p[len(pre):]
	if i := strings.Index(rest, `\`); i >= 0 {
		return d.mount + rest[i+1:]
	}
	return d.mount
}
func (d deviceFS) FirstRegularFile(ctx context.Context, root string, ignore []string) (source.WalkResult, error) {
	return source.FirstRegularFile(ctx, d.real(root), ignore)
}
func (d deviceFS) Mtimes(root string, rel []string) map[string]source.Mtime {
	return source.Mtimes(d.real(root), rel)
}
func (d deviceFS) ListDirs(root string) ([]string, error) { return source.ListDirs(d.real(root)) }

// ---- the rig ----

type pipeOpts struct {
	mode       string   // "fy" (default) or "whole_drive"
	years      []string // fy mode year folders
	targets    []target.Target
	noSnap     bool // no snapshot manager
	createErrs []error
	probe      func(root, rel string, folder bool) (bool, string)
	checkNight bool
	nightRule  func(target string, scheduledFor time.Time) bool // overrides checkNight
	clockOK    bool                                             // a clock checker that confirms the clock
	clock      *clockcheck.Checker
	notify     runner.Notifier
	snapshots  runner.Snapshotter // overrides the fake manager
	tool       runner.RcloneRunner
	realNotify bool                                                                                    // the real notify.Notifier over the run's store (mail sends are counted, never made)
	flag       func() string                                                                           // runner.Deps.FlagPurpose (maintenance.flag purpose)
	source     runner.SourceFS                                                                         // overrides the device-mapped source view
	traceWrap  func(now func() time.Time) func() time.Time                                             // wraps the flow trace's clock (a hook at each record)
	log        *slog.Logger // runner.Deps.Log (nil: discarded)
	audit      func(env *tempenv.Env, cfg *config.Config, targets map[string]target.Target) *audit.Job // the real audit driver (weekly_audit rows)
}

type pipeRig struct {
	t     *testing.T
	r     *runner.Runner
	env   *tempenv.Env
	tool  *pipeTool
	vss   *winsys.FakeSnapshots
	mgr   *snap.Manager
	cfg   *config.Config
	src   string
	trace string
	ntf   *notify.Notifier
	sends *int
	mails *[]mail.Mail // the mails the real notifier sent (realNotify)
}

type nopEventLog struct{}

func (nopEventLog) Info(int, string) error    { return nil }
func (nopEventLog) Warning(int, string) error { return nil }
func (nopEventLog) Error(int, string) error   { return nil }

const pipeVol = `\\?\Volume{11111111-2222-3333-4444-555555555555}\`

func newPipeRig(t *testing.T, o pipeOpts) *pipeRig {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: bdT0})
	if o.mode == "" {
		o.mode = "fy"
	}
	if o.years == nil && o.mode == "fy" {
		o.years = []string{"FY26-27"}
	}
	src := bdSource(t, o.years...)
	cfg := config.Default()
	cfg.Source.Mode = o.mode
	cfg.Source.Path = src
	cfg.Guards.MaxDeleteFiles = 100
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 2
	if o.targets == nil {
		o.targets = []target.Target{&pipeTarget{name: "cloud", kind: "cloud", root: "aam_gcs:bucket"}}
	}
	targets := map[string]target.Target{}
	for _, tg := range o.targets {
		targets[tg.Name()] = tg
		if err := env.DB.SetSetting(context.Background(), store.KeyAdoptedMarkerID(tg.Name()), "m1"); err != nil {
			t.Fatal(err)
		}
	}
	tool := newPipeTool()
	mount := filepath.VolumeName(src) + `\`
	vss := &winsys.FakeSnapshots{
		Volumes:    map[string]winsys.VolumeInfo{src: {SourcePath: src, RealPath: src, Mount: mount, GUIDPath: pipeVol, Serial: 0x1234ABCD, FileSystem: "NTFS", DriveType: "fixed"}},
		CreateErrs: o.createErrs,
		Now:        env.Clock.Now,
	}
	mgr := &snap.Manager{VSS: vss, Ledger: env.DB, Now: env.Clock.Now, Sleep: func(context.Context, time.Duration) error { return nil }}
	traceDir := filepath.Join(env.Paths.Root, "trace")
	traceNow := env.Clock.Now
	if o.traceWrap != nil {
		traceNow = o.traceWrap(traceNow)
	}
	var rt runner.RcloneRunner = tool
	if o.tool != nil {
		rt = o.tool
	}
	ntf := o.notify
	var real *notify.Notifier
	sends := new(int)
	mails := new([]mail.Mail)
	if o.realNotify {
		cfg.Notifications.Alerts = []string{"alerts@example.test"}
		real = notify.New(notify.Deps{
			DB:      env.DB,
			Config:  func() *config.Config { return &cfg },
			Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil },
			Send: func(_ context.Context, _ mail.Settings, _ string, m mail.Mail) mail.Result {
				*sends++
				*mails = append(*mails, m)
				return mail.Result{Outcome: mail.SENT, Attempts: 1}
			},
			EventLog: nopEventLog{},
			Protect:  func(b []byte) ([]byte, error) { return b, nil },
			Paths:    env.Paths,
			Now:      env.Clock.Now,
		})
		ntf = real
	}
	if ntf == nil {
		ntf = &fakeNotifier{}
	}
	d := runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        env.DB,
		Tool:         rt,
		Targets:      targets,
		Notify:       ntf,
		Config:       func() *config.Config { return &cfg },
		Paths:        env.Paths,
		Now:          env.Clock.Now,
		Sleep:        env.Clock.Sleep,
		BootID:       "boot1",
		PID:          1,
		EnableGuards: true,
		Source:       deviceFS{mount: mount},
		Trace:        flowtrace.New(traceDir, "boot1", traceNow, nil),
		ProbeSource:  o.probe,
		FlagPurpose:  o.flag,
		Log:          o.log,
	}
	if o.source != nil {
		d.Source = o.source
	}
	if o.audit != nil {
		d.Audit = o.audit(env, &cfg, targets)
	}
	switch {
	case o.snapshots != nil:
		d.Snapshots = o.snapshots
	case !o.noSnap:
		d.Snapshots = runner.SnapManager(mgr)
	}
	if o.checkNight {
		d.CheckNight = func(string, time.Time) bool { return true }
	}
	if o.nightRule != nil {
		d.CheckNight = o.nightRule
	}
	if o.clockOK {
		d.Clock = fcChecker(t, bdT0)
	}
	if o.clock != nil {
		d.Clock = o.clock
	}
	if d.ProbeSource == nil {
		// The default probe reads the device path; map it like the source view.
		dfs := deviceFS{mount: mount}
		d.ProbeSource = func(root, rel string, folder bool) (bool, string) {
			return source.ProbeReadable(dfs.real(root), rel, folder)
		}
	}
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	return &pipeRig{t: t, r: r, env: env, tool: tool, vss: vss, mgr: mgr, cfg: &cfg, src: src, trace: traceDir, ntf: real, sends: sends, mails: mails}
}

// occurrence writes one QUEUED occurrence of target with one row per year (or one whole-mode row).
func (g *pipeRig) occurrence(targetName string, deadline *time.Time) []store.Run {
	g.t.Helper()
	ctx := context.Background()
	var passes []runner.PassSpec
	if g.cfg.Source.Mode == "fy" {
		for i, y := range strings.Fields(strings.Join(yearsOf(g.src), " ")) {
			passes = append(passes, runner.PassSpec{FY: y, Order: i + 1})
		}
	} else {
		passes = []runner.PassSpec{{FY: "", Order: 0}}
	}
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: targetName, ScheduledFor: bdT0, Trigger: "scheduled",
			Passes: passes, DeadlineAt: deadline, EnqueuedAt: bdT0})
		return err
	}); err != nil {
		g.t.Fatalf("WriteOccurrence: %v", err)
	}
	var rows []store.Run
	for _, id := range res.RowIDs {
		rows = append(rows, g.row(id))
	}
	return rows
}

func yearsOf(src string) []string {
	ents, _ := os.ReadDir(src)
	var out []string
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), "FY") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func (g *pipeRig) row(id int64) store.Run {
	g.t.Helper()
	r, err := g.env.DB.GetRun(context.Background(), id)
	if err != nil {
		g.t.Fatalf("GetRun %d: %v", id, err)
	}
	return r
}

func (g *pipeRig) detail(id int64) map[string]any {
	g.t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal([]byte(g.row(id).DetailJSON), &m); err != nil {
		g.t.Fatalf("detail of %d: %v", id, err)
	}
	return m
}

func (g *pipeRig) run(ctx context.Context, first store.Run) { g.r.ExecuteRowForTest(ctx, first) }

func (g *pipeRig) wantStatus(id int64, st, reason, fault string) {
	g.t.Helper()
	r := g.row(id)
	gotR, gotF := deref(r.StatusReason), deref(r.FaultCode)
	if r.Status != st || (reason != "*" && gotR != reason) || (fault != "*" && gotF != fault) {
		g.t.Fatalf("row %d (%s) = %s/%s/%s, want %s/%s/%s; detail %s", id, r.FY, r.Status, gotR, gotF, st, reason, fault, r.DetailJSON)
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ledgerOpen returns the snapshot ledger rows still creating or active.
func (g *pipeRig) ledgerOpen() []store.SnapshotRow {
	g.t.Helper()
	rows, err := g.env.DB.OpenSnapshots(context.Background())
	if err != nil {
		g.t.Fatal(err)
	}
	return rows
}

func (g *pipeRig) wantNoSnapshotLeft() {
	g.t.Helper()
	if l := g.vss.Listed(); len(l) != 0 {
		g.t.Fatalf("snapshots still listed by the fake Windows: %v", l)
	}
	if o := g.ledgerOpen(); len(o) != 0 {
		g.t.Fatalf("ledger rows still open: %+v", o)
	}
}

// ---- trace ----

type tRec struct {
	Seq     int64           `json:"seq"`
	Boot    string          `json:"boot"`
	Step    string          `json:"step"`
	Edge    string          `json:"edge"`
	Run     int64           `json:"run"`
	Occ     string          `json:"occ"`
	Target  string          `json:"target"`
	FY      string          `json:"fy"`
	Outcome string          `json:"outcome"`
	Reason  string          `json:"reason"`
	Data    json.RawMessage `json:"data"`
	TS      string          `json:"ts"`
}

func (g *pipeRig) traceRecs() []tRec {
	g.t.Helper()
	ents, err := os.ReadDir(g.trace)
	if err != nil {
		g.t.Fatalf("trace folder: %v", err)
	}
	var out []tRec
	for _, e := range ents {
		f, err := os.Open(filepath.Join(g.trace, e.Name()))
		if err != nil {
			g.t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			var r tRec
			if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
				g.t.Fatalf("trace line %q: %v", sc.Text(), err)
			}
			out = append(out, r)
		}
		f.Close()
	}
	return out
}

// find returns the end records of step (in order).
func ends(recs []tRec, step string) []tRec {
	var out []tRec
	for _, r := range recs {
		if r.Step == step && r.Edge == "end" {
			out = append(out, r)
		}
	}
	return out
}

func starts(recs []tRec, step string) int {
	n := 0
	for _, r := range recs {
		if r.Step == step && r.Edge == "start" {
			n++
		}
	}
	return n
}

var traceSteps = []string{"S0", "S1", "S2", "S3", "S4", "S5", "S6", "S7", "S7a", "S7b", "S7c", "S7d", "S7e", "S7f", "S8", "S9", "S10"}

func stepIx(s string) int {
	for i, x := range traceSteps {
		if x == s {
			return i
		}
	}
	return -1
}

// checkTrace applies the product-independent rules of SIMULATION.md s3.2 (as internal/sim/trace does): fields,
// rising seq, a reason on every non-ok end, every end after its start, step order per run with a new pass at S6
// or S7 and repeated S7e, the S1..S6 chain before later steps unless an end stopped the flow, one rerun per pass.
func checkTrace(t *testing.T, recs []tRec) {
	t.Helper()
	if len(recs) == 0 {
		t.Fatal("no trace records")
	}
	lastSeq := map[string]int64{}
	for _, r := range recs {
		last := lastSeq[r.Boot]
		if r.Seq <= last || r.Boot == "" || r.TS == "" || stepIx(r.Step) < 0 || (r.Edge != "start" && r.Edge != "end") {
			t.Fatalf("bad record %+v (prev seq %d)", r, last)
		}
		lastSeq[r.Boot] = r.Seq
		if r.Edge == "start" && r.Outcome != "" {
			t.Fatalf("start with outcome: %+v", r)
		}
		if r.Edge == "end" {
			switch r.Outcome {
			case "ok":
			case "skip", "block", "fail", "stop":
				if r.Reason == "" {
					t.Fatalf("%s ended %s without a reason", r.Step, r.Outcome)
				}
			default:
				t.Fatalf("%s end outcome %q", r.Step, r.Outcome)
			}
		}
	}
	groups := map[string][]tRec{}
	for _, r := range recs {
		groups[r.Boot+"|"+r.Occ] = append(groups[r.Boot+"|"+r.Occ], r)
	}
	for occ, g := range groups {
		open := map[string]int{}
		var prev string
		seen := map[string]bool{}
		stopped := false
		reruns := 0
		for _, r := range g {
			k := r.Step + "|" + r.FY + "|" + r.Target
			if r.Edge == "end" {
				if open[k] == 0 {
					t.Fatalf("occ %s: %s end without start", occ, r.Step)
				}
				open[k]--
				if r.Outcome != "ok" {
					stopped = true
				}
				continue
			}
			open[k]++
			if r.Step == "S1" {
				// A new run of the same occurrence (a run paused by the clock and picked again, a transport retry):
				// the step order starts again.
				prev, seen, stopped = "", map[string]bool{}, false
			}
			if r.Step == "S7" {
				reruns = 0
			}
			if r.Step == "S7c" {
				reruns++
				if reruns > 1 {
					t.Fatalf("occ %s: a second rerun in one pass", occ)
				}
			}
			if prev != "" {
				pi, ix := stepIx(prev), stepIx(r.Step)
				newPass := (r.Step == "S7" || r.Step == "S6") && pi >= stepIx("S7") && pi <= stepIx("S7f")
				again := r.Step == "S7e" && prev == "S7e"
				if (ix < pi && !newPass) || (ix == pi && !again && !newPass) {
					t.Fatalf("occ %s: %s started after %s", occ, r.Step, prev)
				}
			}
			if !stopped && stepIx(r.Step) > stepIx("S1") && !strings.HasSuffix(occ, "|startup") {
				for _, c := range []string{"S1", "S2", "S3", "S4", "S5", "S6"} {
					if stepIx(c) < stepIx(r.Step) && !seen[c] {
						t.Fatalf("occ %s: %s reached but %s never started", occ, r.Step, c)
					}
				}
			}
			seen[r.Step] = true
			prev = r.Step
		}
		for k, n := range open {
			if n != 0 {
				t.Fatalf("occ %s: %s left open", occ, k)
			}
		}
	}
}

func dataOf(r tRec) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal(r.Data, &m)
	return m
}

func fmtRecs(recs []tRec) string {
	var b strings.Builder
	for _, r := range recs {
		fmt.Fprintf(&b, "%s %s %s %s %s\n", r.Step, r.Edge, r.FY, r.Outcome, r.Reason)
	}
	return b.String()
}
