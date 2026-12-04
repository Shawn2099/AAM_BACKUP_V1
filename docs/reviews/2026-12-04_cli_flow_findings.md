# CLI flow findings, build 2.0.2, real trial install (2026-12-04)

Exploratory test of every CLI verb that can be invoked without changing config, secrets, service or data. No code was changed.
Box: Windows Server 2016 (`innoviztawinserver2016`), `C:\Program Files\AAM Backup\aam.exe` 2.0.2 (commit 2c0d406), service running, 21:40 to 21:45 box time.

**Evidence (on the box, not committed):** `C:\aam_trial_evidence\cli_flow_20261204_2140\` holds per command `NN_name.out.txt`, `.err.txt`, plus `commands.log` (command line, exit code, start time, duration), `bundle\` (support bundle zip, extracted copy), `dbcopy\` (copy of aam.db and wal), `hashcmp_nas.txt`, `hashcmp_cloud.txt`, `dashboard.txt`, `shadows_before.txt`, `procs_before.txt`. Restored trees: `C:\aam_scratch_restore\20261204_2141\{nas,cloud}`.

Not run (by instruction or because they change or delete data): install, uninstall, rollback, set-password, set-secret, `run maintenance`, `run weekly_report`, `run monthly_report` (maintenance prunes, reports mail the report list), `decide`.

Side effect seen during the test, not caused by it: at 21:41:55 `web:admin` saved `cloud.schedule,nas.schedule` from the dashboard (app log `config_saved`). `aam status` later showed daily 21:45 cloud and 21:46 nas, so scheduled runs fell inside the test window. Rows 9 and 10 in the table of runs are mine; any later scheduled rows are not.

## Flow table

| # | Command | Expected | Observed | Result |
|---|---|---|---|---|
| 1 | `aam version` | version line, 0 | `aam 2.0.2 (commit 2c0d406, built ...) (expected rclone v1.76.0)`, 0 | PASS |
| 2 | `aam version --bogus` | usage error, 2 | "unexpected arguments: [--bogus]", 2 | PASS |
| 3 | `aam` (no args) | usage, 2 | usage on stderr, 2 | PASS |
| 4 | `aam --help` | usage, 0 | usage, 0 | PASS |
| 5 | `aam help` | usage (most users type this) | `Unknown command "help"`, 2 | ISSUE (L1) |
| 6 | `aam frobnicate` | unknown command, 2 | message plus usage, 2. The Commands list omits `doctor`, `rollback`, `decide`, which exist | ISSUE (M1) |
| 7 | `aam status` | per-destination block, 0 | enabled, last run, next due, open incidents, 0 | PASS |
| 8 | `aam status -h` | usage, 0 | prints `Usage of status:` and nothing else (no flags listed), 0 | ISSUE (L2) |
| 9 | `aam status --json` | error or JSON | `flag provided but not defined: -json`, then the empty `Usage of status:`, 2 | ISSUE (L2) |
| 10 | `aam status foo` | usage, 2 | "unexpected arguments: [foo]", 2 | PASS |
| 11 | `aam doctor` | all checks, 0 | 31 PASS, 3 WARN, 1 SKIPPED, 0 FAIL in 6 to 11 s, 0. JSON log lines interleaved on stderr | ISSUE (L3, L4) |
| 12 | `aam doctor --quick` | 0.2 s subset | 18 PASS 3 WARN, 0 | PASS |
| 13 | `aam doctor --json` | JSON array | valid JSON array on stdout, 0 | PASS |
| 14 | `aam run` / `run foo` / `run backup` / `run backup --target tape` / `run backup extra --target nas` / `run maintenance --target cloud` | usage errors, 2 | all 2 with clear one-line messages | PASS |
| 15 | `aam run --help` | usage, 0 | usage on stdout, 0 | PASS |
| 16 | `aam run weekly_audit --target nas` (manual audit) | queue to the service | "Queued weekly_audit nas (1 pass(es), first row 8). The service starts it within a minute." exit 0. Row 8 ran 21:41:13 to 21:41:50, VERIFIED, 0 differences, Event Log 200 | PASS (see M2) |
| 17 | second `run weekly_audit --target nas` while row 8 queued | clear refusal | "A weekly_audit of nas is already waiting or running. Nothing was queued.", exit 1 | PASS |
| 18 | `aam run backup --target nas`, `--target cloud` (manual) | queue | queued rows 9 and 10, both SUCCESS `no_changes`, 282 dest files, ran serially after the audit (21:41:55, 21:42:13), snapshots made and released, no incident, no mail | PASS |
| 19 | duplicate of each while queued | refusal | same "already waiting or running" message, exit 1 | PASS |
| 20 | `aam mail-test` | one test mail | two lines "Mail 1: SENT", "Mail 2: SENT" (one per list: alerts and reports), exit 0, 10 s | ISSUE (L5) |
| 21 | `aam watchdog` | one-shot check | no output, exit 0, 0.2 s. `watchdog-2026-12-04.jsonl` still ends at 07:50 (no new line) | ISSUE (L6) |
| 22 | `aam watchdog --foo` | usage, 2 | "flag provided but not defined", empty `Usage of watchdog:`, 2 | ISSUE (L2) |
| 23 | `aam support-bundle --out <evidence>\bundle` | zip, no secrets | 104 KB zip in 0.5 s. No password, key or token text found (grep for password, passwd, private_key, BEGIN, client_secret, session_key, AIza, ya29, Bearer: only `secrets.txt` lines "smtp_password  set", "nas_password   set", "session_key    set"). Contains config.toml (e-mail addresses, bucket, NAS path), all run logs of the day with client file names, as the printed warning says | PASS (see L7) |
| 24 | `aam support-bundle --help` | usage, 0 | `Usage: aam support-bundle [--out DIR] [--no-filenames]`, 0 | PASS |
| 25 | `aam restore` with EOF on stdin, `q`, or a wrong choice (`9`) | stop, nothing done | "Nothing was restored." For `9` it re-asks, then stops. Exit 1 each time | ISSUE (M3) |
| 26 | `aam restore` from NAS, year FY26-27, into `C:\aam_scratch_restore\20261204_2141\nas` | whole year, 0 | 282 files, 0.35 GiB, 43.5 s, "Done. 282 files restored", 0 | PASS |
| 27 | same from cloud into `...\cloud` | same | 282 files, 41.8 s, 0 | PASS |
| 28 | SHA-256 compare restored trees with `E:\v2trial_source\FY26-27` | 0 differences | both trees: 283 source files, 282 restored, one MISSING: `Varghese Hardware\Audit\~$Final Accounts 2026-27.xlsx` (Office lock file, excluded by design, RUNBOOK section 8). No DIFF, no EXTRA | PASS |
| 29 | restore into a folder inside the source | refuse | "Never restore into the live data." and re-asks | PASS |
| 30 | restore into a non-empty folder | refuse | "That folder is not empty. Choose an empty folder or a new one." | PASS |
| 31 | restore into a relative path | refuse | "Type a folder on this computer, such as D:\Restore\Jan. Network paths are not allowed." Message is wrong for a relative path (it is not a network path) | ISSUE (L8) |
| 32 | restore into `E:\...` (same drive as the source, outside it) | RUNBOOK says another drive than the source | accepted: went on to "Copy 282 files ... to E:\aam_restore_probe...? Type YES" (answered no, nothing created) | ISSUE (M4) |
| 33 | restore, answer `yes` (lower case) | stops unless `YES` | "Nothing was restored." | PASS |
| 34 | `aam install --help`, `uninstall --help`, `watchdog --help`, `mail-test --help`, `restore --help` | usage, 0 | usage printed (flag defaults only), but exit 2. `status -h`, `run --help`, `support-bundle --help`, `version --help`, `--help` exit 0 | ISSUE (L2) |
| 35 | Dashboard anonymous: `/`, `/runs`, `/settings` | login redirect | 303 to `/login?next=...`, `/login` 200, `/healthz` 404, `/api/status` 404, `/nonexistent` 404 | PASS |
| 36 | After-run checks | clean | no ERROR or panic in app log (only the WARN lines below), runs 8 to 10 clean, `vssadmin` shadow count 1 before and 1 after, no extra aam or rclone process, no flag files, no files left outside the scratch and evidence folders. Restore logs written to `C:\Restored\*.restore-log` and beside the destination | PASS (see L9) |
| 37 | DB copy | rows consistent | runs 8 to 10 as above; notifications 10 to 12 are EVENTLOG only; no new incidents; the earlier AAM-AUD-01 incident is closed `audit_ok` (RESOLVED mail 21:29:53) | PASS |

## Issues, ranked

No HIGH issue found. Core flows (run, audit, restore from both targets with hash match, bundle, refusals) behaved as documented.

### MEDIUM

**M1. Usage text omits real verbs.** `aam` lists run, status, install, uninstall, watchdog, set-secret, set-password, mail-test, restore, support-bundle, version. `doctor` (very useful, used in all support talk), `rollback` and `decide` work but are not listed. Evidence: `02b_dashdash_help.out.txt`, `04_unknown.err.txt`. Cause: `printUsage` in `v2/internal/cli/main.go` (the switch at about line 153 knows more verbs than the text). Fix: build the usage line from one verb table; mark rollback/decide as support verbs if they should stay quiet.

**M2. `aam run ...` gives no result.** With the service running the CLI only queues ("starts it within a minute") and exits 0; the user gets no progress, no final status and no pointer to where to see it. Non-technical staff will think nothing happened. Evidence: `17_run_audit_target.out.txt`, `31_run_backup_nas.out.txt` (queue to start was 55 s, run took 15 to 40 s more). Cause: `runQueue`, `v2/internal/cli/cmd_run.go:152-185`. Fix: add the text "Check progress with `aam status` or on the dashboard", and optionally a `--wait` that polls the row to its end and returns 0 or 1.

**M3. Quitting restore returns exit 1 (and EOF on stdin too).** `q`, a closed stdin and a failed answer all print "Nothing was restored." and exit 1, same as a real failure. Scripts and the Restore shortcut cannot tell "user quit" from "failed". Evidence: `41_restore_eof`, `45_restore_q` in `commands.log` (exit=1). Cause: restore.go lines 230, 233, 259 (`nothingMessage` paths) return the failure code. Fix: exit 0 (or a distinct code, for example 7) for a deliberate quit, 1 for a failure.

**M4. Restore accepts a folder on the source drive.** RUNBOOK section 8 says the destination must be "on another drive than the source" and the year size plus 1 GiB free. Observed: `E:\aam_restore_probe_do_not_create` (source drive E:) was accepted and went to the YES prompt. Either the document is too strict or the code check is missing (the code only refuses a path inside the source: `liveDataMessage`, restore.go:60). Fix: decide; then align code or RUNBOOK. Evidence: `52_restore_dest_on_source_drive.out.txt`.

### LOW

**L1. `aam help` is "Unknown command".** Accept `help` and `/?` as `--help`. `v2/internal/cli/main.go:144`.

**L2. Help and usage handling is inconsistent.** `install/uninstall/watchdog/mail-test/restore --help` exit 2 (usage errors); `status -h` exits 0 but prints only `Usage of status:` with no text; unknown flags on status and watchdog print an empty `Usage of ...:` line after the error (the flag set has no flags to list). Cause: `ErrHelp` is handled only in cmd_run.go:71, cmd_doctor.go:37, cmd_status.go:20, cmd_support_bundle.go:39, cmd_decide.go:69; the others return `ExitUsage` straight from `parseFlags` (for example cmd_restore.go about line 66, cmd_watchdog.go:43). Also `--json` is not offered by `status` though `doctor` has it. Fix: one shared helper that prints a real usage line and returns 0 for help, 2 for errors.

**L3. `aam doctor` writes JSON log lines to stderr.** Console output is mixed with `{"time":...,"msg":"nas_wake"...}`. Same for `mail-test`, `restore`, `support-bundle`. Staff will see this noise. Evidence: `09_doctor.err.txt`, `37_mailtest.err.txt`. Fix: send CLI-verb app logs to the file only (or at WARN to stderr).

**L4. Doctor WARN "no database backup younger than 3 days" on a box installed 14 hours earlier**, and WARN "cloud.schedule window overlaps with nas.schedule" at every service start plus every doctor. The first is expected on day 1 only if the maintenance job has not run yet (not run in this test); the second is a config of this trial (21:13 and 21:20). Judge: expected here, but the database WARN reads as a fault to the client on day 1. Evidence: `09_doctor.out.txt`. Fix: suppress the database-backup check until the first maintenance is due (installed-state grace).

**L5. `mail-test` prints "Mail 1: SENT / Mail 2: SENT"** without saying which list each went to. The owner asked for one mail; it sends one per list (alerts, reports). `v2/internal/cli/cmd_mailtest.go:66`. Fix: print "Alerts list: SENT", "Reports list: SENT" and the recipients count.

**L6. `aam watchdog` prints nothing and wrote no log line.** Exit 0 after 0.2 s with no output; the watchdog log has no entry for this run (last line 07:50 morning check), so it cannot be told whether it checked anything. `v2/internal/cli/cmd_watchdog.go:40-59`. Fix: print one line ("Service running, heartbeat 0 min old, no missed run") and log it at INFO.

**L7. Support bundle includes `config.toml` with all e-mail addresses and run logs with client file names** (the tool warns about names; addresses are not mentioned). No secrets. Option `--no-filenames` exists but was not exercised here. Fix: mention addresses in the warning, or redact them.

**L8. Restore: wrong message for a relative path** ("Network paths are not allowed" when a relative path was typed). restore.go around line 957 (`filepath.VolumeName`). Fix: say "Type a full folder path, such as D:\Restore\Jan."

**L9. App log WARN noise: `http: TLS handshake error ... unknown certificate`** from one client (10.10.151.53) every few minutes (a browser rejecting the self-signed certificate). 10 lines in the day. `v2/internal/web/server.go:201` (ErrorLog at WARN). Fix: log handshake errors at DEBUG, or once per client per hour.

## Observations (no action proposed)

- A scheduled run due 21:13 was enqueued at 21:15:58 (3 min late) and the 21:20 run at 21:20:58; other runs the same day started within one minute. Not caused by this test; worth checking `core/sched` tick behaviour after the 21:12 service start (the service was restarted at 21:12, 21:35 and 21:39 for the upgrade).
- `runs.boot_id` is `2026-11-23T18:11:00` for rows 8 to 10 and `...18:11:26` for earlier rows: the boot time is computed at different precision after the restart. Harmless but unexplained.
- `run.jsonl` is empty for cloud runs (2, 3, 4, 10); for NAS runs it holds the nas_wake and nas_connect lines. Expected.
- `restore` of a folder with a non-ASCII (Malayalam) name restored correctly (hash match); the console shows it as `????????` only because of the code page.
- Restore speed: 282 files, 0.35 GiB in about 42 s from NAS and from cloud.
