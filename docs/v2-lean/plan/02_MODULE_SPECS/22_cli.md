# 22 internal/cli - verb dispatch, flags, prompts, elevation and exit codes of aam.exe

## s1 Purpose and scope

`internal/cli` is the only entry point called by `cmd/aam/main.go` (`cli.Main(os.Args)`). It decides service
mode vs console mode, parses every verb of 03 s15, checks elevation, prints plain-English output, and maps
results to the exit codes of 03 s15. It contains no business logic: each verb calls the owning package.

Implements: 03 s15 (all verbs), the `run` rule "service running -> QUEUED rows; stopped -> backup.lock +
foreground", `status --busy` for the upgrade prompt (H15, R23), `decide` as the admin CLI alternative to the
dashboard buttons (H3/H4/H5/H18/H19), `set-secret`/`set-password` hidden input (H14, "not set up" recovery),
`mail-test --samples` (v1 `email_samples`), `version`.

## s2 Files

As in 01 s4: `main.go` (Main, dispatch, usage, exit mapping, shared helpers); one file per verb:
`cmd_install.go`, `cmd_uninstall.go`, `cmd_watchdog.go`, `cmd_run.go`, `cmd_doctor.go`, `cmd_status.go`,
`cmd_restore.go`, `cmd_rollback.go`, `cmd_set_secret.go`, `cmd_set_password.go`, `cmd_decide.go`,
`cmd_support_bundle.go`, `cmd_mail_test.go`, `cmd_version.go`, `cmd_private_dir.go` (R3: hidden helper for the installer); `*_test.go` (CLI-*).

## s3 Public API

```go
func Main(args []string) int          // called by cmd/aam; returns the process exit code (main calls os.Exit)
type Env struct {                     // injected for tests; production values built by Main
    Stdin  io.Reader; Stdout, Stderr io.Writer
    Paths  paths.Paths
    Now    func() time.Time
    Win    WinOps                     // subset of winsys used here (fake in tests)
}
type WinOps interface {
    IsWindowsService() (bool, error)
    IsElevated() bool
    CurrentUser() string               // "DOMAIN\user"
    ServiceState(name string) (string, error) // R3: adapter over winsys.QueryService(name).State: "running","stopped","start_pending","stop_pending","not_installed" (StateNotInstalled with nil error, 21 s3)
    ReadHidden(prompt string) (string, error)  // no echo on a console; one line from Stdin otherwise (winsys.ReadHidden)
    EventLog(id int, typ, msg string) error    // R3: ids are 1..1000 (21 s6.11); config invalid = 190
    AccountSID(account string) (string, error) // R3: for `private-dir`
    ApplyACL(ctx context.Context, argvs [][]string) error // R3: for `private-dir`
}
func Run(env Env, args []string) int  // the testable core of Main (args without argv[0])
```

Exit code constants (03 s15, R3 / ER-02, ER-03): `ExitOK=0`, `ExitFail=1`, `ExitUsage=2`, `ExitNotElevated=3`,
`ExitLockHeld=4`, `ExitConfig=5`, `ExitDBNewer=6` (R3 ER-03: the database needs a newer program, `store.ErrReaderVersion`,
Event Log 191; also the service exit code 6, 26 s3), `ExitBusy=10`. There is no CLI exit code for "database
unrecoverable": that is a service-only code (26: 9); a CLI verb that cannot open the DB prints the store error and exits 1.

### s3.1 Required from other modules

| Module (spec) | Needed | Verb |
|---|---|---|
| app (26) | `RunService() int`; `NewForeground(paths, cfg, secrets, log) (*Foreground, error)` giving store, notify, runner without sched/web | service mode, `run` |
R3: names below were aligned to the OWNING specs (07, 02, 14, 17, 19, 23, 24, 25, 28); where an owner lacks a function the
table says NEEDED.

| Module (spec) | Needed | Verb |
|---|---|---|
| setup (20) | `Install(ctx, InstallOptions{AnswersPath, Quiet, ReportPath, FromDir}) error` (R3: `--report <file>`, `--from <dir>`, 30 s6.4/s6.6), `Upgrade(ctx, opts) error`, `Rollback(ctx) error`, `Uninstall(ctx, UninstallOptions{KeepData, Purge}) error`; errors carry the failed step name (NEEDED in 20: ReportPath, FromDir) | install, uninstall, rollback |
| watchdog (18) | `Run(ctx, paths) ` (logs its own errors) | watchdog |
| doctor (19) | `Run(ctx, d Deps, quick bool) []Check`; `Check{Name, Result (PASS/WARN/FAIL/SKIPPED), Detail, Target, Quick}`; `FormatLine(c)`, `Summarize(cs)`; cli builds `Deps` (19 s3) | doctor |
| restore (23) | `Run(ctx, Env) int` (R3: `restore.Env`, 23 s3) | restore |
| support (24) | `Build(ctx, Env, Options{OutDir}) (path string, err error)` (R3: `support.Env` built by cli) | support-bundle |
| web (17) | `PrepareDecision(ctx, deps, DecisionRequest) (PreparedDecision, error)`, `ErrBadRequest`, `ErrStale`, `ErrClockWrong`, `ErrNotAllowed` | decide |
| core/runner (07) | `Enqueue(ctx, ManualRequest) ([]OccurrenceResult, error)`, `ErrBusy` (R3: the 07 name; this spec's old `ErrAlreadyQueued` = `ErrBusy`), `AcquireLock() (*Lock, error)` + `ErrLockHeld` + `(*Lock).Release()`, `RunForeground(ctx, ManualRequest) (ForegroundResult{RowIDs, AllGood}, error)` (it runs `Sweep(ctx, FlagPurpose())` and `Enqueue` itself, 07 s6), **`ApplyDecision(ctx, store.NewDecision) (decisionID int64, err error)`** (ER-09: the one L3 function that applies decision effects; NEEDED in 07, signature proposed) | run, decide |
| store (02) | `Open(ctx, OpenOptions{Mode, Root, Now}) (*DB, OpenReport, error)`: `ModeTool` for status/decide/set-password/support/doctor, `ModeService` for a foreground `run`; `GetSetting/SetSetting/DeleteSetting`, `Running(ctx)`, `HeavyBusy(ctx, heavyJobs) (bool, *time.Time, error)`, `LastGoodForTarget`, `OpenIncidents(ctx, nil)`, `OpenOccurrenceExists`, `ErrNotFound`, `ErrReaderVersion` | run, status, decide, set-password |
| config (01) | `Load(path) (*Config, []Problem, error)`, `Validate` | most verbs |
| secrets (01) | R3 one API: `secrets.Store` with `Set(name, value) error`, `Get(name)`, `IsSet(name) bool`, plus `secrets.ValidateGCSKey(data) (clientEmail, error)`, `secrets.RotateSessionKey(path)` | set-secret, mail-test, decide |
| notify (14) | `(*Notifier).SendTest(ctx, samples bool) ([]string, error)` (R3: one entry per mail; `samples=true` = one sample of every kind to the alerts list; no incidents created) | mail-test |
| password (17) | `Hash(pw, rnd)`, `Verify`, `CheckNew` | set-password |
| core/status (03) | `IsGood`, `Label` | run, status |
| applog (25) | `Open(dir, Options{Prefix: "aam", Console})` (R3: not `New`) | every verb except version |
| buildinfo, rclone (10) | `buildinfo.String()` / `Version/Commit/BuildDate`, `RcloneVersion` | version |
| winsys (21) | `winsys.Real` (WinOps adapter), `ACLPrivateDirArgv`, `AccountSID`, `ApplyACL` | private-dir |

## s4 Data owned

None of its own. Through callees: `set-password` writes `admin_hash`/`viewer_hash`; `decide` writes a decision
(created_by `cli:<DOMAIN\user>`); `run` writes manual QUEUED rows via `runner.Enqueue` (detail `actor =
cli:<DOMAIN\user>`); `set-secret` writes `secrets.dpapi`. Reads `aam.db` (status), `config.toml`.

## s5 States and transitions

`run` mode selection only:

| Service state (`ServiceState(ServiceName)`) | Job | Mode |
|---|---|---|
| `running` | any | enqueue (service runs it) |
| any other, incl. `not_installed`, `start_pending`, `stop_pending` | `backup`, `weekly_audit` | foreground with `backup.lock` |
| any other | `weekly_report`, `monthly_report`, `maintenance` | foreground without lock |

## s6 Algorithms

### s6.1 Main / dispatch
1. `IsWindowsService()` true -> `return app.RunService()` (argv ignored). Error -> treat as console.
2. No verb -> usage to Stderr, exit 2. `-h`/`--help` as only arg or after a verb -> usage of that verb to Stdout, exit 0.
3. Unknown verb -> "Unknown command <x>." + usage, exit 2.
4. Each verb has its own `flag.FlagSet` (`ContinueOnError`, output to Stderr); a parse error or an unexpected
   positional argument -> exit 2.
5. Elevation (R3, ER-02: **every verb except `version` needs elevation**, including `doctor`, `status`, `restore`,
   `support-bundle`, `mail-test`, because `Root` is readable only by SYSTEM, Administrators and the service identity,
   03 s10.1; 03 s15's "no" cells are superseded): `IsElevated()` is the first check; false -> Stderr "This command needs
   administrator rights. Open the command prompt with 'Run as administrator'." exit 3, nothing else runs (watchdog:
   exit 0 with a log line, its row says "always 0"). One delegation: **`restore`** is not refused by cli; `restore.Run`
   itself self-elevates through the Windows UAC prompt (23 s6.1; an Inno [Icons] shortcut cannot carry the
   "run as administrator" bit, so the Start-menu shortcut works through this self-elevation); it returns 3 when
   elevation was declined or failed. `status --busy` also exits 3 when not elevated (30 s6.6: the installer is always elevated).
6. Logging: open `applog.Open(Root\logs, Options{Prefix: "aam", Console: Stderr})`; failure -> log to Stderr at WARN
   and continue. `version` opens no log.
7. Config loading (verbs that need it, column "config" below): invalid -> print every error-level Problem as
   "<key> (line N): <message>", write Event Log 190 (R3: was 1900; message = first problem; ignore Event Log errors), exit 5.
8. Database newer than this binary (R3, ER-03): any verb that opens the store and gets `store.ErrReaderVersion` prints
   "The database needs a newer version of AAM Backup. Run the installer of the newer version." writes Event Log 191 and exits 6.

| Verb | Elevated | Needs config | Calls |
|---|---|---|---|
| install | yes | no (answers file) | setup.Install / setup.Upgrade (`--upgrade`); flags `--answers`, `--upgrade`, `--quiet`, `--report <file>`, `--from <dir>` (R3, below) |
| uninstall | yes | no | setup.Uninstall |
| watchdog | yes (SYSTEM) | no (watchdog handles it) | watchdog.Run, always exit 0 |
| run | yes | yes | s6.2 |
| doctor | yes (R3) | doctor reports it | doctor.Run |
| status | yes (R3) | yes | s6.3 |
| restore | yes (R3; checked inside `restore.Run`, which self-elevates; exit 3 if declined) | yes | restore.Run |
| rollback | yes | no | setup.Rollback |
| set-secret | yes | no | s6.5 |
| set-password | yes | no | s6.6 |
| decide | yes | yes | s6.4 |
| support-bundle | yes (R3) | no (copies whatever exists) | support.Build |
| mail-test | yes (R3) | yes | s6.7 |
| version | **no** (the only verb) | no | s6.8 |
| private-dir (hidden, not frozen, R3) | yes | no | s6.9 |

Exit mapping of thin verbs: install/uninstall/rollback: nil -> 0 ("Done."), error -> print "Failed at step
<step>: <error>" exit 1. **`install --report <file>` (R3, FIXLIST Q):** Inno Setup cannot capture a child's stdout, so
`install` additionally writes its full redacted report (the text it prints, including the marker lines
`DASHBOARD <url>` and `AAM-SETUP-NEEDS-NAS-USER`, 30 s6.4/6.5) to `<file>` as UTF-8 **without BOM**, atomically, even when
it fails; a failure to write the file is a WARN and does not change the exit code. `--from <dir>` = directory holding the
new binaries for `--upgrade` (30 s6.6). doctor: prints one line per check via `doctor.FormatLine` "PASS|WARN|FAIL|SKIPPED  <name>  <detail>"
(`--json`: JSON array of `{name,result,detail}`), exit 1 if any FAIL else 0; `--quick` passed through.
support-bundle: prints "Support bundle written: <path>" exit 0, error exit 1; `--out` default `Root\support`.

### s6.2 `run <job> [--target t]`
1. `<job>` must be one of 03 s1 jobs else exit 2. `--target` required for `backup` and `weekly_audit` (must be
   an enabled target in the job table) and forbidden for the other jobs; violation exit 2.
2. Elevation (exit 3), config (exit 5), secrets load (failure is not fatal here: the run itself records
   `AAM-SYS-14`).
3. Service `running`: open store (ModeTool); `runner.Enqueue(ctx, ManualRequest{Job, Target, Actor: "cli:"+CurrentUser()})`
   (R3: 07 names; `weekly_audit` without `--target` is not allowed from the CLI, step 1 requires it).
   OK -> "Queued <job> <target> (<n> pass(es), first row <id>). The service starts it within a minute." exit 0.
   `runner.ErrBusy` ("already queued", R3: **exit 1**, now also listed in 03 s15's `run` row) -> "A <job> of <target> is already waiting or running (row <id>). Nothing was queued."
   exit 1. Other error -> exit 1.
4. Otherwise (foreground): build `app.NewForeground`. Heavy job: `runner.AcquireLock()`; `ErrLockHeld` ->
   "Another AAM process holds the backup lock (the service may be starting or stopping). Try again later." exit 4.
   With the lock: `runner.RunForeground(ctx, ManualRequest{...})`, which itself runs `Sweep(ctx, FlagPurpose())` (the lock
   proves RUNNING rows are dead, 03 s18.3) BEFORE it enqueues (07 s6; R3: the CLI no longer calls Sweep/Enqueue itself).
   Light jobs: no lock, no sweep. Opening the store gives `ErrReaderVersion` -> exit 6 (s6.1 step 8).
5. Ctrl+C / console close: cancel the context; the runner ends the pass ABANDONED `stop` (03 s5 row 2) within
   `StopGrace`; the CLI then prints "Stopped." and exits 1.
6. Output during the run: one line per phase change and one line per terminal pass row:
   "<fy or whole drive>: <status label> (<files_transferred> files, <bytes> )" plus the fault title if any.
7. Exit: 0 when every row of the occurrence is good (backup: `status.IsGood`; weekly_audit: VERIFIED or
   PENDING_BACKUP; reports/maintenance: SUCCESS); else 1. Release the lock; mails/Event Log as normal (notify).

### s6.3 `status [--busy] [--json]`
1. Open store with `ModeTool` (read only in effect: no restore, no migrate, never creates). Open failure -> "Cannot read the backup
   database: <err>." exit 1 (ErrReaderVersion -> exit 6, s6.1 step 8).
2. `--busy` (R3: exit codes fully defined; the installer maps them, 30 s6.6): busy = `store.HeavyBusy(ctx, [backup, weekly_audit])`
   (a RUNNING heavy row, or a QUEUED heavy row of an occurrence that already started). Busy -> print "busy until about HH:MM"
   (IST, the second result of `HeavyBusy` = latest `deadline_at`; NULL -> "busy (end time unknown)") exit **10**;
   idle -> "idle" exit **0**; DB cannot be read -> "unknown: <err>" exit **1**; not elevated -> exit **3**; usage error exit 2. Nothing
   else is ever returned by `--busy`. `--json`: `{"busy":true,"until":"<ts>|''","job":"..","target":".."}`.
3. Without `--busy`: lines "Service: <state>", "Heartbeat: <age>", per target "<label>: last good backup <ts>
   (<age> ago)" or "no good backup yet", "Running: <job> <target> <fy> <phase>", "Open problems: <n>", mail banner
   text if set. `--json`: `{"service":"..","heartbeat_age_s":n,"targets":[{"target":"..","last_good":"..",
   "age_s":n}],"running":[...],"open_incidents":n,"mail_banner":".."}`. Exit 0.

### s6.4 `decide <kind> --target t [--fy F] [--from-run id] [--yes]`
1. kind in the 4 kinds of 03 s3.3, `--target` required, else exit 2. Elevation, config.
2. `web.PrepareDecision` with `Actor = "cli:"+CurrentUser()`, `FromRunID` from `--from-run` (0 = newest).
   Errors: `ErrBadRequest` -> exit 2; `ErrStale`, `ErrNotAllowed`, `ErrClockWrong` -> print the reason, exit 1.
3. Print `Summary`. Unless `--yes`: prompt "Type <WORD> to confirm:" with WORD = `ALLOW` (allow_deletes),
   `ADOPT` (adopt_target), `RETIRE` (retire_folder), `EXTEND` (extend_final); read one line; trimmed text must equal
   WORD exactly (case-sensitive) else "Not confirmed. Nothing changed." exit 1.
4. `runner.ApplyDecision(ctx, prepared.New)` (R3, ER-09: the ONE function that writes the decision row AND applies its
   effects in the same transaction; the CLI never calls `store.CreateDecision` itself); success "Saved (decision <id>)." exit 0;
   `store.ErrConflict` -> exit 1. Log `decision`. Same function the web handler calls (17), so CLI and dashboard cannot diverge.
5. No run-now option: the user runs `aam run backup --target t`.

### s6.5 `set-secret <name> [--from-file path] | --rotate-session-key`
1. Exactly one of `<name>` or `--rotate-session-key`, else exit 2. name in {`smtp_password`, `nas_password`,
   `gcs_key_json`}, else exit 2. `gcs_key_json` requires `--from-file`; the others forbid it (exit 2).
2. Elevation.
3. Value: `gcs_key_json` -> read the file (max `HTTPMaxBodyBytes`), `secrets.ValidateGCSKey` (failure exit 1 with
   reason). Others -> `ReadHidden("Enter the value (input is hidden): ")`; `smtp_password` has all whitespace
   removed; empty after that -> exit 1.
4. `secrets.Store.Set` (atomic). Print "Saved <name>." (`gcs_key_json`: "for <client_email>"; `smtp_password`: "(<n>
   characters)"), plus (R3, FIXLIST O: **restart required**, the service loads secrets once at startup, 26 s6.2 step 2)
   "The running service keeps the old value until it is restarted. Restart the AAM Backup service when no backup is
   running (check with: aam status --busy). aam mail-test uses the new value immediately." Log `secret_set` (name only).
5. `--rotate-session-key`: `secrets.RotateSessionKey(path)`; print "New session key saved. The running service keeps the
   old key until it is restarted; after the restart everyone must sign in to the dashboard again." exit 0.
6. Save error or unreadable existing file -> exit 1 ("Stored passwords cannot be read (AAM-SYS-14)").

### s6.6 `set-password admin|viewer [--clear]`
1. Role argument required (exit 2); `--clear` only with viewer (exit 2). Elevation. Open store (writer).
2. `--clear`: `viewer_hash = ''`, "Viewer password removed." exit 0.
3. `ReadHidden("New password: ")`, `ReadHidden("Repeat: ")`; differ -> exit 1; `password.CheckNew` -> exit 1 with
   text; other role's hash verifies the new one -> exit 1 "must be different".
4. `password.Hash(pw, crypto/rand)`; `SetSetting` (ModeTool store). Print "Password saved." (R3: the running service reads the
   hash from the DB on each login and `Fingerprint` of the hash is in the session cookie, 17, so old sessions end at once without a
   restart). Log `password_set`. Exit 0. This is the documented recovery for the "not set up" page.

### s6.7 `mail-test [--samples]`
1. Config (exit 5), secrets. Without `--samples`: `notify.SendTest(ctx, false)` (one INFO test mail to the alerts list,
   falling back per 03 s7.1). With: `notify.SendTest(ctx, true)` (R3: one sample of every kind of 03 s7.1, critical ACTION
   included, all to the alerts list).
2. Print one line per mail "SENT|FAILED <subject>  <smtp code> <short error>". A 535 adds "Gmail rejected the app
   password: create a new one and run aam set-secret smtp_password."
3. Exit 0 when every outcome is SENT, else 1. (A SENT clears `mail_banner` through notify, which confirms H14.)

### s6.8 `version`
Print "aam <Version> (commit <Commit>, built <BuildDate>)" and "rclone <RcloneVersion> (pinned)". Exit 0. No
config, DB, log or network access.

### s6.9 `private-dir <path>` (hidden, R3, FIXLIST Q)
Used only by the installer (30 s6.4): the installer cannot set a restrictive ACL itself (30 forbids `icacls` in the script),
so the wizard calls `aam.exe private-dir "<path>"` once `aam.exe` is copied. Elevation required (exit 3). `<path>` must be
absolute and under `%TEMP%` of the calling user or `Root\run`, else exit 2. Creates the folder when missing; computes the
caller's SID (`AccountSID(CurrentUser())`); applies `winsys.ACLPrivateDirArgv` (grant caller + SYSTEM + Administrators
full control, THEN remove inheritance) through `ApplyACL`; prints nothing on success, exit 0; failure exit 1 with the reason.
Not listed in 03 s15 (not frozen, undocumented to staff).

## s7 External commands and system calls

Only through callees and `WinOps` (winsys): token elevation, `GetUserNameEx`, SCM query, console mode (no
echo), Event Log write. No rclone or system tool is started by cli itself.

## s8 Config keys and constants used

`ServiceName` (state query), `StopGrace` (foreground stop wait, via runner), `HTTPMaxBodyBytes` (PROPOSED-ADD,
key file size), `PasswordMinLength` (PROPOSED-ADD, via password), `RcloneVersion`. Config keys only through callees.

## s9 Logging and events

`decision`, `enqueue`, `secret_set` (PROPOSED-ADD), `password_set` (PROPOSED-ADD), `run_start`/`run_end` (runner).
Event Log 190 on invalid config and 191 on a newer database (R3 ids; were 1900/1901; 03 s12: app, cli). No secret values are ever printed or logged.

## s10 Failure behaviour

| Failure | Behaviour |
|---|---|
| Crash / power loss during foreground run | row stays RUNNING; the next lock holder's sweep marks it ABANDONED `crash` (03 s18.3) |
| Clock jump | foreground run follows runner rules; `status --busy` uses `deadline_at` text only |
| Runtime disk full | runner fails the pass before transfer (`MinFreeRuntimeBytes`); set-secret/decide report save errors, exit 1 |
| SMB flap / rclone hang | runner rules (transport retry row is written; in foreground mode it is left QUEUED for the service) |
| DB locked/busy | busy_timeout 10 s, then exit 1 with the error |
| Config invalid | exit 5 + Event Log 190 (verbs that need config; R3 id) |
| Database newer than the binary | exit 6 + Event Log 191 (R3, ER-03) |
| Secrets unreadable | set-secret exit 1; mail-test exit 1; run continues and records `AAM-SYS-14` |
| Lock held | foreground heavy run exit 4 |

## s11 Security notes

Hidden console input for every secret and password; values never echo, never in argv (except the key file
path), never logged. Elevation checked before any write. `decide` records `cli:<DOMAIN\user>`. Answers file
handling is setup's (03 s10.8).

## s12 Must NOT be in this module

Decision preconditions (web `PrepareDecision`), queue/lock/sweep (runner), install steps (setup), check logic
(doctor), restore prompts (restore), mail composition (notify), any SQL or rclone argv.

## s13 Tests

Component tests use `Run(env, args)` with fake `WinOps`, temp env (`testsupport/tempenv`), fake runner/notify where noted.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| CLI-001 | unit | No verb / unknown verb / bad flag | `[]`, `[x]`, `[run --nope]` | exit 2, usage on Stderr | M0 |
| CLI-002 | unit | Help | `[run -h]` | exit 0, usage on Stdout | M0 |
| CLI-003 | unit | Service mode | IsWindowsService true | app.RunService called, its code returned | M1 |
| CLI-004 | unit | Elevation table (R3, ER-02) | EVERY verb except `version` (incl. doctor, status, status --busy, support-bundle, mail-test, private-dir) with IsElevated false | exit 3, nothing else called (no DB/log/config open); watchdog exit 0; `version` runs; `restore` is passed to `restore.Run` (which self-elevates, RST-017) | M1 |
| CLI-005 | component | Config invalid | run with unknown key | exit 5, problem printed with line, EventLog(190) once | M0 |
| CLI-006 | component | run arg rules | backup without target; maintenance --target cloud; target nas when NAS off | exit 2 each | M0 |
| CLI-007 | component | run service running | ServiceState running | Enqueue manual, actor cli:DOM\u; exit 0; no lock taken | M1 |
| CLI-008 | component | run already queued | `runner.ErrBusy` | exit 1, message | M1 |
| CLI-009 | component | run foreground good | service stopped, fakerclone success | AcquireLock, `RunForeground` (fake records Sweep before Enqueue inside it), exit 0, lock released | M0 |
| CLI-010 | component | run foreground not good | fakerclone exit 3 | exit 1 | M0 |
| CLI-011 | component | run lock held | other holder | exit 4, no Enqueue | M1 |
| CLI-012 | component | run light job foreground | maintenance, stopped | no lock, exit 0 | M1 |
| CLI-013 | component | Ctrl+C foreground | cancel during transfer | row ABANDONED stop, exit 1 | M1 |
| CLI-014 | component | start_pending / stop_pending | | foreground path (lock likely held -> 4) | M1 |
| CLI-015 | component | status --busy idle | no RUNNING | "idle", exit 0 | M1 |
| CLI-016 | component | status --busy busy | RUNNING backup deadline 2026-11-28T00:00:00+05:30 | "busy until about 00:00", exit 10 | M1 |
| CLI-017 | component | busy ignores QUEUED and light jobs | QUEUED backup, RUNNING maintenance | idle, 0 | M1 |
| CLI-018 | component | busy null deadline / two rows | | "end time unknown" / latest deadline | M1 |
| CLI-019 | component | status --json fields | | keys exactly as s6.3 | M1 |
| CLI-020 | component | status DB unreadable | | exit 1; `--busy` prints "unknown", exit 1 (never 0 or 10) | M1 |
| CLI-041 | component | exit 6 on newer DB (R3, ER-03) | store returns `ErrReaderVersion` (run, status, decide) | exit 6, Event Log 191, message; exit 5 stays config-invalid only | M1 |
| CLI-042 | component | `install --report` (R3) | setup fake returns a report; also on failure | file UTF-8 without BOM with the marker lines, atomic; unwritable path -> WARN, exit code unchanged | M1 |
| CLI-043 | component | `private-dir` (R3) | path under temp; path elsewhere; not elevated | ACL argv = `ACLPrivateDirArgv` applied (grant before inheritance off); 2; 3 | M7 |
| CLI-044 | component | decide uses ApplyDecision (R3, ER-09) | each kind | `runner.ApplyDecision` called once with `prepared.New`; `store.CreateDecision` never called by cli | M2 |
| CLI-045 | component | set-secret restart message (R3) | smtp_password | output says restart required and `aam mail-test` uses it at once; no "next job" wording | M1 |
| CLI-021 | component | decide confirm ok | allow_deletes, input "ALLOW" | decision created_by cli:DOM\u, exit 0 | M2 |
| CLI-022 | component | decide confirm wrong | "allow", "" | exit 1, no row | M2 |
| CLI-023 | component | decide --yes | | no prompt read, row written | M2 |
| CLI-024 | component | decide words per kind | each kind | ALLOW/ADOPT/RETIRE/EXTEND prompt | M2/M4 |
| CLI-025 | component | decide error mapping | ErrBadRequest / ErrStale / ErrNotAllowed / ErrClockWrong | 2 / 1 / 1 / 1 | M2 |
| CLI-026 | component | decide newest row | no --from-run | PrepareDecision FromRunID 0 | M2 |
| CLI-027 | component | set-secret smtp | hidden "abcd efgh ijkl mnop" | stored "abcdefghijklmnop", prints 16 characters, value not in output/log | M1 |
| CLI-028 | component | set-secret arg rules | gcs_key_json without file; smtp with --from-file; name+rotate; bad name | exit 2 | M1 |
| CLI-029 | component | set-secret gcs file valid/invalid | | 0 with client_email / 1 | M1 |
| CLI-030 | component | rotate session key | | key changed, 32 bytes, exit 0 | M5 |
| CLI-031 | component | set-password ok | two equal valid inputs | admin_hash verifies, exit 0 | M1 |
| CLI-032 | component | set-password mismatch/short/equal other | | exit 1, hash unchanged | M1 |
| CLI-033 | component | set-password --clear viewer / admin | | viewer '' exit 0 / exit 2 | M1 |
| CLI-034 | component | mail-test plain / samples (smtpsink) | | 1 mail / one per kind incl. CRITICAL; all to alerts; exit 0 | M1/M6 |
| CLI-035 | component | mail-test 535 | sink replies 535 | exit 1, hint text | M1 |
| CLI-036 | unit | version | | exact two lines, exit 0, no files opened | M0 |
| CLI-037 | component | doctor exit | one FAIL / only WARN+SKIPPED | 1 / 0; --json array | M2 |
| CLI-038 | component | install/uninstall/rollback error mapping | setup returns step error | "Failed at step ...", exit 1 | M1/M7 |
| CLI-039 | component | support-bundle default out | | path under Root\support, exit 0 | M6 |
| CLI-040 | unit | ReadHidden used for secrets | | never Stdin plain read when console | M1 |

## s14 Mutation-check targets

- service `running` vs other states in `run` (CLI-007, CLI-014).
- busy only for RUNNING heavy rows (CLI-017); latest deadline chosen (CLI-018).
- exact confirmation word compare (CLI-022).
- exit-code constants per verb (CLI-004, CLI-011, CLI-016, CLI-025).
- Sweep before Enqueue in foreground (CLI-009).

## s15 UNVERIFIED items and open questions

RESOLVED in R3 (ER-02): every verb except `version` needs elevation (Root ACL) and exits 3 otherwise; the old errata candidate
("status/restore/doctor... need none, exit 1") is closed. 03 s15 carries the general note; its per-verb "no" cells are
superseded (NEEDED FROM OWNER: 03 s15 table cells and exit-code column for doctor/status/restore/support-bundle/mail-test = 3 added,
`run` "already queued" = 1).

PROPOSED-ADD: `HTTPMaxBodyBytes`, `PasswordMinLength`/`PasswordMaxLength`, events `secret_set`/`password_set`
(same as spec 17); hidden verb `private-dir` and `install` flags `--report`, `--from` (R3).

`decide` has no `--run-now` (decided: the user runs `aam run backup --target t`).
