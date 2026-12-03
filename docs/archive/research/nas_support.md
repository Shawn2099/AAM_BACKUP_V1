# NAS handling and supporting services: research

Scope: NAS wake, shutdown and SMB connection; time check; mail; secrets; SQLite; config; PDF; web and login.
Method: official Microsoft, Google and Go sources where found; GitHub data from `gh api` (archived flag, last push, licence, latest release). Where a claim could not be confirmed it says **not verified**. Nothing here was tested on a real NAS (no second machine, see CONTEXT P63).

Verdicts: USE (adopt new), KEEP (current code is right), MAYBE (decide later), NO (do not adopt).

## Summary

| Area | In code now | Verdict | Reason |
|---|---|---|---|
| Wake-on-LAN packet | own `nas/wake.go` (`MagicPacket`) | KEEP | 102-byte frame is ~20 lines; libraries are tiny or stale |
| Wake timer / RTC alarm | not used | NO (for now) | NAS vendor-specific; Task Scheduler wake from full shutdown not verified |
| Remote shutdown | `shutdown.exe /m` via tool runner | KEEP | Built into Windows; needs documented rights (see below) |
| Scheduled shutdown on NAS | not used | MAYBE | Fallback only; cannot know when backup ends |
| SMB from LocalSystem | `WNetAddConnection2W`, flags 0 | KEEP | Explicit credentials avoid the computer account; no persistence |
| Time check | HTTPS `Date` (stdlib) | KEEP | No extra port; Google Date already used |
| Time correction | not used | MAYBE | `w32tm /resync` built in; large offsets are logged, not applied |
| NTP library (`beevik/ntp`) | not used | MAYBE | Needs UDP 123; only measures |
| SMTP client | `wneessen/go-mail` v0.8.2 | KEEP | Maintained, MIT, STARTTLS and auth covered |
| SMTP retry | own `mail/retry.go`, backoff 30 s / 2 min | KEEP | go-mail offers no retry |
| Gmail limits and app passwords | n/a | (facts) | See section 3 |
| Secrets | DPAPI via `x/sys/windows`, `LOCAL_MACHINE` | KEEP | Works for a LocalSystem service |
| Credential Manager | not used | NO | Per logon session; adds nothing over DPAPI |
| `billgraziano/dpapi` | not used | NO | Thin wrapper; stale (last push 2025-01) |
| SQLite | `modernc.org/sqlite` v1.63.0 | KEEP | Pure Go, BSD-3, active; CGO off in build |
| `mattn/go-sqlite3` | not used | NO | Needs CGO; build sets `CGO_ENABLED=0` |
| Config | `pelletier/go-toml/v2` v2.4.3 | KEEP | MIT (LICENSE file read); active |
| PDF reports | `johnfercher/maroto/v2` v2.4.4 | KEEP | MIT, active; uses gofpdf fork |
| `pdfcpu` | not used | NO | Apache-2.0; for merge/split only |
| Web server | stdlib `net/http`, HMAC session cookie | KEEP | Go 1.25 added `CrossOriginProtection` |
| `alexedwards/scs` | not used | MAYBE | Only if server-side session revocation is needed |
| `gorilla/sessions` | not used | NO | Last push 2024-08 |
| Per-person login | two shared role hashes | MAYBE (owner decision) | See section 9 |

## 1. Wake-on-LAN and the NAS

**Code now:** `v2/internal/nas/wake.go` builds the magic packet itself (6 x `0xFF` plus the MAC repeated 16 times, UDP port 9, 3 packets, 900 s wait).

- Magic packet format: Microsoft's WOL methods page describes it as "16 contiguous copies of the receiving NIC's Ethernet address" (https://learn.microsoft.com/en-us/previous-versions/ff571098(v=vs.85)). The 6 x `0xFF` header and 102-byte size come from a secondary source (https://en.wikipedia.org/wiki/Wake-on-LAN); AMD's 1995 original was not retrieved.
- Libraries: `sabhiram/go-wol` (MIT, active, last push 2025-08-15, https://github.com/sabhiram/go-wol); `mdlayher/wol` (MIT, last push 2022-02-21, https://github.com/mdlayher/wol); `linde12/gowol` (MIT, last push 2018-09-26, https://github.com/linde12/gowol, stale).
- **Verdict KEEP own code.** The packet is trivial and already tested; a library adds a dependency for 20 lines.
- **Not verified:** that the NAS wakes from full shutdown (S5). Microsoft's Windows Server 2016 page on this was not found. The Windows 7-era WoL page (https://learn.microsoft.com/en-us/previous-versions/ff571098(v=vs.85)) says NIC power settings and BIOS may both need enabling. OS support: pure UDP, any Windows.

**Wake timer (BIOS RTC alarm):** vendor-specific; no vendor page checked, so **not verified** for this NAS. Task Scheduler's "Wake the computer" setting (`WakeToRun`, https://learn.microsoft.com/en-us/windows/win32/taskschd/tasksettings-waketorun) is documented as waking from sleep; a secondary guide says it does not work from full shutdown (https://positioniseverything.net, not an official source). **Verdict NO** for now. Fast Startup effect on WoL from shutdown: **not verified**.

## 2. Remote shutdown and the NAS

**Code now:** `shutdown.exe /m \\host /s /t 60 /f` through the tool runner, 445 closed check, then cancel of the WNet session.

- `shutdown /m` requires that users hold the **Shut down the system** user right (https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/shutdown).
- Remote shutdown also needs the **Force shutdown from a remote system** right (`SeRemoteShutdownPrivilege`), default **Administrators** on stand-alone servers (https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-10/security/threat-protection/security-policy-settings/force-shutdown-from-a-remote-system). The NAS admin account must have both.
- UAC remote restriction: a local admin account on a workgroup NAS gets a filtered token over the network unless `LocalAccountTokenFilterPolicy` is 1 (https://support.microsoft.com/help/951016, read from a search snippet). Default is filtered (0). **Not verified** on this NAS; the trial box cannot test it (P63).
- Which credentials `shutdown /m` uses when run as LocalSystem, and whether the earlier WNet session is used: **not verified**. Needs a real NAS test.
- **Verdict KEEP** `shutdown.exe`: built in, no dependency, already gated by the code.

**Scheduled shutdown on the NAS** (alternative): `schtasks /create /ru SYSTEM ...` (https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/schtasks-create) runs locally and needs no remote right. Trade-off: it runs at a fixed time and can stop the NAS mid-backup. **Verdict MAYBE**, as a fallback if remote shutdown is refused.

## 3. SMB from LocalSystem

- `WNetAddConnection2W` takes explicit user and password; flags 0 means no persistence (https://learn.microsoft.com/en-us/windows/win32/api/winnetwk/nf-winnetwk-wnetaddconnection2w). Code: `winsys/wnet_windows.go` (`dwFlags` 0) and `winsys/real.go` ("no persistence"). Matches.
- LocalSystem uses the computer account on the network unless other credentials are given (LocalSystem Account page, https://learn.microsoft.com/en-us/windows/win32/services/localsystem-account, read from search snippet). Explicit credentials are therefore required for a workgroup NAS.
- Error 1312 (`ERROR_NO_SUCH_LOGON_SESSION`): not listed among `WNetAddConnection2` return codes. Sources found (a KB article on DFS mapping, an ITPro tip on NTLM) describe other cases. The cause when a service makes this call is **not verified**. The CONTEXT.md open item stays open until a real test.
- **Verdict KEEP.**
- OS: `WNetAddConnection2` from Windows 2000 onward; fine on Server 2016.

## 4. Time check and resync

**Code now:** `clockcheck/check.go` does HEAD on `storage.googleapis.com` (fallback `googleapis.com`) and reads the `Date` header; stdlib `net/http`. **KEEP.** Needs only HTTPS (443), no UDP 123.

- Windows Time: domain members sync from the domain hierarchy; non-domain machines default to NTP with `time.windows.com`; `w32tm /resync` needs local Administrators (https://learn.microsoft.com/en-us/windows-server/networking/windows-time-service/windows-time-service-tools-and-settings). Whether LocalSystem passes that check: **not verified**.
- Correction limit (same page): on stand-alone servers `MaxNegPhaseCorrection` and `MaxPosPhaseCorrection` default to 54,000 s (15 h). A larger change "logs an event instead" of applying. So `w32tm /resync` will not fix a badly wrong clock on a non-domain server. Secure time seeding (`UtilizeSslTimeData`, default 1 except Server 2025) can help with a grossly wrong clock.
- **Verdict MAYBE** for `w32tm /resync` as an automatic fix (needs a real test with the clock out by hours).
- `beevik/ntp` (BSD-2, active, last push 2026-09-24, https://github.com/beevik/ntp): measures only and needs UDP 123. **Verdict MAYBE**, only if an NTP reference is wanted; not needed now.

## 5. SMTP mail and retry

**Code now:** `wneessen/go-mail` v0.8.2 (MIT, active, last push 2026-11-30, https://github.com/wneessen/go-mail). Supports implicit TLS, explicit STARTTLS, PLAIN, LOGIN, XOAUTH2 (go-mail README). Code requires STARTTLS on 587 and refuses 465 (`mail/send.go`). **KEEP**: the port 465 path is unused, and go-mail supports it if needed.

- Retry: go-mail's feature list has no retry or backoff (README). **KEEP** `mail/retry.go` and the schedule `MailBackoff` (30 s, 2 min), which is about 20 lines.
- XOAUTH2 is possible with Google Workspace: **MAYBE** later (not researched further).

## 6. Gmail sending limits and app passwords

- Google Workspace: 2,000 messages per user per day; 2,000 recipients per message (To+Cc+Bcc), at most 500 external; rolling 24-hour window (https://knowledge.workspace.google.com/admin/gmail/gmail-sending-limits-in-google-workspace).
- Consumer Gmail: a Google help page gives 500 messages per day (https://support.google.com/mail/answer/22839), read through a paraphrasing fetch; **not quoted directly**. Recipients per message: 500.
- App passwords: need 2-Step Verification on; for apps without "Sign in with Google"; 16 characters (https://support.google.com/accounts/answer/185833). Not shown for Advanced Protection or work accounts. Whether they are revoked on password change: **not verified**.
- Workspace "less secure apps" password-only sign-in ended **January 2025** (https://support.google.com/accounts/answer/6010255). The client account type is unknown (CONTEXT says the client owns the mail account), so both cases apply.
- SMTP settings: smtp.gmail.com, 465 SSL, 587 TLS (https://knowledge.workspace.google.com/admin/gmail/send-email-from-a-printer-scanner-or-app).

## 7. Secrets

**Code now:** `winsys/dpapi_windows.go` calls `windows.CryptProtectData` (`golang.org/x/sys/windows`) with `CRYPTPROTECT_LOCAL_MACHINE | CRYPTPROTECT_UI_FORBIDDEN`. The `LOCAL_MACHINE` flag means any user on the machine can decrypt, which lets the SYSTEM service read the secrets (https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata). It also means any local account on the server can read them. That is a real trade-off to state to the owner. `x/sys/windows` exports `CryptProtectData` (https://pkg.go.dev/golang.org/x/sys/windows; latest module shown is v0.50.0, go.mod has v0.49.0). **KEEP.** The prompt-struct deprecation (April 2027) does not apply: no prompt struct is passed.

- Credential Manager: `CredWriteW` writes to "the user's credential set" tied to the logon session (https://learn.microsoft.com/en-us/windows/win32/api/wincred/nf-wincred-credwritew). A LocalSystem service has no interactive user session to hold them. **Verdict NO.** (The MPR "credential-manager" provider page is a different API and was not used for this.)
- `billgraziano/dpapi` (MIT, 35 stars, last push 2025-01-31, https://github.com/billgraziano/dpapi): a wrapper we do not need. **NO.**

## 8. SQLite, config, PDF

- SQLite: `modernc.org/sqlite` v1.63.0, pure Go, BSD-3, last push 2026-12-02 (https://github.com/modernc-org/sqlite). Supports Windows Server 2016 (pure Go). **KEEP.** `mattn/go-sqlite3` (MIT, active, https://github.com/mattn/go-sqlite3) needs CGO; `tools/build.ps1` sets `CGO_ENABLED=0`. **NO.**
- Config: `pelletier/go-toml/v2` v2.4.3, LICENSE file reads MIT (GitHub shows NOASSERTION; corrected by the file). Active (last push 2026-08-03; https://github.com/pelletier/go-toml). **KEEP.** Alternative `BurntSushi/toml` (MIT, active, https://github.com/BurntSushi/toml) is equal; no reason to switch.
- PDF: `johnfercher/maroto/v2` v2.4.4, MIT, active (last push 2026-10-22; https://github.com/johnfercher/maroto). It builds on `phpdave11/gofpdf` (MIT, last push 2026-04-16; https://github.com/phpdave11/gofpdf), because `jung-kurt/gofpdf` is archived (2021; https://github.com/jung-kurt/gofpdf) and `go-pdf/fpdf` is archived too. **KEEP maroto.** `pdfcpu` (Apache-2.0, active, https://github.com/pdfcpu/pdfcpu) is for merge/split/validate, not needed for reports: **NO.**
- go.mod issue (not fixed): `x/sys`, `go-mail`, `go-toml`, `maroto`, `modernc sqlite` are direct imports but marked `// indirect`. `go mod tidy` would fix it.

## 9. Web dashboard and login

- Stdlib `net/http` (ServeMux patterns) and the HMAC session cookie (`web/auth.go`). **KEEP.** Go 1.25 added `http.CrossOriginProtection` for CSRF (https://pkg.go.dev/net/http#CrossOriginProtection), which the code uses.
- `alexedwards/scs` (MIT, active, last push 2026-11-19; https://github.com/alexedwards/scs; SQLite store `sqlite3store`): **MAYBE**, only if sessions must be revoked on the server.
- `gorilla/sessions` (BSD-3, last push 2024-08-20; https://github.com/gorilla/sessions): **NO**, stale.
- Per-person login (owner decision): today there are two shared role password hashes (`web/auth.go`, `password/argon2id.go`). Options: (a) keep shared roles, no change; (b) per-person accounts in SQLite with argon2id (already a dependency) plus scs, which is custom password-store code; (c) Windows accounts through `LogonUserW` (not verified in `x/sys/windows`). **MAYBE**, pending the owner's choice in the PRD.

## 10. Windows Server 2016 support

- All APIs used (`WNetAddConnection2W`, `CryptProtectData`, `shutdown.exe`, `w32tm`, UDP, HTTPS) exist on Windows Server 2016.
- Go toolchain minimum Windows version: **not verified** here; check https://go.dev/doc/install against `go 1.26` in go.mod before a Server 2016 build.

## Open items

1. Real NAS test: WoL from S5, shutdown credentials under LocalSystem, error 1312 cause.
2. Fast Startup and WoL from shutdown (not verified).
3. Gmail app-password revocation on password change (not verified).
4. Owner decisions: per-person login; DPAPI local-machine scope.
