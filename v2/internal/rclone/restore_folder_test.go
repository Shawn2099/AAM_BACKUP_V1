package rclone

import (
	"errors"
	"testing"
)

// A restore folder must not escape the backup root.
func TestBuildRestoreRejectsEscapingFolder(t *testing.T) {
	runDir := t.TempDir()
	for _, folder := range []string{`..`, `a\..\..\b`, `a/../b`, `/etc`, `\windows`, `C:\x`} {
		if _, err := BuildRestore(KindGCS, "gcs:bkt/p", folder, `D:\out`, runDir, TreeOpts{}); !errors.Is(err, ErrBadArgs) {
			t.Errorf("folder %q: err = %v, want ErrBadArgs", folder, err)
		}
	}
	if _, err := BuildRestore(KindGCS, "gcs:bkt/p", `FY26-27\ledgers`, `D:\out`, runDir, TreeOpts{}); err != nil {
		t.Errorf("plain sub-folder rejected: %v", err)
	}
}
