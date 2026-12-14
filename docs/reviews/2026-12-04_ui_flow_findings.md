# UI flow findings (dashboard web UI), build 2.0.2, real trial install (2026-12-04)

Black-box test of every route of `v2/internal/web/routes.go` on the real trial install, driven over HTTPS from the box itself (`https://localhost:8443`, self-signed, Windows PowerShell 5.1 with `HttpWebRequest`; the box has no `curl.exe`). No code was changed. Box: Windows Server 2016 (`innoviztawinserver2016`), `aam.exe` 2.0.2, data root `C:\ProgramData\AAM`.
Prior CLI findings (`cli-flow-findings`) and the known R1 (refresh on the Restarting page re-POSTs `/settings/restart`) are not repeated.

**Evidence (on the box, not committed):** `C:\aam_trial_evidence\ui_flow_20261204_2222\`. `requests.log` is one line per request (method, path, form with the password shown as `***`, extra headers, status, Location). Per request `<phase>_<nn>_<name>.headers.txt` (session cookie value redacted) and `.body.html` (full body). Phases: `p1_` anonymous, login and every GET page; `p2_` CSRF, settings, password and secret refusals, logout; `p3b_` run pages after the Run-now tests; `p4_` decisions refusals, report and path edge cases; `p5_` admin freshness (after 30 minutes). Also `cookie_flags.txt`, `config_after.toml` plus `config_after.sha256` and `config_bak_after.toml`, `db_after\` (copy of `aam.db` plus `aam.db-wal`, taken at 22:58; a second copy is in `C:\Users\Public\uiflow_db2\`; the live db was never opened) and `app_log_after.txt` (WARN/ERROR lines, then every log line from 22:20).
Evidence caveats (honest list):
- The first runs of phases `p1`, `p2` and `p3` shared one file counter, so some bodies were overwritten and the rest were renamed afterwards (`p1_` was re-run read-only to get its bodies back; `p3_` bodies are lost except what `p3b_` re-fetched). All status lines are intact in `requests.log`. The Run-now 409 text was captured again with one more start-and-duplicate pair (`p6_`, run 18).
- `config_hash_checks.txt` is **invalid** and must not be cited: its helper `H()` was shadowed by PowerShell's built-in alias `h` (Get-History), so every line compared null with null. `config_before.sha256` was overwritten by a read-only re-run at about 22:28 (after the settings tests), so it is not a pre-test copy either; it carries a note. What proves what the settings tests did is the app log (`config_saved` lines) and the `config_changes` table in `db_after` (rows 3 and 4 are the only rows of the test window), plus `config_after.sha256` equal to the first hash taken before any test (`8CB01C78...8633`).
- Session tokens that landed in `requests.log` were redacted afterwards (also the 5 MB filler line); the temporary token file in `C:\Users\Public` was emptied. The admin password was only ever passed as a command argument inside the box session; a scan of the evidence folder finds neither it nor a session token.

## Not tested, and why

- **Viewer role:** no `viewer_hash` exists in the settings table (checked in the db copy), so viewer-only behaviour (403 on admin routes, no nav entries) was not testable. Not created, per instruction.
- **POST /settings/restart:** not pressed (Windows counts each Restart toward its 24 h recovery limit; one was used at 21:38). It sits behind the same `accessAdminFresh` wrapper as the routes that were tested.
- **Real secret and password changes:** only refusals were posted (`/settings/secret` unknown name, `/settings/password` mismatch, too short, unknown role, clear admin). No schedule, path, mail or password was changed (one accident, see H1).
- **Restore page:** `GET /restore` is plain text (no form, no input, "Nothing on this page changes a file"), so there is nothing to submit; no restore was started and no scratch restore or hash compare was possible from the UI. The real restore is the CLI `aam restore` (covered by the CLI findings).
- **Decisions:** only the read-only page and refused bogus forms (`kind=bogus`, empty) were used. Nothing was approved, adopted or declined.
- Login throttle, 12 h hard session lifetime and body-read timeout (A11) were not exercised.

## Flow table

Status codes are as observed on the box. "PASS" means the observed behaviour matches the design in `routes.go`, the handlers and the docs.

### Anonymous access (no cookie)

| # | Route / action | Expected | Observed | Result |
|---|---|---|---|---|
| 1 | GET /health | 200 JSON, public | 200 `{"service":"ok","heartbeat_age_s":43,"db":"ok"}` | PASS |
| 2 | GET /static/app.css | 200, public, cacheable | 200, `Cache-Control: max-age=3600` | PASS |
| 3 | GET /static/other.css, /static/../config.toml | 404 | 404, 404 | PASS |
| 4 | GET /login | 200 form | 200 | PASS |
| 5 | GET /, /status, /runs, /runs/1, /decisions, /settings, /restore, /reports, /reports/weekly/2026-11-23.html | 303 to `/login?next=<path>` | 303 `/login?next=%2F...` for all nine | PASS |
| 6 | GET /nonexistent | 404 page | 404 "Page not found" with link (not a login redirect) | PASS |
| 7 | POST /logout, /decisions, /trigger/backup, /settings, /settings/secret, /settings/password, /settings/restart | 303 to `/login?next=/status`, action not done | 303 `/login?next=/status` for all seven | PASS |

### Login, cookie, logout

| # | Route / action | Expected | Observed | Result |
|---|---|---|---|---|
| 8 | POST /login wrong password | form again, error | 401 "Wrong password." | PASS |
| 9 | POST /login empty password | form again, error | 400 "Enter the password." | PASS |
| 10 | POST /login correct | 303 to `next`, cookie set | 303 `/status` | PASS |
| 11 | Cookie flags | Secure, HttpOnly, SameSite, Path=/ | `aam_s=...; Path=/; HttpOnly; Secure; SameSite=Lax`, no Domain, no Max-Age (browser-session cookie) | PASS |
| 12 | POST /login with `next=//evil.example/x` | open redirect refused | 303 `/status`; GET /login?next=https://evil.example, `//evil.example`, `/status%0d%0a...` render the hidden `next` as `/status` | PASS |
| 13 | Garbage, tampered (issued time changed) and role-swapped (admin to viewer) cookies | treated as not logged in | all 303 to `/login?next=%2Fstatus` | PASS |
| 14 | POST /logout, then GET /status | cookie cleared, login required | 303 `/login`, then 303 to login | PASS |
| 15 | Replay of the old cookie after logout | (design check) | 200: the cookie is stateless, logout only clears it in the browser; valid up to 12 h | ISSUE (L1) |
| 16 | Security headers on every page | CSP, nosniff, frame deny, no-store | CSP `default-src 'none'`, `X-Content-Type-Options`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Cache-Control: no-store`; no HSTS | PASS (no HSTS is deliberate, `server.go:303-314`) |
| 17 | Wrong method: GET /trigger/backup, GET /logout, PUT /status, DELETE /runs, OPTIONS /status, POST /status | 405 | 405 for all six; HEAD /status 200 | PASS |

### Pages as admin (GET)

| # | Route | Expected | Observed | Result |
|---|---|---|---|---|
| 18 | GET / | 303 /status | 303 /status | PASS |
| 19 | GET /status | 200, protection summary, run buttons | 200: "Yes. All backups are current.", cloud and NAS per FY, 4 Run-now forms (2 backup, 2 safety audit), 30-night strip, "AAM 2.0.2" | PASS |
| 20 | GET /runs, /runs?target=nas, /runs?target=cloud | 200 list | 200, newest first, filter works | PASS |
| 21 | GET /runs?target=bogus | clear refusal | 400 "Unknown target" | PASS |
| 22 | GET /runs/{1..15} | 200 detail | 200 for all 15 rows; backup rows show checks, mode, counts, run folder. **Every weekly_audit row (4, 5, 7, 8, 15) shows "details unreadable"** | ISSUE (H2) |
| 23 | GET /runs/999999, /runs/0, /runs/-1, /runs/abc, /runs/99999999999999999999 | 404 "Run not found" | 404 for all | PASS |
| 24 | GET /decisions | 200, nothing waiting | 200 "Nothing is waiting for a decision. No decisions in the last 30 days." | PASS |
| 25 | GET /restore | 200 plain instructions | 200: NAS mirror paths FY25-26 and FY26-27, `_versions` folder, 90-day note, cloud restore steps (`C:\Restored\`), no form | PASS |
| 26 | GET /reports | 200 list | 200 "No completed weekly period yet. No completed monthly period yet." (install was 4 Dec, so none ended yet) | PASS |
| 27 | GET /settings | 200 form | 200: 31 fields in 8 groups, secrets (SMTP, NAS password, GCS key file), password forms, Restart form | PASS |
| 28 | GET /settings?done=saved, ?done=restart_both, /status?done=run_now, ?done=`<script>` | banner text only from a fixed list | banners shown for any visitor URL; the `<script>` value is not reflected | PASS (see L4) |

### Reports

| # | Route | Expected | Observed | Result |
|---|---|---|---|---|
| 29 | GET /reports/monthly/2026-11.html, .csv, .pdf | 200 for an ended period, right content type | 200; HTML inline; CSV attachment `aam-monthly-2026-11.csv` (header row only, 206 bytes); PDF attachment starting `%PDF-1.3` | PASS (content: M1) |
| 30 | GET /reports/weekly/2026-11-23.html/.csv/.pdf, 2026-11-30.html, monthly 2026-10.html | 200 | 200 | PASS (content: M1) |
| 31 | Pre-install periods | not offered | the list hides them but the direct URL returns an "AT RISK, AAM-RPT-01 No backups recorded" report whose "Last good backup" is 2026-12-04 | ISSUE (M1) |
| 32 | 2026-11-24 (not a Monday), 2026-12-07 and monthly 2026-12 (not ended), 2026-13, `.txt`, kind `foo`, `bad.html`, `..%2F..%2Fconfig.toml`, `%2e%2e/x.html`, 2099-01 | 404 "no report at this address" | 404 for all | PASS |

### Run now (one of each, then duplicates)

| # | Action | Expected | Observed | Result |
|---|---|---|---|---|
| 33 | POST /trigger/foo | 404 | 404 | PASS |
| 34 | POST /trigger/backup `target=bogus`, and with no target | 400 | 400, 400 | PASS |
| 35 | POST /trigger/backup `target=nas` | 303 `/status?done=run_now`, run starts | 303; run 13 started 22:26, SUCCESS no_changes, 282 files, TARGET and G1 PASS, started by `web:admin` | PASS |
| 36 | second POST /trigger/backup nas while running or waiting (twice in p3, once more in p6) | clear message, nothing queued | 409 each time; body captured in `p6_03_trg_nas_backup_dup`: title "The run was not started", "A Backup of Office NAS Backup is already waiting or running. It was not started again.", link "Back to the status page" | PASS |
| 37 | POST /trigger/backup `target=cloud`, then duplicate | run, then 409 | 303, run 14 No changes; duplicate 409 | PASS |
| 38 | POST /trigger/weekly_audit `target=nas`, then duplicate | run, then 409 | 303, run 15 Verified; duplicate 409. Runs 13, 14, 15 ran one after the other, as designed | PASS (page of run 15: H2) |
| 39 | Status and runs pages during the run | shows Running / Waiting | `/runs` showed "Running" and "Waiting" rows; the run page carries a 15 s refresh while open | PASS |

### Settings (all full-form posts, as a browser sends them; `config.toml` hash before and after: `8CB01C78...8633`, identical)

| # | Action | Expected | Observed | Result |
|---|---|---|---|---|
| 40 | (a) Save with no changes | 303 `/settings?done=nochange`, no write | 303 nochange (also with `source.mode=whole_drive` and `schema_version=99` added: ignored, WARN `config_field_ignored` logged) | PASS |
| 41 | (b) `source.path` = `E:\this_folder_does_not_exist_ui` | 422, nothing saved | 422 "Source folder: this folder does not exist..."; nothing saved | PASS |
| 42 | `source.path` empty | refused | 422 | PASS |
| 43 | `source.path` = `C:\Windows\notepad.exe` (an existing file) | refused | **303 saved**: `config_saved keys=source.path` at 22:24:40.679, live config swapped | ISSUE (H1) |
| 44 | (c) `cloud.schedule` = `bogus`, empty, `<script>alert(1)</script>`; `nas.schedule` = `daily 25:99` | 422 | 422 for all four; the script text comes back escaped (`&lt;script&gt;`) | PASS |
| 45 | `cloud.max_hours`=`abc`, `guards.max_delete_percent` = `-5` and `500`, `smtp_port`=`99999`, `dashboard.listen`=`nonsense`, `fy.old_year_deadline`=`13-45`, `cloud.bucket` empty, `nas.path`=`C:\notunc` | 422 | 422 for all eight; none saved | PASS |
| 46 | (d) Config file before and after | unchanged | the file hash before the first settings test (`8CB01C78...8633`, p1 and p3 direct hashes) equals `config_after.sha256`. In between H1 happened: two `config_saved` lines (22:24:40.679 notepad, 22:24:41.280 back) and `config_changes` rows 3 and 4. All 422 requests of rows 41 to 45 left no row | PASS for the 422 cases; ISSUE H1 |
| 47 | Form over 1 MiB (5 MB POST to `/trigger/bogus`, a 404 path, so nothing can be saved) | 413 page | the server closes the connection while the client is still sending ("connection forcibly closed"); no 413 page seen by this client | PASS (see L3) |
| 48 | POST /settings/password `which=viewer`, new/confirm differ | 422, nothing saved | 422 | PASS |
| 49 | same, `new=short` | 422 | 422 | PASS |
| 50 | same, `which=root` | 400 | 400 | PASS |
| 51 | `which=admin&clear=true` | 400 "cannot be cleared" | 400 | PASS |
| 52 | POST /settings/secret `name=bogus` | 400 | 400 | PASS |
| 53 | POST /decisions empty, `kind=bogus`, `kind=` | 400 | 400, 400, 400 (logged `decision_refused`, INFO) | PASS |

### CSRF and admin freshness

| # | Action | Expected | Observed | Result |
|---|---|---|---|---|
| 54 | POST /settings, /login, /logout, /trigger, /decisions with `Origin: https://evil.example` | refused | 403 "Request refused" for all (and the settings form never reached the handler) | PASS |
| 55 | POST /settings with `Sec-Fetch-Site: cross-site`, and with `Origin: null` | refused | 403, 403 | PASS |
| 56 | POST /settings with `Origin: https://localhost:8443` + `Sec-Fetch-Site: same-origin` | accepted | 303 nochange | PASS |
| 57 | POST /settings with neither header (a script, not a browser) | accepted by Go's cross-origin protection | 303 nochange; there is no CSRF token, protection is Origin and Fetch-Metadata only | PASS (by design) |
| 58 | Stale admin session (token from the 22:24:39 login, tested 22:55:19, 30 min 40 s later; window is `AdminFreshness` = 30 min, `auth.go:30`) | viewer-level pages still open | GET /status, /restore, /reports, /runs all 200 | PASS |
| 59 | same stale session: GET /settings | 303 to `/login?reauth=1&next=/settings` | 303 `/login?reauth=1&next=%2Fsettings` | PASS |
| 60 | same stale session: POST /settings (full form), /trigger/backup nas, /decisions, /settings/password | 303 to `/login?reauth=1&next=/status`, action not done | 303 for all four; runs list before and after identical (newest run 15 both times), no `config_saved`, no `password_set` | PASS |
| 61 | GET /login?reauth=1 | confirm line shown | 200 | PASS |
| 62 | Re-auth: POST /login `reauth=1&next=/settings` with the right password, then GET /settings | 303 `/settings`, then 200 | 303 `/settings`, 200 | PASS |
| 63 | Re-auth with a wrong password | 401 form | 401 | PASS |
| 64 | Fresh login (second jar) then POST /settings with no change | 303 nochange | 303 nochange | PASS |

## Issues, ranked

**Test accident to know first (H1 side effect).** My own request 43 saved a bad source path, and my own scripting error reverted it 0.6 s later. Details under H1. The final config file is byte-identical to the one before the test (SHA-256 `8CB01C78...8633`), but residue is left: `config_changes` rows 3 and 4, `config.toml.bak` now holds the notepad version, and `last_good_alerts.json` was rewritten at 22:24:41.

### HIGH

**H1. A source folder that is an existing file is accepted and saved live (P251 check is "exists", not "is a folder").**
- Evidence: `p2_25_set_source_is_file` (303 `/settings?done=saved`), `requests.log`, `app_log_after.txt` (`config_saved keys=source.path` 22:24:40.679, then again 22:24:41.280), `db_after` `config_changes` row 3 (`E:\v2trial_source` to `C:\Windows\notepad.exe`) and row 4 (back). The path `E:\this_folder_does_not_exist_ui` and an empty path were correctly refused with 422 (rows 41 and 42).
- Why it matters: the save swaps the live config at once (`d.SetConfig(next)`, no restart needed for this key), so the next scheduled or manual backup would run against a file. The guards would very likely fail the run rather than lose data, but the owner gets a failed night and a confusing alert instead of a refused form, and a typo that happens to hit a file passes the one check added for typos. It was live for about 0.6 s in this test (no run was due).
- How it was reverted: request 38 of the same script (a 5 MB `firm_name` test) failed to encode `firm_name` on the client side and posted the rest of the form with the original `source.path`. That was luck, not a product feature.
- Likely code: `v2/internal/web/h_settings.go:547-553` (the P251 check calls `config.DefaultEnv().PathExists`), `v2/internal/config/config.go:215-224` (`PathExists` is `os.Stat` and counts a file as existing), `v2/internal/config/validate.go:219-225` (same warning only).
- Suggested fix: add a directory check (`Stat` and `IsDir`) and use it in both the save-time check and `Validate`; add a table test with a file path. Consider also refusing a path that is a drive root file such as `.exe`.
- Residue for the owner to decide (not touched): `config.toml.bak` (`config/save.go:136`, `keepBak`, one copy overwritten on each save) now contains `path = 'C:\Windows\notepad.exe'`. Copy in the evidence folder: `config_bak_after.toml`. Anyone restoring "the last backup of the config" would get the bad value; the next real save overwrites it.

**H2. Run detail page says "details unreadable" for every weekly_audit run, and the alert mail points to details that do not exist.**
- Evidence: `p3b_*run_detail*` bodies. Exactly runs 4, 5, 7, 8 and 15 (all five `weekly_audit` rows, including the VERIFIED ones and the AUDIT_FAILED row 5) show the red "details unreadable"; none of the ten backup rows does. Run 5's own text says "Forward this email to support. The list of files is on the dashboard (run details)." and then shows "details unreadable".
- Cause (proven from the db copy): the audit writes `"killed":""` (a string) into `detail_json` (`core/audit/audit.go:513`, `detail["killed"] = res.Killed`), and the page decodes it strictly into `Killed *bool` (`web/h_runs.go:204`, `parseRunJSON` at 337-346), so `json.Unmarshal` fails and the whole detail is dropped. The lenient `parseDetail` (`view.go:509`) used for the label still works. A killed backup would hit the same thing: `core/runner/pipeline_pass.go:100-101` also writes `killed` as a string, but only when non-empty.
- Also missing even when it parses: `runJSON` has no `audit` member, so differences, pending and verdict (for run 5: differences 8, pending 7) are never shown, and no file list exists on any page, although `faults/catalog.go:353` (AAM-AUD-01) and `:262` tell the owner to look there.
- Suggested fix: make `Killed` a string (or `json.RawMessage`) in `runJSON`; add an `audit` block (verdict, differences, pending, one-way) and the file list or a pointer to the run folder; add a test that feeds a real audit `detail_json`.

### MEDIUM

**M1. Reports can be fetched and mailed for periods before the install, as "AT RISK", with data from after the period.**
- Evidence: `p1_44_adm_reports_monthly_2026_11_html` (and the `.csv`, `.pdf`), `p4_10_g_reports_weekly_2026_11_30_html`, `p4_13` (monthly 2026-10): 200 with "AT RISK / AAM-RPT-01: No backups recorded in this period", "0 of 0" nights, and "Last good backup 2026-12-04 22:26" inside a November report. The install was 2026-12-04 07:40, and `/reports` lists nothing because the list applies the install cut. Related: `notifications` ids 18 and 20 in `db_after` are `[AAM REPORT] ... ATTENTION: Weekly backup report 2026-11-24..2026-11-30` and `... Monthly backup report Nov 2026`, both SENT at 22:56-22:57, for manual `weekly_report` and `monthly_report` runs 16 and 17 that were not started by this test (see side checks). A client would receive an ATTENTION mail for a week before the program existed.
- Likely code: `web/h_report_download.go:38-57` checks only `p.End.After(now)`, not `installed_at` or the 90 day window that `web/h_reports.go:65-100` (`completedReportPeriods`) applies to the list; the report model's "last good" fields are current values, not period-bounded (`report/model.go`, around line 282). For the mail path see `report/run.go:161-166`.
- Suggested fix: 404 (or an "installed on ..." page) for a period that starts before `installed_at`, same rule in the report job; bound "last good backup" to the period end or label it "now".

### LOW

- **L1. Logout does not end the session on the server.** `p2_46_replay_old_token_after_logout` returned 200 with the old cookie after `POST /logout`. The token is a stateless HMAC (12 h, `auth.go:29`), logout only clears the browser cookie (`login.go:132-135`). Likely by design (spec 17 s6.4), but a copied cookie survives logout and survives until 12 h, or until either password changes (fingerprint, WEB-104). Suggested: say so in the RUNBOOK, or add a server-side "not before" setting that logout bumps.
- **L2. Login attempts are logged without the client address.** App log lines are `login outcome=fail` / `ok role=admin` only (`web/login.go:53-83`), so a run of failed logins cannot be traced to a machine. Suggested: add `remote` (host only) to the record.
- **L3. A form over 1 MiB gets a closed connection, not the 413 page.** The 5 MB POST to `/trigger/bogus` was cut by the server while the client was still sending (`server.go:35` `HTTPMaxBodyBytes = 1 << 20`, `limitBody` at `server.go:319-345` writes the 413 only after reading everything). A browser would show a network error. Unrealistic for the dashboard's forms; suggested: drain a little and close, or ignore.
- **L4. The `done=` banners can be shown by any link.** `/settings?done=saved`, `/status?done=run_now` show "Settings saved." / the run-started banner to a logged-in visitor without any action having happened (`p4_29`, `p4_28`). The values are a fixed list and nothing is reflected, so only a cosmetic or social-engineering risk. Suggested: flash cookie or one-shot token.
- **L5. A partial POST /settings turns checkboxes off.** `submittedValue` (`h_settings.go:644-651`) treats an absent checkbox as "off", so a script that posts only some fields silently disables `jobs.weekly_report`, `jobs.monthly_report`, WOL and shutdown. Browsers always send the whole form, so this only bites scripts (request 38 of this test posted a partial form by accident; its checkboxes were included, so nothing was switched off). Suggested: ignore a form that lacks a hidden "all fields" marker, or document it.
- **L6. Settings 422 page repeats itself and shows raw key names.** For the bad source folder the top of the page lists the warning "source.path does not exist now" and, in the field, the error "this folder does not exist"; for schedules the top line is `cloud.schedule must match 'daily HH:MM', ...` (config key, not the label). Also every settings page carries the trial's standing warning "cloud.schedule window overlaps with nas.schedule" (cloud 21:45 for 7 h vs NAS 21:46; the owner's own test setting). Cosmetic.
- **L7. "Boot ID" on the run page is a timestamp that drifts.** Run 5 shows `2026-11-23T18:11:26+05:30`, run 13 `...18:11:00` on the same boot (`p3b_11`, `p3b_19`); it looks derived from uptime. Cosmetic, but it is no use as an identifier.
- No HSTS header: deliberate (`server.go:303-314`, H13), not an issue.


## Side checks after the tests

- **App log** (`app_log_after.txt`): 0 ERROR lines, 0 panic lines. WARN lines: TLS handshake errors from the owner's PC (10.10.151.53, "unknown certificate" and "HTTP request to an HTTPS server", expected with the self-signed certificate; none caused by the test, which ran on `localhost`), the standing config warning about overlapping schedules at each service start, and two `config_field_ignored` WARNs from row 40 (`source.mode`, `schema_version`). INFO lines show the expected `login ok/fail`, `enqueue` for backup nas, backup cloud and weekly_audit nas (22:26) and backup nas again (22:57, p6), `decision_refused 400` x3, and the two `config_saved` of H1. There is no `password_set` and no restart line.
- **Database** (`db_after`, copy of `aam.db` plus WAL taken at 22:58, opened only as a copy): new runs 13 (backup nas SUCCESS no_changes), 14 (backup cloud SUCCESS no_changes), 15 (weekly_audit nas VERIFIED) from the Run-now tests, and run 18 (backup nas SUCCESS, the p6 pair). `config_changes` gained rows 3 and 4 (H1) and nothing else; `decisions` is still empty; the only incident is the earlier, already closed `audit:nas:FY26-27:AAM-AUD-01` (closed 21:29:48 `audit_ok`); no new incident. No notification belongs to the dashboard test except Event Log rows for the runs.
- **Concurrent activity not from this test:** runs 16 (`weekly_report`, manual, 22:55:52) and 17 (`monthly_report`, manual, 22:56:35) and their two report mails (notifications 18 and 20, both subject "ATTENTION") appeared while the freshness test waited. The dashboard has no button for these jobs, so someone used the CLI (`aam run weekly_report`, or another session). They are noted here only because they show M1 in the mail.
- **Config file:** `config_after.sha256` = `8CB01C781A57EADFCC99D83980352708ECBF2779B6A002277ABF4B31F9C68633`, equal to the hash before the first test; no schedule, path, mail, password or secret was changed by the test. Restart was not pressed by this test (the app log has no restart line).

