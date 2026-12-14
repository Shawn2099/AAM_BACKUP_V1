# Surface review (web, cli, app, watchdog, doctor, cmd/aam) - SURF-

Snapshot: `C:\Users\malliath\Desktop\aam_review_snapshot` @ 80e56ae. Paths below are relative to `v2/`.
Proof tests were run only in a throwaway copy of the module, never in the snapshot:
- `C:\Users\malliath\AppData\Local\Temp\claude\s\812965006230\scratchpad\surfmod\v2\internal\web\zz_surf_test.go` (SURF-01, SURF-02, pure builder)
- `C:\Users\malliath\AppData\Local\Temp\claude\s\812965006230\scratchpad\surfmod\v2\internal\web\zz_surf3_test.go` (SURF-01 end to end through GET /status)
- `C:\Users\malliath\AppData\Local\Temp\claude\s\812965006230\scratchpad\surfmod\v2\internal\web\zz_surf2_test.go` (SURF-15)
- `C:\Users\malliath\AppData\Local\Temp\claude\s\812965006230\scratchpad\surfmod\v2\internal\doctor\zz_surf_test.go` (SURF-10)

Rules used: CLAUDE.md, BRIEF, DECISIONS P165, P180, P248, P249 (via CLIENT_YEAR_FOLDERS_GUIDE), P251, C3, P221/P252
(restart), P227 (restart keys); PRD CFG-1/CFG-2/CFG-6; ARCHITECTURE s14 watchdog and line 438 (healthcheck);
RUNBOOK restart and install sections; CLIENT_YEAR_FOLDERS_GUIDE. Other DECISIONS rows only via grep.

## Route table (internal/web/routes.go) and access check

| Route | Access | CSRF (POST) | Notes |
|---|---|---|---|
| GET /health | public | - | heartbeat age + db ok only; no secrets |
| GET /static/app.css | public | - | |
| GET /{$} | viewer | - | 303 /status |
| GET /login | public | - | `next` checked by safeNext |
| POST /login | public | CrossOriginProtection | global gate, 1 s per failure, 8 queued max |
| POST /logout | viewer | yes | cookie cleared only (L1 in progress) |
| GET /status, /runs, /runs/{id}, /decisions, /restore, /reports, /reports/{kind}/{file}, /settings/restarting | viewer | - | |
| POST /decisions, /trigger/{job}, /settings, /settings/secret, /settings/password, /settings/restart | admin-fresh (30 min) | yes | |
| GET /settings | admin-fresh | - | |

Every route goes through `wrapRole`; the setup gate runs before everything except /health and the CSS. CSRF is
`http.CrossOriginProtection` over every non-GET request (server.go:173-184). All pages use html/template (no
`template.HTML`/`template.URL`). CSP `default-src 'none'` blocks script on every page, including the inline HTML
report. The session key is read from secrets.dpapi on every request (no cache).

## Findings (VERIFIED / LIKELY)

### SURF-01 HIGH - Whole-folder mode: the status page always says "No. Action needed." (VERIFIED, end to end)
`internal/web/view.go:189-194`
```go
cur := fy.Of(in.Now)
lines := []fyLine{{name: cur.Name(), label: cur.Name() + " (this year)"}}
if in.FY.Mode != fy.ModeFY {
    return lines, nil
}
```
In whole_drive mode `buildHeroFY` adds the "Whole drive" row (view.go:137-142) and also a "FY26-27 (this year)" row
from `heroFYLines`. Whole-drive backup rows are stored with `FY == ""` (fy.ExpectedPasses returns `{FY: ""}`), so
`evalRow` with `scope{fy:"FY26-27"}` never finds a good row and rule 3 gives red "Not backed up yet". `overallAnswer`
takes the worst row.
Proof: whole_drive config through the real `GET /status` handler (hstEnv), one SUCCESS row with FY "" 20 h ago ->
200, page shows both "Protected" and "Not backed up yet", answer "No. Action needed." (zz_surf3_test.go). The pure
builder gives the same (zz_surf_test.go). Existing view tests call `BuildHero` with a zero fy.Config, so this path
is untested.
Rule broken: whole-folder mode is a supported mode (P248(2)); wrong status shown to the user. The pilot starts in
year-folder mode (P249), so HIGH, not BLOCKER.
Fix: in `heroFYLines` return `nil, nil` for `fy.ModeWholeDrive`; add a whole_drive test through `statusPageFor`.

### SURF-02 MEDIUM - A "manual" destination turns red a few hours after every manual run (VERIFIED, test)
`internal/web/view.go:448-454` with `view.go:280-284`
```go
s, err := schedule.Parse(spec)
if err != nil {
    return 0
}
...
if age > period+maxH+OverdueGrace {
    res.colour, res.text = ColourRed, "Not backed up for "+ageText(age)
```
`schedule.Parse` rejects "manual" (core/schedule/mode.go:12), so the period is 0 and the row is overdue after
`max_hours + 2 h`. Proof: schedule "manual", max_hours 6, good run 20 h ago -> red "Not backed up for 20 h", answer
"No. Action needed.". A manual destination is red nearly all the time. C3/PRD CFG-2 want a reminder when the copy
is old, not a permanent red; the watchdog already treats manual as never missed. (`manual` is provisional, P180.)
Fix: for `schedule.DestModeOf(spec) == ModeManual`, skip rule 4 or use a fixed reminder age (for example 7 days).

### SURF-03 MEDIUM - Panics in the runner's worker goroutines are not recovered: the process dies with no log (LIKELY)
`internal/app/lifecycle.go:309` with `internal/core/runner/runner.go:197-207`
```go
guard("runner", func() { _ = a.Runner.Run(workCtx) })
...
go func() {
    defer wg.Done()
    r.StartupSnapshotCleanup(ctx)
    r.workerLoop(ctx, heavyJobs, r.heavyWake, false)
}()
```
`guard` recovers only in the goroutine that calls `Runner.Run`. `Run` starts two inner goroutines, and only the
backup pipeline has its own `recover` (pipeline.go:168, 782). `executeAuditOccurrence`, `executeMaintenanceRow`,
the report closure, `skipOffTarget`, `nextRunnable`, `Notify.Flush` and `StartupSnapshotCleanup` have none (no
`recover()` in core/audit, core/maint, report or notify). A panic there ends the process with Go exit 2: no
"goroutine panic" app-log line, no Event Log 102, no exit 8. The stack goes to stderr, which a service does not keep
(no `debug.SetCrashOutput` anywhere). SCM recovery still restarts and Sweep closes the row, but the cause is lost.
Rule: "panic exits 8"; failures must be logged.
Fix: add `defer recover()` per row in `workerLoop` (log, end the row FAILED SYS-13, signal panicCh) and call
`debug.SetCrashOutput` to a file under logs at service start.

### SURF-04 MEDIUM - `aam doctor` (full, the default) sends a success ping to the healthcheck URL (LIKELY)
`internal/notify/healthcheck.go:88` (doctor row 35, checks_mail.go:327) versus the real success ping at healthcheck.go:45-46, 60
```go
// doctor probe
req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, base, nil)
// service success ping
case PingSuccess:
    targetURL = base
req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
```
The doctor sends HEAD to the same base URL that the service uses for "backup succeeded". Healthchecks-style
services count HEAD, GET and POST on the ping URL as a success ping (this part is LIKELY, not tested against the
service). So every full `aam doctor` run, which is what support runs while chasing a missed backup, tells the
outside monitor (ARCHITECTURE line 438: "the only layer that notices a server that is switched off") that the
backup succeeded and resets its timer. Rule: no false OK.
Fix: do not request the URL: resolve the host and complete a TLS handshake to host:443 only.

### SURF-14 MEDIUM - Doctor `gcs_access` passes cloud states that the target guard blocks (VERIFIED by reading both)
`internal/doctor/checks_cloud.go:142-157` versus `internal/core/guard/targetguard.go:90-143`
```go
if list.Empty {
    return passf("prefix is empty, marker absent (new target)")
}
if !list.MarkerPresent {
    return passf("prefix holds data, marker absent (not adopted yet)")
}
...
if !strings.EqualFold(list.MarkerID, adopted) {
    return warnf("marker id differs from the adopted target: review the target before the next backup")
}
```
Guard: an empty prefix without a marker is adopted only on the first run (T5); with an adopted id stored it is
BLOCK AAM-DST-09 (T6). A populated prefix without a marker is always BLOCK AAM-DST-10 (T7). A marker that differs
from the adopted id is BLOCK AAM-DST-08 (T9). Doctor gives PASS, PASS and WARN for these three. Scenario: after the
first good run someone empties the bucket prefix or deletes `.AAM_TARGET_MOUNTED`; `aam doctor` says the cloud is
fine and the next backup blocks. (`first_upload` only covers the time before the first good run.)
Rule: a guard block must not show as OK; doctor false OK.
Fix: read the adopted id first and mirror T5-T10: empty+adopted -> FAIL DST-09, populated+no marker -> FAIL DST-10
(WARN with the adopt step while no good run exists), mismatch -> FAIL DST-08.

### SURF-15 MEDIUM - FY mode: the answer can say "No. Action needed." over an all-green panel with no red row (VERIFIED, test)
`internal/web/view.go:132-142, 157` with `internal/web/h_status.go:243-246`
```go
res.colour = applyIncidents(res.colour, t.Name, "", in.Incidents)
results = append(results, res)
// Year mode shows year rows only ... The row still counts in the overall answer.
...
out.Overall = overallAnswer(results)
// h_status.go
for _, row := range hero.Rows {
    worst = worseColour(worst, row.Colour)
}
```
In FY mode the hidden whole-drive result counts in `Overall`, but the panel colour (`HeroClass`) is built from the
visible rows only. An open ACTION incident of the target with FY "" (any non-TARGET-guard target-level fault, for
example AAM-CLD-08) matches only the hidden row. Proof: FY mode, current FY SUCCESS 20 h ago, open ACTION incident
cloud/FY "" -> the only visible row is green "Protected", HeroClass green, answer "No. Action needed."
(zz_surf2_test.go). The user sees a contradiction and no row naming the problem. Wrong status shown.
Fix: compute HeroClass from the same results as Overall and show target-level incidents on a visible row (or as a
line under the target group).

### SURF-10 MEDIUM - Doctor ACL rows miss real write rights and treat any "*system*" name as SYSTEM (VERIFIED, test)
`internal/doctor/checks_local.go:697-699, 706`
```go
g.write = g.modify || strings.Contains(rights, "(W)")
...
func isSystemGrant(g aclGrant) bool { return strings.Contains(g.lower, "system") }
```
icacls prints granular write masks as lists. Real output on this PC: `icacls C:\ProgramData` gives
`BUILTIN\Users:(CI)(WD,AD,WEA,WA)` (create files and folders). Through `parseACL`/`evalRootACL` (zz_surf_test.go):
Users -> write=false, verdict WARN "extra read principal BUILTIN\Users on Root"; `CORP\SystemOps:(OI)(CI)(M)` ->
counted as SYSTEM and ignored. So `root_acl` (Root holds aam.db, secrets.dpapi, config) and the `tls_cert` key-ACL
check can pass or mislabel a principal that can write. Doctor false OK.
Fix: split the rights list on `,` and treat W, WD, AD, WA, WEA, M, F, GA, GW as write; match SYSTEM by exact name
(`NT AUTHORITY\SYSTEM`) or SID.

### SURF-16 LOW - Some startup failures leave no Event Log entry (VERIFIED)
`internal/app/service.go:13-16`, `internal/app/lifecycle.go:108-117, 203-208, 225-229`
```go
p, err := ResolvePaths()
if err != nil {
    return 1
}
...
if err := os.Chdir(opts.Paths.Bin); err != nil {
    sendStatus(winsys.Status{State: winsys.StateStopped, ExitCode: 1, ServiceSpecific: true})
    return true, 1
}
log, logCloser, lerr := applog.Open(...)
if lerr != nil {
    log = applog.Discard()
```
Config and database failures write Event Log 190/191/192, but a paths failure, a chdir failure, a compose failure
and a lock failure write only to the app log or to nothing, and an app-log open failure silently discards every log
line for the whole run. The watchdog mails "stopped" after about 16 minutes, so this is a diagnosis gap, not a
missed alert. Fix: Event Log error for each startup exit and for an app-log open failure.

### SURF-05 LOW - "Saving Settings once hides this message" is false when nothing changed (VERIFIED)
`internal/web/banners.go:39-40` and `internal/web/h_settings.go:539-541`
```go
"missing. Saving Settings once hides this message.",
...
if len(parseErrs) == 0 && len(changed) == 0 {
    redirect(w, "/settings?done=nochange", http.StatusSeeOther)
```
An unchanged save never calls `config.Save`, so `ClearDBRestored` does not run and the banner stays.
Fix: let a save clear `db_restored_from` even with no change, or reword the banner.

### SURF-06 LOW - `set-secret --rotate-session-key` says the old key stays until a restart; rotation is immediate (VERIFIED)
`internal/cli/cmd_set_secret.go:432-433`
```go
fmt.Fprintln(env.Stdout, "New session key saved. The running service keeps the old key until it is restarted; "+
    "after the restart everyone must sign in to the dashboard again.")
```
`web/gate.go:85,114` calls `Secrets.SessionKey()` on every request, and `secrets.Store.SessionKey` -> `Snapshot` ->
`snapshotLocked` reads and decrypts the file each call (secrets.go:79-93). Everyone is signed out at once.
Fix: correct the text.

### SURF-07 LOW - A certificate failure disables the dashboard with a log line only (VERIFIED)
`internal/app/web_wiring.go:518-523`
```go
cert, err := web.EnsureCert(a.Paths, a.Now(), dashboardNames(), log)
if err != nil {
    log.Error("tls_cert", "reason", "generate_failed", "err", err.Error())
    log.Error("dashboard disabled", "reason", "tls_cert")
    return nil, tls.Certificate{}, false
}
```
No Event Log entry, no incident or mail, no retry while the process runs; the office finds out when the page does
not load. Fix: Event Log error plus a WARNING incident, or retry in the serve loop.

### SURF-08 LOW - Login gate: one global queue, no per-client limit, no client IP logged (VERIFIED; L2 in progress)
`internal/web/login.go:583-596`
```go
if g.queued.Add(1) > loginMaxQueued {
    g.queued.Add(-1)
    return "", outcomeBusy
}
...
g.mu.Lock()
```
Any LAN host can keep 8 attempts queued (each failure holds the mutex 1 s), so the real admin gets 503 while the
flood lasts; guessing runs at about 86 400 tries a day with no lockout or alert; the `login` record has no remote
address. The 10-character minimum limits the guessing risk. Fix: per-IP back-off, IP in the log (L2), WARN after N
failures.

### SURF-09 LOW - Logout does not revoke the session (VERIFIED; L1 in progress)
`internal/web/login.go:623-626`
```go
func logoutResponse(w http.ResponseWriter) {
    clearSessionCookie(w)
    redirect(w, "/login", http.StatusSeeOther)
}
```
The HMAC cookie is stateless; a copied cookie stays valid for up to 12 h (admin actions 30 min). Being fixed.

### SURF-11 LOW - Doctor `last_good_alerts` PASS ignores port, user name and sender (VERIFIED)
`internal/doctor/checks_local.go:531-535`
```go
n := cfg.Notifications
if lg.SMTPHost != n.SMTPHost || !sameList(lg.Alerts, n.Alerts) || !sameList(lg.Reports, n.Reports) {
```
A changed `smtp_port`, `smtp_username` or `sender` (hand edit, installer rerun) passes while the watchdog's
fallback mail would still use the old values. Fix: compare those fields too.

### SURF-12 LOW - `aam mail-test` stops printing at the first failed mail (VERIFIED)
`internal/cli/cmd_mailtest.go:278-283`
```go
for _, o := range outcomes {
    fmt.Fprintln(env.Stdout, mailTestLine(o))
    if o.Outcome != string(mail.SENT) {
        return ExitFail
    }
}
```
With `--samples` or two lists, the outcomes after the first failure were attempted but are never shown.
Fix: print every line, then return ExitFail if any failed.

### SURF-13 LOW - `aam run <light job>` opens the DB in ModeService without the lock (LIKELY)
`internal/cli/cmd_run.go:130-133` and `internal/cli/runops_live.go:356`
```go
if state == "running" {
    return runQueue(ctx, env, req)
}
return runForeground(ctx, env, req, runTargetJobs[job])
...
s, err := o.open(store.ModeService)
```
For maintenance and report jobs `heavy` is false, so no lock is taken, yet `RunForeground` opens the store in
ModeService (which may auto-restore or migrate; runops_live.go:278 says only the lock holder may). With the service
in START_PENDING or STOP_PENDING (state is not "running") both processes can open, migrate or restore at once, and
the light job runs beside the service's own runner. Fix: open light foreground jobs in ModeTool, or take the lock
for every foreground job.

### In progress (another agent), seen and not re-analysed
L1 logout revocation (SURF-09), L2 login IP (SURF-08), L3 413 page (server.go:470-480; the 413 is written before
the gate, apart from the page text no issue seen), L6 422 page (h_settings.go:564, h_password.go:145,
h_secrets.go:229), M1 report period (h_reports.go, h_report_download.go).

## SUSPECT (not counted)
- SURF-S1: CSRF in browsers that send neither `Sec-Fetch-Site` nor `Origin` on a cross-site form POST (IE11, the
  default browser on Server 2016): `CrossOriginProtection` lets such requests through and IE11 ignores SameSite=Lax.
  Needs a fresh admin session in that browser. A per-session form token would close it if IE11 use is possible.
- SURF-S2: after a Settings save of `cloud.bucket`/`cloud.prefix`, before the restart, the cloud target keeps the old
  bucket (composed once) while code that reads `Config().Cloud.Bucket` live (P203 versioning confirmation, mail
  text) uses the new one; backups may block with AAM-CLD-08 until the restart. Not traced into the runner.
- SURF-S3: stop budget elapsed (lifecycle.go:368-374): Execute returns and the deferred `db.Close()`/`lk.Release()`
  run while runner goroutines may still write; rows left RUNNING are closed by the next Sweep.
- SURF-S4: `GET /status` and `GET /decisions` (viewer, refresh every 30 s) run a writer transaction
  (`persistPrevFY`) on each load; during a long runner write the page may fail with 500 on SQLITE_BUSY.
- SURF-S5: a `dashboard.listen` saved that cannot be bound: `serveDashboard` retries every minute forever and the
  web UI cannot be used to fix it (config.toml or installer only).

## Checked and found correct (no finding)
Session cookie encode/verify (password fingerprint, 12 h cap, future skew, constant-time MAC); safeNext
open-redirect rules; setup gate fails closed; admin-fresh redirects drop the POST action; settings save: mutex,
deep clone, `config.Validate` (read: firm_name control chars, source.path format plus exists/is-folder on change,
FY ranges 10-01..03-31 and 04-02..06-30, schedule grammar incl. manual/off, max_hours 1..23, bwlimit, NAS UNC/user/
MAC/broadcast, guards bounds, SMTP host/port, plain e-mail addresses via net/mail (no CR/LF), sender = user,
https-only healthcheck and public URL, listen host:port), risky-key 409, atomic Save, SetConfig. The restart-key list
matches what app.compose freezes (cloud bucket/prefix, NAS path/user/WOL/shutdown/retention); bwlimit, schedules,
max_hours, guards, mail and healthcheck are read live. Restart handler: 2-minute guard, RUNNING backup/audit block,
PRG redirect, exit 9. Trigger and decision form validation. Secret handlers never log or echo values. TLS 1.2
minimum, certificate regeneration and key ACL. Watchdog: corrupt/unreadable/unwritable state, kill rules, stopped
grace, start once per 24 h, morning check and its clock gate, fallback mail. CLI: elevation gate, exit codes
0/1/2/3/4/5/6, set-password rules. Lifecycle: startup exits 1/5/6/7, Restart exit 9, guarded-goroutine panic exit 8,
pre-shutdown budget.

## Files read fully
web: auth.go, banners.go, decision.go, destoff.go, gate.go, h_decisions.go, h_health.go, h_login.go, h_password.go,
h_reports.go, h_report_download.go, h_restart.go, h_restore.go, h_runs.go, h_secrets.go, h_settings.go, h_status.go,
h_trigger.go, login.go, prompts.go, render.go, routes.go, server.go, tls.go, view.go; templates decisions.html,
layout.html, login.html, message.html, notsetup.html, reports.html, restore.html, run.html, runs.html,
settings.html, status.html.
cli: cmd_decide.go, cmd_doctor.go, cmd_install.go, cmd_mailtest.go, cmd_restore.go, cmd_rollback.go, cmd_run.go,
cmd_set_password.go, cmd_set_secret.go, cmd_status.go, cmd_support_bundle.go, cmd_uninstall.go, cmd_version.go,
cmd_watchdog.go, doctor_live.go, doctor_nas_live.go, flagargs.go, main.go, runops_live.go.
app: app.go, audit_source.go, lab_wiring.go, lifecycle.go, maint_wiring.go, nas_wiring.go, service.go, web_wiring.go.
watchdog: decide.go, fallback.go, state.go, watchdog.go, win.go.
doctor: checks_cloud.go, checks_host.go, checks_local.go, checks_mail.go, checks_nas.go, checks_service.go, doctor.go.
cmd/aam/main.go.
Outside the area, read for cross-checks: config/validate.go (lines 1-260 and the helpers), core/guard/targetguard.go
(T1-T10), notify/healthcheck.go, secrets/secrets.go (Snapshot, SessionKey), core/maint/fyactions.go (FYConfig,
LoadPrevFY), core/runner/runner.go (Run, workerLoop, executeRow).
Not read: web/static/app.css (stylesheet, no logic).

COVERAGE: 76 files read fully, 0 skimmed (1 stylesheet not read)
