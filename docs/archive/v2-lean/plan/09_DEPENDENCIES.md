# 09 - Dependencies: libraries, tools, versions, licences, wrappers

Source of health data: the library-health review of 2026-11-27 (its findings are folded into this file, R3; the review document was deleted). Architecture: `GO_ARCHITECTURE_V3.md` rev 3 s1 (D-table) and
"Runtime dependencies (six)". A new dependency needs the owner's approval (00 s5.6). Each library is imported by
exactly one package (01 s3); a second importer is a review failure.

## 1. Version policy (all items)

1. **Exact pins.** `go.mod` lists exact versions; `go.sum` is committed. No `latest`, no ranges, no `replace`
   except the vendored gofpdf fork (row 6) if SPK-22 requires it.
2. **Upgrades are chunks.** A version bump is its own chunk (`M<m>-Cnn`, scope = `go.mod`, `go.sum`, the one
   wrapper package, its tests). It must pass `go test ./...`, the integration suite of the wrapper, and
   `govulncheck ./...`. Opus approves.
3. **Security:** `govulncheck ./...` runs in `tools/ci.ps1` on every milestone close and before every release.
   A reachable vulnerability blocks the release.
4. **Licences:** `tools/gen-licenses.ps1` writes `THIRD_PARTY_LICENSES.txt` from the module graph + rclone + Inno
   notice; the installer ships it. Allowed licences: MIT, BSD-2/3, Apache-2.0, ISC, Zlib, public domain, Inno
   Setup licence. Anything else needs the owner.
5. **Transitive dependencies** are reviewed at each bump (`go mod graph` diff in the chunk's commit body).
6. **rclone** changes only with our installer: new `RcloneVersion` constant (03 s9), `rclone help flags` re-check
   of every flag in 03 s13, re-recorded goldens (05 s3) and the M0 spike list re-run (SPK-02/04/05/06/09/10/23/24/25).
   No self-update.

## 2. Go toolchain

| Item | Pin | Why | Notes |
|---|---|---|---|
| Go | `go 1.25` minimum in `go.mod`; `toolchain go1.<newest stable patch>` chosen in chunk M0-C01 | `http.CrossOriginProtection` and `os.Root` need 1.25+ (architecture s1) | Server 2016 is supported by Go 1.21+ (R3: GO_SPIKE_RESULTS). GO spike 9 ran a go1.27.4 binary on the trial box (Server 2016 build 14393). Build `CGO_ENABLED=0`, `GOOS=windows`, `GOARCH=amd64`, `-trimpath`, `-ldflags "-s -w -X aam/internal/buildinfo.Version=..."`. Blank import `time/tzdata`. |

## 3. Runtime libraries (six, as in the architecture)

| # | Module | Version | Licence | Purpose | Why chosen | Replaces (v1) | Only wrapper |
|---|---|---|---|---|---|---|---|
| 1 | `modernc.org/sqlite` | v1.63.0 | BSD-3-Clause (SQLite public domain) | the `aam.db` state | pure Go (no cgo), ACTIVE; dual pool + WAL + `VACUUM INTO` proven in GO spike 2 | `sqlite3` stdlib in Python | `internal/store/db.go` |
| 1a | `modernc.org/libc` (+ `modernc.org/mathutil`, `memory`) | **exactly** the versions `modernc.org/sqlite` v1.63.0 requires | BSD-3-Clause | sqlite's runtime | must never be bumped independently (known modernc rule) | - | (transitive only) |
| 2 | `github.com/pelletier/go-toml/v2` | v2.4.3 | MIT | strict `config.toml` decode (`DisallowUnknownFields`) and encode | ACTIVE; BurntSushi/toml is SLOW | `pyyaml`, `ruamel.yaml`, pydantic | `internal/config/load.go`, `save.go` |
| 3 | `github.com/gofrs/flock` | v0.13.2 | BSD-3-Clause | `run\backup.lock` | ACTIVE; LockFileEx on Windows (SPK-21: OS releases the lock of a dead process) | PID file `pid:create_time` | `internal/core/runner/lock.go` |
| 4 | `github.com/wneessen/go-mail` | v0.8.2 | MIT | Gmail SMTP (STARTTLS 587, app password) | ACTIVE; proven in GO spike 3 | `smtplib` + `tenacity` | `internal/mail/send.go` |
| 5 | `github.com/johnfercher/maroto/v2` | v2.4.4 (from M7) | MIT | weekly/monthly PDF | ACTIVE; pure Go; GO spike 3 produced a PDF | `fpdf2` (planned) | `internal/report/pdf.go` |
| 5a | maroto's gofpdf fork (`github.com/phpdave11/gofpdf` or the fork maroto v2.4.4 requires) | exactly as required by maroto v2.4.4; vendored | MIT (UNVERIFIED, SPK-22) | PDF engine | transitive | - | (transitive only) |
| 6 | `golang.org/x/sys` | v0.50.0 | BSD-3-Clause | `windows`, `windows/svc`, `svc/mgr`, `svc/eventlog`: SCM, DPAPI, Job Objects, LSA, WNet, SendARP, disk free | official; ACTIVE | NSSM, `pywin32`, `sc.exe` | `internal/winsys/*_windows.go` |
| 7 | `golang.org/x/crypto` | newest tag at M0 (pinned exactly in M0-C01) | BSD-3-Clause | `argon2` (Argon2id) | official | PBKDF2 hand-rolled (v1 `admin_auth`) | `internal/password/argon2id.go` |

The architecture counts x/sys and x/crypto as one item ("six"); this plan lists them separately for wrappers.

## 4. Go standard library packages with a single owner

| Package | Purpose | Owner |
|---|---|---|
| `net/http` (server), `html/template`, `embed`, `crypto/tls`, `crypto/ecdsa`, `crypto/x509` | dashboard, self-signed cert | `internal/web` |
| `net/http` (client) | Google `Date` header | `internal/clockcheck`; healthcheck pings: `internal/notify/healthcheck.go` |
| `crypto/hmac`, `crypto/sha256` | session cookie | `internal/web/auth.go` |
| `log/slog` | logging setup | `internal/applog` |
| `os/exec` | rclone only | `internal/rclone/exec.go`; Windows tools via `internal/winsys/systool_windows.go` |
| `net` (UDP) | WoL magic packet; TCP 445 probe | `internal/nas/wake.go` |
| `archive/zip` | support bundle | `internal/support` |
| `encoding/csv` | report CSV | `internal/report/csv.go` |
| `os.Root` | `_versions` purge confinement | `internal/nas/versions.go` |

## 5. External tools

| Tool | Version | Licence | Purpose | Shipped? | Started only by |
|---|---|---|---|---|---|
| `rclone.exe` | v1.76.0 windows-amd64 (zip SHA256 `8B4FD2737ADE4E70C057EF4A49DEB7CFFE94B0FB9D7587C189D149823F21A1DC`, published-checksum match SPK-01) | MIT | both legs: lsjson, cat, size, sync/copy, check, copyto | yes, `C:\Program Files\AAM\rclone.exe` | `internal/rclone/exec.go` |
| `shutdown.exe` | Windows built-in | - | remote NAS shutdown | no | `internal/winsys/systool_windows.go` (called by `internal/nas/shutdown.go`) |
| `icacls.exe` | built-in | - | ACLs on Root, source parent | no | winsys (called by `internal/setup/acl.go`) |
| `netsh.exe advfirewall` | built-in | - | dashboard firewall rule | no | winsys (called by `internal/setup/firewall.go`) |
| `schtasks.exe` | built-in | - | `\AAM\Watchdog` task | no | winsys (called by `internal/setup/task.go`) |
| Inno Setup | 6.x (R3: pin the exact version at M0-Cxx; 7.x only if verified on the build machine) | Inno Setup Licence | installer | build-time | `installer/aam.iss` |
| `signtool.exe` (Windows SDK) | current SDK | Microsoft | Authenticode SHA-256 + RFC 3161 timestamp (`/fd sha256 /td sha256`); signs the setup exe, uninstaller and `aam.exe`; NOT `rclone.exe` (R3: signing changes its bytes and breaks the pinned SHA256) | build-time | `tools/sign.ps1` |
| `govulncheck` | `golang.org/x/vuln/cmd/govulncheck`, pinned in `tools/ci.ps1` | BSD-3-Clause | vulnerability scan | dev only | `tools/ci.ps1` |

Not used: `sc.exe` (svc/mgr instead), `secedit` (LsaAddAccountRights instead, D11), `net use` (WNet API instead),
`whoami` (token API instead), `gcloud` (no SDK on the server), `robocopy` (v1 moved to rclone).

## 6. Rejected (do not add) - with the reason and the decision that rejected it

| Candidate | Reason | Decision |
|---|---|---|
| `go-co-op/gocron/v2` | relative timers, no persisted catch-up | D2 |
| `sqlc-dev/sqlc` | SLOW, extra toolchain | D5 |
| `golang-migrate`, `pressly/goose`, any ORM | 20 lines of embedded migrations suffice | D5 |
| `go-chi/chi/v5`, `a-h/templ`, HTMX, Tailwind, SSE | stdlib ServeMux + html/template enough | D6 |
| `alexedwards/scs/v2` | STALE; stateless HMAC cookie instead | D7, R1 |
| `natefinch/lumberjack.v2` | STALE; daily file + purge | D8 |
| `BurntSushi/toml` | SLOW | D9 |
| `avast/retry-go/v4` | SLOW; 15-line loop | D10 |
| `kardianos/service`, NSSM, Servy | x/sys svc + mgr | D11 |
| Caddy, local CA, `ca.cer` | owner: one self-signed cert | OWN-TLS, F23 |
| `golang.org/x/time/rate` | global 1 s login delay | D14, R4 |
| `alexedwards/argon2id` | 30-line PHC encoder | D14 |
| Microsoft Graph / XOAUTH2 | Gmail SMTP chosen | OWN-MAIL |
| `cloud.google.com/go/storage` | would allow listing/restoring GCS noncurrent versions in-app (GO spike: rclone cannot); a large new dependency. Rejected for now: point-in-time cloud restore goes through the Cloud Console runbook (SPK-13). **Owner may revisit** (ERRATA E-02). | this plan |
| VSS libraries | deferred (architecture s13) | owner-accepted risk |

## 7. Test-only dependencies

None from outside the stdlib. `fakerclone`, `smtpsink`, `fakewin`, `fakeclock` are our own code in
`internal/testsupport`. Real rclone for local-to-local tests comes from `third_party/rclone/v1.76.0/rclone.exe`
(downloaded and SHA256-verified by `tools/fetch-rclone.ps1`; git-ignored). The Windows Server 2016 VM for
`-tags integration` is an environment, not a dependency.
