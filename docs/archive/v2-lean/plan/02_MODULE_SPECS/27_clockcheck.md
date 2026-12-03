# 27 internal/clockcheck - is the server clock right? (Google Date header, offline fallback)

## s1 Purpose and scope

One function that tells the runner and maintenance whether the wall clock can be trusted: compare with the `Date`
header of `HEAD ClockCheckURL`, both directions, limit `ClockSkewLimit`; when Google cannot be reached, fall back to
evidence from our own run history. Results `OK`, `SKEWED`, `UNVERIFIED` (03 s3.6 `detail.clock`).

Implements F19 (forward and backward detection; maintenance also checks), H17, architecture s9 clock row, [E-19]
(the check lives here, not in a `clock` package), v1 CL7 (`health.check_clock`). Layer L1 (stdlib `net/http` is the
wrapped library, 01 s3). It does not read the DB: callers pass the history value.

## s2 Files

- `internal/clockcheck/check.go` - Checker, Check, Result (L1)
- `internal/clockcheck/check_test.go` - CLK-*

## s3 Public API

```go
type Purpose int
const (
    ForBackup Purpose = iota   // runner prepare: backward fallback only
    ForFY                       // FY actions: backward and forward fallback (03 s9 ClockForwardOfflineLimit)
)
type Kind string               // "OK" | "SKEWED" | "UNVERIFIED"
type Result struct {
    Kind           Kind
    SkewS          int64         // local - reference, seconds (positive = server clock ahead)
    Source         string        // "google" | "offline"
    Plausible      bool          // UNVERIFIED only: FY/run-history plausibility check passed (s6.1 step 6; OWNER_DECISIONS_2026-11-28.md "Clock plausibility check")
    ForwardSuspect bool          // offline only, ForFY only: now > lastStarted + ClockForwardOfflineLimit
    Reason         string        // short English text for logs/detail, never shown as a fault title
}
func (r Result) AllowsFYActions() bool       // Kind != SKEWED && !ForwardSuspect: next-FY folder creation and implicit retirement by a good run (harmless / evidence-based)
func (r Result) AllowsDeadlineAction() bool  // Kind == OK, or UNVERIFIED with Plausible && !ForwardSuspect (EC-CLK-1 DECIDED 2026-11-28, OWNER_DECISIONS decision 2; 03 s18.7: the AAM-FY-01 hold and the deadline retire are calendar decisions; SKEWED and UNVERIFIED without Plausible take none)
type Checker struct {
    Client *http.Client            // nil = default client built by New (timeout ClockCheckTimeout, no redirects)
    URL    string                  // ClockCheckURL; tests point it at httptest.Server
    URLFallback string             // ClockCheckURLFallback (constant); tests point it at httptest.Server
}
func New() *Checker
func (c *Checker) Check(ctx context.Context, now time.Time, lastStarted time.Time, p Purpose) Result
func (r Result) DetailJSON() map[string]any      // {"result","skew_s","source"} (+ "forward_suspect" when true; + "plausible" on UNVERIFIED)
func (r Result) SettingJSON(at time.Time) string // settings clock_last value {"result","at","skew_s"}
```

`lastStarted` = newest `runs.started_at` from `store.MaxStartedAt(ctx, ownRunID)`, which excludes the caller's own row (`ownRunID` = its `runs.id`; doctor passes 0; resolved, s15). The caller reads it
before or after its row is marked RUNNING (the result is the same because its own row is excluded); zero = no history.

### s3.1 Required from other modules

| Function | Module | Use |
|---|---|---|
| `store.MaxStartedAt(ctx, excludeRunID int64) (*time.Time, error)` | store (02 s3.3; nil = no history -> pass the zero time) | callers pass their own `runs.id` (0 for doctor) and compute `lastStarted`; the own row is excluded (07 s3.3 clockcheck row; s15 resolved) |
| `store.SetSetting(ctx, "clock_last", value)` | store | callers persist the newest result |
| `Notifier.CloseFor(ctx, "", "", []string{"clock"}, "clock_ok")` | notify (14) | callers on Kind OK: close class `clock` with note `clock_ok` |

## s4 Data owned

None written by this package. Callers write `settings.clock_last` (03 s3.7) and `runs.detail_json.clock` (03 s3.6).

## s5 States and transitions

None (stateless per call).

## s6 Algorithms

### s6.1 Check(ctx, now, lastStarted, p)

1. Take `t0 := time.Now()` only to measure elapsed time with `time.Since(t0)` (monotonic). The wall reference is
   always the caller's `now`, never `t0`.
2. Request: `HEAD c.URL`, context with timeout `ClockCheckTimeout` (10 s). Client: system TLS roots, normal
   certificate verification, `CheckRedirect` returns `http.ErrUseLastResponse` (the first response's Date is used),
   no proxy configuration beyond `http.ProxyFromEnvironment`. Body closed immediately.
3. Any HTTP status code counts (Google returns 4xx for a bare HEAD; v1 did the same). If the request fails
   (DNS, TCP, TLS - including a TLS-inspecting firewall with an untrusted cert, timeout) or `Date` is missing or
   `http.ParseTime(Date)` fails: send the same request once to the second HTTPS Date source `ClockCheckURLFallback`
   (config-free constant `https://www.googleapis.com`, the host v1 used, s6.3; same rules, `Source` stays "google").
   Only if that also fails, go to step 6 (offline).
4. `local := now.Add(time.Since(t0))`; `skew := local.Sub(serverDate)`; `SkewS := round(skew.Seconds())`.
   The Date header has 1 s resolution; that error is far below the limit.
5. If `|skew| > ClockSkewLimit` (strictly greater, both directions): `{SKEWED, SkewS, "google"}`. Else
   `{OK, SkewS, "google"}`. An online OK ignores run history (rows written during an earlier wrong clock do not
   matter once Google confirms).
6. Offline fallback (`Source = "offline"`):
   - If `lastStarted` is zero: `{UNVERIFIED, 0, offline, Plausible false, Reason "no internet time and no run history"}`.
   - Behind: if `now.Before(lastStarted.Add(-ClockBehindSlack))`: `{SKEWED, SkewS = round((now-lastStarted).Seconds())
     (negative), offline}`.
   - Forward suspect (only `p == ForFY`): if `now.After(lastStarted.Add(ClockForwardOfflineLimit))`:
     `{UNVERIFIED, 0, offline, ForwardSuspect: true, Plausible false}`.
   - Else `{UNVERIFIED, 0, offline, Plausible: <rule below>}`.
   Plausibility (owner decision 2026-11-28, OWNER_DECISIONS_2026-11-28.md "Clock plausibility check"; computed for both purposes): `Plausible = true` only when all three hold: (a) `now` is not behind `lastStarted` by more than `ClockBehindSlack` (the behind branch above already returned, so this holds here); (b) `!now.After(lastStarted.Add(ClockForwardOfflineLimit))`; (c) `fy.Of(now)` equals `fy.Of(lastStarted)` or `fy.Of(lastStarted).Next()`. Otherwise `Plausible = false` (fail closed). `Plausible` never changes `Kind`; it only feeds `AllowsDeadlineAction()`.
   Boundaries: exactly `lastStarted - 5 min` is not behind; exactly `lastStarted + 8 d` is not suspect and still passes (b).

### s6.2 Callers and what they do with each result

| Caller | When | Purpose | OK | SKEWED | UNVERIFIED | UNVERIFIED + ForwardSuspect |
|---|---|---|---|---|---|---|
| runner prepare (backup pass, every pass; audit pass) | start of phase `prepare` | `ForFY` in fy mode, `ForBackup` in whole_drive mode and for weekly_audit | continue; detail.clock; clock_last; close `clock` incident | pass ends FAILED `fault` `AAM-CLK-03` (not retried; class `clock`, key `clock:-:-:AAM-CLK-03`, var `skew`) | continue; `fyActionsAllowed = res.AllowsFYActions()` (true unless ForwardSuspect); no deadline decision in the runner; detail.clock result UNVERIFIED with `plausible`; log `clock` WARN code `AAM-CLK-02` (no mail, no incident) | continue the pass but `MayCreate=false` (no folder creation, guard s6.7 step 5) and do not call `fy.OnGoodRun` at post (`AllowsFYActions()` false); log `clock` WARN `AAM-CLK-02` with `forward_suspect` |
| core/maint (daily) | before FY actions | `ForFY` | do FY actions (FoldersToCreate, OnDeadline with `clockAllows = res.AllowsDeadlineAction()`, true for OK); close `clock` incident | skip FY actions, do backup copy, end FAILED `AAM-CLK-03` | create folders if `AllowsFYActions()`; OnDeadline with `clockAllows = res.AllowsDeadlineAction()` (true only when `Plausible`; otherwise false, fail closed) | skip both (`AllowsFYActions()` and `AllowsDeadlineAction()` are false), end SUCCESS, log WARN |
| doctor | on demand | `ForFY` | shows "clock OK (+n s)" | check FAILED | SKIPPED "could not reach Google" | WARN, forward suspect (19 check row `clock`) |

All callers except doctor write `settings.clock_last = SettingJSON(now)` after every check.

EC-CLK-1 (DECIDED 2026-11-28, OWNER_DECISIONS_2026-11-28.md decision 2): the deadline action (hold + AAM-FY-01, deadline retire) needs `AllowsDeadlineAction()`: clock OK, or UNVERIFIED with `Plausible` and not `ForwardSuspect`. Sources in order: Google (`ClockCheckURL`), then `ClockCheckURLFallback` (s6.1 step 3), then offline.
On UNVERIFIED (no internet time) the server still creates next-FY folders and applies good-run retirement (`AllowsFYActions()`), so an offline server keeps working. An UNVERIFIED clock that fails the plausibility check takes no deadline action (fail closed, as before). The `ClockForwardOfflineLimit` rule still stops folder creation and retirement when the offline clock jumped forward.

### s6.3 v1 comparison (CL7)

v1 `health.check_clock`: HEAD `www.googleapis.com` Date, fallback one `w32tm /stripchart` sample, UNVERIFIED only when
both fail, skew = abs, SKEWED blocks the cloud leg only. v2: URL `storage.googleapis.com` (the host rclone uses
anyway, 03 s9), no w32tm (one less tool; offline fallback uses run history instead), both legs and maintenance,
signed skew kept for the message.

## s7 External commands and system calls

| Call | Error | Result |
|---|---|---|
| HTTPS HEAD `ClockCheckURL` | DNS/TCP/TLS/timeout | offline fallback |
| response without/unparsable `Date` | - | offline fallback |

## s8 Config keys and constants used

`ClockCheckURL`, `ClockCheckTimeout` (10 s), `ClockSkewLimit` (10 min), `ClockBehindSlack` (5 min),
`ClockForwardOfflineLimit` (8 d), `source.mode` (caller chooses purpose). Constant, not a config key: `ClockCheckURLFallback` = `https://www.googleapis.com` (owner decision 2026-11-28, decision 2 (b)).

## s9 Logging and events

Callers log event `clock` (INFO on OK, WARN on UNVERIFIED with code `AAM-CLK-02`, ERROR on SKEWED with code
`AAM-CLK-03`), fields `skew_s`, `source`, `forward_suspect`, `plausible`. The incident and mail for CLK-03 come from the run's
terminal path (notify). No Event Log write here.

## s10 Failure behaviour

| Failure | Behaviour |
|---|---|
| crash mid-check | nothing persisted; next pass checks again |
| clock jump forward | online: SKEWED -> FAILED CLK-03; offline: ForwardSuspect for FY purposes only (no folder, no retirement) |
| clock jump backward | online: SKEWED; offline: behind if before lastStarted - 5 min |
| clock corrected after a forward jump, offline | rows in the future make every check "behind" until real time passes them (documented; spec 08 OQ-TCK-1) |
| TLS-inspecting firewall | untrusted cert -> offline fallback; trusted proxy -> its Date is used (SPK-19) |
| runtime disk full, DB busy, SMB, rclone, config invalid, secrets | not applicable; the check needs no secret |

## s11 Security notes

TLS verification is never disabled. No credentials, cookies or query strings are sent. The proxy from the
environment is honoured (corporate proxies).

## s12 Must NOT be in this module

| Not here | Owner |
|---|---|
| reading runs / writing settings | store via callers |
| raising incidents, mail | notify |
| deciding FY actions | fy / maint / runner using `AllowsFYActions` |
| any other HTTP client | notify healthcheck has its own (01 s3) |

## s13 Tests

All unit tests use `httptest.NewTLSServer` with the client from the server (`c.Client = srv.Client()`). Rows that expect the offline path (CLK-007..010, 012..015, 017e) point BOTH `URL` and `URLFallback` at a failing server (no Date, TLS-untrusted or timeout) because the second HTTPS Date source is tried before going offline (s6.1 step 3); only CLK-007b lets the fallback answer.

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| CLK-001 | unit | OK small skew | Date = now - 3 s | OK, SkewS 3, google | M2 |
| CLK-002 | unit | ahead exactly 10 min | Date = now - 600 s | OK | M2 |
| CLK-003 | unit | ahead 10 min 1 s | - | SKEWED, SkewS 601 | M2 |
| CLK-004 | unit | behind 10 min 1 s | Date = now + 601 s | SKEWED, SkewS -601 | M2 |
| CLK-005 | unit | non-200 status with Date | 400 | OK path used | M2 |
| CLK-006 | unit | redirect not followed | 301 with Date + Location | Date of the 301 used | M2 |
| CLK-007 | unit | no Date header | - | offline path | M2 |
| CLK-008 | unit | unparsable Date | `yesterday` | offline path | M2 |
| CLK-009 | unit | timeout | handler sleeps > timeout (test sets 100 ms) | offline path within timeout + margin | M2 |
| CLK-010 | unit | TLS untrusted | default client against httptest TLS | offline path | M2 |
| CLK-011 | unit | elapsed added | handler sleeps 2 s, Date = now (at handler) | skew about 0 (not -2) | M2 |
| CLK-012 | unit | offline no history | lastStarted zero | UNVERIFIED offline | M2 |
| CLK-013 | unit | offline behind boundary | now = last - 5 min / - 5 min 1 s | UNVERIFIED / SKEWED | M2 |
| CLK-014 | unit | offline forward boundary ForFY | now = last + 8 d / + 8 d 1 s | not suspect / ForwardSuspect | M2 |
| CLK-015 | unit | ForBackup ignores forward | now = last + 30 d | UNVERIFIED, not suspect | M2 |
| CLK-016 | unit | online OK ignores history | lastStarted = now + 3 d, Date ok | OK | M2 |
| CLK-017 | unit | AllowsFYActions table | OK, SKEWED, UNVERIFIED, UNVERIFIED+suspect | true, false, true, false | M2 |
| CLK-017b | unit | AllowsDeadlineAction table | OK, SKEWED, UNVERIFIED (Plausible false), UNVERIFIED+suspect | true, false, false, false | M2 |
| CLK-017c | unit | AllowsDeadlineAction plausible offline | UNVERIFIED, Plausible true, ForwardSuspect false | true | M2 |
| CLK-017d | unit | plausible but forward suspect | UNVERIFIED, Plausible true, ForwardSuspect true | false | M2 |
| CLK-017e | unit | FY mismatch inside slack (Plausible false) | no internet; lastStarted 2026-04-01 00:02 IST, now 2026-03-31 23:58 IST (4 min behind, inside slack) | UNVERIFIED, Plausible false, AllowsDeadlineAction false, AllowsFYActions true | M2 |
| CLK-017f | unit | Check computes Plausible true (same FY) | both URLs fail; lastStarted 2026-11-26 02:00 IST, now 2026-11-28 06:00 IST | UNVERIFIED, Plausible true, ForwardSuspect false, AllowsDeadlineAction true | M2 |
| CLK-017g | unit | Check computes Plausible true across April 1 (next FY) | both URLs fail; lastStarted 2026-03-31 22:00 IST (FY25-26), now 2026-04-01 06:00 IST (FY26-27) | UNVERIFIED, Plausible true | M2 |
| CLK-017h | unit | Plausible false past the day limit (ForBackup) | both URLs fail; ForBackup; lastStarted = now - 9 d | UNVERIFIED, ForwardSuspect false, Plausible false | M2 |
| CLK-007b | unit | second HTTPS Date source | primary URL TLS-untrusted or no Date; `URLFallback` answers Date = now | OK, SkewS 0, google | M2 |
| CLK-018 | unit | DetailJSON / SettingJSON shapes | each kind | 03 s3.6 / s3.7 keys exactly | M2 |
| CLK-019 | component | runner prepare SKEWED -> FAILED AAM-CLK-03, not retried | fake checker | one FAILED row, no retry row (owned by RUN tests; listed for traceability) | M2 |
| CLK-020 | component | maint skips FY actions on SKEWED and suspect | fake checker | no folder created, no OnDeadline | M4 |
| INT-CLK-001 | integration | real `HEAD https://storage.googleapis.com` on the trial box (SPK-19) | - | OK with |skew| < 5 s | M2 |

## s14 Mutation-check targets

- `>` vs `>=` at ClockSkewLimit (CLK-002/003); `abs` removed (CLK-004).
- behind `Before` vs `!After` and the minus sign (CLK-013); forward `After` boundary (CLK-014).
- forward check applied for ForBackup (CLK-015).
- elapsed not added (CLK-011).

## s15 UNVERIFIED items and open questions

- SPK-19: Date header through a TLS-inspecting firewall.
- EC-CLK-1: DECIDED 2026-11-28 (OWNER_DECISIONS_2026-11-28.md decision 2): UNVERIFIED gives folders yes; deadline action only when the plausibility check passes (s6.1 step 6). PROPOSED-ADD `detail_json.clock.forward_suspect` (optional field).
- OPEN item resolved: `store.MaxStartedAt(ctx, excludeRunID)` (02 s3.3) excludes the caller's own row; runner prepare and maintenance pass their row id, doctor passes 0.
- ACCEPTED LIMITATION (inherent): the exclusion removes only the caller's own row. A row of ANOTHER target or job that started while the clock was wrong (offline, so `ForBackup` ran without a forward check, or inside the 8-day limit) has a jumped `started_at` and becomes `lastStarted` for the next check. After the clock is corrected the next offline checks read "behind" (SKEWED) until real time passes that value (as in s10 and 08 OQ-TCK-1); online checks are unaffected (step 5 ignores history). The runner cannot tell which rows were written under a wrong clock.
- Doctor with an empty `runs` table: `MaxStartedAt` returns nil, `lastStarted` = zero, offline result is `UNVERIFIED`, `Plausible=false`, not suspect; the doctor row shows SKIPPED with "no run history yet", not a failure.
