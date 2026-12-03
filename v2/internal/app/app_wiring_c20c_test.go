package app

// M6-C20c test writer file (D-218): the production composition must hand the real weekly_audit job and
// the real report closure to runner.Deps (spec 26 s6.3; spec 13 s3.2 for audit, spec 16 s3 for report).
// Until the code writer wires them, compose leaves Deps.Audit and Deps.Report nil and the runner's M1
// stubs mark both row kinds SUCCESS without doing anything. These tests make that visible.
//
// Provisional IDs: APP-C20c-01 (weekly_report row mails through the real runner, see spec 16 s13 RPT-022
// for the mail rules) and APP-C20c-02 (weekly_audit row ends with a real audit verdict, spec 13 s6.4 and
// s13 VER-100 for the clean verdict). Spec 26 s13 has no C20c row, so the IDs are provisional like APP-M3.
//
// Rigs (all real except where noted):
//   - SQLite: tempenv (real store in t.TempDir), clock fixed at the tempenv default (fake clock).
//   - SMTP: a loopback smtpsink with AUTH and STARTTLS; the mail goes through mail.SendWith with the
//     sink's CA (same rig as report/run_test.go runSMTPNotifier).
//   - rclone: testsupport.BuildFakerclone copied to env.Paths.RcloneExe(), scripted per test. The
//     check rule writes diff.txt into the row's run dir, whose name is computed with runlog.Name.
//   - Cloud target: a fake target.Target (no GCS), passed through the seam below.
//   - httptest clock checker (m4Clock from compose_m4_test.go), so no test reaches the network.
//
// SEAM: the two tests need composeSeams to carry the SMTP send function and the cloud target. That field
// does not exist yet, so the STUB block at the bottom declares the seam type and a compile-only wrapper
// c20cCompose. The code writer (M6-C20c-C) deletes the STUB block, adds mailSend and cloud to composeSeams
// (maint_wiring.go), and makes compose use them; the tests do not change.

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/runlog"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"

	"aam/internal/clockcheck"
	"aam/internal/testsupport/diskfree"
	"aam/internal/winsys"
)

const (
	c20cFirm       = "Firm"
	c20cSMTPUser   = "alerts@example.test"
	c20cSMTPPass   = "app-password"
	c20cReports    = "reports@example.test"
	c20cPublicURL  = "https://aam.example.test:8443/"
	c20cAuditFY    = "FY26-27"
	c20cBaselineFY = "FY25-26"
	c20cReportCSV  = "aam-weekly-2026-11-23.csv"
)

// c20cSched is the Monday 08:00 IST report slot of the week 2026-11-17..2026-11-23 (weekly report, 16 s6.1).
var c20cSched = time.Date(2026, time.November, 23, 8, 0, 0, 0, buildinfo.IST())

// c20cEventLog discards Event Log writes (the production adapter would write to the real Event Log).
type c20cEventLog struct{}

func (c20cEventLog) Info(int, string) error    { return nil }
func (c20cEventLog) Warning(int, string) error { return nil }
func (c20cEventLog) Error(int, string) error   { return nil }

// c20cTarget is a fake cloud target. It counts Prepare calls so a test can see that the audit ran
// through the target the app composed.
type c20cTarget struct {
	prepares atomic.Int64
}

func (f *c20cTarget) Name() string              { return "cloud" }
func (f *c20cTarget) Kind() string              { return "gcs" }
func (f *c20cTarget) Root() string              { return "aam-v2-test" }
func (f *c20cTarget) Remote(target.Pass) string { return ":gcs:aam-v2-test/" + c20cAuditFY }
func (f *c20cTarget) Env() []string             { return nil }
func (f *c20cTarget) RedactValues() []string    { return nil }
func (f *c20cTarget) FreeBytes(context.Context) (int64, error) {
	return 1 << 40, nil
}
func (f *c20cTarget) DestIsLocal(context.Context, string) (bool, error) { return false, nil }
func (f *c20cTarget) Finish(context.Context, target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{}, nil
}
func (f *c20cTarget) Prepare(context.Context, *slog.Logger, target.PrepareOptions) error {
	f.prepares.Add(1)
	return nil
}

// c20cConfig is the effective config: whole_drive source at the tempenv source dir, the reports
// recipient, the SMTP fields pointing at the sink, and a public dashboard URL (no hostname lookup).
func c20cConfig(env *tempenv.Env, sink *smtpsink.Sink) *config.Config {
	cfg := config.Default()
	cfg.FirmName = c20cFirm
	cfg.Source.Mode = "whole_drive"
	cfg.Source.Path = env.SourceDir
	cfg.Cloud.Bucket = "b"
	cfg.Dashboard.PublicURL = c20cPublicURL
	cfg.Notifications.Reports = []string{c20cReports}
	host, port := sink.Addr()
	cfg.Notifications.SMTPHost = host
	cfg.Notifications.SMTPPort = port
	cfg.Notifications.SMTPUsername = c20cSMTPUser
	cfg.Notifications.Sender = c20cSMTPUser
	return &cfg
}

// c20cSink starts the loopback SMTP sink that requires AUTH and STARTTLS.
func c20cSink(t *testing.T) *smtpsink.Sink {
	t.Helper()
	return smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: c20cSMTPUser, AuthPass: c20cSMTPPass})
}

// c20cEnv is a tempenv with the SMTP password in the secrets store (the app reads it fresh on use).
func c20cEnv(t *testing.T) *tempenv.Env {
	t.Helper()
	return tempenv.New(t, tempenv.Options{Secrets: map[string]string{secrets.NameSMTPPassword: c20cSMTPPass}})
}

// c20cMailSend is the notify send function that delivers to the sink with the sink's CA.
func c20cMailSend(sink *smtpsink.Sink) func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
	return func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result {
		s.RootCAs = sink.CA()
		return mail.SendWith(ctx, s, password, m, mail.Options{
			Backoff:  []time.Duration{time.Millisecond},
			Attempts: 1,
			Timeout:  2 * time.Second,
		})
	}
}

// c20cInsertQueued inserts one QUEUED row and returns its id.
func c20cInsertQueued(t *testing.T, env *tempenv.Env, nr store.NewRun) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, nr)
		return err
	})
	if err != nil {
		t.Fatalf("insert %s row: %v", nr.Job, err)
	}
	return id
}

// c20cSeedGoodCloudBackup writes one transferred healthy SYNC backup row of the cloud target in fy, so
// the cloud target is not in first-upload state (audit step c, P-3) and the audit has a reference row.
func c20cSeedGoodCloudBackup(t *testing.T, env *tempenv.Env, fy string) {
	t.Helper()
	ctx := context.Background()
	now := env.Clock.Now()
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", FY: fy, Trigger: "schedule",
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
		t.Fatalf("seed backup row: %v", err)
	}
}

// c20cInstallFakeRclone copies the built fakerclone to the rclone path the app composes (Bin\rclone.exe)
// and scripts it with rules. It returns the calls file, which lists every invocation.
func c20cInstallFakeRclone(t *testing.T, env *tempenv.Env, rules []testsupport.Rule) string {
	t.Helper()
	src, err := os.ReadFile(testsupport.BuildFakerclone(t))
	if err != nil {
		t.Fatalf("read fakerclone: %v", err)
	}
	if err := os.WriteFile(env.Paths.RcloneExe(), src, 0o755); err != nil {
		t.Fatalf("install fake rclone: %v", err)
	}
	dir := t.TempDir()
	script := testsupport.Script{Rules: rules}.Write(t, dir)
	calls := filepath.Join(dir, "calls.jsonl")
	t.Setenv("AAM_FAKERCLONE_SCRIPT", script)
	t.Setenv("AAM_FAKERCLONE_CALLS", calls)
	return calls
}

// c20cRunUntilTerminal runs the composed runner's workers (the real queue loop, both heavy and light)
// until row id leaves QUEUED and RUNNING, then stops them. It fails the test after 20 s.
func c20cRunUntilTerminal(t *testing.T, env *tempenv.Env, a *App, id int64) store.Run {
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

	deadline := time.After(20 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		row, err := env.DB.GetRun(context.Background(), id)
		if err != nil {
			t.Fatalf("GetRun(%d): %v", id, err)
		}
		if row.Status != string(status.Queued) && row.Status != string(status.Running) {
			return row
		}
		select {
		case <-deadline:
			t.Fatalf("row %d still %s after 20s", id, row.Status)
		case <-tick.C:
		}
	}
}

// APP-C20c-01: a queued weekly_report row, run by the composed runner, ends SUCCESS and one report mail
// with the CSV attachment reaches the reports recipient on the SMTP sink. A stub SUCCESS sends nothing.
func TestAPP_C20c_01_WeeklyReportRowSendsCSVMailThroughRunner(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	cfg := c20cConfig(env, sink)
	var hits atomic.Int64
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, m4Clock(t, env, 0, &hits),
		c20cSeams{mailSend: c20cMailSend(sink)})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}

	id := c20cInsertQueued(t, env, store.NewRun{
		Job: "weekly_report", Target: "", FY: "", PassOrder: 0,
		Trigger: "scheduled", ScheduledFor: c20cSched, Status: string(status.Queued),
		AppVersion: "test", DetailJSON: "{}",
	})

	row := c20cRunUntilTerminal(t, env, a, id)
	if row.Status != string(status.Success) {
		t.Fatalf("weekly_report row %d status = %q fault=%v, want SUCCESS", id, row.Status, row.FaultCode)
	}

	mails := sink.Mails()
	if len(mails) != 1 {
		t.Fatalf("SMTP sink got %d mails, want exactly 1 report mail", len(mails))
	}
	m := mails[0]
	found := false
	for _, to := range m.To {
		if to == c20cReports {
			found = true
		}
	}
	if !found {
		t.Errorf("mail recipients = %v, want %q (reports audience)", m.To, c20cReports)
	}
	if !bytes.Contains(m.Data, []byte(c20cReportCSV)) {
		t.Errorf("mail carries no CSV attachment named %s", c20cReportCSV)
	}
}

// APP-C20c-02: a queued weekly_audit row on the fake cloud target, with a fake rclone check that exits 0
// and writes a clean diff, ends with the audit verdict VERIFIED (spec 13 s6.4 step g, VER-100). It is
// never SUCCESS (weekly_audit does not end SUCCESS by the store rules) and never the M1 stub.
func TestAPP_C20c_02_WeeklyAuditRowEndsWithRealVerdict(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	cfg := c20cConfig(env, sink)
	c20cSeedGoodCloudBackup(t, env, c20cBaselineFY)

	now := env.Clock.Now()
	id := c20cInsertQueued(t, env, store.NewRun{
		Job: "weekly_audit", Target: "cloud", FY: c20cAuditFY, PassOrder: 1,
		Trigger: "schedule", ScheduledFor: now, DeadlineAt: c20cPtrTime(now.Add(6 * time.Hour)),
		Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}",
	})

	// The run dir of the row is runlog.Name(start, job, target, fy, id) under RunLogsDir (runlog.Create).
	// The fake check writes the clean diff there, where the audit reads it.
	day, leaf := runlog.Name(now, "weekly_audit", "cloud", c20cAuditFY, id)
	diffPath := filepath.Join(env.Paths.RunLogsDir(), day, leaf, "diff.txt")
	calls := c20cInstallFakeRclone(t, env, []testsupport.Rule{{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n"}, {
		Cmd:        "check",
		Exit:       0,
		WriteFiles: []testsupport.FileSpec{{Path: diffPath, Body: "= a.txt\n"}},
	}})

	tgt := &c20cTarget{}
	var hits atomic.Int64
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, m4Clock(t, env, 0, &hits),
		c20cSeams{mailSend: c20cMailSend(sink), cloud: tgt})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}

	row := c20cRunUntilTerminal(t, env, a, id)
	if row.Status == string(status.Success) {
		t.Fatalf("weekly_audit row %d ended SUCCESS, the M1 stub; want an audit verdict", id)
	}
	if row.Status != string(status.Verified) {
		t.Fatalf("weekly_audit row %d status = %q fault=%v, want VERIFIED", id, row.Status, row.FaultCode)
	}
	if row.FaultCode != nil {
		t.Errorf("fault = %q, want none", *row.FaultCode)
	}

	var detail map[string]any
	if err := json.Unmarshal([]byte(row.DetailJSON), &detail); err != nil {
		t.Fatalf("detail_json %s does not parse: %v", row.DetailJSON, err)
	}
	audit, _ := detail["audit"].(map[string]any)
	if audit == nil || audit["verdict"] != string(status.Verified) {
		t.Errorf("detail.audit = %v, want verdict VERIFIED", audit)
	}

	if tgt.prepares.Load() == 0 {
		t.Errorf("the composed audit never prepared the cloud target: the audit job is not wired")
	}
	got := testsupport.Calls(t, calls)
	// Prepare checks the rclone version first (spec 07 s6.5), then exactly one check runs.
	if len(got) != 2 || len(got[0].Argv) == 0 || got[0].Argv[0] != "version" || len(got[1].Argv) == 0 || got[1].Argv[0] != "check" {
		t.Errorf("fake rclone calls = %v, want version then exactly one check", got)
	}
}

// c20cPtrTime returns a pointer to t.
func c20cPtrTime(t time.Time) *time.Time { return &t }

// c20cSeams carries the M6-C20c seams the tests set. They map onto composeSeams in maint_wiring.go:
//
//	mailSend  replaces notify.Deps.Send (nil keeps mail.Send); the tests point it at the loopback sink.
//	cloud     replaces the cloud target that compose builds with cloud.New, in a.Targets["cloud"].
type c20cSeams struct {
	mailSend func(context.Context, mail.Settings, string, mail.Mail) mail.Result
	cloud    target.Target
	timeOps  *timeOps // nil: no domain role reader (the clock watcher treats the machine as a domain controller)
}

// c20cCompose composes the app with the M6-C20c seams. The clock checker is the m4Clock checker of the
// tests, so compose makes no network call.
func c20cCompose(p paths.Paths, cfg *config.Config, s *secrets.Store, db *store.DB, nowFn func() time.Time, el notify.EventLogWriter, chk *clockcheck.Checker, w c20cSeams) (*App, error) {
	return compose(p, cfg, s, nil, db, nowFn, el, composeSeams{clock: chk, mailSend: w.mailSend, cloud: w.cloud, diskFree: diskfree.Fake, snapshots: &winsys.FakeSnapshots{}, timeOps: w.timeOps})
}
