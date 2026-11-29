package app

// E2E rows 155, 156, 157 of docs/v2-lean/plan/04_FLOWS.md (F-AUDIT and NAS wake/shutdown).
//
// Rig (all real composition except the fakes named here):
//   - compose(...) with composeSeams{nas: nas.Deps{...}}: the real nas target, the real runner
//     (Runner.Enqueue for the backup passes, Runner.Run for the workers), the real audit job.
//   - FR: fakerclone (c20cInstallFakeRclone), scripted per test.
//   - FW: fakewin for WNet, the system tool runner (shutdown.exe) and disk free.
//   - NAS power state: a test-local model (e2eCNAS). Port 445 answers only while the model is awake;
//     the first magic packet wakes it, the shutdown tool puts it to sleep. Nothing dials a network.
//   - FC: tempenv fake clock for the DB and the NAS, m4Clock for the clock checker.
//   - SS: smtpsink with the c20c mail sender.
//
// The machine running these tests is never shut down: shutdown.exe only runs through fakewin
// (ScriptTool), and no test ever calls a real network, share or UDP socket.

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/nas"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/fakewin"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

const (
	e2eCNASPath   = `\\nas-test.invalid\b\Data`
	e2eCNASHost   = "nas-test.invalid"
	e2eCWOLMAC    = "00:11:22:aa:bb:cc"
	e2eCWOLBcast  = "192.168.1.255"
	e2eCNASPass   = "Nas-Pw-5530"
	e2eCFYPrev    = "FY25-26"
	e2eCFYCur     = "FY26-27"
	e2eCRunBudget = 20 * time.Second
)

// e2eCEnv is a tempenv with the SMTP and NAS passwords in the secrets store and the two FY folders
// (current and previous) in the source tree, so the fy mode passes find their folders.
func e2eCEnv(t *testing.T) *tempenv.Env {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Secrets: map[string]string{
		secrets.NameSMTPPassword: c20cSMTPPass,
		secrets.NameNASPassword:  e2eCNASPass,
	}})
	for _, fyName := range []string{e2eCFYCur, e2eCFYPrev} {
		dir := filepath.Join(env.SourceDir, fyName)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
			t.Fatalf("write %s: %v", fyName, err)
		}
	}
	return env
}

// e2eCConfig is c20cConfig with source.mode fy and a [nas] section with WoL and shutdown on.
func e2eCConfig(env *tempenv.Env, sink *smtpsink.Sink) *config.Config {
	cfg := c20cConfig(env, sink)
	cfg.Source.Mode = "fy"
	cfg.NAS = &config.NAS{
		Path:                  e2eCNASPath,
		Username:              "svc-aam",
		Schedule:              "daily 01:00",
		MaxHours:              6,
		VersionsRetentionDays: 90,
		ShutdownAfterBackup:   true,
		WOL:                   config.WOL{Enabled: true, MAC: e2eCWOLMAC, Broadcast: e2eCWOLBcast},
	}
	return cfg
}

// e2eCNAS is the NAS power model. It is awake from the first magic packet until the shutdown tool
// runs. It records every datagram and every shutdown call, and what the backup rows looked like
// at the moment of each shutdown.
type e2eCNAS struct {
	fw *fakewin.FW
	db *store.DB

	mu        sync.Mutex
	awake     bool
	udpAddrs  []string
	udpBodies [][]byte
	shutdowns int
	openAtOff []int // number of QUEUED or RUNNING backup rows of the occurrence at each shutdown
	occ       time.Time
}

// dial answers port 445 only while the model is awake.
func (n *e2eCNAS) dial(context.Context, string, string) (net.Conn, error) {
	n.mu.Lock()
	up := n.awake
	n.mu.Unlock()
	if !up {
		return nil, errors.New("connection refused")
	}
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

// sendUDP records one datagram and wakes the model.
func (n *e2eCNAS) sendUDP(addr string, payload []byte) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.udpAddrs = append(n.udpAddrs, addr)
	n.udpBodies = append(n.udpBodies, append([]byte(nil), payload...))
	n.awake = true
	return nil
}

// runTool forwards to fakewin. A shutdown call also puts the model to sleep and records the open
// backup rows of the occurrence at that moment.
func (n *e2eCNAS) runTool(ctx context.Context, name string, args []string, limit time.Duration) winsys.ToolResult {
	if name == "shutdown" {
		open := 0
		n.mu.Lock()
		occ := n.occ
		n.mu.Unlock()
		if !occ.IsZero() {
			rows, err := n.db.RowsForOccurrence(context.Background(), "backup", "nas", occ)
			if err == nil {
				for _, r := range rows {
					if r.Status == string(status.Queued) || r.Status == string(status.Running) {
						open++
					}
				}
			}
		}
		n.mu.Lock()
		n.shutdowns++
		n.openAtOff = append(n.openAtOff, open)
		n.awake = false
		n.mu.Unlock()
	}
	return n.fw.RunSystemTool(ctx, name, args, limit)
}

// e2eCDeps is the nas.Deps of the rig: the NAS model for the network and power seams, fakewin for
// WNet, the tool runner and disk free. Sleep is a no-op so the wake and verify loops never wait.
// Now, Settings, Secrets, ClockResult and Log come from the app (fake clock, db, secrets store).
func e2eCDeps(n *e2eCNAS, fw *fakewin.FW) nas.Deps {
	return nas.Deps{
		Sleep:      func(context.Context, time.Duration) error { return nil },
		Dial:       n.dial,
		SendUDP:    n.sendUDP,
		WNet:       fw,
		DiskFree:   func(string) (int64, error) { return 1 << 40, nil },
		RunTool:    n.runTool,
		LocalAddrs: func() ([]net.IP, string, error) { return []net.IP{net.ParseIP("10.0.0.9")}, "aam-test-host", nil },
		LookupIP:   func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("10.0.0.5")}, nil },
	}
}

// e2eCRunUntil runs the composed runner workers until cond holds, and fails after e2eCRunBudget.
func e2eCRunUntil(t *testing.T, env *tempenv.Env, a *App, cond func() bool, what string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = a.Runner.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	deadline := time.After(e2eCRunBudget)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !cond() {
		select {
		case <-deadline:
			e2eCDumpRuns(t, env)
			t.Fatalf("%s: not reached within %s", what, e2eCRunBudget)
		case <-tick.C:
		}
	}
}

// e2eCRowsTerminal reports whether every row id has left QUEUED and RUNNING.
func e2eCRowsTerminal(t *testing.T, env *tempenv.Env, ids []int64) bool {
	t.Helper()
	for _, id := range ids {
		row, err := env.DB.GetRun(context.Background(), id)
		if err != nil {
			t.Fatalf("GetRun(%d): %v", id, err)
		}
		if row.Status == string(status.Queued) || row.Status == string(status.Running) {
			return false
		}
	}
	return true
}

// e2eCGetRows returns the rows of ids, sorted by pass order.
func e2eCGetRows(t *testing.T, env *tempenv.Env, ids []int64) []store.Run {
	t.Helper()
	var out []store.Run
	for _, id := range ids {
		row, err := env.DB.GetRun(context.Background(), id)
		if err != nil {
			t.Fatalf("GetRun(%d): %v", id, err)
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PassOrder < out[j].PassOrder })
	return out
}

// e2eCCompose composes the app with the NAS model seams and the c20c mail sender.
func e2eCCompose(t *testing.T, env *tempenv.Env, cfg *config.Config, sink *smtpsink.Sink, deps nas.Deps, nowFn func() time.Time) *App {
	t.Helper()
	var hits atomic.Int64
	a, err := compose(env.Paths, cfg, env.Secrets, nil, env.DB, nowFn, c20cEventLog{},
		composeSeams{clock: m4Clock(t, env, 0, &hits), mailSend: c20cMailSend(sink), nas: deps, diskFree: diskfree.Fake})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	return a
}

// e2eCMarkerID is the marker id the NAS already carries (a steady-state target: the marker was
// adopted by an earlier run, so the target guard reads it and nothing is written).
const e2eCMarkerID = "0123456789abcdef0123456789abcdef"

// e2eCRclonePass is the fakerclone script of a clean night on an adopted target: version, lsjson
// shows the marker and one data entry, cat returns the marker, and every other command exits 0.
func e2eCRclonePass(t *testing.T) []testsupport.Rule {
	t.Helper()
	listing := `[{"Name":"` + target.MarkerName + `","IsDir":false,"Size":40},{"Name":"a.txt","IsDir":false,"Size":1}]`
	return []testsupport.Rule{
		{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n"},
		{Cmd: "lsjson", Exit: 0, Stdout: listing},
		{Cmd: "cat", Exit: 0, Stdout: e2eCMarkerJSON(t)},
		{Cmd: "size", Exit: 0, Stdout: `{"count":10,"bytes":1000}`},
		// The real transfer (the dry run has no --max-delete): exit 0 with a stats line, no changes.
		{Cmd: "sync", ArgsContain: []string{"--max-delete"}, Exit: 0, Log: []map[string]any{
			{"time": "2026-11-28T18:00:02+05:30", "level": "notice", "msg": "Transferred",
				"stats": map[string]any{"bytes": 0, "transfers": 0, "errors": 0}},
		}},
		{Exit: 0},
	}
}

// TestE2E_155_OneNASWakeOneShutdown: a fy mode backup with two passes (current FY and previous FY
// while it is active) on the NAS. The NAS is asleep at the first pass, so the first pass wakes it
// with one wake sequence: three identical magic packets to the directed broadcast (nas spec s6.3,
// wakePackets). The second pass finds the NAS up and sends nothing. shutdown.exe runs exactly once,
// after the last pass row is terminal, and the NAS is powered off through the fake tool only.
func TestE2E_155_OneNASWakeOneShutdown(t *testing.T) {
	env := e2eCEnv(t)
	sink := c20cSink(t)
	cfg := e2eCConfig(env, sink)
	c20cInstallFakeRclone(t, env, e2eCRclonePass(t))

	fw := fakewin.New(t, nil)
	fw.ScriptTool("shutdown", winsys.ToolResult{Exit: 0})
	n := &e2eCNAS{fw: fw, db: env.DB}
	a := e2eCCompose(t, env, cfg, sink, e2eCDeps(n, fw), env.Clock.Now)
	e2eCSeedAdopted(t, env, "nas", e2eCMarkerID)
	e2eCSeedGoodBackup(t, env, "nas", e2eCFYCur)
	e2eCSeedGoodBackup(t, env, "nas", e2eCFYPrev)

	res, err := a.Runner.Enqueue(context.Background(), runner.ManualRequest{Job: "backup", Target: "nas", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	var ids []int64
	for _, r := range res {
		ids = append(ids, r.RowIDs...)
	}
	if len(ids) != 2 {
		t.Fatalf("Enqueue made %d rows, want 2 fy passes (current and previous)", len(ids))
	}
	n.mu.Lock()
	n.occ = e2eCGetRows(t, env, ids)[0].ScheduledFor
	n.mu.Unlock()

	e2eCRunUntil(t, env, a, func() bool {
		n.mu.Lock()
		off := n.shutdowns
		n.mu.Unlock()
		return off >= 1 && e2eCRowsTerminal(t, env, ids)
	}, "both passes terminal and the NAS shut down")

	rows := e2eCGetRows(t, env, ids)
	if rows[0].FY != e2eCFYCur || rows[0].PassOrder != 0 || rows[1].FY != e2eCFYPrev || rows[1].PassOrder != 1 {
		t.Fatalf("pass set = (%s,%d) (%s,%d), want (%s,0) (%s,1)", rows[0].FY, rows[0].PassOrder, rows[1].FY, rows[1].PassOrder, e2eCFYCur, e2eCFYPrev)
	}
	for _, r := range rows {
		if r.Status != string(status.Success) {
			t.Errorf("pass %d (%s) status = %s fault=%v, want SUCCESS", r.PassOrder, r.FY, r.Status, r.FaultCode)
		}
	}

	// One wake = wakePackets (3) identical datagrams to the directed broadcast, nothing else.
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.udpAddrs) != 3 {
		t.Fatalf("datagrams sent = %d, want 3 (one wake sequence of identical magic packets)", len(n.udpAddrs))
	}
	want, err := nas.MagicPacket(e2eCWOLMAC)
	if err != nil {
		t.Fatal(err)
	}
	for i := range n.udpAddrs {
		if n.udpAddrs[i] != e2eCWOLBcast+":9" || string(n.udpBodies[i]) != string(want) {
			t.Errorf("datagram %d to %q, want the magic packet to %s:9", i, n.udpAddrs[i], e2eCWOLBcast)
		}
	}

	if n.shutdowns != 1 {
		t.Fatalf("shutdown calls = %d, want exactly 1", n.shutdowns)
	}
	if n.openAtOff[0] != 0 {
		t.Errorf("shutdown ran while %d backup rows of the occurrence were still open; want 0 (after the last pass)", n.openAtOff[0])
	}
	if tools := fw.Calls("Tool"); len(tools) != 1 || !strings.Contains(strings.Join(tools[0].Args, " "), e2eCNASHost) {
		t.Errorf("tool calls %+v: want one shutdown naming the NAS host %s", tools, e2eCNASHost)
	}
}

// e2eCDumpRuns logs every run row (diagnostics for a stuck wait).
func e2eCDumpRuns(t *testing.T, env *tempenv.Env) {
	t.Helper()
	rows, err := env.DB.ListRuns(context.Background(), store.RunFilter{Limit: 50})
	if err != nil {
		t.Logf("ListRuns: %v", err)
		return
	}
	for _, r := range rows {
		reason := ""
		if r.StatusReason != nil {
			reason = *r.StatusReason
		}
		fault := ""
		if r.FaultCode != nil {
			fault = *r.FaultCode
		}
		t.Logf("row %d job=%s target=%s fy=%s pass=%d status=%s reason=%q fault=%q detail=%s", r.ID, r.Job, r.Target, r.FY, r.PassOrder, r.Status, reason, fault, r.DetailJSON)
	}
}

// e2eCSeedAdopted records that target already adopted the marker id (the steady state after the
// first night). The target guard then matches the marker on the share against the adopted id.
func e2eCSeedAdopted(t *testing.T, env *tempenv.Env, targetName, id string) {
	t.Helper()
	if err := env.DB.SetSetting(context.Background(), store.KeyAdoptedMarkerID(targetName), id); err != nil {
		t.Fatalf("seed adopted_marker_id: %v", err)
	}
}

// e2eCRunAudit enqueues one weekly_audit occurrence for target nas and waits until its rows are
// terminal. It returns the row ids.
func e2eCRunAudit(t *testing.T, env *tempenv.Env, a *App) []int64 {
	t.Helper()
	res, err := a.Runner.Enqueue(context.Background(), runner.ManualRequest{Job: "weekly_audit", Target: "nas", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("Enqueue weekly_audit: %v", err)
	}
	var ids []int64
	for _, r := range res {
		ids = append(ids, r.RowIDs...)
	}
	if len(ids) == 0 {
		t.Fatalf("Enqueue weekly_audit made no rows (result %+v)", res)
	}
	e2eCRunUntil(t, env, a, func() bool { return e2eCRowsTerminal(t, env, ids) }, "audit rows terminal")
	return ids
}

// e2eCMailsWith counts the sink mails whose body contains needle.
func e2eCMailsWith(sink *smtpsink.Sink, needle string) int {
	n := 0
	for _, m := range sink.Mails() {
		if strings.Contains(string(m.Data), needle) {
			n++
		}
	}
	return n
}

// TestE2E_156_RetiredFYWatch: FY25-26 is retired at T on the NAS. A file in it is touched at T+1 d.
// Two audits raise one WARNING AAM-FY-02 mail (the second audit finds the incident open and does not
// mail again). extend_final on that FY closes the incident and sends no RESOLVED mail.
func TestE2E_156_RetiredFYWatch(t *testing.T) {
	env := e2eCEnv(t)
	sink := c20cSink(t)
	cfg := e2eCConfig(env, sink)
	c20cInstallFakeRclone(t, env, e2eCRclonePass(t))

	fw := fakewin.New(t, nil)
	fw.ScriptTool("shutdown", winsys.ToolResult{Exit: 0})
	n := &e2eCNAS{fw: fw, db: env.DB, awake: true}
	a := e2eCCompose(t, env, cfg, sink, e2eCDeps(n, fw), env.Clock.Now)
	e2eCSeedAdopted(t, env, "nas", e2eCMarkerID)
	e2eCSeedGoodBackup(t, env, "nas", e2eCFYCur)
	e2eCSeedGoodBackup(t, env, "nas", e2eCFYPrev)

	ctx := context.Background()
	retiredAt := time.Date(2026, time.November, 27, 12, 0, 0, 0, buildinfo.IST())
	if err := env.DB.SetSetting(ctx, store.KeyFYState("nas", e2eCFYPrev), "retired"); err != nil {
		t.Fatal(err)
	}
	if err := env.DB.SetSetting(ctx, store.KeyFYRetiredAt("nas", e2eCFYPrev), buildinfo.TS(retiredAt)); err != nil {
		t.Fatal(err)
	}
	touched := retiredAt.Add(24 * time.Hour)
	file := filepath.Join(env.SourceDir, e2eCFYPrev, "a.txt")
	if err := os.Chtimes(file, touched, touched); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(env.SourceDir, e2eCFYPrev), touched, touched); err != nil {
		t.Fatal(err)
	}

	e2eCRunAudit(t, env, a)
	if got := e2eCMailsWith(sink, "[AAM WARNING] Firm - A retired financial-year folder changed"); got != 1 {
		t.Fatalf("after audit 1: %d FY-02 WARNING mails, want 1", got)
	}
	e2eCRunAudit(t, env, a)
	if got := e2eCMailsWith(sink, "[AAM WARNING] Firm - A retired financial-year folder changed"); got != 1 {
		t.Fatalf("after audit 2: %d FY-02 WARNING mails, want still 1 (open incident is not re-mailed)", got)
	}
	before := len(sink.Mails())

	key := notify.IncidentKey("retired_changed", "nas", e2eCFYPrev, "AAM-FY-02", "")
	inc, err := env.DB.GetIncident(ctx, key)
	if err != nil || inc == nil || inc.ClosedAt != nil {
		t.Fatalf("incident %s before extend_final: %+v err=%v, want open", key, inc, err)
	}

	if _, err := a.Runner.ApplyDecision(ctx, runner.DecisionRequest{Kind: runner.KindExtendFinal, Target: "nas", FY: e2eCFYPrev, Actor: "cli:test"}); err != nil {
		t.Fatalf("extend_final: %v", err)
	}
	inc, err = env.DB.GetIncident(ctx, key)
	if err != nil || inc == nil || inc.ClosedAt == nil {
		t.Fatalf("incident %s after extend_final: %+v err=%v, want closed", key, inc, err)
	}
	if got := len(sink.Mails()); got != before {
		t.Errorf("extend_final sent %d mails, want none", got-before)
	}
	if got := e2eCMailsWith(sink, "[AAM RESOLVED]"); got != 0 {
		t.Errorf("%d RESOLVED mails, want none", got)
	}
}

// TestE2E_157_AuditBudget: a weekly_audit occurrence with two passes and a short deadline. The clock
// the runner and the audit read runs 60 times faster than the wall clock, so the 90 s budget of the
// occurrence passes in about 1.5 s of real time. Pass 1's rclone check sleeps past the deadline
// (fakerclone sleep_ms); pass 2 starts with no budget left and ends MISSED with reason budget.
// Pass 1 starts with 90 s left, above audit.BudgetMinRemaining (60 s), so its check is allowed to run.
func TestE2E_157_AuditBudget(t *testing.T) {
	env := e2eCEnv(t)
	sink := c20cSink(t)
	cfg := e2eCConfig(env, sink)
	c20cInstallFakeRclone(t, env, []testsupport.Rule{
		{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n"},
		{Cmd: "lsjson", Exit: 0, Stdout: `[{"Name":"` + target.MarkerName + `","IsDir":false,"Size":40},{"Name":"a.txt","IsDir":false,"Size":1}]`},
		{Cmd: "cat", Exit: 0, Stdout: e2eCMarkerJSON(t)},
		{Cmd: "size", Exit: 0, Stdout: `{"count":10,"bytes":1000}`},
		{Cmd: "check", Exit: 0, SleepMS: 5000},
		{Exit: 0},
	})

	fw := fakewin.New(t, nil)
	fw.ScriptTool("shutdown", winsys.ToolResult{Exit: 0})
	n := &e2eCNAS{fw: fw, db: env.DB, awake: true}

	base := env.Clock.Now()
	realStart := time.Now()
	const speed = 60
	scaled := func() time.Time { return base.Add(time.Since(realStart) * speed) }
	a := e2eCCompose(t, env, cfg, sink, e2eCDeps(n, fw), scaled)
	e2eCSeedAdopted(t, env, "nas", e2eCMarkerID)
	e2eCSeedGoodBackup(t, env, "nas", e2eCFYCur)
	e2eCSeedGoodBackup(t, env, "nas", e2eCFYPrev)

	// 240 s at 60x is 4 s of real time: pass 1 keeps about 3 s of margin above BudgetMinRemaining
	// (60 s) for scheduling jitter, and its 5 s real sleep (300 s fake) runs past the deadline.
	deadline := base.Add(240 * time.Second)
	var ids []int64
	for _, pass := range []struct {
		fy    string
		order int
	}{{e2eCFYCur, 0}, {e2eCFYPrev, 1}} {
		ids = append(ids, c20cInsertQueued(t, env, store.NewRun{
			Job: "weekly_audit", Target: "nas", FY: pass.fy, PassOrder: pass.order,
			Trigger: "schedule", ScheduledFor: base, DeadlineAt: c20cPtrTime(deadline),
			Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}",
		}))
	}

	e2eCRunUntil(t, env, a, func() bool { return e2eCRowsTerminal(t, env, ids) }, "audit passes terminal")

	rows := e2eCGetRows(t, env, ids)
	if rows[1].Status != string(status.Missed) || rows[1].StatusReason == nil || *rows[1].StatusReason != "budget" {
		t.Fatalf("pass 2 status = %s reason=%v, want MISSED/budget", rows[1].Status, rows[1].StatusReason)
	}
	t.Logf("pass 1 status = %s (check ran past the deadline)", rows[0].Status)
}

// e2eCMarkerJSON is the marker file the NAS carries for e2eCMarkerID.
func e2eCMarkerJSON(t *testing.T) string {
	t.Helper()
	b, err := json.Marshal(target.MarkerInfo{MarkerID: e2eCMarkerID})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// e2eCSeedGoodBackup writes one transferred, healthy SYNC backup row of target in fy, the reference
// row the audit compares against (a target with no good backup is in first-upload state).
func e2eCSeedGoodBackup(t *testing.T, env *tempenv.Env, targetName, fy string) {
	t.Helper()
	ctx := context.Background()
	now := env.Clock.Now()
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: targetName, FY: fy, Trigger: "schedule",
			ScheduledFor: now, Status: "QUEUED", AppVersion: "test", DetailJSON: "{}",
		})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: now, BootID: "boot-test", PID: 1, RunDir: ""}); err != nil {
			return err
		}
		if err := tx.StartTransfer(ctx, id, now); err != nil {
			return err
		}
		if err := tx.SetMode(ctx, id, "SYNC", nil); err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: "SUCCESS", EndedAt: now, DetailPatch: `{"deletes_held": false}`})
	})
	if err != nil {
		t.Fatalf("seed backup row %s/%s: %v", targetName, fy, err)
	}
}
