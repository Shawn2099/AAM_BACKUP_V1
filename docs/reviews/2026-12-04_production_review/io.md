# io.md: production review of rclone, cloud, nas, source, winsys, paths

Snapshot: `C:\Users\malliath\Desktop\aam_review_snapshot` (80e56ae). Paths below are relative to `v2/`.

Summary: no BLOCKER found. The rclone argv, exit-code and log handling fail closed everywhere I traced. An error is never read as success: `cleanRun` needs exit 0, a stats object, `errors==0` and no error or generic line, and an unreadable log gives empty evidence and FAILED. Child processes are always in a kill-on-close job. The NAS password goes only into WNetAddConnection2W and the GCS key only into the child environment, never into argv or logs. The VSS primitives are strict and idempotent.

There are three MEDIUM findings: one verified by a test (P70 on the live drive), one data-loss risk in `_versions` (live retry), and one local secret-exposure risk (Root owner).

## Findings

### IO-1 MEDIUM (VERIFIED): the probe calls a byte-range-locked file "readable", so P70 fails when reading from the drive
`internal/source/probe.go:283-292`
```go
f, err := os.Open(p)
...
var b [1]byte
if _, err := f.Read(b[:]); err != nil && !errors.Is(err, io.EOF) {
    return false, err.Error()
}
return true, ""
```
- **What is wrong:** the probe reads only byte 0. Database and accounting programs lock a record or page range, not byte 0. rclone reads the whole file and fails with `another process has locked a portion of the file`, but the probe succeeds. `DecideRerun` then refuses with `probe_readable` (`rclone/rerun.go:140`). The pass ends PARTIAL `AAM-RUN-02` instead of SKIPPED_FILES. Deletions are not applied (rclone logs "not deleting files as there were IO errors"), and this repeats every night while the program holds the file open.
- **Proof:** a throwaway test in scratch (`scratchpad/ioj/main.go`) creates a 1 MiB file and runs `LockFileEx` exclusive on bytes 4096-8191 through a second handle. The probe logic returns `readable=true`. A full read fails with "The process cannot access the file because another process has locked a portion of the file."
- **Why the proof test misses it:** `rclone/locked_proof_windows_test.go:74` locks from offset 0 with length 0xFFFFFFFF, which covers byte 0.
- **Precondition:** this happens only when the pass reads the drive, not a snapshot (VSS ignores locks). That covers a source that cannot be snapshotted (`CannotSnapshot`: network path, FAT, removable), a failed VSS create (P54 FromDrive), and the P175 live-drive retry.
- **Rule broken:** P70 (locked files are skipped and named, the run ends SKIPPED_FILES); deletions not mirrored.
- **Fix:** for a file, read to EOF (`io.Copy(io.Discard, f)`; at most 200 candidates). Alternatively, report not readable when any read returns ERROR_LOCK_VIOLATION (33).

### IO-2 MEDIUM (LIKELY): the live-drive retry reuses the first attempt's `_versions` folder and can overwrite the previous night's saved version
- **Code:** `internal/core/runner/pipeline_pass.go:419` (`versionsAt, syncStep = p.live.syncStarted, liveRetryStep`), then `:455` `backupDir = v.VersionsDir(row.FY, versionsAt)`, then `rclone/argv.go:317` `--backup-dir`.
- **What is wrong:** with `--backup-dir`, rclone overwrites a file that already exists in the backup folder. `repairVersionsDir` (`pipeline_check.go:280-293`) and ARCHITECTURE s12 already rely on this: "rclone overwrites a file already in the backup folder".
- **Scenario:**
  1. Attempt 1 reads snapshot T0 and replaces NAS `X` (last night's copy moves to `_versions\<stamp>_FYxx\X`).
  2. The snapshot is then dropped. This is the trigger of the live retry (P175).
  3. `X` changes on the drive again before the retry. Nightly Tally or Access writes, or a user working late, are enough.
  4. The live retry sees NAS `X` (the T0 copy) differ from the drive, so it moves it into the same `_versions\<stamp>_FYxx\X`. That replaces last night's version.
- **Result:** the only NAS copy of the previous version is lost. The cloud keeps at most 2 (P205).
- **Why the skip rerun is safe:** it reads the same snapshot, so files it already copied are not moved again.
- **Rule broken:** CORE-6 / P205 ("NAS `_versions` (90 days, every version) is the deep history").
- **Note:** ARCHITECTURE s5 (P175) and s6 [d6] say the retry uses "the same `_versions` folder", so this change needs an owner decision.
- **Confidence:** LIKELY. The mechanism is documented and used by the repair; it has not been run with real rclone for the live retry.
- **Fix:** give the live retry its own stamp, the way `repairVersionsDir` does (its start time, plus one minute when that equals the first attempt's stamp).

### IO-3 MEDIUM (LIKELY): the Root ACL never sets the owner, so a pre-created `%ProgramData%\AAM` keeps a non-admin owner who can read every secret
`internal/winsys/acl.go:438-444`
```go
{root, "/grant", sidSystem + ":(OI)(CI)F", sidAdministrators + ":(OI)(CI)F"},
{root, "/inheritance:r"},
{root, "/remove:g", sidUsers, sidAuthenticated, sidEveryone},
```
- **Install order:** `internal/setup/install.go:181-185` runs `EnsureDirs` (MkdirAll accepts an existing folder), then `ApplyRootACL`. No `/setowner` appears anywhere in the code (grep).
- **What is wrong:** by default, ProgramData lets Users create folders, and the creator becomes the owner. If a local non-admin user creates `C:\ProgramData\AAM` before installation, they stay the owner after these icacls calls. An owner always has implicit READ_CONTROL and WRITE_DAC, so they can grant themselves read on `secrets.dpapi`.
- **Why that exposes every secret:** the secrets use machine-scope DPAPI (`winsys/dpapi_windows.go:29`, `cryptprotectLocalMachine`, no entropy), which any local process can decrypt. That exposes the GCS key, NAS password and SMTP password. The same owner can also replace config.toml.
- **Rule broken:** brief item 8 (no secret exposure); the service ACL comment "grants SYSTEM and Administrators only".
- **Fix:** add `{root, "/setowner", "*S-1-5-32-544", "/T", "/C"}` before the grants, in both `ACLRootArgv` and `ACLRootRepairArgv`. Alternatively, refuse to install over an existing Root whose owner is not SYSTEM or Administrators.

### IO-4 LOW (VERIFIED): a partial cleanup whose log cannot be read is recorded as clean
`internal/rclone/partials.go:360-366`
```go
if f, err := os.Open(LogPath(runDir, step)); err == nil {
    ev, perr := ParseRunEvidence(f)
    _ = f.Close()
    if perr == nil { out.Deleted = ev.CloudDeleted }
}
```
- **What is wrong:** when the open or parse fails, `Deleted` is empty and `Err` stays "" (exit 0). The row shows "nothing deleted", and the defence-in-depth name check (`:377-382`) never runs. So a wrong filter that deleted client files would not be flagged.
- **Fix:** set `out.Err = "log_unreadable: ..."` on an open or parse error.

### IO-5 LOW (VERIFIED absence; impact LIKELY): rclone's config file is not pinned
- **Code:** `internal/rclone/exec.go:233` `cmd.Env = ChildEnv(os.Environ(), req.Env)`.
- **What is wrong:** `ChildEnv` strips the parent's `RCLONE_*`, but no product code sets `RCLONE_CONFIG` or `--config` (grep; only the proof test does). rclone v1.76 therefore loads `rclone.conf` from beside `rclone.exe` or from the LocalSystem profile if one exists. A `[aam_gcs]` section there adds keys the environment does not set (for example `endpoint`, `location`, `object_acl`), which can redirect or alter uploads.
- **Who can exploit it:** only someone who can write to Bin or the system profile, which needs admin.
- **Fix:** add `RCLONE_CONFIG=<an empty, ACL-protected file under Root>` (or rclone's empty-config option) to every child environment.

### IO-6 LOW (LIKELY): the probe and marker network flags can outlast the step limit, so a network outage is reported as a tool hang
- **Code:** `internal/rclone/argv.go:128`: `--retries 3 --retries-sleep 30s --low-level-retries 10 --timeout 5m --contimeout 60s`. The step limits are `StepLimitProbe`/`StepLimitMarker` = 5 min (`:37-38`).
- **Scenario:** a black-holed route to GCS (dial hangs). One attempt can take up to 10 × 60 s. Tool.Run kills the probe at 5 min with `Killed="wall"`, and `measureFailure` (`core/runner/measure.go:94`) returns `AAM-TOOL-02`. The mail then names the tool instead of `AAM-CLD-01`, and the transport classifier never runs.
- **Fix:** make retries × low-level retries × contimeout fit the step limit (for example `--low-level-retries 3`, `--contimeout 20s`). Alternatively, classify a killed probe with `TransportFault` on the lines it did log.

### IO-7 LOW (LIKELY): boot_id comes from the wall clock, so a clock step makes a crash count as a reboot
- **Code:** `internal/winsys/process_windows.go:391-399` with `boot_id.go:11-13` (`now - GetTickCount64`, rounded to the minute) and `parse.go:28-44` (`DifferentBoot`: more than 120 s apart).
- **Scenario:** the clock is stepped by more than 2 minutes within one boot. Examples: w32time corrects a bad RTC after the service started, a VM time resync, or a manual fix of a known-skewed client server. Every boot_id computed after the step then differs from the stored one, so a service crash in the same boot is swept as `reboot` (`core/runner/sweep.go:36`), not `crash`. It is then not counted toward `CrashLoopAbandons`. The 4-cut limit still bounds it.
- **Fix:** use a boot-stable value that does not depend on the clock, for example the boot counter `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management\PrefetchParameters\BootId`.

### IO-8 LOW (VERIFIED, defence in depth; documented gap): the NAS purge function runs on an unverified clock and accepts 7 days
- **Code:** `internal/nas/versions.go:136` skips only `SKEWED`. `UNVERIFIED`, and a nil `ClockResult`, purge.
- **Why it is not live:** the live caller gates it with `guard.PurgeAllowed(b.clockKind)` (`core/runner/pipeline.go:907`). However `core/runner/post.go:14` `postVersionsPurge` calls `PurgeVersions` with no clock gate. It has no caller today.
- **Retention:** `config/validate.go:111` allows a retention of 7 days, while ARCHITECTURE s7 [d6] requires at least 30.
- **Status:** ARCHITECTURE s7 already lists "it must run only on a confirmed clock" as open.
- **Fix:** purge only on `ClockOK` inside `PurgeVersions`, delete the unused `postVersionsPurge`, and raise the bound to 30.

## SUSPECT (not counted)
- **S1:** `rclone/transport.go:438`. The GCS `bucket` rule matches `directory not found`, and the scan does not exclude source-side lines. On a drive read, a source subfolder deleted mid-run logs `error reading source directory: directory not found`. If the rerun is then refused (the probe finds the path missing, so it is "readable"), `ClassifyPass` (`pass.go:96`) can end the pass FAILED `AAM-CLD-06` ("bucket missing"). Windows "Access is denied." does not match the GCS permission patterns, so that case is fine.
- **S2:** `rclone/pass.go:63`. The same vanished subfolder can make rclone exit 3 (its last error is ErrorDirNotFound). Exit 3 is read as a source-root failure: FAILED `AAM-SRC-01`, no rerun, no retry. This affects drive reads only; a snapshot cannot change.
- **S3:** `winsys/snapshot_vss.go:18` with `core/snap/snap.go:336-376`. A create that times out leaves a ClientAccessible snapshot whose ID is never learned. By design (P67) it is only reported as a suspect, never deleted, so repeated timeouts can fill the shadow storage. This is a design choice, noted for the 14-night watch.

## Checked and found correct (no finding)
- **Exit codes:**
  - spawn, stop, kill and deadline are handled before any exit code;
  - exit 0 needs a clean log;
  - exit 3 and 7 never become success;
  - an unforeseen code means no rerun and FAILED `AAM-TOOL-04`.
- **Log parsing:**
  - the attempt-marker logic picks the final attempt correctly (traced against rclone's retry loop);
  - "Fatal error received" is classed fatal through its text;
  - a torn last line or a line over 1 MiB ends in StatsGap, so there is no rerun.
- **Child processes:**
  - rclone and PowerShell/system tools run in KILL_ON_JOB_CLOSE jobs;
  - wall, deadline, stall and stop kills each wait on `waitCh`;
  - tools are started by full System32 path from an allow-list.
- **Partial cleanup** deletes only `*.{{[0-9a-f]{8}}}.aampartial` under the year folder, never `_versions`.
- **Exclude list:** escaping, the trailing-space `[ ]` rule, control-character, BOM and `..` refusals, and folder coverage all check out.
- **VSS:**
  - the scripts are constants and values reach them through the environment;
  - the result-line parse is strict;
  - delete success is decided by the listing, not by vssadmin;
  - the alias removal is exact-match and idempotent;
  - core/snap writes the ledger intent before the create and releases with `WithoutCancel`.
- **Service:**
  - Stopped is not forwarded early, so the SCM sees the real exit code (9 restart, 8 panic);
  - recovery is 60/300/900 s, then none, with a 24 h reset and `onNonCrash=true`.
- **SMB:**
  - the password goes only into the WNet call and is zeroed after it;
  - 1219 is cancelled and retried;
  - a bare share root gets a trailing backslash;
  - whole-drive mode requires a folder below the share (`config/validate.go:213`), so `_versions` at the parent is valid.

## Files read fully
- **rclone:** argv.go, checkrepair.go, classify.go, combined.go, deletions.go, evidence.go, excludelist.go, exec.go, jsonlog.go, lines.go, partials.go, pass.go, rerun.go, skiperrors.go, stats.go, transport.go, version.go (17)
- **cloud:** env.go, gcs.go, local.go (3)
- **nas:** connect.go, finish_occurrence.go, prepare.go, purge_target.go, shutdown.go, smb.go, versions.go, wake.go (8)
- **source:** fyfolders.go, mtimes.go, oddnames.go, probe.go, times.go, times_other.go, times_windows.go, walk.go (8)
- **paths:** paths.go, root_other.go, root_windows.go, seams_testseams.go (4)
- **winsys (39):** acl.go, acl_windows.go, adpaths.go, adpaths_windows.go, arp.go, arp_windows.go, boot_id.go, disk.go, disk_windows.go, dosdevice_other.go, dosdevice_windows.go, dpapi_windows.go, elevate_windows.go, eventlog_windows.go, iface.go, jobobject_windows.go, labtool_testseams.go, longpaths.go, longpaths_windows.go, parse.go, process_windows.go, real.go, realpath_other.go, realpath_windows.go, service_windows.go, snapshot.go, snapshot_alias.go, snapshot_vss.go, sysinfo.go, sysinfo_windows.go, systool_windows.go, task.go, task_windows.go, timesvc.go, user_windows.go, volume_windows.go, winsys.go, wnet.go, wnet_windows.go
- **Skimmed:** winsys/fakes_other.go (`!windows` only, never in the release build), winsys/snapshot_fake.go (test fake, no product caller).
- **Cross-checked outside my area:** core/runner pipeline_pass.go (runSync, decideRerun, versions dir), pipeline_check.go:280-300, pipeline.go:890-915, post.go, finish.go:60-110, measure.go:85-101, sweep.go; core/snap/snap.go:120-215 and 330-385; app/nas_wiring.go; setup/service.go and install.go; config/validate.go:111 and 213; ARCHITECTURE s5-s7 and s12; DECISIONS P107, P174, P175, P202-P206.

COVERAGE: 79 files read fully, 2 skimmed
