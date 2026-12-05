//go:build livebox

package livebox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/core/status"
)

// oraSpyWriteCommands writes one commands.jsonl under runLogs\run with one record per argv.
func oraSpyWriteCommands(t *testing.T, runLogs, run string, argvs ...[]string) {
	t.Helper()
	dir := filepath.Join(runLogs, run)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, argv := range argvs {
		line, err := json.Marshal(map[string]any{"step": "fixture", "argv": argv})
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteString("\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "commands.jsonl"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestLBORA26NASAwakeRule covers CheckNASOccurrencesAwakeRule (GO-SPY-01 of the whole-drive lane): only an occurrence
// after a non-good night that found the NAS awake on 445 is held to wake 0 and shutdown 0; every other one gets the
// normal judgement.
func TestLBORA26NASAwakeRule(t *testing.T) {
	occ := func(afterNotGood, foundAwake bool, wake, shutdown int) []NASOccurrence {
		return []NASOccurrence{{Job: "backup", Target: "nas", Day: "2026-12-01", PassStatuses: []string{string(status.Success)},
			ShutdownAfterBackup: true, WokeByUs: wake > 0, WakeCalls: wake, ShutdownCalls: shutdown,
			AfterNotGood: afterNotGood, FoundAwake: foundAwake}}
	}
	cases := []struct {
		name                     string
		afterNotGood, foundAwake bool
		wake, shutdown           int
		want                     string
	}{
		{"awake_after_blocked_no_calls", true, true, 0, 0, Pass},
		{"awake_after_blocked_wrong_shutdown", true, true, 0, 1, Fail},
		{"awake_after_blocked_needless_wake", true, true, 1, 0, Fail},
		{"asleep_after_blocked_missed_wake", true, false, 0, 0, Fail},
		{"asleep_after_blocked_normal", true, false, 1, 1, Pass},
		{"after_good_missed_wake", false, false, 0, 0, Fail},        // the old wholeOccs dropped this one
		{"after_good_found_awake_no_wake", false, true, 0, 0, Fail}, // not exempt: a good night shuts the NAS down
		{"after_good_normal", false, false, 1, 1, Pass},
		{"after_good_normal_missing_shutdown", false, false, 1, 0, Fail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := CheckNASOccurrencesAwakeRule("GO-SPY-01", "backup", occ(tc.afterNotGood, tc.foundAwake, tc.wake, tc.shutdown))
			oraWantVerdict(t, c, tc.want)
		})
	}
	// The FY lane's CheckNASOccurrences ignores the new fields.
	oraWantVerdict(t, CheckNASOccurrences("GO-SPY-01", "backup", occ(true, true, 0, 0)), Fail)
	oraWantVerdict(t, CheckNASOccurrences("GO-SPY-01", "backup", occ(true, true, 1, 1)), Pass)
}

// TestLBORA26NASOccurrences covers GO-SPY-01 (job backup), GO-SPY-03 (job weekly_audit) and GO-SPY-02.
func TestLBORA26NASOccurrences(t *testing.T) {
	nasBackup := func(passes []string, shutdownAfter, wokeByUs bool, wake, shutdown int) NASOccurrence {
		return NASOccurrence{Job: "backup", Target: "nas", Day: "2026-12-01", PassStatuses: passes,
			ShutdownAfterBackup: shutdownAfter, WokeByUs: wokeByUs, WakeCalls: wake, ShutdownCalls: shutdown}
	}
	one := func(o NASOccurrence) []NASOccurrence { return []NASOccurrence{o} }
	success := []string{string(status.Success)}

	t.Run("spy01_pass_all_success_shutdown_once", func(t *testing.T) {
		c := CheckNASOccurrences("GO-SPY-01", "backup", one(nasBackup(success, true, true, 1, 1)))
		oraWantVerdict(t, c, Pass)
	})

	t.Run("spy01_pass_failed_pass_no_shutdown", func(t *testing.T) {
		c := CheckNASOccurrences("GO-SPY-01", "backup", one(nasBackup([]string{"FAILED"}, true, true, 1, 0)))
		oraWantVerdict(t, c, Pass)
	})

	t.Run("spy01_pass_partial_is_not_success", func(t *testing.T) {
		c := CheckNASOccurrences("GO-SPY-01", "backup",
			one(nasBackup([]string{"SUCCESS", "PARTIAL"}, true, true, 1, 0)))
		oraWantVerdict(t, c, Pass)
	})

	t.Run("spy01_pass_skipped_files_is_good", func(t *testing.T) {
		for _, s := range []status.Status{status.SkippedFiles} {
			c := CheckNASOccurrences("GO-SPY-01", "backup", one(nasBackup([]string{string(s)}, true, true, 1, 1)))
			oraWantVerdict(t, c, Pass)
		}
	})

	t.Run("spy01_pass_shutdown_after_off_no_shutdown", func(t *testing.T) {
		c := CheckNASOccurrences("GO-SPY-01", "backup", one(nasBackup(success, false, true, 1, 0)))
		oraWantVerdict(t, c, Pass)
	})

	t.Run("spy01_pass_nas_was_awake_no_shutdown", func(t *testing.T) {
		c := CheckNASOccurrences("GO-SPY-01", "backup", one(nasBackup(success, true, false, 1, 0)))
		oraWantVerdict(t, c, Pass)
	})

	t.Run("spy01_fail_should_shutdown_but_did_not", func(t *testing.T) {
		c := CheckNASOccurrences("GO-SPY-01", "backup", one(nasBackup(success, true, true, 1, 0)))
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "shutdown called 0 times, want 1")
	})

	t.Run("spy01_fail_shutdown_after_failed_pass", func(t *testing.T) {
		c := CheckNASOccurrences("GO-SPY-01", "backup", one(nasBackup([]string{"FAILED"}, true, true, 1, 1)))
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "shutdown called 1 times, want 0")
	})

	t.Run("spy01_fail_no_passes_with_shutdown", func(t *testing.T) {
		// An occurrence without passes never counts as all SUCCESS.
		c := CheckNASOccurrences("GO-SPY-01", "backup", one(nasBackup(nil, true, true, 1, 1)))
		oraWantVerdict(t, c, Fail)
	})

	t.Run("spy01_fail_wake_not_called", func(t *testing.T) {
		c := CheckNASOccurrences("GO-SPY-01", "backup", one(nasBackup(success, false, false, 0, 0)))
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "wake called 0 times, want 1")
	})

	t.Run("spy01_not_run_only_cloud_occurrence", func(t *testing.T) {
		cloud := NASOccurrence{Job: "backup", Target: "cloud", Day: "2026-12-01", PassStatuses: success, WakeCalls: 9}
		c := CheckNASOccurrences("GO-SPY-01", "backup", one(cloud))
		oraWantVerdict(t, c, NotRun)
	})

	t.Run("spy01_other_targets_ignored_when_nas_ok", func(t *testing.T) {
		cloud := NASOccurrence{Job: "backup", Target: "cloud", Day: "2026-12-01", PassStatuses: success, WakeCalls: 9}
		c := CheckNASOccurrences("GO-SPY-01", "backup", []NASOccurrence{cloud, nasBackup(success, true, true, 1, 1)})
		oraWantVerdict(t, c, Pass)
	})

	t.Run("spy03_weekly_audit_pass_and_fail", func(t *testing.T) {
		audit := NASOccurrence{Job: "weekly_audit", Target: "nas", Day: "2026-12-06", PassStatuses: success,
			ShutdownAfterBackup: true, WokeByUs: true, WakeCalls: 1, ShutdownCalls: 1}
		oraWantVerdict(t, CheckNASOccurrences("GO-SPY-03", "weekly_audit", one(audit)), Pass)
		audit.ShutdownCalls = 0
		c := CheckNASOccurrences("GO-SPY-03", "weekly_audit", one(audit))
		oraWantVerdict(t, c, Fail)
		if c.ID != "GO-SPY-03" {
			t.Fatalf("id %s", c.ID)
		}
	})

	t.Run("spy03_not_run_without_audit_occurrence", func(t *testing.T) {
		oraWantVerdict(t, CheckNASOccurrences("GO-SPY-03", "weekly_audit", one(nasBackup(success, true, true, 1, 1))), NotRun)
	})

	t.Run("spy02_pass_two_passes_wake_once", func(t *testing.T) {
		occ := nasBackup([]string{"SUCCESS", "SUCCESS"}, false, false, 1, 0)
		oraWantVerdict(t, CheckWakePerPass(one(occ)), Pass)
	})

	t.Run("spy02_fail_two_passes_wake_twice", func(t *testing.T) {
		occ := nasBackup([]string{"SUCCESS", "SUCCESS"}, false, false, 2, 0)
		c := CheckWakePerPass(one(occ))
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "wake called 2 times, want 1")
	})

	t.Run("spy02_not_run_single_pass_only", func(t *testing.T) {
		oraWantVerdict(t, CheckWakePerPass(one(nasBackup(success, false, false, 1, 0))), NotRun)
	})

	t.Run("spy02_not_run_two_pass_weekly_audit_is_not_backup", func(t *testing.T) {
		audit := NASOccurrence{Job: "weekly_audit", Target: "nas", PassStatuses: []string{"SUCCESS", "SUCCESS"}, WakeCalls: 3}
		oraWantVerdict(t, CheckWakePerPass(one(audit)), NotRun)
	})
}

// TestLBORA27CallScopeShutdownLock covers GO-SPY-04, GO-SPY-05 and GO-LOCK-01.
func TestLBORA27CallScopeShutdownLock(t *testing.T) {
	t.Run("spy04_pass_only_nas_backup_and_audit_calls", func(t *testing.T) {
		calls := []NASCall{
			{Op: "wake", Job: "backup", Target: "nas", Day: "2026-12-01"},
			{Op: "shutdown", Job: "weekly_audit", Target: "nas", Day: "2026-12-06"},
		}
		oraWantVerdict(t, CheckNASCallScope(calls), Pass)
	})

	t.Run("spy04_pass_no_calls", func(t *testing.T) {
		c := CheckNASCallScope(nil)
		oraWantVerdict(t, c, Pass)
		if c.Observed != "0 NAS spy calls" {
			t.Fatalf("observed %v", c.Observed)
		}
	})

	t.Run("spy04_fail_call_on_rollover_job", func(t *testing.T) {
		c := CheckNASCallScope([]NASCall{{Op: "wake", Job: "rollover", Target: "nas", Day: "2026-04-01"}})
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "2026-04-01 wake on job rollover")
	})

	t.Run("spy04_fail_call_on_cloud_row", func(t *testing.T) {
		c := CheckNASCallScope([]NASCall{{Op: "wake", Job: "backup", Target: "cloud", Day: "2026-12-01"}})
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, `target "cloud"`)
	})

	t.Run("spy05_pass_clean_commands", func(t *testing.T) {
		runLogs := t.TempDir()
		oraSpyWriteCommands(t, runLogs, "r1", []string{"rclone.exe", "copy", `C:\x\y`})
		oraWantVerdict(t, CheckNoShutdownBinary(runLogs), Pass)
	})

	t.Run("spy05_pass_empty_run_logs", func(t *testing.T) {
		oraWantVerdict(t, CheckNoShutdownBinary(t.TempDir()), Pass)
	})

	t.Run("spy05_fail_shutdown_exe_full_path", func(t *testing.T) {
		runLogs := t.TempDir()
		oraSpyWriteCommands(t, runLogs, "r1", []string{`C:\Windows\System32\shutdown.exe`, "/s", "/t", "0"})
		c := CheckNoShutdownBinary(runLogs)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "shutdown.exe")
	})

	t.Run("spy05_fail_shutdown_exe_not_argv0_any_case", func(t *testing.T) {
		runLogs := t.TempDir()
		oraSpyWriteCommands(t, runLogs, "r2", []string{"cmd.exe", "/c", "SHUTDOWN.EXE", "/r"})
		oraWantVerdict(t, CheckNoShutdownBinary(runLogs), Fail)
	})

	t.Run("spy05_fail_run_logs_unreadable", func(t *testing.T) {
		oraWantVerdict(t, CheckNoShutdownBinary(filepath.Join(t.TempDir(), "gone")), Fail)
	})

	t.Run("spy05_fail_malformed_record", func(t *testing.T) {
		runLogs := t.TempDir()
		dir := filepath.Join(runLogs, "r3")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "commands.jsonl"), []byte("{not json\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		oraWantVerdict(t, CheckNoShutdownBinary(runLogs), Fail)
	})

	t.Run("lock01_pass_absent", func(t *testing.T) {
		c := CheckLockAbsent(filepath.Join(t.TempDir(), "backup.lock"))
		oraWantVerdict(t, c, Pass)
		if c.Observed != "absent" {
			t.Fatalf("observed %v", c.Observed)
		}
	})

	t.Run("lock01_fail_present", func(t *testing.T) {
		lock := filepath.Join(t.TempDir(), "backup.lock")
		if err := os.WriteFile(lock, []byte("pid 1"), 0o644); err != nil {
			t.Fatal(err)
		}
		c := CheckLockAbsent(lock)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "still exists")
	})
}

// TestLBORA28ArgvInLaneAndOrphans covers GO-ARGV-01 (commands.jsonl fixtures) and GO-ORPH-01 (injected process list).
func TestLBORA28ArgvInLaneAndOrphans(t *testing.T) {
	const lane = `C:\AAMLivebox\dev`
	hosts := []string{"nas01"}

	// argvCheck writes one record with argv and runs GO-ARGV-01 over it.
	argvCheck := func(t *testing.T, argv ...string) Check {
		t.Helper()
		runLogs := t.TempDir()
		oraSpyWriteCommands(t, runLogs, "run", argv)
		return CheckArgvInLane(runLogs, lane, hosts)
	}

	t.Run("argv01_pass_paths_in_lane_and_allowed_unc", func(t *testing.T) {
		runLogs := t.TempDir()
		oraSpyWriteCommands(t, runLogs, "run",
			[]string{`C:\Program Files\rclone\rclone.exe`, "copy", `C:\AAMLivebox\dev\bucket\x`, `--backup-dir=C:\AAMLivebox\dev\_versions\s`},
			[]string{"rclone.exe", "copy", `\\nas01\share\fy`, `c:\aamlivebox\dev\x`},
			[]string{"rclone.exe", "copy", `aam_gcs:C:\AAMLivebox\dev\bucket\fy`, "x"},
		)
		c := CheckArgvInLane(runLogs, lane, hosts)
		oraWantVerdict(t, c, Pass)
	})

	t.Run("argv01_pass_argv0_is_not_checked", func(t *testing.T) {
		oraWantVerdict(t, argvCheck(t, `D:\Tools\rclone.exe`, "version"), Pass)
	})

	t.Run("argv01_pass_remote_equal_to_bucket", func(t *testing.T) {
		oraWantVerdict(t, argvCheck(t, "rclone.exe", `aam_gcs:C:\AAMLivebox\dev\bucket`), Pass)
	})

	t.Run("argv01_fail_path_outside_lane", func(t *testing.T) {
		c := argvCheck(t, "rclone.exe", "copy", `C:\Users\malliath\Desktop\x`)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, `argv path C:\Users\malliath\Desktop\x outside`)
	})

	t.Run("argv01_fail_sibling_folder_with_lane_prefix", func(t *testing.T) {
		c := argvCheck(t, "rclone.exe", "copy", `C:\AAMLivebox\dev2\x`)
		oraWantVerdict(t, c, Fail)
	})

	t.Run("argv01_fail_unc_host_not_allowed", func(t *testing.T) {
		c := argvCheck(t, "rclone.exe", "copy", `\\otherhost\share\x`)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "not on an allowed host")
	})

	t.Run("argv01_fail_remote_outside_bucket", func(t *testing.T) {
		c := argvCheck(t, "rclone.exe", "copy", `aam_gcs:C:\AAMLivebox\dev\other`)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "outside")
	})

	t.Run("argv01_not_run_no_records", func(t *testing.T) {
		runLogs := t.TempDir()
		c := CheckArgvInLane(runLogs, lane, hosts)
		oraWantVerdict(t, c, NotRun)
	})

	t.Run("argv01_fail_run_logs_unreadable", func(t *testing.T) {
		oraWantVerdict(t, CheckArgvInLane(filepath.Join(t.TempDir(), "gone"), lane, hosts), Fail)
	})

	t.Run("orph01_pass_rclone_outside_lane_and_other_tool_inside", func(t *testing.T) {
		procs := []LiveProcess{
			{Image: `C:\Program Files\rclone\rclone.exe`, CmdLine: `rclone copy C:\Users\x\y`},
			{Image: `C:\Windows\explorer.exe`, CmdLine: `explorer C:\AAMLivebox\dev\x`},
		}
		oraWantVerdict(t, CheckNoOrphanRclone(lane, procs), Pass)
	})

	t.Run("orph01_fail_live_rclone_under_lane", func(t *testing.T) {
		procs := []LiveProcess{
			{Image: `C:\Program Files\rclone\rclone.exe`, CmdLine: `"C:\Program Files\rclone\rclone.exe" copy C:\AAMLivebox\dev\x\y`},
		}
		c := CheckNoOrphanRclone(lane, procs)
		oraWantVerdict(t, c, Fail)
		oraWantEvidence(t, c, "live rclone.exe under lane")
	})

	t.Run("orph01_fail_case_and_slash_insensitive", func(t *testing.T) {
		procs := []LiveProcess{{Image: "rclone.exe", CmdLine: "rclone copy c:/aamlivebox/dev/x"}}
		oraWantVerdict(t, CheckNoOrphanRclone(lane, procs), Fail)
	})

	t.Run("orph01_fail_trailing_separator_on_root", func(t *testing.T) {
		procs := []LiveProcess{{Image: "rclone.exe", CmdLine: `rclone copy C:\AAMLivebox\dev\x`}}
		oraWantVerdict(t, CheckNoOrphanRclone(lane+`\`, procs), Fail)
	})

	// Expected to FAIL against the current code: a process under the sibling folder dev2 is not under the
	// lane dev, but CheckNoOrphanRclone matches the lane root as a bare substring (strings.Contains),
	// unlike GO-ARGV-01 which compares whole path segments. Reported as a bug.
	t.Run("orph01_sibling_folder_is_not_under_lane", func(t *testing.T) {
		procs := []LiveProcess{{Image: "rclone.exe", CmdLine: `rclone copy C:\AAMLivebox\dev2\x`}}
		oraWantVerdict(t, CheckNoOrphanRclone(lane, procs), Pass)
	})
}
