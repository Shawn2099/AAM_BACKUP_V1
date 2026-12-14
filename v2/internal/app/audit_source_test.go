package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestAuditSourceFS_ConvertsTimes checks the adapter's conversion on real files. DestTimes is the plain
// mtime, so it is exact on every platform; a missing folder gives Known=false with a nil error.
func TestAuditSourceFS_ConvertsTimes(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "dest.txt")
	if err := os.WriteFile(p, []byte("d"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	want := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	if err := os.Chtimes(p, want, want); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	var sfs auditSourceFS
	got := sfs.DestTimes(root, []string{"dest.txt", "gone.txt"})
	if g := got["dest.txt"]; !g.Known || !g.T.Equal(want) {
		t.Errorf("DestTimes(dest.txt) = %+v, want Known with mtime %v", g, want)
	}
	if g := got["gone.txt"]; g.Known {
		t.Errorf("DestTimes(gone.txt) Known=true, want false")
	}

	nt, err := sfs.NewestTime(context.Background(), filepath.Join(root, "no-such-folder"), nil)
	if err != nil {
		t.Errorf("NewestTime(missing) err=%v, want nil", err)
	}
	if nt.Known {
		t.Errorf("NewestTime(missing) Known=true, want false")
	}
}
