package rclone_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/rclone"
)

func TestRCL006_019_BuildCheckAndParseCombined(t *testing.T) {
	runDir := filepath.Join(t.TempDir(), "run1")
	gcsArgs, err := rclone.BuildCheck(rclone.KindGCS, `D:\Src`, "aam_gcs:bucket", runDir, rclone.TreeOpts{})
	if err != nil {
		t.Fatalf("BuildCheck gcs: %v", err)
	}
	joined := strings.Join(gcsArgs, " ")
	for _, want := range []string{"check", "--one-way", "--files-from-raw", filepath.Join(runDir, "copied.txt"), "--combined", filepath.Join(runDir, "diff.txt"), "--fast-list"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("gcs BuildCheck missing %q in %v", want, gcsArgs)
		}
	}

	if strings.Contains(joined, "--size-only") || strings.Contains(joined, "--exclude") || strings.Contains(joined, "--modify-window") {
		t.Fatalf("gcs BuildCheck must have no --size-only, --exclude or --modify-window: %v", gcsArgs)
	}

	smbArgs, err := rclone.BuildCheck(rclone.KindSMB, `D:\Src`, `\\nas\b`, runDir, rclone.TreeOpts{})
	if err != nil {
		t.Fatalf("BuildCheck smb: %v", err)
	}
	smbJoined := strings.Join(smbArgs, " ")
	for _, want := range []string{"check", "--one-way", "--files-from-raw", filepath.Join(runDir, "copied.txt"), "--combined", "--ignore-case-sync"} {
		if !strings.Contains(smbJoined, want) {
			t.Fatalf("smb BuildCheck missing %q in %v", want, smbArgs)
		}
	}

	// ParseCombined with BOM, CRLF, spaces in path.
	input := "\xEF\xBB\xBF= same/a b.txt\r\n* changed.xlsx\r\n+ added.pdf\r\n- extra.txt\r\n! locked.doc\r\n\r\n"
	c, err := rclone.ParseCombined(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseCombined: %v", err)
	}
	if len(c.Entries) != 5 || c.Count['='] != 1 || c.Count['*'] != 1 || c.Count['+'] != 1 || c.Count['-'] != 1 || c.Count['!'] != 1 {
		t.Fatalf("unexpected Combined: %+v", c)
	}
	if c.Entries[0].Path != "same/a b.txt" {
		t.Fatalf("entry 0 path = %q", c.Entries[0].Path)
	}

	if _, err := rclone.ParseCombined(strings.NewReader("badline\n")); !errors.Is(err, rclone.ErrUnparsable) {
		t.Fatalf("expected ErrUnparsable, got %v", err)
	}
}
