package runner_test

// D-233 (M6-C20d, spec 07 s6.5 step 3, T10): the runtime free-space check. Below MinFreeRuntimeBytes
// (1 GiB) or when DiskFree errors, the backup prepare and the audit RowWriter.Prepare fail with
// AAM-SYS-05 before Target.Prepare. The run-folder failure is AAM-SYS-05 when the disk is short and
// AAM-SYS-13 otherwise. The tests use real SQLite (tempenv), the audit_dispatch fakes and a fake DiskFree.

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// d233Free returns a DiskFree fake that reports bytes for every path and records the paths it was asked about.
func d233Free(bytes int64, err error, paths *[]string) func(string) (int64, error) {
	return func(p string) (int64, error) {
		if paths != nil {
			*paths = append(*paths, p)
		}
		return bytes, err
	}
}

// d233Backup runs one manual backup row of cloud with the given DiskFree and returns the row and the
// target (for its Prepare count).
func d233Backup(t *testing.T, env *tempenv.Env, free func(string) (int64, error)) (store.Run, *auDispTarget) {
	t.Helper()
	cfg := auDispConfig(env)
	tgt := &auDispTarget{name: "cloud", kind: "cloud"}
	d := auDispDeps(env, &cfg, map[string]target.Target{"cloud": tgt}, &fakeNotifier{})
	d.DiskFree = free
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	fg, err := r.RunForeground(context.Background(), runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("RunForeground: %v", err)
	}
	if len(fg.RowIDs) != 1 {
		t.Fatalf("RunForeground rows = %v, want one backup row", fg.RowIDs)
	}
	row, err := env.DB.GetRun(context.Background(), fg.RowIDs[0])
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	return row, tgt
}

// D-233: free space below the 1 GiB floor fails the backup row with AAM-SYS-05 and Target.Prepare is never called.
func TestD233_BackupBelowFloorFailsSYS05BeforePrepare(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	var paths []string
	row, tgt := d233Backup(t, env, d233Free(512<<20, nil, &paths))

	if row.Status != string(status.Failed) {
		t.Fatalf("status = %q, want FAILED", row.Status)
	}
	if row.StatusReason == nil || *row.StatusReason != "fault" {
		t.Fatalf("reason = %v, want fault", row.StatusReason)
	}
	if got := auDispFault(row); got != faults.CodeSYS05 {
		t.Fatalf("fault = %q, want %s", got, faults.CodeSYS05)
	}
	if n := tgt.prepareCount(); n != 0 {
		t.Fatalf("Target.Prepare calls = %d, want 0 (no NAS wake on a short disk)", n)
	}
	if len(paths) == 0 || paths[0] != env.Paths.Root {
		t.Fatalf("DiskFree paths = %v, want the runtime root %q", paths, env.Paths.Root)
	}
}

// D-233: a DiskFree error is treated as short disk: AAM-SYS-05 before Target.Prepare.
func TestD233_BackupDiskFreeErrorFailsSYS05(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	row, tgt := d233Backup(t, env, d233Free(0, errors.New("GetDiskFreeSpaceExW failed"), nil))

	if got := auDispFault(row); got != faults.CodeSYS05 {
		t.Fatalf("fault = %q, want %s", got, faults.CodeSYS05)
	}
	if row.Status != string(status.Failed) {
		t.Fatalf("status = %q, want FAILED", row.Status)
	}
	if n := tgt.prepareCount(); n != 0 {
		t.Fatalf("Target.Prepare calls = %d, want 0", n)
	}
}

// D-233: the floor is inclusive. Exactly 1 GiB passes the check and Target.Prepare runs.
func TestD233_BackupAtFloorProceeds(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	row, tgt := d233Backup(t, env, d233Free(runner.MinFreeRuntimeBytes, nil, nil))

	if n := tgt.prepareCount(); n != 1 {
		t.Fatalf("Target.Prepare calls = %d, want 1", n)
	}
	if got := auDispFault(row); got == faults.CodeSYS05 {
		t.Fatalf("fault = %q, want no SYS-05 at the floor", got)
	}
}

// D-233: one byte under the floor fails with AAM-SYS-05.
func TestD233_BackupOneByteBelowFloorFails(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	row, tgt := d233Backup(t, env, d233Free(runner.MinFreeRuntimeBytes-1, nil, nil))

	if got := auDispFault(row); got != faults.CodeSYS05 {
		t.Fatalf("fault = %q, want %s", got, faults.CodeSYS05)
	}
	if n := tgt.prepareCount(); n != 0 {
		t.Fatalf("Target.Prepare calls = %d, want 0", n)
	}
}

// D-233: plenty of free space proceeds to Target.Prepare and does not fail with AAM-SYS-05.
func TestD233_BackupSufficientDiskProceeds(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	row, tgt := d233Backup(t, env, d233Free(64<<30, nil, nil))

	if n := tgt.prepareCount(); n != 1 {
		t.Fatalf("Target.Prepare calls = %d, want 1", n)
	}
	if got := auDispFault(row); got == faults.CodeSYS05 {
		t.Fatalf("fault = %q, want no SYS-05 with 64 GiB free", got)
	}
}

// d233RunFolderBlocked makes runlog.Create fail: a regular file sits where the run_logs folder must be.
func d233RunFolderBlocked(t *testing.T, env *tempenv.Env) {
	t.Helper()
	dir := env.Paths.RunLogsDir()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("remove run_logs: %v", err)
	}
	if err := os.WriteFile(dir, []byte("not a folder"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
}

// D-233 (T10): a run-folder failure with a short disk is AAM-SYS-05, and Target.Prepare is not reached.
func TestD233_RunFolderFailureShortDiskIsSYS05(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	d233RunFolderBlocked(t, env)
	row, tgt := d233Backup(t, env, d233Free(1<<20, nil, nil))

	if row.Status != string(status.Failed) {
		t.Fatalf("status = %q, want FAILED", row.Status)
	}
	if got := auDispFault(row); got != faults.CodeSYS05 {
		t.Fatalf("fault = %q, want %s", got, faults.CodeSYS05)
	}
	if n := tgt.prepareCount(); n != 0 {
		t.Fatalf("Target.Prepare calls = %d, want 0", n)
	}
}

// D-233 (T10): a run-folder failure with enough disk stays AAM-SYS-13.
func TestD233_RunFolderFailureSufficientDiskIsSYS13(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	d233RunFolderBlocked(t, env)
	row, tgt := d233Backup(t, env, d233Free(64<<30, nil, nil))

	if row.Status != string(status.Failed) {
		t.Fatalf("status = %q, want FAILED", row.Status)
	}
	if got := auDispFault(row); got != faults.CodeSYS13 {
		t.Fatalf("fault = %q, want %s", got, faults.CodeSYS13)
	}
	if n := tgt.prepareCount(); n != 0 {
		t.Fatalf("Target.Prepare calls = %d, want 0", n)
	}
}

// d233Audit runs one weekly_audit row of cloud through the real audit driver with the given DiskFree and
// returns the row and the target. The rclone tool is the dispatch fake and is not used by the prepare step.
func d233Audit(t *testing.T, env *tempenv.Env, free func(string) (int64, error)) (store.Run, *auDispTarget) {
	t.Helper()
	cfg := auDispConfig(env)
	tgt := &auDispTarget{name: "cloud", kind: "cloud"}
	targets := map[string]target.Target{"cloud": tgt}
	aud := &auDispAuditNotifier{}
	job := auDispAuditJob(env, &cfg, targets, aud)

	now := env.Clock.Now()
	ids := auDispInsertOccurrence(t, env, auDispAuditRow(0, now, now.Add(8*time.Hour)))

	d := auDispDeps(env, &cfg, targets, &fakeNotifier{})
	d.Audit = job
	d.DiskFree = free
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	stop := auDispStartWorkers(t, r)
	auDispWaitAuditDone(env, ids, aud)
	stop()

	return auDispRows(t, env, ids)[0], tgt
}

// D-233: the audit RowWriter.Prepare fails a short-disk row with AAM-SYS-05 before Target.Prepare.
func TestD233_AuditPrepareShortDiskIsSYS05BeforeTargetPrepare(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	row, tgt := d233Audit(t, env, d233Free(256<<20, nil, nil))

	if row.Status != string(status.Failed) {
		t.Fatalf("status = %q, want FAILED (local prepare fault, spec 13 s6.4 2b)", row.Status)
	}
	if got := auDispFault(row); got != faults.CodeSYS05 {
		t.Fatalf("fault = %q, want %s", got, faults.CodeSYS05)
	}
	if n := tgt.prepareCount(); n != 0 {
		t.Fatalf("Target.Prepare calls = %d, want 0", n)
	}
}

// D-233: the audit RowWriter.Prepare with a DiskFree error is AAM-SYS-05 too.
func TestD233_AuditPrepareDiskFreeErrorIsSYS05(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	row, tgt := d233Audit(t, env, d233Free(0, errors.New("disk query failed"), nil))

	if got := auDispFault(row); got != faults.CodeSYS05 {
		t.Fatalf("fault = %q, want %s", got, faults.CodeSYS05)
	}
	if n := tgt.prepareCount(); n != 0 {
		t.Fatalf("Target.Prepare calls = %d, want 0", n)
	}
}

// D-233: with enough disk the audit row reaches Target.Prepare once and is not failed with AAM-SYS-05.
func TestD233_AuditPrepareSufficientDiskReachesTargetPrepare(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	row, tgt := d233Audit(t, env, d233Free(64<<30, nil, nil))

	if n := tgt.prepareCount(); n != 1 {
		t.Fatalf("Target.Prepare calls = %d, want 1", n)
	}
	if got := auDispFault(row); got == faults.CodeSYS05 {
		t.Fatalf("fault = %q, want no SYS-05 with 64 GiB free", got)
	}
}
