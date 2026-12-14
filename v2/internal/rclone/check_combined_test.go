package rclone

// M6-C04 tests: rclone check --combined for the audit (spec 10 s6.2 rows 12, 13, 15; RCL-021..023).
// Internal package on purpose: the compile-only stubs at the bottom of this file live in package rclone.

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// c04Concat joins argv groups into a fresh slice.
func c04Concat(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// c04Log is LOG(step) from 10 s6.1 with runDir.
func c04Log(runDir, step string) []string {
	return []string{"--use-json-log", "--log-file", filepath.Join(runDir, step+".rclone.jsonl"), "--log-level", "INFO"}
}

// c04Stats is STATS from 10 s6.1.
var c04Stats = []string{"--stats", "1m", "--stats-log-level", "NOTICE"}

// c04Net is NET from 10 s6.1.
var c04Net = []string{"--retries", "3", "--retries-sleep", "30s", "--low-level-retries", "10", "--timeout", "5m", "--contimeout", "60s"}

// c04NetTransfer is the net block of transfer, check, audit and restore: one attempt, 5 s sleep (phase B).
var c04NetTransfer = []string{"--retries", "1", "--retries-sleep", "5s", "--low-level-retries", "10", "--timeout", "5m", "--contimeout", "60s"}

// c04Tree is TREE with TreeOpts{} (WholeDrive=false): no --modify-window; marker and office temp excludes at
// any depth; --ignore-case so they match in any letter case.
var c04Tree = []string{"--skip-links", "--exclude", "/.AAM_TARGET_MOUNTED", "--exclude", "/.aam_write_test_*", "--exclude", "/.aam-install-canary-*", "--exclude", "/.aam-install-probe", "--exclude", "~$*", "--exclude", "~WRL*.tmp", "--exclude", "Thumbs.db", "--exclude", "desktop.ini", "--ignore-case"}

// c04CloudX is CLOUDX from 10 s6.1.
var c04CloudX = []string{"--fast-list", "--checkers", "8"}

// c04NasX is NASX from 10 s6.1 (--ignore-case-sync, not --ignore-case).
var c04NasX = []string{"--ignore-case-sync", "--checkers", "4"}

func c04AssertArgv(t *testing.T, name string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s argv mismatch\n got: %q\nwant: %q", name, got, want)
	}
}

// c04MaskRestoreLog replaces the --log-file value with "<LOG>" after checking it is <runDir>\<step>.rclone.jsonl.
// The restore step name is PROPOSED in spec 10 s6.2 (owned by spec 23), so only its place is asserted.
func c04MaskRestoreLog(t *testing.T, runDir string, argv []string) []string {
	t.Helper()
	out := append([]string(nil), argv...)
	for i := range out {
		if out[i] != "--log-file" || i+1 >= len(out) {
			continue
		}
		logPath := out[i+1]
		if filepath.Dir(logPath) != runDir || !strings.HasSuffix(logPath, ".rclone.jsonl") {
			t.Errorf("restore log file %q is not <runDir>\\<step>.rclone.jsonl", logPath)
		}
		out[i+1] = "<LOG>"
	}
	return out
}

// TestRCL021_BuildAuditOneWayFlagPosition: row 12 (gcs) and row 13 (smb) with oneWay false and true.
// --one-way is absent when oneWay is false and sits right after the diff path when true.
func TestRCL021_BuildAuditOneWayFlagPosition(t *testing.T) {
	runDir := t.TempDir()
	diff := filepath.Join(runDir, "diff.txt")
	const src = `D:\Src`

	cases := []struct {
		name   string
		kind   Kind
		remote string
		x      []string
	}{
		{"row 12 gcs", KindGCS, "aam_gcs:bkt/pfx", c04CloudX},
		{"row 13 smb", KindSMB, `\\nas\b\Data`, c04NasX},
	}
	for _, tc := range cases {
		for _, oneWay := range []bool{false, true} {
			name := tc.name
			if oneWay {
				name += " oneWay=true"
			} else {
				name += " oneWay=false"
			}

			got, err := BuildAudit(tc.kind, src, tc.remote, runDir, TreeOpts{}, oneWay, "")
			if err != nil {
				t.Fatalf("%s: BuildAudit: %v", name, err)
			}

			head := []string{"check", src, tc.remote, "--combined", diff}
			if oneWay {
				head = append(head, "--one-way")
			}
			want := c04Concat(head, c04Log(runDir, "audit"), c04Stats, c04NetTransfer, c04Tree, tc.x)
			c04AssertArgv(t, name, got, want)
		}
	}
}

// TestRCL022_BuildAuditSMBRowUsesNASX: row 13 (smb audit) ends with NASX and carries no cloud-only or
// copied-list flags (no --fast-list, no --size-only, no --files-from-raw).
func TestRCL022_BuildAuditSMBRowUsesNASX(t *testing.T) {
	runDir := t.TempDir()
	diff := filepath.Join(runDir, "diff.txt")
	const src = `D:\Src`
	const remote = `\\nas\b\Data`

	for _, oneWay := range []bool{false, true} {
		got, err := BuildAudit(KindSMB, src, remote, runDir, TreeOpts{}, oneWay, "")
		if err != nil {
			t.Fatalf("BuildAudit smb oneWay=%v: %v", oneWay, err)
		}

		head := []string{"check", src, remote, "--combined", diff}
		if oneWay {
			head = append(head, "--one-way")
		}
		want := c04Concat(head, c04Log(runDir, "audit"), c04Stats, c04NetTransfer, c04Tree, c04NasX)
		c04AssertArgv(t, "BuildAudit smb oneWay", got, want)

		for _, forbidden := range []string{"--fast-list", "--size-only", "--files-from-raw"} {
			for _, a := range got {
				if a == forbidden {
					t.Errorf("smb audit must not contain %s: %q", forbidden, got)
				}
			}
		}
		if n := len(got); n < 3 || got[n-3] != "--ignore-case-sync" || got[n-2] != "--checkers" || got[n-1] != "4" {
			t.Errorf("smb audit must end with NASX (--ignore-case-sync --checkers 4): %q", got)
		}
	}
}

// TestRCL023_BuildRestoreRow15Joins: row 15 (restore copy). With folder "" remote and dest are unchanged.
// With a folder, remote gets "/"+folder and dest gets "\"+folder (spec 10 s6.2, spec 03 s13.2 row 15).
// Always --ignore-existing, never --max-delete, --track-renames or --backup-dir.
func TestRCL023_BuildRestoreRow15Joins(t *testing.T) {
	runDir := t.TempDir()
	const dest = `D:\Restore\2026-11-29_1200`

	cases := []struct {
		name       string
		kind       Kind
		remote     string
		folder     string
		wantRemote string
		wantDest   string
		x          []string
	}{
		{"gcs folder empty", KindGCS, "aam_gcs:bkt/pfx", "", "aam_gcs:bkt/pfx", dest, c04CloudX},
		{"gcs folder Clients\\ABC", KindGCS, "aam_gcs:bkt/pfx", `Clients\ABC`, `aam_gcs:bkt/pfx/Clients/ABC`, dest + `\Clients\ABC`, c04CloudX},
		{"smb folder empty", KindSMB, `\\nas\b\Data`, "", `\\nas\b\Data`, dest, c04NasX},
	}
	for _, tc := range cases {
		got, err := BuildRestore(tc.kind, tc.remote, tc.folder, dest, runDir, TreeOpts{})
		if err != nil {
			t.Fatalf("%s: BuildRestore: %v", tc.name, err)
		}
		masked := c04MaskRestoreLog(t, runDir, got)

		want := c04Concat(
			[]string{"copy", tc.wantRemote, tc.wantDest, "--ignore-existing"},
			[]string{"--use-json-log", "--log-file", "<LOG>", "--log-level", "INFO"},
			c04Stats, c04NetTransfer, c04Tree, tc.x,
		)
		c04AssertArgv(t, tc.name, masked, want)

		for _, forbidden := range []string{"--max-delete", "--track-renames", "--backup-dir", "--size-only"} {
			for _, a := range got {
				if a == forbidden {
					t.Errorf("%s: restore must not contain %s: %q", tc.name, forbidden, got)
				}
			}
		}
	}
}
