package setup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// UPG-1 (found while preparing the night-7 upgrade, docs/experiments/NIGHT7_UPGRADE_README.md): a failed upgrade
// must leave the rollback target where it was. After a good upgrade A -> B, aam.exe is B and aam.exe.prev is A.
// A later upgrade B -> C that fails after the swap removes aam.exe.prev (A), renames B to aam.exe.prev, and on
// abort renames that back to aam.exe: B runs again, but aam.exe.prev is gone, so `aam rollback` answers
// "nothing to roll back to" and the last different good build (A) is lost. RUNBOOK section 6 promises that
// `aam rollback` still returns to the last different good build. Fixed: Upgrade sets the earlier .prev aside as
// .prev.keep and puts it back on abort.
func TestUpgradeFailureKeepsEarlierPrev(t *testing.T) {
	p, newBinB := upgradeFixture(t) // installed: old-aam (A), old-rclone; staged: new-aam (B), new-rclone
	fw := &lifecycleFakeWin{elevated: true}
	if res := doUpgrade(p, fw, newBinB); res.Exit != 0 {
		t.Fatalf("upgrade A -> B: exit %d\n%s", res.Exit, res.Report)
	}
	if got := readStr(t, p.AamExe()+".prev"); got != "old-aam" {
		t.Fatalf("after A -> B aam.exe.prev = %q, want old-aam", got)
	}

	// Build C is staged; the new service fails to start, so the upgrade rolls back to B.
	newBinC := t.TempDir()
	for name, body := range map[string]string{"aam.exe": "broken-aam", "rclone.exe": "new-rclone"} {
		if err := os.WriteFile(filepath.Join(newBinC, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	res := doUpgrade(p, &startFailOnce{lifecycleFakeWin: fw, calls: &calls}, newBinC)
	if res.Exit == 0 {
		t.Fatalf("upgrade B -> C with a failing start: exit 0\n%s", res.Report)
	}
	if got := readStr(t, p.AamExe()); got != "new-aam" {
		t.Fatalf("after the failed upgrade aam.exe = %q, want new-aam (B) back", got)
	}

	for _, f := range []string{p.AamExe() + ".prev.keep", p.RcloneExe() + ".prev.keep"} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s left behind after the failed upgrade", f)
		}
	}
	if got := readStr(t, p.RcloneExe()+".prev"); got != "old-rclone" {
		t.Errorf("after the failed upgrade rclone.exe.prev = %q, want old-rclone", got)
	}

	// The rollback target A must still be there.
	if _, err := os.Stat(p.AamExe() + ".prev"); err != nil {
		t.Fatalf("after the failed upgrade aam.exe.prev is gone (%v): `aam rollback` can no longer return to A", err)
	}
	if got := readStr(t, p.AamExe()+".prev"); got != "old-aam" {
		t.Errorf("after the failed upgrade aam.exe.prev = %q, want old-aam (A)", got)
	}
	if rb := Rollback(context.Background(), Deps{Paths: p, Win: fw, Now: time.Now}, RollbackOptions{}); rb.Exit != 0 {
		t.Fatalf("rollback after the failed upgrade: exit %d\n%s", rb.Exit, rb.Report)
	}
	if got := readStr(t, p.AamExe()); got != "old-aam" {
		t.Errorf("after rollback aam.exe = %q, want old-aam (A)", got)
	}
}
