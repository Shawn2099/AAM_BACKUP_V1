package rclone_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/rclone"
)

// NAS (smb) fixtures for the M3-C10 argv rows. Paths are Windows-form, as the service passes them.
const (
	nasRunDir      = `C:\R`
	nasRoot        = `\\nas\b\Data`
	nasVersionsDir = `\\nas\b\Data\_versions\2026-11-27_0100_FY26-27`
)

// nasLogFlags is LOG(step) from 10 s6.1 with runDir C:\R.
func nasLogFlags(step string) []string {
	return []string{"--use-json-log", "--log-file", `C:\R\` + step + ".rclone.jsonl", "--log-level", "INFO"}
}

// nasStatsFlags is STATS from 10 s6.1.
func nasStatsFlags() []string {
	return []string{"--stats", "1m", "--stats-log-level", "NOTICE"}
}

// nasNetFlags is NET from 10 s6.1.
func nasNetFlags() []string {
	return []string{"--retries", "3", "--retries-sleep", "30s", "--low-level-retries", "10", "--timeout", "5m", "--contimeout", "60s"}
}

// nasNetTransferFlags is the net block of transfer, check, audit and restore (phase B: one attempt, 5 s).
func nasNetTransferFlags() []string {
	return []string{"--retries", "1", "--retries-sleep", "5s", "--low-level-retries", "10", "--timeout", "5m", "--contimeout", "60s"}
}

// nasTreeFlags is the tree filter with WholeDrive=false: no --modify-window; the marker and the office temp
// names at any depth; --ignore-case so they match in any letter case.
func nasTreeFlags() []string {
	return []string{"--skip-links", "--exclude", "/.AAM_TARGET_MOUNTED", "--exclude", "/.aam_write_test_*", "--exclude", "/.aam-install-canary-*", "--exclude", "/.aam-install-probe", "--exclude", "~$*", "--exclude", "~WRL*.tmp", "--exclude", "Thumbs.db", "--exclude", "desktop.ini", "--ignore-case"}
}

// nasXFlags is NASX from 10 s6.1 (R3 fix A: --ignore-case-sync, not --ignore-case).
func nasXFlags() []string {
	return []string{"--ignore-case-sync", "--checkers", "4"}
}

func nasConcat(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func nasAssertArgv(t *testing.T, name string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s argv mismatch\n got: %q\nwant: %q", name, got, want)
	}
}

func nasAssertNoFlags(t *testing.T, name string, argv []string, forbidden ...string) {
	t.Helper()
	for _, a := range argv {
		for _, f := range forbidden {
			if a == f {
				t.Errorf("%s must not contain %s: %q", name, f, argv)
			}
		}
	}
}

func nasIndex(argv []string, flag string) int {
	for i, a := range argv {
		if a == flag {
			return i
		}
	}
	return -1
}

// TestRCL003_BuildProbeSMBExact: row 2 with an smb root emits the exact probe slice (no smb-only flags).
func TestRCL003_BuildProbeSMBExact(t *testing.T) {
	got, err := rclone.BuildProbe(rclone.KindSMB, nasRoot, nasRunDir)
	if err != nil {
		t.Fatalf("BuildProbe smb: %v", err)
	}
	want := nasConcat(
		[]string{"lsjson", nasRoot, "--max-depth", "1", "--no-mimetype"},
		nasLogFlags("probe"),
		nasNetFlags(),
	)
	nasAssertArgv(t, "BuildProbe smb", got, want)
	nasAssertNoFlags(t, "BuildProbe smb", got, "--ignore-case-sync", "--checkers", "--fast-list")

	// Bare \\host\share UNC root gets a trailing backslash so rclone lsjson does not hang.
	gotShare, err := rclone.BuildProbe(rclone.KindSMB, `\\nas\share`, nasRunDir)
	if err != nil {
		t.Fatalf("BuildProbe share root: %v", err)
	}
	if gotShare[1] != `\\nas\share\` {
		t.Errorf("BuildProbe share root = %q, want \\\\nas\\share\\", gotShare[1])
	}
}

// TestRCL005_BuildMarkerReadSMBPath: row 3 smb marker path uses exactly one backslash before the marker name,
// with or without a trailing backslash on the root.
func TestRCL005_BuildMarkerReadSMBPath(t *testing.T) {
	const wantMarker = `\\nas\b\Data\.AAM_TARGET_MOUNTED`
	for _, root := range []string{nasRoot, nasRoot + `\`} {
		got, err := rclone.BuildMarkerRead(rclone.KindSMB, root, nasRunDir)
		if err != nil {
			t.Fatalf("BuildMarkerRead smb root=%q: %v", root, err)
		}
		want := nasConcat([]string{"cat", wantMarker}, nasLogFlags("marker_read"), nasNetFlags())
		nasAssertArgv(t, "BuildMarkerRead smb root="+root, got, want)
		if strings.Contains(got[1], `\\.AAM`) {
			t.Errorf("marker path has a doubled backslash: %q", got[1])
		}
	}
	if got := rclone.MarkerPath(rclone.KindSMB, nasRoot+`\`); got != wantMarker {
		t.Errorf("MarkerPath smb = %q, want %q", got, wantMarker)
	}
}

// TestRCL008_BuildSizeSMBTailNASX: row 4 smb ends with NASX and never carries --fast-list.
func TestRCL008_BuildSizeSMBTailNASX(t *testing.T) {
	got, err := rclone.BuildSize(rclone.KindSMB, nasRoot+`\FY26-27`, nasRunDir, rclone.TreeOpts{})
	if err != nil {
		t.Fatalf("BuildSize smb: %v", err)
	}
	want := nasConcat(
		[]string{"size", "--json", nasRoot + `\FY26-27`},
		nasLogFlags("size"),
		nasNetFlags(),
		nasTreeFlags(),
		nasXFlags(),
	)
	nasAssertArgv(t, "BuildSize smb", got, want)
	nasAssertNoFlags(t, "BuildSize smb", got, "--fast-list")
	if n := len(got); n < 3 || got[n-3] != "--ignore-case-sync" || got[n-2] != "--checkers" || got[n-1] != "4" {
		t.Errorf("BuildSize smb must end with --ignore-case-sync --checkers 4, got %q", got)
	}
}

// TestRCL014_BuildTransferSMBSyncExact: row 8 smb sync (no --max-delete, P43) with the versions dir as --backup-dir, exact slice.
func TestRCL014_BuildTransferSMBSyncExact(t *testing.T) {
	got, err := rclone.BuildTransfer(rclone.TransferArgs{
		Kind:        rclone.KindSMB,
		Src:         `E:\Data`,
		Remote:      nasRoot,
		RunDir:      nasRunDir,
		MaxDuration: 21540 * time.Second,
		BackupDir:   nasVersionsDir,
	})
	if err != nil {
		t.Fatalf("BuildTransfer smb SYNC: %v", err)
	}
	want := nasConcat(
		[]string{
			"sync", `E:\Data`, nasRoot,
			"--max-duration", "21540s",
			"--cutoff-mode", "SOFT",
			"--transfers", "4",
			"--track-renames", "--delete-after",
			"--create-empty-src-dirs",
			"--backup-dir", nasVersionsDir,
			"--partial-suffix", ".aampartial",
		},
		nasLogFlags("transfer"),
		nasStatsFlags(),
		nasNetTransferFlags(),
		nasTreeFlags(),
		nasXFlags(),
	)
	nasAssertArgv(t, "BuildTransfer smb SYNC", got, want)
	nasAssertNoFlags(t, "BuildTransfer smb SYNC", got, "--gcs-no-check-bucket", "--fast-list", "--buffer-size", "--max-delete")
}

// TestRCL020_BuildCheckSMBFilesFromRawBeforeCombined: row 11 smb check passes copied.txt via --files-from-raw
// before --combined, and ends with NASX.
func TestRCL020_BuildCheckSMBFilesFromRawBeforeCombined(t *testing.T) {
	got, err := rclone.BuildCheck(rclone.KindSMB, `D:\Src`, nasRoot, nasRunDir, rclone.TreeOpts{})
	if err != nil {
		t.Fatalf("BuildCheck smb: %v", err)
	}
	want := nasConcat(
		[]string{
			"check", `D:\Src`, nasRoot,
			"--one-way",
			"--files-from-raw", `C:\R\copied.txt`,
			"--combined", `C:\R\diff.txt`,
		},
		nasLogFlags("check"),
		nasStatsFlags(),
		nasNetTransferFlags(),
		[]string{"--skip-links"},
		nasXFlags(),
	)
	nasAssertArgv(t, "BuildCheck smb", got, want)

	raw := nasIndex(got, "--files-from-raw")
	comb := nasIndex(got, "--combined")
	if raw < 0 || comb < 0 || raw >= comb {
		t.Fatalf("--files-from-raw must come before --combined: %q", got)
	}
	if got[raw+1] != `C:\R\copied.txt` {
		t.Errorf("--files-from-raw value = %q, want C:\\R\\copied.txt", got[raw+1])
	}
	nasAssertNoFlags(t, "BuildCheck smb", got, "--size-only", "--exclude")
}
