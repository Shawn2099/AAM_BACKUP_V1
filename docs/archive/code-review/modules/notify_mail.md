# Code review: v2/internal/notify and v2/internal/mail

Date: 2026-11-29. Read-only review. No code was changed and no tests were run.

## Scope

- Code: `v2/internal/notify/` (notify.go, compose.go, banner.go, healthcheck.go, lastgood.go, templates/) and `v2/internal/mail/` (mail.go, send.go, retry.go).
- Specs: `docs/v2-lean/plan/02_MODULE_SPECS/14_notify.md` and `15_mail.md`. Constants and display names cross-checked against `docs/v2-lean/plan/03_DATA_AND_FORMATS.md` (s3.2, s4.1, s7.0, s7.3, s9).
- Cross-module call sites checked by grep: runner (`internal/core/runner`), sched tick, watchdog, app, cli.
- Store functions used by notify were read for their query and transaction behaviour (`internal/store/incidents.go` fully, notification queries by name).

Spec files `incidents.go`, `deferral.go`, `repeats.go`, `locked.go` and `eventlog.go` (listed in 14 s2) do not exist. Their logic is inside `notify.go`, and `locked.go` has no equivalent (see N5).

## What matches spec

- Event Log IDs per status (`eventLogForRun`, compose.go) match 03 s4.1: 200 for SUCCESS/VERIFIED/PENDING_BACKUP, 201 for COPY_ONLY/LOCKED_FILES/PARTIAL/AUDIT_INCOMPLETE, 202 for FAILED/CHECK_FAILED/MISSED/ABANDONED/AUDIT_FAILED, 203 for BLOCKED. RETIRED writes nothing.
- Run-end outcome to code mapping (`faultCodeForRun`, notify.go:406-452) matches 14 s6.1a, including the first_upload, time_limit and CrashLoop rows.
- `Deferrable` (notify.go:178-190) matches 14 s6.4: never for critical codes, BLOCKED, COPY_ONLY, CHECK_FAILED, PARTIAL; yes for FAILED, ABANDONED, and MISSED with gap or superseded.
- `HeldUntil` formula (notify.go:193-199) matches 14 s6.4 and 03 s3.2 (`NotBefore` else `EnqueuedAt + RetryAfter`, plus grace). The constants differ (N2).
- Decision cadence in `NextRepeatAt` (notify.go:159-171) gives 1d, 3d, 7d, 14d, 21d, 28d, matching NTF-021.
- FY filter and TARGET-guard handling in `closeMatchingForRun` (notify.go:291-298) match 14 s6.5 step 1. Incident keys for TARGET guards use fy `-` (`raiseWithFollowup`, notify.go:473-475).
- Held-incident raise rules (notify.go:560-572), escalation WARNING to ACTION sending at once (notify.go:554-558, 574), SUPPRESSED row for an already-mailed incident (notify.go:584-610), and same-run idempotency (notify.go:547-549) match 14 s6.2.
- Banner: MAIL-01 is never overwritten by MAIL-02 (banner.go, setBanner), and SENT clears it (banner.go, clearBanner). The 535/534 to MAIL-01 mapping matches 14 s6.11.
- Quota refusal (`Quota` flag) is recorded as MAIL-02 and the incident stays PENDING, matching 15 s6.2 and 14 s6.1.
- Secrets are read per send, passed only to `mail.Send`, and never logged or stored. The notify logs (`mail send`, `banner cleared`) carry no password and no recipient addresses.
- In every `DB.Write` closure in the notify package, reads go through `tx` (for example `tx.GetIncident`, `tx.GetSetting`). No read through the read pool inside a write transaction was found.
- Mail: STARTTLS mandatory (`gomail.TLSMandatory`), TLS 1.2 minimum, no `InsecureSkipVerify`, `RootCAs` injection only (send.go:280-285). Port 465 rejected (send.go:227). Message-ID generated once per call and reused across attempts (send.go:58). Display-name sender parsed for the Message-ID domain (send.go:24-30). Password redacted in `Err` (sanitizeErr, retry.go:99-111). 535/534 set AuthRejected, 5xx permanent, 4xx temporary, quota rule per 15 s6.2 (retry.go:86-97).
- Healthcheck: `/start`, `/fail` and base paths per 14 s6.13; non-2xx logs status only (healthcheck.go:77). The body is capped and the client timeout is set.
- `last_good_alerts.json`: tmp file, fsync, rename; password only as DPAPI blob; the previous blob is kept when secrets are unreadable (lastgood.go:30-97), per 14 s6.14.
- Recipient fallback and case-insensitive dedup (compose.go:Recipients) match 14 s6.9 and 03 s7.1.
- Subjects (compose.go:Subject) match 03 s7.1, including CRITICAL.
- Test coverage that does exist: NTF-001..007 (partly), 002-006, 005/032/033/034/037, 039, 040, 047-049 and MAIL-001..012, 014..022 (mail_test.go).

## Findings table

| ID | Severity | Confidence | File:line | Summary | Spec |
|---|---|---|---|---|---|
| N1 | Important | High | internal/notify/healthcheck.go:62, :69 | Healthcheck error text is logged in full, including the capability URL path | 14 s6.13, s11 |
| N2 | Moderate | High | internal/notify/notify.go:24-25, 193-199 | RetryAfter is 15 min and FollowupGrace is 10 min; spec says 30 min and 2 h, so holds expire about 1h50 early | 03 s9 (RetryAfter, FollowupGrace), 03 s3.2 l.1129, 14 s6.4 |
| N3 | Minor | High | internal/notify/notify.go:26 | FailureRepeat is 24 h; spec says 12 h | 03 s9, 03 s7.3, 14 s6.7 |
| N4 | Moderate | High | internal/notify/notify.go:976-981 (Flush) with banner.go | A persisted MAIL-01 banner stops every Flush send until some SENT clears it; set-secret does not clear it | 14 s6.12 step 4, s10 ("stops sending for this round") |
| N5 | Moderate | High | notify.go:256-262 (OnRunEnd); no locked.go | Locked-files escalation (s6.8), AAM-LCK-01 raise and `file_copied` close are not implemented; NTF-041..045 untested | 14 s6.1 step 6, s6.8, 03 s7.3 (`locked`) |
| N6 | Moderate | High | notify.go:299-301 (skip), 813-828 (AuditEnd) | Class `audit` is never closed per row, and AuditEnd has no caller in the v2 tree, so audit incidents cannot close | 14 s3, s6.5 step 2, 03 s7.3 (`audit`) |
| N7 | Minor | High | notify.go:685-687 (only in sendIncident); 655-661, 876-886, 899-925, 1023-1033 | Event Log 210 written only on sendIncident failures. Secrets failure, OneOff, SendReport and SendTest failures write none | 14 s6.10, s6.3 step 6 |
| N8 | Minor | High | notify.go:341-366, condition at :351 | Crash-loop release frees every held incident for target+FY, not only those whose follow-up belongs to the same (occurrence, fy) | 14 s6.4 (d) |
| N9 | Minor | High | internal/notify/compose.go:167 | Mail run reference uses the raw target ("cloud") instead of the display label ("Cloud Backup") | 14 s6.9, 03 s7.0 |
| N10 | Minor | High | notify.go:615-617, 339, 363 via terminal.go:85 | Mail is sent synchronously inside OnRunEnd on the heavy worker, which can block up to about 4.5 min per incident | 15 s3 ("callers run mail off the tick"), 14 s2 |
| N11 | Minor | High | notify.go:896-898 (SendReport); 1030 (SendTest) | SendReport with no recipients writes no notification row. SendTest records the reports-list send under audience "alerts" | 14 s9 ("notifications rows for every outcome"), 14 s6.15 |
| N12 | Minor | High (latent) | notify.go:142-150 (HasRepeatCadence) | Repeats for WARNING of crash_loop/stale/clock/blocked/copy_only/locked are allowed; spec says false for every WARNING. No current catalog entry is a WARNING of these classes | 14 s6.7 (HasRepeatCadence paragraph) |
| N13 | Minor | Low | notify.go:968-996 (Flush); runner.go:98-105, 132; sched/tick.go:149 | No mutex. Flush (light worker), OnRunEnd (heavy worker) and ReleaseDueHolds (tick) act on snapshots, so duplicate mail is possible if they interleave | 14 s10, 14 s6.12 |
| N14 | Minor | High | notify.go:982-990 | An incident whose send fails permanently (for example a 550 recipient refusal) is retried every 30 min forever, each attempt writing a notifications row | 14 s6.12 step 3 (spec-conformant; design point) |
| N15 | Minor | Low | notify.go:707-733 (recordMailResult), 745 (Event Log 210) | Raw SMTP reply text (up to 300 chars) goes into notifications.error and Event Log. It may echo a recipient address, which spec says is never logged | 14 s11 |
| N16 | Minor | High | notify.go:669-684 (`_ = n.d.DB.Write`) after SENT insert at :722-733 | If the incident update after a SENT fails, FirstMailedAt stays NULL, and Flush resends the same alert 30 min later | 14 s6.3 step 6, s10 (crash case accepted, error case not discussed) |
| N17 | Moderate | High | internal/notify/notify_test.go (7 test funcs); internal/mail/mail_test.go | Most deferral, hold, repeat, closing, escalation, idempotency, Flush-gate, locked and audit rules have no test. MAIL-013 (attachment) has no test | 14 s13 (NTF-008..031, 035, 036, 041..056, INT-NTF-001), 15 s13 (MAIL-013) |

## Details

### N1. Healthcheck error text leaks the capability URL (Important, High)

Code (healthcheck.go:62 and :69):

```go
req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
if err != nil {
    ... n.d.Log.Warn("healthcheck request build failed", ..., "host", host, "err", err.Error())
...
resp, err := client.Do(req)
if err != nil {
    ... n.d.Log.Warn("healthcheck failed", ..., "host", host, "err", err.Error())
```

`targetURL` is `base + "/start"`, `base + "/fail"` or `base`, and `base` is the full `healthcheck_url`. The path is the capability. `http.Client.Do` returns a `*url.Error`, and its `Error()` text includes the full URL (for example `Get "https://hc.example/<uuid>/start": dial tcp ...`). `NewRequestWithContext` also quotes the URL in parse errors. The code therefore writes the capability into the application log even though `host` was computed to avoid exactly that.

Failure scenario: DNS or TLS failure, or a 10 s timeout, on any ping. The Warn line lands in the app log with the full ping URL. Anyone who can read the log can ping or fake the healthcheck.

Spec: 14 s6.13: "log `healthcheck` WARN with host only (the path is a capability URL; never logged)". 14 s11: "the healthcheck path is not logged."

Suggested direction (not applied): log `err` with the URL stripped, for example by logging only the `*url.Error.Err` field.

### N2. RetryAfter and FollowupGrace differ from spec (Moderate, High)

Code (notify.go:24-25 and 193-199):

```go
RetryAfter       = 15 * time.Minute
FollowupGrace    = 10 * time.Minute
...
func HeldUntil(followup store.Run) time.Time {
    base := followup.EnqueuedAt.Add(RetryAfter)
    if followup.NotBefore != nil {
        base = *followup.NotBefore
    }
    return base.Add(FollowupGrace)
}
```

Spec 03 s9 (lines 617-618): `RetryAfter` = 30 min (runner), `FollowupGrace` = 2 h ("hold ends RetryAfter + 2 h after the follow-up was queued"). Spec 03 s3.2 l.1129: `held_until = (followup.not_before if set, else followup.enqueued_at + RetryAfter) + FollowupGrace`.

Failure scenario: a transport retry is queued with `not_before = T+30 min` (03 s3.2 E-04). The heavy worker is busy with a long backup, so the follow-up is still QUEUED at T+40 min. The code's `held_until` is T+40 min. ReleaseDueHolds (called from sched tick, sched/tick.go:149) clears the hold, and Flush mails an ACTION for a transient failure that the spec says stays held until T+2h30. This produces alerts for failures the retry would have fixed.

Note that `RetryAfter` is a runner constant. Notify keeps its own copy, so changing one does not change the other.

### N3. FailureRepeat is 24 h (Minor, High)

Code (notify.go:26): `FailureRepeat = 24 * time.Hour`. Spec 03 s9 (line 622): `FailureRepeat` = 12 h. Spec 03 s7.3 (line 462): "`FailureRepeat` (12 h) for ACTION". Spec 14 s6.7 uses the constant without a value.

Failure scenario: an open run_failed ACTION is reminded once a day rather than twice a day, so reminders are half as frequent as the owner specified.

### N4. Persisted MAIL-01 banner silences Flush until a SENT (Moderate, High)

Code (notify.go:976-981):

```go
if inc.HeldUntil != nil {
    continue
}
if code, _, ok := n.GetBanner(ctx); ok && code == BannerCodeAuth {
    break
}
```

The banner is read from the DB on each iteration. Only a SENT clears it (banner.go, clearBanner, called from updateBannerFromResult). `set-secret` does not touch `mail_banner` (grep: `KeyMailBanner` is used only in store/settings.go and notify/banner.go), and no other path clears it.

Spec 14 s6.12 step 4: "after a MAIL-01 outcome the rest of this Flush skips sending". Spec 14 s10: "Gmail 535 ... Flush stops sending for this round". "This round" means one Flush call, not until the banner is cleared.

Failure scenario: Gmail rejects the app password (535). A CLD-01 incident is PENDING and banner MAIL-01 is set. The owner runs `aam set-secret smtp_password` with the new password. Every later Flush hits the `break` and sends nothing, including PENDING and released-hold incidents. Nothing re-sends until a new alert goes out directly (sendIncident is not gated, so a new raise does send and clears the banner) or someone runs `mail-test`. If no new alert occurs, the pending alert is never delivered by the scheduler.

### N5. Locked-files escalation is not implemented (Moderate, High)

Spec 14 s6.1 step 6 requires: "LOCKED_FILES: run s6.8 escalation for (target, fy). Any good backup row: s6.8 closing for open `locked` incidents." Spec 14 s6.8 describes `LockedEscalations` (pure, locked.go) and raising AAM-LCK-01 with a path hash in the key. Spec 03 s7.3 defines the `locked` class closing on `file_copied`.

Code: OnRunEnd (notify.go:202-263) runs steps 1-5 and 7 only. Step 6 is absent. No `LockedEscalations`, no `locked.go`, and no `file_copied` close exist in the package. `faults.CodeLCK01` exists only in the catalog and codes (faults/codes.go:51, faults/catalog.go:325). `raiseForRun` never raises it, because `faultCodeForRun` returns no code for LOCKED_FILES (notify.go:409-410). NTF-041..045 have no tests.

Failure scenario: a file stays open for 7 consecutive runs. No escalation mail is sent, and the operator is not told that a file has never been backed up.

Context: the owner's auto-memory lists "locked files" under accepted risks (2026-10-19). The owner should confirm whether this is an accepted gap or a missing feature before it is treated as a defect.

### N6. Audit incidents can never close in the current tree (Moderate, High)

Code: closeMatchingForRun skips class `audit` (notify.go:299-301). The only other close path is AuditEnd (notify.go:813-828). A grep of `v2/` found no call to `AuditEnd` outside notify.go, and `internal/core` has no audit package (the directory list is faults, fy, guard, runner, sched, schedule, status, target, verify).

Failure scenario: an AUDIT_FAILED row raises AUD-01 (ACTION). That incident repeats daily (`HasRepeatCadence`, notify.go:145-148) and can never be closed by a later clean audit, because nothing calls AuditEnd. Once the audit module (spec 13) is wired, this stays broken unless it calls AuditEnd.

Spec 14 s3 lists AuditEnd as called by audit (13) once per occurrence, and s6.5 step 2 says class audit is closed only by AuditEnd.

### N7. Event Log 210 missing on some mail-failure paths (Minor, High)

Spec 14 s6.10: "Mail failure (any final outcome FAILED_TEMP or FAILED_PERM): 210". Spec 14 s6.3 step 6 applies the same to the secrets-failure path.

Code: `writeMailFailureEventLog` is called only from sendIncident (notify.go:685-687). `recordSecretsFailure` (notify.go:691-704), OneOff (notify.go:876-886), SendReport (notify.go:899-925) and SendTest (notify.go:1023-1033) write no Event Log entry on failure. Only the banner is set on those paths.

Failure scenario: the operator's SendTest or SendReport fails with 535. Only the banner changes, and the Windows Event Log stays silent.

### N8. Crash-loop release ignores which run the follow-up belongs to (Minor, High)

Code (notify.go:348-352):

```go
all, err := n.d.DB.OpenIncidents(ctx, targetPtr)
...
if inc.HeldUntil == nil || inc.FY != run.FY {
    continue
}
```

Spec 14 s6.4 (d): "additionally every open held incident whose `followup_run_id` belongs to the same (occurrence, fy) is released." The code uses target and FY only and never looks at `FollowupRunID` or the occurrence.

Failure scenario: a CrashLoop on backup for cloud/FY26-27 also releases a held weekly_audit incident for the same target and FY whose follow-up is still queued, so that mail goes out early.

### N9. Mail run reference uses the raw target (Minor, High)

Code (compose.go:166-172): `parts = append(parts, target)` where `target` is `run.Target` ("cloud", "nas").

Spec 14 s6.9: body contains `Run <id>, <target label>, <fy>`. Spec 03 s7.0: `target cloud` displays as "Cloud Backup" in "mail titles" and "target nas" as "Office NAS Backup". The Event Log message (14 s6.10, compose.go:243) uses the raw target, and spec 14 s6.10 says the same, so that one is correct.

### N10. Mail is sent inline in OnRunEnd (Minor, High)

Code: `sendIncident` is called synchronously from `raiseWithFollowup` (notify.go:615-617), `releaseFollowups` (notify.go:339, 363) and `closeIncident` (notify.go:837). `OnRunEnd` is called from the worker loop (runner terminal.go:85, executed by both heavy and light workers, runner.go:98-105). `mail.Send` can block for `MailAttempts x SMTPTimeout + backoff` (15 s3, about 4.5 min with defaults).

Spec 15 s3: "CALLERS RUN MAIL OFF THE TICK AND OFF WEB REQUEST HANDLERS: notify sends from the runner light worker / its own goroutine." The current code sends from the heavy worker, which blocks the next backup from starting for the duration of the SMTP retries.

### N11. Notification rows missing or mislabelled in SendReport and SendTest (Minor, High)

- notify.go:896-898: `if len(to) == 0 { return ReportResult{Outcome: NO_RECIPIENTS}, nil }` writes no notification row. Spec 14 s9: "Notifications rows for every outcome". Other NO_RECIPIENTS paths do write one (notify.go:642-651, 862-873).
- notify.go:1030: `n.recordMailResult(ctx, nil, "INFO", "alerts", s, nil, res)` is also used for the reports-list send at :1037, so that row is labelled audience "alerts" although it was sent to reports.

### N12. HasRepeatCadence ignores kind for some classes (Minor, High, latent)

Code (notify.go:142-150):

```go
case "crash_loop", "stale", "clock", "blocked", "copy_only", "locked":
    return true
```

Spec 14 s6.7: "`HasRepeatCadence` ... false for every WARNING". The catalog has no WARNING entry of these classes today (checked: all 11 WARNING entries are other classes), so this does not fire now. It would fire as soon as one is added.

### N13. Concurrent Flush, OnRunEnd and ReleaseDueHolds (Minor, Low)

`Flush` runs from the light worker after each loop (runner.go:132). `OnRunEnd` runs from both workers (runner.go:98-105). `ReleaseDueHolds` runs from the sched tick (sched/tick.go:149). `Notifier` has no mutex (grep of `internal/notify` for `sync` or `Mutex` returns nothing). Flush takes its incident list (notify.go:968) and then sends without re-reading `FirstMailedAt` or `LastSentAt`. A raise in the other worker can send the same incident in between.

Failure scenario (not reproduced): an incident is PENDING after a failed send. A new raise for the same key sends it and sets `FirstMailedAt`. A Flush that read its snapshot before that still sends it again.

### N14. Permanent failures are retried every 30 min without limit (Minor, High)

Code: Flush sends PENDING incidents when the last notification is at least `MailResendAfter` old (notify.go:982-990). A FAILED_PERM outcome such as a 550 for a bad recipient keeps the incident PENDING, so it is retried indefinitely, with a notifications row each time.

Spec 14 s6.12 step 3 asks for exactly this, so this is spec-conformant. It is recorded as a design point: the row count grows without bound, and SMTP is hit every 30 min for as long as the bad recipient stays configured.

### N15. SMTP reply text may contain a recipient address (Minor, Low)

Code: `res.Err` (up to 300 chars, sanitizeErr in mail/retry.go:99-111) is stored in `notifications.error` (notify.go:707-733) and in the Event Log 210 message (notify.go:745). Spec 14 s11: "Recipient addresses are not logged (count only)." Whether a given SMTP server echoes the address is not verified here. This is a potential leak and needs a check against real Gmail replies.

### N16. SENT followed by a failed incident update can resend (Minor, High)

Code: `sendIncident` records the notification row first (recordMailResult, notify.go:665, insert at 722-733) and then updates the incident in a write whose error is discarded (notify.go:669-684, `_ = n.d.DB.Write(...)`).

Failure scenario: the SENT row is written, then the incident update fails (DB busy, spec 14 s10). `FirstMailedAt` is still NULL, so the incident is PENDING. The next Flush sees `LastNotificationFor(key)` (the SENT row) older than 30 min (notify.go:983-987) and sends the same alert again.

Spec 14 s10 accepts a duplicate after a crash between send and row update. It does not address the busy-DB error case, which is the same window.

### N17. Most of the spec test matrix is not implemented (Moderate, High)

notify_test.go has 7 test functions (TestNTF001_007..., TestNTF002_003_004_006..., TestNTF005_032..., TestNTF033..., TestNTF039..., TestNTF040..., TestNTF047_049...). Not present: NTF-008..031 (holds, repeats, escalation, closing, FY filter, Deferrable table, HeldUntil, NextRepeatAt), NTF-035/036 (Flush gate, resend), NTF-041..046 (locked), NTF-050..056 (missing fault code, PARTIAL first upload, mail-class skip, AuditEnd, empty-target job match, per-effect idempotence), INT-NTF-001.

mail_test.go has no test for MAIL-013 (attachment): grep for "Attachment" returns nothing.

Most of the high-risk logic (N2, N3, N4, N8, N16) would be caught by the missing tests.

## Not reviewed

- Store package beyond `incidents.go`: the `notifications` query bodies (HasEventLogMarker, LastNotificationFor, InsertNotification), the `settings` helpers, `Write` and transaction semantics (single writer, busy handling).
- `status.ClosesIncident` (internal/core/status/closes.go) and `status.Label` / `IsGood`, which drive closing and Event Log text.
- `faults` catalog contents beyond the grep for WARNING entries, and `faults.Render`.
- go-mail v0.8.x behaviour: the STARTTLS "not offered" error string matched in retry.go:66, `Probe` (whether `DialWithContext` performs AUTH and whether Close is equivalent to QUIT), `SendError.ErrorCode()` / `EnhancedStatusCode()`. Not checked against the module source.
- `winsys.Protect` scope (machine or user DPAPI), and secrets store error texts.
- Callers outside this review, noted by grep only: no caller in the tree for `CloseKey` with `shutdown_ok` or `clock_ok`, `CloseFor` with `condition_gone` or `decision`, `SendReport` (report module 16), or `mail.Probe` (doctor/setup). These belong to their modules and are not findings here.
- Watchdog fallback (`internal/watchdog/fallback.go`) and the mail-test CLI wiring beyond SendTest.
- Tests were not executed. Findings are from reading code and spec only.
- Templates: 14 s2 lists action, warning, resolved, info and report templates. The package has action and resolved only, and warning and info use action. Not treated as a finding.
