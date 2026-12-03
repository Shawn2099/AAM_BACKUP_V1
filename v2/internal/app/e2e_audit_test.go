package app

// E2E rows 150-154 of docs/v2-lean/plan/04_FLOWS.md (F-AUDIT). A weekly_audit row runs through the composed
// app: the real queue loop, the real audit driver (core/audit), verify.DecideAudit, the real notifier and
// the loopback SMTP sink. Only rclone (fakerclone, scripted) and the cloud target (fake) are faked, through
// the c20c helpers. Helpers and tests here use the e2eA / TestE2E_ prefixes.

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/runlog"
	"aam/internal/source"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

const (
	// e2eAAgo is how long before the fixed clock the seeded good backup row started.
	e2eAAgo = 2 * time.Hour
	// e2eAOld is a source mtime older than any good backup row the tests seed (the "old" side of a diff).
	e2eAOld = 5 * 24 * time.Hour
	// e2eAAlerts is the alerts recipient of the test config (c20cConfig sets only the reports one).
	e2eAAlerts = "alerts-audit@example.test"
	// e2eASettle is the grace after the row ends, so the notifier (which runs on the runner's context)
	// finishes its mail and DB writes before the runner is cancelled.
	e2eASettle = 300 * time.Millisecond
)

// e2eABackup describes one seeded backup row of the cloud target in FY c20cAuditFY.
type e2eABackup struct {
	At          time.Time
	Status      string
	Reason      string
	Mode        string
	DeletesHeld *bool
}

// e2eABoolPtr returns a pointer to b.
func e2eABoolPtr(b bool) *bool { return &b }

// e2eASeedBackup writes one finished backup row of the cloud target.
func e2eASeedBackup(t *testing.T, env *tempenv.Env, b e2eABackup) {
	t.Helper()
	ctx := context.Background()
	detail := "{}"
	if b.DeletesHeld != nil {
		if *b.DeletesHeld {
			detail = `{"deletes_held": true}`
		} else {
			detail = `{"deletes_held": false}`
		}
	}
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", FY: c20cAuditFY, Trigger: "schedule",
			ScheduledFor: b.At, Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}",
		})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: b.At, BootID: "boot-test", PID: 1, RunDir: ""}); err != nil {
			return err
		}
		if err := tx.StartTransfer(ctx, id, b.At); err != nil {
			return err
		}
		if b.Mode != "" {
			if err := tx.SetMode(ctx, id, b.Mode, nil); err != nil {
				return err
			}
		}
		return tx.Finish(ctx, id, store.Terminal{Status: b.Status, StatusReason: b.Reason, EndedAt: b.At, DetailPatch: detail})
	})
	if err != nil {
		t.Fatalf("seed backup row (%s): %v", b.Status, err)
	}
}

// e2eAInsertAudit inserts one QUEUED weekly_audit row of the cloud target and returns its id and the
// diff.txt path of its run dir (runlog.Name, the path the audit reads).
func e2eAInsertAudit(t *testing.T, env *tempenv.Env) (int64, string) {
	t.Helper()
	now := env.Clock.Now()
	id := c20cInsertQueued(t, env, store.NewRun{
		Job: "weekly_audit", Target: "cloud", FY: c20cAuditFY, PassOrder: 1,
		Trigger: "schedule", ScheduledFor: now, DeadlineAt: c20cPtrTime(now.Add(6 * time.Hour)),
		Status: string(status.Queued), AppVersion: "test", DetailJSON: "{}",
	})
	day, leaf := runlog.Name(now, "weekly_audit", "cloud", c20cAuditFY, id)
	return id, filepath.Join(env.Paths.RunLogsDir(), day, leaf, "diff.txt")
}

// e2eARules is the fakerclone script of an audit: the Prepare version call first (spec 07 s6.5), then
// the given check rule.
func e2eARules(check testsupport.Rule) []testsupport.Rule {
	return []testsupport.Rule{{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n"}, check}
}

// e2eACheckArgv returns the argv of every fakerclone "check" call, in order.
func e2eACheckArgv(t *testing.T, calls string) [][]string {
	t.Helper()
	var out [][]string
	for _, c := range testsupport.Calls(t, calls) {
		if len(c.Argv) > 0 && c.Argv[0] == "check" {
			out = append(out, c.Argv)
		}
	}
	return out
}

// e2eAHasArg reports whether argv contains arg.
func e2eAHasArg(argv []string, arg string) bool {
	for _, a := range argv {
		if a == arg {
			return true
		}
	}
	return false
}

// e2eACompose composes the app with the alerts recipient set, the cloud fake and the SMTP sink.
func e2eACompose(t *testing.T, env *tempenv.Env, sink *smtpsink.Sink, tgt target.Target) *App {
	t.Helper()
	cfg := c20cConfig(env, sink)
	cfg.Notifications.Alerts = []string{e2eAAlerts}
	var hits atomic.Int64
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, m4Clock(t, env, 0, &hits),
		c20cSeams{mailSend: c20cMailSend(sink), cloud: tgt})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	return a
}

// e2eARunUntil runs the composed runner until row id ends, then lets the notifier settle, then stops the
// runner. settled (may be nil) is polled up to 10 s after the row ends: it reports when the mail and
// incident writes the row causes are done. The runner is cancelled only after that, because the notifier
// runs on the runner's context and a cancel would cut its mail.
func e2eARunUntil(t *testing.T, env *tempenv.Env, a *App, id int64, settled func() bool) store.Run {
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

	deadline := time.Now().Add(20 * time.Second)
	var row store.Run
	for {
		r, err := env.DB.GetRun(context.Background(), id)
		if err != nil {
			t.Fatalf("GetRun(%d): %v", id, err)
		}
		if r.Status != string(status.Queued) && r.Status != string(status.Running) {
			row = r
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("row %d still %s after 20s", id, r.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if settled != nil {
		until := time.Now().Add(10 * time.Second)
		for !settled() && time.Now().Before(until) {
			time.Sleep(10 * time.Millisecond)
		}
	}
	time.Sleep(e2eASettle)
	return row
}

// e2eAOpenIncidents returns the open incidents of every target.
func e2eAOpenIncidents(t *testing.T, env *tempenv.Env) []store.Incident {
	t.Helper()
	inc, err := env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatalf("OpenIncidents: %v", err)
	}
	return inc
}

// e2eAMailedOpen reports whether at least one incident is open and every open incident has been mailed.
func e2eAMailedOpen(t *testing.T, env *tempenv.Env) bool {
	t.Helper()
	open := e2eAOpenIncidents(t, env)
	if len(open) == 0 {
		return false
	}
	for _, inc := range open {
		if inc.FirstMailedAt == nil {
			return false
		}
	}
	return true
}

// e2eANotifyDump lists the notification rows of the store, for failure messages.
func e2eANotifyDump(t *testing.T, env *tempenv.Env) string {
	t.Helper()
	ns, err := env.DB.ListNotifications(context.Background(), 20)
	if err != nil {
		return "list notifications: " + err.Error()
	}
	var b strings.Builder
	for _, n := range ns {
		b.WriteString(n.Kind + "/" + n.Outcome + "/" + n.Subject + "; ")
	}
	return b.String()
}

// e2eASubjects lists the mail subjects, for failure messages.
func e2eASubjects(ms []smtpsink.Mail) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Subject)
	}
	return out
}

// TestE2E_150_VerifiedClosesAuditIncident: an AUDIT_FAILED row opens and mails the AAM-AUD-01 incident;
// the next audit with a clean check of one compared file ends VERIFIED, closes the incident and mails RESOLVED.
func TestE2E_150_VerifiedClosesAuditIncident(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	e2eAPlaceSource(t, env, e2eAOld, time.Hour)

	// Phase 1: a '*' entry with an old source time, so the row ends AUDIT_FAILED and opens the incident.
	id1, diff1 := e2eAInsertAudit(t, env)
	c20cInstallFakeRclone(t, env, e2eARules(testsupport.Rule{
		Cmd: "check", Exit: 1, WriteFiles: []testsupport.FileSpec{{Path: diff1, Body: "* a.txt\n"}},
	}))
	row1 := e2eARunUntil(t, env, e2eACompose(t, env, sink, &c20cTarget{}), id1, func() bool {
		return len(sink.Mails()) >= 1 && e2eAMailedOpen(t, env)
	})
	if row1.Status != string(status.AuditFailed) {
		t.Fatalf("phase 1 row %d status = %q fault=%v, want AUDIT_FAILED", id1, row1.Status, row1.FaultCode)
	}
	mails := sink.Mails()
	if len(mails) != 1 || !strings.Contains(mails[0].Subject, "ACTION") {
		t.Fatalf("phase 1 mails = %v, want exactly 1 ACTION mail", e2eASubjects(mails))
	}
	open := e2eAOpenIncidents(t, env)
	if len(open) != 1 || open[0].FaultCode != "AAM-AUD-01" || open[0].FirstMailedAt == nil {
		t.Fatalf("after phase 1 open incidents = %+v, want one mailed AAM-AUD-01", open)
	}

	// Phase 2: a fresh audit row, the check exits 0 with no differences: VERIFIED, incident RESOLVED.
	id2, diff2 := e2eAInsertAudit(t, env)
	c20cInstallFakeRclone(t, env, e2eARules(testsupport.Rule{
		Cmd: "check", Exit: 0, WriteFiles: []testsupport.FileSpec{{Path: diff2, Body: "= a.txt\n"}},
	}))
	row2 := e2eARunUntil(t, env, e2eACompose(t, env, sink, &c20cTarget{}), id2, func() bool {
		return len(sink.Mails()) >= 2 && len(e2eAOpenIncidents(t, env)) == 0
	})
	if row2.Status != string(status.Verified) {
		t.Fatalf("phase 2 row %d status = %q fault=%v, want VERIFIED", id2, row2.Status, row2.FaultCode)
	}
	mails = sink.Mails()
	if len(mails) != 2 {
		t.Fatalf("mails = %v, want 2 (ACTION then RESOLVED)", e2eASubjects(mails))
	}
	if !strings.Contains(mails[1].Subject, "RESOLVED") {
		t.Errorf("second mail subject = %q, want RESOLVED", mails[1].Subject)
	}
	if open := e2eAOpenIncidents(t, env); len(open) != 0 {
		t.Errorf("open incidents after VERIFIED = %+v, want none", open)
	}
}

// TestE2E_150b_NothingToDoIsNotVerified (R4): the last good backup had nothing to copy and the check compares
// no file: the row ends SUCCESS / nothing_to_compare, never VERIFIED, with no mail and no incident. The check
// runs (no shortcut) and leaves out the year note.
func TestE2E_150b_NothingToDoIsNotVerified(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	e2eAPlaceSource(t, env, e2eAOld, time.Hour)
	e2eASeedBackup(t, env, e2eABackup{At: env.Clock.Now().Add(-time.Hour), Status: string(status.Success), Reason: "nothing_to_do"})

	id, diff := e2eAInsertAudit(t, env)
	calls := c20cInstallFakeRclone(t, env, e2eARules(testsupport.Rule{
		Cmd: "check", Exit: 0, WriteFiles: []testsupport.FileSpec{{Path: diff, Body: ""}},
	}))
	row := e2eARunUntil(t, env, e2eACompose(t, env, sink, &c20cTarget{}), id, nil)
	if row.Status == string(status.Verified) {
		t.Fatalf("row %d compared nothing but ended VERIFIED", id)
	}
	if row.Status != string(status.Success) || row.StatusReason == nil || *row.StatusReason != "nothing_to_compare" {
		t.Fatalf("row %d = %q reason=%v detail=%s, want SUCCESS / nothing_to_compare", id, row.Status, row.StatusReason, row.DetailJSON)
	}
	if n := len(e2eACheckArgv(t, calls)); n != 1 {
		t.Fatalf("check calls = %d, want 1", n)
	}
	if mails := sink.Mails(); len(mails) != 0 {
		t.Errorf("SMTP sink got %d mails, want none (%v)", len(mails), e2eASubjects(mails))
	}
}

// TestE2E_151_DiffAfterGoodBackupIsPendingNoMail: a '*' entry whose source time is after the newest good
// backup start is pending: the row ends PENDING_BACKUP and nothing is mailed.
func TestE2E_151_DiffAfterGoodBackupIsPendingNoMail(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	e2eAPlaceSource(t, env, time.Hour, -time.Hour)

	id, diff := e2eAInsertAudit(t, env)
	c20cInstallFakeRclone(t, env, e2eARules(testsupport.Rule{
		Cmd: "check", Exit: 1, WriteFiles: []testsupport.FileSpec{{Path: diff, Body: "* a.txt\n"}},
	}))
	row := e2eARunUntil(t, env, e2eACompose(t, env, sink, &c20cTarget{}), id, nil)
	if row.Status != string(status.PendingBackup) {
		t.Fatalf("row %d status = %q fault=%v detail=%s, want PENDING_BACKUP", id, row.Status, row.FaultCode, row.DetailJSON)
	}
	if mails := sink.Mails(); len(mails) != 0 {
		t.Errorf("SMTP sink got %d mails, want none (subjects %v)", len(mails), e2eASubjects(mails))
	}
	if open := e2eAOpenIncidents(t, env); len(open) != 0 {
		t.Errorf("open incidents = %+v, want none", open)
	}
}

// TestE2E_152_DiffBeforeGoodBackupFailsAndMailsOnce: a '*' entry with an old source time is not pending:
// AUDIT_FAILED with exactly one ACTION mail and an open AAM-AUD-01 incident.
func TestE2E_152_DiffBeforeGoodBackupFailsAndMailsOnce(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	e2eAPlaceSource(t, env, e2eAOld, time.Hour)

	id, diff := e2eAInsertAudit(t, env)
	c20cInstallFakeRclone(t, env, e2eARules(testsupport.Rule{
		Cmd: "check", Exit: 1, WriteFiles: []testsupport.FileSpec{{Path: diff, Body: "* a.txt\n"}},
	}))
	row := e2eARunUntil(t, env, e2eACompose(t, env, sink, &c20cTarget{}), id, func() bool {
		return len(sink.Mails()) >= 1 && e2eAMailedOpen(t, env)
	})
	if row.Status != string(status.AuditFailed) {
		t.Fatalf("row %d status = %q fault=%v, want AUDIT_FAILED", id, row.Status, row.FaultCode)
	}
	mails := sink.Mails()
	if len(mails) != 1 || !strings.Contains(mails[0].Subject, "ACTION") {
		t.Fatalf("SMTP sink got %v, want exactly 1 ACTION mail; notes %s", e2eASubjects(mails), e2eANotifyDump(t, env))
	}
	open := e2eAOpenIncidents(t, env)
	if len(open) != 1 || open[0].FaultCode != "AAM-AUD-01" {
		t.Errorf("open incidents = %+v, want one AAM-AUD-01", open)
	}
}

// TestE2E_153_CheckNoSuchHostIsIncompleteWarning: a check that exits 1 with "no such host" on stderr and
// no parsable diff ends AUDIT_INCOMPLETE with an open AAM-AUD-02 incident and no mail: AAM-AUD-02 is a warning,
// dashboard only (C1; before C1 it sent one WARNING mail).
func TestE2E_153_CheckNoSuchHostIsIncompleteWarning(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	now := env.Clock.Now()
	e2eASeedBackup(t, env, e2eABackup{At: now.Add(-e2eAAgo), Status: "SUCCESS", Mode: "SYNC", DeletesHeld: e2eABoolPtr(false)})

	id, _ := e2eAInsertAudit(t, env)
	c20cInstallFakeRclone(t, env, e2eARules(testsupport.Rule{
		Cmd: "check", Exit: 1, Stderr: "2026/11/28 18:00:00 ERROR : dial tcp: lookup storage.example.test: no such host\n",
	}))
	row := e2eARunUntil(t, env, e2eACompose(t, env, sink, &c20cTarget{}), id, func() bool {
		return len(e2eAOpenIncidents(t, env)) >= 1
	})
	if row.Status != string(status.AuditIncomplete) {
		t.Fatalf("row %d status = %q fault=%v, want AUDIT_INCOMPLETE", id, row.Status, row.FaultCode)
	}
	mails := sink.Mails()
	if len(mails) != 0 {
		t.Fatalf("SMTP sink got %v, want no mail (C1); notes %s", e2eASubjects(mails), e2eANotifyDump(t, env))
	}
	open := e2eAOpenIncidents(t, env)
	if len(open) != 1 || open[0].FaultCode != "AAM-AUD-02" || open[0].FirstMailedAt != nil {
		t.Errorf("open incidents = %+v, want one unmailed AAM-AUD-02", open)
	}
}

// TestE2E_154_OneWayUnlessLastRunWasCleanSync: the audit check runs with --one-way unless the newest
// transferred backup row ended SUCCESS (only then were all deletions applied; P43 removed deletes_held,
// and a SKIPPED_FILES run applies no deletions).
func TestE2E_154_OneWayUnlessLastRunWasCleanSync(t *testing.T) {
	cases := []struct {
		name   string
		seed   func(t *testing.T, env *tempenv.Env, at time.Time)
		oneWay bool
	}{
		{
			name: "newest_skipped_files",
			seed: func(t *testing.T, env *tempenv.Env, at time.Time) {
				e2eASeedBackup(t, env, e2eABackup{At: at, Status: "SKIPPED_FILES", Mode: "SYNC"})
			},
			oneWay: true,
		},
		{
			name: "newest_failed",
			seed: func(t *testing.T, env *tempenv.Env, at time.Time) {
				// An older good two-way SYNC so the target is not in first-upload state, then the FAILED row.
				e2eASeedBackup(t, env, e2eABackup{At: at.Add(-24 * time.Hour), Status: "SUCCESS", Mode: "SYNC", DeletesHeld: e2eABoolPtr(false)})
				e2eASeedBackup(t, env, e2eABackup{At: at, Status: "FAILED", Reason: "fault", Mode: "SYNC", DeletesHeld: e2eABoolPtr(false)})
			},
			oneWay: true,
		},
		{
			name: "newest_clean_sync",
			seed: func(t *testing.T, env *tempenv.Env, at time.Time) {
				e2eASeedBackup(t, env, e2eABackup{At: at, Status: "SUCCESS", Mode: "SYNC", DeletesHeld: e2eABoolPtr(false)})
			},
			oneWay: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := c20cEnv(t)
			sink := c20cSink(t)
			tc.seed(t, env, env.Clock.Now().Add(-e2eAAgo))

			id, diff := e2eAInsertAudit(t, env)
			calls := c20cInstallFakeRclone(t, env, e2eARules(testsupport.Rule{
				Cmd: "check", Exit: 0, WriteFiles: []testsupport.FileSpec{{Path: diff, Body: "= a.txt" + string(rune(10))}},
			}))
			row := e2eARunUntil(t, env, e2eACompose(t, env, sink, &c20cTarget{}), id, nil)
			if row.Status != string(status.Verified) {
				t.Fatalf("row %d status = %q fault=%v, want VERIFIED", id, row.Status, row.FaultCode)
			}

			checks := e2eACheckArgv(t, calls)
			if len(checks) != 1 {
				t.Fatalf("fake rclone check calls = %d, want 1", len(checks))
			}
			if got := e2eAHasArg(checks[0], "--one-way"); got != tc.oneWay {
				t.Errorf("check argv has --one-way = %v, want %v; argv %v", got, tc.oneWay, checks[0])
			}
		})
	}
}

// e2eAPlaceSource writes a.txt in the source tree and seeds the good cloud backup row relative to it.
// On Windows the source time of a file is max(mtime, creation time) (source/times.go timeOf), and a file
// written now is created now, so the fake clock is first moved just past the real time, the file is
// written, and the good backup row is placed refOffset away from the file's source time. refOffset < 0
// puts the file after the good backup (pending); refOffset > 0 puts it before (not pending). mtimeAgo is
// the mtime of the file before the clock, as the scenario states it.
func e2eAPlaceSource(t *testing.T, env *tempenv.Env, mtimeAgo, refOffset time.Duration) {
	t.Helper()
	env.Clock.Set(time.Now().Add(time.Hour))
	now := env.Clock.Now()
	env.WriteSource(t, "a.txt", "content", now.Add(-mtimeAgo))
	st := source.SourceTimes(env.SourceDir, []string{"a.txt"})["a.txt"]
	if !st.Known {
		t.Fatalf("source time of a.txt is unknown")
	}
	e2eASeedBackup(t, env, e2eABackup{At: st.T.Add(refOffset), Status: "SUCCESS", Mode: "SYNC", DeletesHeld: e2eABoolPtr(false)})
}
