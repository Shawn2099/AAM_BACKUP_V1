# 23 internal/restore - interactive "aam restore": copy a backup into a new folder, never overwrite

## s1 Purpose and scope

Implements H12 (restore), F25 and the v1 `09_restore_from_gcs.bat` prompt flow: numbered prompts choose the target
(cloud or NAS), the financial year, the folder and the point in time; rclone copies into a new empty folder
(default `RestoreRoot\<stamp>`); nothing is ever overwritten. A Start-menu shortcut "Restore from cloud" runs it.
Cloud restores only the **current** version of each object (rclone cannot list noncurrent GCS versions, GO
spike); older versions go through the Cloud Console runbook (SPK-13, `plan/RUNBOOK_gcs_noncurrent_restore.md`, shipped as `docs/runbooks/gcs-noncurrent-restore.md`).
NAS restore is mainly Explorer copy (dashboard Restore page, spec 17); this verb also supports it.

## s2 Files

`internal/restore/restore.go` (prompts, listing, copy), `internal/restore/restore_test.go` (RST-*).

## s3 Public API

```go
type Env struct {
    In io.Reader; Out io.Writer
    Paths paths.Paths; Config *config.Config; Secrets *secrets.Store
    Tool rclone.Tool; Now func() time.Time; Log *slog.Logger
    Win WinOps // R3: winsys subset, names = 21 s3: IsElevated, RunElevated, DiskFreeBytes, ApplyACL, AccountSID, CurrentUser, NotifyConsoleClose, plus the shared interfaces winsys.WNet and winsys.Ports
}
func Run(ctx context.Context, e Env) int   // exit 0 restored, 1 anything else, 3 not elevated and UAC declined/failed (03 s15, ER-02); called by cli
```

### s3.1 Required from other modules

| Module (spec) | Needed |
|---|---|
| rclone (10) | `Tool.Run(ctx, step, args, env, runDir, limit, onStats)` with a stats callback; argv builder for 03 s13 row 15 (`copy ... --ignore-existing`), row 4 (`size --json`) and PROPOSED row 16 `restore_list` (`lsjson <path> --max-depth 1 --dirs-only --no-mimetype` + LOG + NET); `RcloneVersion` check (row 1) |
| cloud (11) | `New(cfg, secrets)` -> `Root()`, `Remote(pass)`, `Env()` (RCLONE_CONFIG_AAM_GCS_*) |
| nas (12) | R3: `nas.New(Options)` then `(*SMB).Prepare(ctx, log, PrepareOptions{NoWake: true})` (port 445 probe + WNet connect, never wakes the NAS; ADDED-R3 in 12, NEEDED FROM OWNER) and `winsys.WNet.Cancel` for the disconnect (nas uses `nas.username` + `nas_password` when set) |
| core/fy (05) | `Of`, `Prev`, `Next`, `Parse`, `Name` |
| winsys (21) | `IsElevated`, `RunElevated(exe string, args []string) error` (ShellExecute "runas"), `DiskFreeBytes` (R3: 21's name; 07's `DiskFree` is an alias), `ApplyACL` + `ACLPrivateDirArgv` + `AccountSID`, `NotifyConsoleClose` |
| paths (28) | `Paths.RcloneExe()` (R3: 28's name) |

## s4 Data owned

Writes only `RestoreRoot\<YYYYMMDD-HHmmss>\...` (03 s10.1) or the user-chosen empty folder, and the rclone log
`<dest>.restore-log\` (PROPOSED-ADD path, s15) holding `restore.rclone.jsonl`, `commands.jsonl`, stdout/stderr.
Reads config and secrets. Writes nothing to the DB or settings. Never touches the source or the targets.

## s5 States and transitions

Prompt sequence: `elevate -> target -> fy -> point_in_time -> folder -> destination -> confirm -> copy -> done`.
Every prompt accepts `q` = quit (exit 1, "Nothing was restored."). Invalid input re-asks the same prompt (max 5
times, then exit 1).

## s6 Algorithms

1. **Elevation** (R3, ER-02: every verb needs elevation; restore self-elevates because a Start-menu shortcut cannot carry the
   "run as administrator" bit): not elevated -> print "Restore needs administrator rights. Press Enter and allow the Windows
   prompt." wait for Enter, `winsys.RunElevated(self, ["restore"])` (opens a NEW elevated console), exit 0 when it started
   (the elevated copy does the work), **3** when the UAC prompt was declined or `RunElevated` failed. An already-elevated run
   skips this step.
2. **rclone version** (row 1): mismatch -> "Backup tool version mismatch (AAM-TOOL-01)" exit 1.
3. **Target**: if `[nas]` absent, cloud is chosen without a prompt. Else "1) Online backup (Google Cloud)  2)
   Office NAS". 
4. **FY** (fy mode only; whole_drive skips): list folders at the target root with `restore_list` (cloud
   `aam_gcs:<bucket>[/<prefix>]`, NAS `nas.path`); keep names matching the FY regex, sorted newest first; numbered.
   None -> "No financial-year folders were found in the backup." exit 1.
5. **Point in time**:
   - cloud: no prompt; print "Cloud restores the newest copy of each file. For an older version, use the Google
     Cloud Console (see the runbook gcs-noncurrent-restore.md) or call support."
   - NAS: "1) Latest copy (the mirror)" then each `_versions` folder, newest first, from `restore_list` of
     `<nas.path>\_versions` (fy mode: names `^\d{4}-\d{2}-\d{2}_\d{4}_<FY>$`) or `<parent of nas.path>\_versions`
     (whole_drive: `^\d{4}-\d{2}-\d{2}_\d{4}$`), shown as "D Mon YYYY HH:MM". Text: "A versions folder holds only
     the files that the backup at that time replaced or deleted, as they were before. It is not a full copy."
     Missing `_versions` (exit 3) -> only option 1.
   - NAS access: `Prepare(ctx, log, PrepareOptions{NoWake: true})` (R3): port 445 closed -> "The NAS is off or not reachable. Switch it on, or restore from
     the cloud." exit 1. Connect failure -> print the error (1219/access denied text) exit 1. Disconnect (`WNet.Cancel`) at the end
     only if this run connected.
6. **Folder**: `restore_list` of the chosen base (`base` = root\FY, root (whole_drive), or the versions folder):
   "0) Everything", 1..n sub-folders (sorted by name), "p) Type a path". A typed path is relative, uses `\` or `/`,
   must not contain `..` segments, `:`, a leading separator, or control characters; it is checked with
   `restore_list` (exit 3 = "not found", re-ask).
7. **Destination**: default `RestoreRoot\<YYYYMMDD-HHmmss>` (IST now). Enter accepts it; else the user types an
   absolute local path `X:\...` (no UNC). Refuse: a path inside `source.path` ("Never restore into the live
   data."), inside `nas.path`, or an existing folder that is not empty (re-ask).
   **Containment check (R3, FIXLIST R)** `inside(child, parent)`: both paths are made absolute, `\\?\` prefix removed,
   cleaned, and every existing ancestor is resolved with `filepath.EvalSymlinks` (junctions and symlinks followed; the
   resolution also expands 8.3 short names, UNVERIFIED RST-020), the not-yet-existing tail is appended unresolved; the
   comparison is **case-insensitive** (`strings.EqualFold` per path element, `/` and `\` equal) and element-wise (so
   `C:\Data2` is not inside `C:\Data`); a destination that is itself a reparse point (symlink/junction) is refused
   ("Choose a normal folder."). An unresolvable parent (error other than not-exist) refuses fail-closed.
   **Creating the folder (R3):** `RestoreRoot` (`C:\Restored`) and the stamp folder are created by restore, never relying
   on the ACL they would inherit from `C:\` (which includes `Users:RX`): immediately after creating a folder this run created, apply
   `winsys.ACLPrivateDirArgv(dir, callerSID)` through `ApplyACL` (SYSTEM, Administrators and the elevated caller only,
   inheritance removed) BEFORE any file is written; failure -> exit 1 "Could not protect the restore folder". A typed existing
   empty folder keeps its ACL and restore prints "Permissions of this folder were not changed." Free space:
   `size --json` (row 4) of the chosen remote -> bytes B, count N; `DiskFree(dest) < B + MinFreeRuntimeBytes`
   -> "Not enough free space on <drive>: need <B>, free <F>." exit 1. A size failure -> print the rclone error, exit 1.
8. **Confirm**: "Copy <N> files (<B GiB>) from <source label> to <dest>? Type YES to start:" exact `YES` else exit 1.
9. **Copy**: row 15 `copy <remote>[/<folder>] <dest>[\<folder>] --ignore-existing` + LOG + STATS + NET + TREE +
   (CLOUDX or NASX), env = cloud `Env()` or none. Limit none; the stall watch of spec 10 still applies. Each
   stats line prints "Copied <bytes> of <B> (<files> files)". Ctrl+C -> cancel (Job Object kills rclone) ->
   "Stopped. Files copied so far are in <dest>." exit 1. **Cleanup on every exit path (R3, FIXLIST R):** the NAS
   disconnect is a `defer` AND is also registered with `winsys.NotifyConsoleClose` (Ctrl+C, Ctrl+Break, closing the console window,
   logoff, shutdown): the handler cancels the context and runs the same idempotent `cleanup()` (kill rclone via its Job Object,
   `WNet.Cancel` if this run connected) within the ~5 s Windows allows; `cleanup` runs exactly once.
10. **Result**: exit 0 and no final-attempt errors -> "Done. <files> files restored to <dest>." exit 0. Else
    print up to 10 final-attempt error messages and "Some files were not restored; see <log folder>." exit 1.
    Log `restore` (PROPOSED-ADD event) with target, fy, folder, dest, exit.

## s7 External commands and system calls

| Call | Row | Handling |
|---|---|---|
| `rclone version` | 03 s13 row 1 | mismatch -> exit 1 |
| `lsjson --dirs-only` | PROPOSED row 16 | 0 parse; 3 = missing (empty list / not found); other -> print error, exit 1 |
| `size --json` | row 4 | 0 parse; other -> exit 1 |
| `copy --ignore-existing` | row 15 | 0 done; other -> errors shown, exit 1 |
| WNet, 445 dial (`winsys.Ports`), DiskFreeBytes, RunElevated, ApplyACL, NotifyConsoleClose | winsys/nas | as above |

## s8 Config keys and constants used

`source.mode`, `source.path` (refusal), `cloud.bucket`, `cloud.prefix`, `nas.path`, `nas.username`;
`RestoreRoot`, `MinFreeRuntimeBytes`, `RcloneVersion`, `StatsInterval`, `StallLines`, `WholeDriveExcludes` (TREE).

## s9 Logging and events

App log `restore` (PROPOSED-ADD); the rclone log and `commands.jsonl` in the restore log folder. No Event Log,
no notification.

## s10 Failure behaviour

| Failure | Behaviour |
|---|---|
| Crash / power loss mid-copy | partial files in the new folder only; a re-run must choose a new (empty) folder |
| Clock jump | only the default folder name changes |
| Destination disk full | rclone errors -> exit 1 with the messages |
| SMB flap | rclone retries (NET); then errors -> exit 1 |
| rclone hang | stall watch kills it -> "The backup tool stopped making progress (AAM-TOOL-02)" exit 1 |
| DB locked | not used |
| Config invalid | cli exits 5 before restore starts |
| Secrets unreadable | cloud: "Stored passwords cannot be read (AAM-SYS-14)" exit 1; NAS without username still works |

## s11 Security notes

Never overwrites (`--ignore-existing` + empty destination + no restore into `source.path`). GCS key only in env.
NAS password only to WNet. The typed path is validated against traversal.

## s12 Must NOT be in this module

Guided web restore (deferred, architecture s13), noncurrent GCS version restore (runbook), any write to targets,
NAS wake (the user switches the NAS on), argv text (rclone builders).

## s13 Tests

Component tests with fakerclone (03 s16) and scripted `In`.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| RST-001 | component | Cloud fy happy path | answers `1`,`1`,`0`,Enter,`YES` | argv row 15 with `--ignore-existing`, dest `C:\Restored\<stamp>`, exit 0 | M6 |
| RST-002 | component | NAS off config | no `[nas]` | no target prompt | M6 |
| RST-003 | component | No FY folders | lsjson empty | exit 1 | M6 |
| RST-004 | component | whole_drive | | no FY prompt; base = root | M6 |
| RST-005 | component | NAS versions list fy | dirs `2026-11-20_0100_FY26-27`, `..._FY25-26`, `junk` | only the FY26-27 entry, newest first | M6 |
| RST-006 | component | NAS versions whole_drive | parent `_versions` | stamps listed | M6 |
| RST-007 | component | NAS unreachable | 445 closed | exit 1 message | M6 |
| RST-008 | component | Typed path validation | `..\x`, `C:\x`, `\x`, `a:b`, valid `Clients\A` | first four re-asked; valid accepted | M6 |
| RST-009 | component | Typed path not found | lsjson exit 3 | re-ask | M6 |
| RST-010 | component | Destination non-empty / inside source / UNC | | re-ask each | M6 |
| RST-020 | unit | Containment check (R3) | source `C:\Data`; dest `c:\data\x` (case), `C:\DATA\.\x`, `C:\Data2\x`, junction `C:\J` -> `C:\Data`, 8.3 `C:\DATA~1\x`, `\\?\C:\Data\x` | refused, refused, allowed, refused, refused, refused (junction/8.3 rows need a real FS: INT) | M6 |
| RST-021 | component | Restricted ACL on created folders (R3) | default dest; typed new folder; typed existing empty folder | `ApplyACL(ACLPrivateDirArgv)` called BEFORE any rclone copy for the first two (grant first, inheritance off); third: notice only | M6 |
| RST-022 | component | Cleanup on Ctrl+C and console close (R3) | cancel mid-copy; fake `NotifyConsoleClose` fires | rclone killed, `WNet.Cancel` called exactly once if this run connected, not called if it did not | M6 |
| RST-023 | component | Destination is a reparse point (R3) | fake lstat says symlink | refused | M6 |
| RST-011 | component | Free space boundary | free = B + MinFree - 1 / = B + MinFree | exit 1 / continues | M6 |
| RST-012 | component | Confirm wrong | `yes` | exit 1, no copy call | M6 |
| RST-013 | component | rclone copy errors | exit 1 with error lines | exit 1, errors printed (max 10) | M6 |
| RST-014 | component | Quit | `q` at each prompt | exit 1, no copy | M6 |
| RST-015 | component | 5 invalid answers | | exit 1 | M6 |
| RST-016 | component | Version mismatch | | exit 1 before prompts | M6 |
| RST-017 | component | Not elevated (R3, ER-02) | IsElevated false; RunElevated ok / declined | RunElevated called with `restore`, exit 0 / exit 3; no prompt, no rclone call in either case | M6 |
| RST-018 | component | Cloud notice | | noncurrent-version text printed | M6 |
| RST-019 | component | Env and argv | | cloud env names present; no secret in argv/commands.jsonl | M6 |
| INT-RST-001 | integration | Real rclone local->local "NAS" restore | temp folders | files restored, existing dest file never overwritten | M6 |
| INT-RST-002 | integration | Shortcut + UAC flow on Server 2016 | Start menu | prompts appear elevated (PROPOSED SPK-27) | M7 |

## s14 Mutation-check targets

Non-empty destination refusal; inside-source refusal; `..` rejection; free space `<` boundary; exact `YES`;
`--ignore-existing` always present (RST-001).

## s15 UNVERIFIED items and open questions

- SPK-13 (noncurrent restore runbook); SPK-26 (WNet session inherited by rclone) applies to the NAS path too.
- PROPOSED-ADD 03 s13 row 16 `restore_list` and step name `restore_list`/`restore` (s11.1 step names are frozen;
  the restore log is not a run folder).
- PROPOSED-ADD 03 s10.1 path `RestoreRoot\<stamp>.restore-log\` (rclone log beside the restored folder).
- PROPOSED-ADD winsys `RunElevated`; event `restore`; SPK-27 "Start-menu shortcut + self-elevation".
- Shortcut (R3 reconciled with 30 s6.9): created by the installer (`installer/aam.iss` [Icons], INS-*): "AAM Backup\Restore from cloud" ->
  `"{app}\aam.exe" restore`, working dir `{app}`. The shortcut itself is NOT marked "run as administrator" (Inno [Icons] has no such
  flag); elevation comes from `restore.Run` self-elevating (s6.1). 03 s15's old "restore needs no elevation" is superseded by ER-02.
