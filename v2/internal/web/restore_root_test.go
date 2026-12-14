package web

import (
	"strings"
	"testing"
)

// TestRestorePageNamesTheDerivedRestoreFolder (B5): the page names the same folder the restore tool uses, derived
// from the system drive.
func TestRestorePageNamesTheDerivedRestoreFolder(t *testing.T) {
	t.Setenv("SystemDrive", "D:")
	e := hdEnv(t, pgConfig(t, "fy", `\nas\b\Data`, 45), srvNow)
	body := pgRestore(t, e)
	if !strings.Contains(body, `D:\Restored\`) || strings.Contains(body, `C:\Restored`) {
		t.Errorf(`restore page does not name D:\Restored\`)
	}
}
