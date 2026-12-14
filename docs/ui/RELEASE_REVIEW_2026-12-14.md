# Release review 2.1.1 (2026-12-14)

The final combined review of branch `2.1.1-fixes` before it goes on the trial server.
Round base: `30a759f3`. Head at review start: `ccf4236d` (41 commits). The fixes from this review follow in their own commits.

Round rule: UI, texts, logs, reports and dependency updates only. No change to backup behaviour.

## Verdict

**GO** for installing on the trial server, with the fixes below (all committed and pushed).
One Must was found (a behaviour change caused by a log feature). It is fixed and tested.
No other change in this round changes what the backup does.

## Musts

| # | Must | State |
|---|------|-------|
| M1 | `runlog.PurgeOlderThan` now also purges `logs\crash-*.txt` (added in this round). The running service holds its own crash file open (`debug.SetCrashOutput`). After an uptime longer than the retention (90 days), the purge cannot delete that file ("being used by another process", proven with a scratch program on Windows). `firstErr` was set, housekeeping returned an error, and `maint.go:134-137` set fault SYS-13: the maintenance row failed every day, with possible alert mails. | Fixed: a crash file that cannot be deleted is skipped without error (`purge.go`), test `TestPurgeOpenCrashFileIsNotAnError`. |

## Coordinator item: LCK-01 eyebrow

Seen in click-through screen `B_d13_files_skipped_1440.png`: the AAM-LCK-01 card eyebrow said amber "Note", while the NAS card and the wire chip said red "Needs Action".

- Cause: `0b19c301` (daily-use fixes) added `{{else if .Note}}Note` to the eyebrow, and the problem card showed "Note" for every LCK-01 prompt. The amber "Note" row chip for P7 existed already at `30a759f3`.
- LCK-01 is `KindAction` and Critical in the catalog (P287(8)). True label: an ACTION problem says "Needs Your Action"; a WARNING or INFO prompt says "Note".
- Fix (web layer only): `Prompt.Note` is set from the incident kind (`inc.Kind != "ACTION"`). The problem card eyebrow is "Note" only for the warn tone. An ACTION prompt without a button (LCK-01) is a red "Needs Action" row, ranked after the decisions and before the notes (`rankAttention`, so the order of other rows does not change).
- Tests: `TestLockedPromptNoteFollowsIncidentKind`, `TestProblemCardEyebrowFollowsKind` (fails on the old template). Goldens: only `d13_files_skipped.html` (eyebrow) and `d27_many_pending.html` (LCK-01 chip warn Note -> bad Needs Action, same order) changed.
- Checked in headless Chrome: d13 shows one eyebrow "Needs Your Action" as Admin and as User, at 1440 and 390.
- Colour: the eyebrow stays amber. That is the design for every action card: `.dash-eyebrow` always uses `--warn-fg` (the NAS-failed card d03 is the same). Only the word was wrong.
- Email: the chip comes from `notify.kindText`; LCK-01 is Critical, so the email says "Critical", not "Note". No mismatch there.

## Other fixes in this review

| Fix | Test |
|-----|------|
| Report PDF footer: a long firm name (about 90 characters) printed over "Page 1 of 2". The firm name is now cut short with "..." so the footer ends before the page number (`pdf.go` `footerFit`). | `TestFooterFitsBesidePageNumber` (fails without the fix: 181.8 mm in 168 mm). Rendered and checked. |
| Sim tooling: `timeline.MailLabel` did not map the new RESOLVED subject "Fixed: <title>" to `RESOLVED:<code>` (build tag `sim`, not product). | New case in `verdict_test.go`. |
| Report edge cases: new `TestReleaseEdgeCasesRender` (empty period, 0 destinations weekly and monthly, 300-character path, Devanagari, rupee sign, curly quotes, 27 incidents, long firm name). No panic, at least 1 page, all text Latin-1 after `pdfSafe`, no `{var}` left, subject set. | Itself. `AAM_REPORT_EDGE_OUT=<dir>` writes the PDFs. |

## 1. Backup behaviour: classification of `30a759f3..ccf4236d`

Packages: core, rclone, nas, cloud, store, notify, app, config, watchdog, runlog, applog, cmd (70 files, +1477 -290, tests included).

| Area | Class | Evidence |
|------|-------|----------|
| `core/runner` (finish, occurrence, pipeline, pipeline_pass, measure, maintrow, post, runner, sweep, yearfolder) | log-only | `_ = Store.Write(...)` became `r.warnWrite(...)` (logs, same flow). `logRunFolderErr`, `logPassEnd` added. `b.log = Log.With(job, target, scheduled_for, occ)`; `New` defaults `Log` to `applog.Discard()`. `Notify.OnRunEnd` errors now logged, no new return. Flush error throttled. `runtimeFreeFault` still returns SYS05. Sweep notify loop unchanged. Log key in `logFinish` renamed `event` -> `step`. |
| `core/sched/tick.go` | log-only | failLog/okLog through `applog.Throttle`. Invalid schedule: was logged and returned before, now wrapped and logged by the caller. first_sight write error logged; `chg=&now` stays. New lines for maintenance-flag pause and clock-pause end. |
| `core/status` | text-only | Labels only ("Running now", "Passed", "Stopped to protect your files" ...). No label is used as a key (grep). |
| `core/faults` | text-only / wiring | DEL-01 cloud risk and steps when target is not "nas"; SRC-03 step without the retire button; weekly line removed when `weekly_report=off`; empty `smtp_host/dest/folder` brackets removed; LCK-01 web What; `FormatBytes` KB/MB/GB. Every catalog variable has a fallback, so no `{x}` is shown. `Lookup` clones the fault (mutating Steps is safe). |
| `notify` | text-only / wiring / log-only | RESOLVED subject title is "Fixed: <title>"; the `[AAM Backup RESOLVED]` tag is unchanged (P277 holds). `failvars` adds minutes, retention_days, smtp_host, weekly_report; every caller passes a non-nil map (`h_decisions.go:65`, `h_runs.go:519`, `notify.go:722`, `prompts.go:317`). Dedupe and send decisions unchanged; vars are not compared. `recordMailResult` gets recipients and code for the log. Banner write error logged. |
| `app/lifecycle.go`, `app/app.go` | log-only | Event-log lines on chdir/applog failure. `OpenCrashFile` + `SetCrashOutput`: a failure only logs a warning, start-up goes on; deferred `SetCrashOutput(nil)` and close. Stop reason plumbing for the log. Restart request logged. |
| `applog` | log-only | `Throttle` (first failure, then one line per hour, plus "works again"). `KeyFileOnly`, log_dropped/log_cap with pid, `OpenCrashFile`, `PruneEmptyCrashFiles`. |
| `runlog/purge.go` | **behaviour (M1)** | Crash files added to the purge. Fixed, see M1. |
| `config` | log-only | `FileFingerprint` (SHA-256, mtime), `ReduceForLog` (healthcheck URL to scheme+host, proxy without credentials). |
| `nas`, `rclone/exec.go` | log-only | Log attrs; failed command record logged. |
| `rclone/argv.go` | dependency | `RcloneVersion = "v1.76.1"`. |
| `store` | read-only queries | `IncidentsSince`, `AllSkippedPaths`. No migration change (latest `006_users_audit.sql`). |
| `watchdog` | log-only / text-only | Log lines; `kill()` split with the same condition; fallback mail headings "What Happened", "What To Do". |
| `support/bundle.go` | support bundle | History tables, heartbeat, watchdog_state, event log (with timeout), trace tails (1 MiB), crash files, 3 days of run folders; `proxy` added to secret words. All through `w.add` (scrub, 25 MiB cap); errors become notes. |

## 2. Dependencies

- `go.mod`: toolchain go1.27.5; x/crypto v0.61.0; x/sys v0.51.0; modernc sqlite v1.64.0; maroto removed, gofpdf direct. `go mod verify`: all modules verified. `go mod tidy -diff`: clean.
- rclone v1.76.1: `v2/third_party/rclone/v1.76.1/rclone.exe` sha256 `a85e45ea...ad80c7` (P288), prints `rclone v1.76.1`. `RcloneVersion`, `tools/build.ps1`, installer `aam.iss` and doctor all use v1.76.1. The string 1.76.0 is left only in code comments and in `docs/experiments` scripts.
- Real-rclone proofs with v1.76.1 (`AAM_TEST_RCLONE`, `-count=1`): `internal/rclone`, `core/runner`, `core/audit`, run `Locked|Real|INTVER|Proof`: 70 PASS, 0 FAIL, 0 SKIP (includes `TestProofSkippedUnreadableSourceFiles`, `TestRealRclone_LongPaths`, `TestRealRclone_LockedFileRerunSkippedFiles`).
- argon2: the golden hash in `password/argon2id_test.go` predates the round (`0e026f24`) and verifies on x/crypto v0.61.0. Package `password` unchanged.
- SQLite: migrations unchanged; store tests pass on v1.64.0.

## 3. Report and email

- PDF edge cases: see `TestReleaseEdgeCasesRender`. Rendered pages checked as PNG.
- Footer overlap: fixed (above).
- The email forbidden-pattern test passes in the gates.

## 4. Web security

- Cross-origin protection (`http.CrossOriginProtection`) wraps the whole handler (`server.go` `newServer`). Every POST is in the route table with an access level; `routes.go` is unchanged in this round. `POST /report-email/{kind}` is viewer level (P282).
- Role checks: User gets 403 on `/settings`, `/users`, `/audit` (checked in Chrome at 1440 and 390).
- Demo code: `AAM_UI_DEMO` appears only in `internal/web/ui_demo_test.go` (test binary only).
- Output: `html/template` only, no `template.HTML`.
- Query and path values: report download checks `kind` against weekly/monthly and parses the period (`report.ParsePeriod`); report email checks the kind, readiness and busy state.

## 5. Gates (head with the fixes, GOTOOLCHAIN=go1.27.5, -count=1)

Head `39bbb271` (the review fixes on top of `ccf4236d`):

- `go build ./...` OK; `go vet ./...` OK; `go vet -tags livebox ./internal/livebox/ ./internal/app/` OK; `go vet -tags sim ./internal/sim/... ./cmd/aamsim/` OK.
- `go test -count=1 ./...`: exit 0, no failures. `go test -count=1 -tags testseams ./...`: exit 0. `go test -tags sim ./internal/sim/timeline/`: ok.
- `.\tools\ci.ps1`: "CI checks passed", govulncheck "No vulnerabilities found".
- Real rclone v1.76.1 proofs: 70 PASS (section 2). `go mod verify` and `go mod tidy -diff` clean.

Fix commits: `771e9a9e` (M1 crash purge), `5f5479e4` (LCK-01 labels), `f03ddfad` (PDF footer, edge tests), `39bbb271` (sim MailLabel).

## 6. Click-through sample (headless Chrome, demo server)

Script and screens: scratchpad `release_review/rr.py`, `release_review/shots/` (not committed). Servers stopped by PID.
36 checks, 0 FAIL. Admin and User, widths 1440 and 390:

- Dashboard d01_all_good, d13_files_skipped (one eyebrow "Needs Your Action"), d14_email_broken (red email banner), d20_check_differences: loads, no side scroll.
- Backup History -> details `/runs/5`: For Support only for Admin.
- Download Weekly Report: 200, valid PDF, 2 pages; page 1 rendered and looked at.
- Admin: Settings save without change ("There is no change to save."); save with an empty Firm Name ("AAM Backup saved nothing", Look At These Settings, field error); Users add (done line names the user).
- User: `/settings`, `/users`, `/audit` give 403.

## Shoulds (not blocking) and their state

1. Log key `event` -> `step` in `runner` `logFinish`: FIXED/no consumer. No script, tool, sim, harness or doc reads the old values (grep of the step names). The line keeps one `event` key (`run_end`); the step is in `step`. Test `TestLogFinishHasOneEventKey`.
2. Crash-file purge: FIXED. Only the Windows sharing violation is skipped (`winsys.IsFileInUse`, `errors.Is` with `ERROR_SHARING_VIOLATION`); every other error is returned. Tests `TestSkipCrashErr`, `TestIsFileInUse` (real open file), `TestPurgeOpenCrashFileIsNotAnError`.
3. Stop path `db.Running`: FIXED. 5 s timeout context (`runningRowsAttrs`). Test `TestRunningRowsAttrsIsBounded`.
4. Users page `name` echo: FIXED. The name is shown only when a user of that name exists (removed users included). Test `TestUsersNoticeOnlyKnownNames`.
5. Support bundle trace tails with `noFileNames`: FIXED. Every `*path*` field is redacted to `<redacted>`; a line that is not whole JSON is dropped. Test `TestTraceTailRedactsPathsWithNoFileNames`.
6. Devanagari prints as "?" in the PDF: SKIPPED, known limit (built-in Helvetica).
7. Empty period shows "No night due" cells: SKIPPED, known limit (artificial case).
8. 1.76.0 in comments: FIXED for comments that describe current behaviour or the gated real-rclone tests. Left as 1.76.0: recorded evidence (real-log fixtures and their comments, `docs/experiments`, archives), and version-string test data.
9. `origin/main` has no `v2/`: note only; use `30a759f3` as baseline.

Also: `tools/build.ps1` decided "-dirty" with `git status --porcelain`, which counts untracked files. It now uses `--untracked-files=no`, so the known untracked audit and stitch folders do not stamp the build.
