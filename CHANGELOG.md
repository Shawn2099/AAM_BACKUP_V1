# Changelog

All notable changes to AAM Backup are recorded here, in the style of [Keep a Changelog](https://keepachangelog.com/).

## Version lineage

- **v0** is the first version (the Python code on the `main` branch, tag `v0.0`).
- **v1** is the Python and Prefect version with financial-year overlap (tag `v1`).
- **v2** is the Go rewrite: one Windows service, `aam.exe`, with a pinned `rclone.exe`. The entries below are all v2.

## [2.0.3] - Unreleased

Fix batch `fix-batch-203` (not yet merged).

### Fixed
- Dashboard Restart: a browser refresh no longer re-sends it (post/redirect/get, plus a 2-minute guard after service start) (RESTART-1, #6).
- CLI: usage lists every verb; `aam help`, `help <verb>`, `/?`; `--help` exits 0 for every verb; flag errors print the verb usage (CLI-M1, CLI-L1, CLI-L2, #7).
- CLI: `aam run` points to the dashboard and `aam status` after queuing (CLI-M2, #8).
- Restore: quitting exits 0 ("Cancelled") (CLI-M3, #9).
- Restore: RUNBOOK restore destination wording now matches the code (CLI-M4, #10).
- Restore: a relative path gets the right message and a request for a full path (CLI-L8, #13).
- CLI: `doctor`, `mail-test`, `restore`, `status` and `support-bundle` no longer print JSON log lines to the console; no false "no database backup" warning on a young install; TLS handshake errors are rate-limited in the log (CLI-L3, CLI-L4, CLI-L9, #11).
- `mail-test`, `watchdog` and `support-bundle` messages are clearer (CLI-L5, CLI-L6, CLI-L7, #12).
- Upgrade: a service already running (error 1056) counts as started, and an exe started by the SCM is stopped again after the swap (#14).
- Source folder that is a file (for example `notepad.exe`) is refused on save from the dashboard, and the config check warns about it (UI-H1).
- The weekly audit run page is readable again, with a "Safety audit" block and the first 20 differing files (UI-H2).
- A report for a period before the install shows "Not installed yet" and sends no mail (UI-M1).
- Logout ends the session on the server, so a copy of the session cookie no longer opens the dashboard (UI-L1).
- Failed logins are logged with the client address (UI-L2).
- A form over 1 MiB gets the "too large" page instead of a connection reset (UI-L3).
- Settings errors list each problem once, under its field name (UI-L6).
- Test harness no longer pre-creates `_versions` inside the NAS root, which blocked every night (#15).

### Added
- Test: the failure classification of a test write is pinned (CLD-01 for network faults, DST-12 for a local write error); no behaviour change.
- Test: the live-box calendar plans no report mail for a period that ended at the install (UI-M1).

## [2.0.2] - 2026-12-04

### Fixed
- Service recovery never fired: the service reported exit code 0 to the Windows Service Control Manager on every stop, so "restart after 60 s" was dead for the dashboard Restart and for crashes. The real exit code is now reported (SCM-1, commit 7524fd6).

## [2.0.1] - 2026-12-04

Pilot batch.

### Fixed
- Alert mails show the real file count (A1).
- The installer never deletes accounts (P248).
- The dashboard refuses a source folder that does not exist; the new path is used without a restart (P251).
- Review follow-ups S1 to S7 from the combined pilot review.

### Added
- Whole-folder mode tests and lane.
- Harness fixes (evidence share reuse, mail labels, morning-check rows, test-restore prefix).

## [2.0.0] - 2026-12-03

First trial install of the Go rewrite.
