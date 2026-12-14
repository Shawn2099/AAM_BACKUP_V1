# Client usage scenarios (2.1)

Source: the owner's description of how the client will use AAM Backup 2.1. The owner's words are
translated into plain English. Every point the owner made is kept. Where the owner did not state
what AAM should do, the entry says so. Nothing here is a decision yet.

Starting point for every scenario: the program is installed, the clock is right, the program is running,
and everything was pointed at correctly on install day (day one).

## Scenarios

**S1. Normal running.**
- What happens: the client uses the system normally. It runs for a few days without trouble.
- How often: every day (normal use).
- Owner expects: AAM keeps backing up normally.

**S2. Server shut down for maintenance.**
- What happens: the client shuts the server down for maintenance.
- How often: about twice a month, or whenever the client decides. Some periods it may be frequent, other periods rare.
- Owner expects: not stated.

**S3. Internet connection.**
- What happens: the internet connection is up.
- How often: 99% of the time (owner's estimate). So the 1% case is a short outage.
- Owner expects: not stated.

**S4. Clock jumps backwards.**
- What happens: the server is old. Its CMOS battery may fail, and the clock may jump backwards.
- How often: not stated.
- Owner expects: not stated. The owner recommends that the client upgrade the server, but says the old server is still a possible case.

**S5. NAS loses or misplaces files.**
- What happens: the client moves files around on the NAS. The NAS may delete some files or put them in the wrong place.
- How often: "a possibility" (no estimate).
- Owner expects: not stated for the case itself.
- Open question (owner): "Will the weekly audit catch it and self-heal it?" The owner says this is a doubt.
- Answer (code, 2.1-w2): every NAS backup is a full `rclone sync` (v2/internal/rclone/argv.go:317). It compares the whole folder with the NAS each time, so a file deleted or moved on the NAS is copied again in the next backup, not only on the weekly check night. A file that someone changed on the NAS is replaced with the main server's copy, and the NAS copy goes to the old versions folder (`--backup-dir`, argv.go:327). The weekly check also repairs differences it finds (pipeline_check.go:250-258). Not yet proven on a real NAS: a real "delete files on the NAS" test is in the 2.1 trial-box plan.

**S6. NAS offline for a long time.**
- What happens: the NAS is offline for more than some period of time.
- How often: not stated.
- Owner says: the client will most probably not schedule anything for the NAS. The client will enable it again by hand. Automatic enabling may also exist.
- Owner expects: not stated.

**S7. Client moves to cloud only.**
- What happens: the client sometimes wants to change to cloud-only backup.
- How often: "sometimes" (no estimate).
- Owner expects: not stated.

**S8. File names.**
- What happens: the client's file names are usually simple. They do not use complex characters.
- How often: usual case.
- Owner expects: not stated.

**S9. Main goal: data is safe.**
- What happens: the client's data must be safe.
- Owner expects: data is at least safe. A gap of 1 week is acceptable, even if daily updates are not possible.

**S10. Schedule.**
- What happens: the client may set the program to run once a month, or twice a week.
- How often: the client's choice.
- Owner expects: the program runs on that schedule.

**S11. Client does not check mail or the dashboard.**
- What happens: the client may not read the alert mails, and may not open the dashboard, for a very long time.
- How often: not stated.
- Owner expects: not stated.

**S12. Audit trail and user accounts.**
- What happens: the admin creates accounts for different users. Each user does things in the program.
- Owner expects:
  - An audit trail of everything.
  - The admin can see which user did what.
  - The audit trail is included in the weekly report or the monthly report, if possible.
- Planned for release 2.1.1 (P276), not in 2.1.

## What exists today

Facts found by searching the code (`v2/internal`, branch `2.1-w2`, commit 88da5453). "Not found" means the search found nothing.

**(a) User accounts, roles, or one admin password?**
- There are no user accounts. Not found: no user table, no username field, no account in `store`.
- There are two roles only: `admin` and `viewer` (`v2/internal/web/auth.go:24-25`). The session stores the role (`auth.go:40`).
- Login uses one password per role. There is an admin password and a viewer password, each stored as its own hash (`v2/internal/password/argon2id.go:101-104`, `v2/internal/web/h_password.go:3`).

**(b) Audit trail of user actions?**
- Partial. Settings saves are written to a `config_changes` table with an actor and the diff (`v2/internal/store/configchanges.go:42-49`). The dashboard save path records it (`v2/internal/config/save.go:192`, `save.go:220`).
- Every dashboard save uses the same fixed actor, `web:admin` (`v2/internal/web/h_settings.go:27`). So the record cannot show which person made a change. Dashboard decisions use the same fixed actor (`v2/internal/web/h_decisions.go:28`).
- Reading the table: `ListConfigChanges` (`v2/internal/store/configchanges.go:67`) has no caller outside tests and the livebox simulator. Not found: any dashboard page or report that shows it.
- Password and secret changes are written to the application log only, with the same fixed actor (`v2/internal/web/h_password.go:86`, `v2/internal/web/h_secrets.go:85`).
- The `config_changes` rows are purged by housekeeping (`v2/internal/core/maint/housekeeping.go:75`).
- Who started a run is shown as "Started by" on the run page (`v2/internal/web/h_runs.go:443`). This is a job actor, not a user.
- In the weekly or monthly report (`v2/internal/report`): not found. No section lists user actions or config changes.

**(c) Does the weekly check re-copy files missing or changed on the NAS?**
- The weekly full check is part of the backup on check nights, not a separate job (`v2/internal/core/audit/audit.go:1-6`). The check night is set per target (`v2/internal/core/runner/runner.go:108`, `v2/internal/core/runner/pipeline_pass.go:634-640`).
- The "Verify now" job in `core/audit` runs a check only. Not found: any copy or repair call in `core/audit/audit.go`.
- The repair is in the backup run. On a check night, the full check runs, then a repair copies the entries marked `+` or `*`, then a second check runs (`v2/internal/core/runner/pipeline_check.go:198`, `pipeline_check.go:250-258`).
- The repair is refused when: the clock is not confirmed, the marker is not OK, the source is not readable, or differences are more than 1% of the compared files and at least 50 files (`v2/internal/core/verify/fullcheck.go:50`, `fullcheck.go:68-87`). A refused repair is reported with its reason.
- Not confirmed in code: which rclone `--combined` mark means "missing on the NAS". The repair copies both `+` and `*` entries.
- Not checked in this pass: whether a normal daily backup (not a check night) re-copies files that are missing on the NAS.
