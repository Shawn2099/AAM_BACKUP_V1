//go:build windows

package audit

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// lockExclusive opens path with GENERIC_READ and dwShareMode 0, so no other handle (rclone included)
// can open it for reading until the returned close func runs. This is the Windows "file held with an
// exclusive lock" condition of SPK-06.
func lockExclusive(t *testing.T, path string) func() {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatalf("UTF16PtrFromString: %v", err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("CreateFile(exclusive) %s: %v", path, err)
	}
	return func() { _ = syscall.CloseHandle(h) }
}

// TestINTVER001_RealRcloneExclusivelyLockedSourceFile runs the real rclone v1.76.0 (local to local, two-way)
// while b.txt in the source is held with an exclusive Windows lock. Source a.txt and b.txt and destination
// a.txt and b.txt are identical in content, so the only difference rclone can report is the unreadable
// source file, which must come out as a '!' entry (error reading). Spec 13 s6.5 / VER-070: a '!' is never
// pending, so the audit fails closed: AUDIT_FAILED with AAM-AUD-01, one difference, zero pending.
//
// What rclone v1.76.0 printed on Windows 11 for this case (same argv as the audit, run by hand while
// holding b.txt with FileShare.None): exit 1; stderr
//
//	ERROR : b.txt: Failed to calculate src hash: hash: failed to open: The process cannot access the file because it is being used by another process.
//	NOTICE: 0 differences found / 1 errors while checking / 1 matching files
//
// and the --combined file holds
//
//	= a.txt
//	! b.txt
//
// So the '!' symbol is real for an exclusively locked source file, with exit 1 (not 2).
//
// Gated by AAM_TEST_RCLONE (path to rclone.exe v1.76.0).
func TestINTVER001_RealRcloneExclusivelyLockedSourceFile(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("INT-VER-001 needs real rclone v1.76.0: set AAM_TEST_RCLONE to its rclone.exe path")
	}
	fx := newFixture(t, fixtureOpt{sourceMode: "whole_drive", exe: exe, stopGrace: time.Second})
	dst := t.TempDir()
	src := fx.env.SourceDir
	writeFile(t, filepath.Join(src, "a.txt"), "same")
	writeFile(t, filepath.Join(dst, "a.txt"), "same")
	writeFile(t, filepath.Join(src, "b.txt"), "locked")
	writeFile(t, filepath.Join(dst, "b.txt"), "locked")
	unlock := lockExclusive(t, filepath.Join(src, "b.txt"))
	defer unlock()
	fx.nas.remote = dst
	fx.nas.root = src

	fx.seedBackup("nas", auditFY, goodSync) // healthy newest SYNC row: two-way check, so '!' is reported
	row := fx.addAuditRow("nas", auditFY, 1, fx.deadline(6*time.Hour))
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status != "AUDIT_FAILED" {
		t.Fatalf("final status = %s, want AUDIT_FAILED (a '!' entry is never pending)", final.Status)
	}
	audit := section(t, final.Detail, "audit")
	if audit["differences"] != float64(1) || audit["pending"] != float64(0) || audit["one_way"] != false {
		t.Fatalf("detail.audit = %v, want differences 1, pending 0, one_way false", audit)
	}
}
