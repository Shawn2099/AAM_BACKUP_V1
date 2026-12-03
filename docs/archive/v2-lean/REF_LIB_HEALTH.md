# Go library and tool health (v2-lean reference)

Research date: 2026-11-27. Sources were fetched during this session; each row cites its URLs. Where a field could not be confirmed it is marked UNVERIFIED.

## Verdict rule

Based on the **latest release date** (the primary signal), measured against 2026-11-27:

- **ACTIVE**: latest release within the last 6 months (after 2026-05-27).
- **SLOW**: latest release 6 to 18 months ago (2025-05-27 to 2026-05-27).
- **STALE**: no release in 18+ months (before 2025-05-27). Per the brief.
- **UNVERIFIED**: a field the verdict depends on could not be confirmed.

Last-commit dates come from the GitHub commits API (`api.github.com/repos/<owner>/<repo>/commits?per_page=1`). Open-issue counts come from the GitHub repos API and include pull requests. The GitHub API returns `open_issues_count` including PRs, so it is a rough signal only.

## Summary

| Verdict | Count | Rows |
| --- | --- | --- |
| ACTIVE | 12 | modernc.org/sqlite, gocron/v2, gofrs/flock, chi/v5, templ, x/sys/windows/svc, go-mail, maroto/v2, go-toml/v2, kardianos/service, rclone (CLI), Inno Setup (see note) |
| SLOW | 3 | sqlc, retry-go/v4, BurntSushi/toml |
| STALE | 2 | scs/v2, lumberjack.v2 |
| UNVERIFIED (cell) | 1 row | Inno Setup: open-issue signal |

Note: 17 rows in total (15 Go libraries, plus rclone and Inno Setup). Inno Setup's verdict is ACTIVE on release date, but its issue signal is UNVERIFIED.

**STALE/UNVERIFIED rows flagged: 3** (scs/v2 STALE, lumberjack.v2 STALE, Inno Setup UNVERIFIED issue signal).

## Health table

| Library | Latest release (date) | Last commit | Open-issue signal | License | Windows support notes | Verdict | Sources |
| --- | --- | --- | --- | --- | --- | --- | --- |
| modernc.org/sqlite | v1.63.0 (Nov 22, 2026) | 2026-11-27 | 0 per GitHub API, but the GitHub repo is a mirror (the README says the GitLab repo is primary), so the count is not meaningful | BSD-3-Clause (repo); SQLite is public domain; sqlite-vec is MIT | No Windows-specific statement in the fetched README. Pure-Go SQLite, so no cgo needed (project knowledge, not fetched). Server 2016 not tested by me: UNVERIFIED | ACTIVE | https://pkg.go.dev/modernc.org/sqlite?tab=versions ; https://github.com/modernc-org/sqlite |
| sqlc (sqlc-dev/sqlc) | v1.31.1 (Apr 22, 2026) | 2026-10-23 | 741 (includes PRs) | MIT | Build-time code generator; no Windows notes fetched. Runtime impact none | SLOW | https://pkg.go.dev/github.com/sqlc-dev/sqlc?tab=versions ; https://github.com/sqlc-dev/sqlc |
| go-co-op/gocron/v2 | v2.23.2 (Nov 18, 2026) | 2026-11-25 | 9 | MIT | No OS-specific notes fetched; pure Go scheduler | ACTIVE | https://pkg.go.dev/github.com/go-co-op/gocron/v2?tab=versions ; https://github.com/go-co-op/gocron |
| gofrs/flock | v0.13.2 (Nov 8, 2026) | 2026-11-08 | 2 | BSD-3-Clause | Cross-platform file lock. Windows locking mechanism not fetched (UNVERIFIED in this session) | ACTIVE | https://pkg.go.dev/github.com/gofrs/flock?tab=versions ; https://github.com/gofrs/flock |
| go-chi/chi/v5 | v5.5.0 (Oct 14, 2026) | 2026-11-07 | 162 | MIT | OS-neutral net/http router; no Windows-specific notes | ACTIVE | https://pkg.go.dev/github.com/go-chi/chi/v5?tab=versions ; https://github.com/go-chi/chi |
| a-h/templ | v0.3.1118 (Nov 12, 2026) | 2026-11-12 | 39 | MIT | Codegen CLI plus runtime; OS-neutral. Windows notes not fetched | ACTIVE | https://pkg.go.dev/github.com/a-h/templ?tab=versions ; https://github.com/a-h/templ |
| alexedwards/scs/v2 | v2.9.0 (Apr 17, 2025) | 2026-11-19 (commits still active, but no release in 19+ months) | 25 | MIT | OS-neutral session manager | **STALE** | https://pkg.go.dev/github.com/alexedwards/scs/v2?tab=versions ; https://github.com/alexedwards/scs |
| golang.org/x/sys/windows/svc | x/sys v0.50.0 (Nov 6, 2026) | 2026-11-20 (x/sys) | 39 (x/sys repo) | BSD-3-Clause | Package doc: "provides everything required to build Windows service" (fetched). The go.dev page warns the package is not in the latest module version: check the import path | ACTIVE | https://pkg.go.dev/golang.org/x/sys/windows/svc ; https://github.com/golang/sys |
| wneessen/go-mail | v0.8.2 (Nov 8, 2026) | 2026-11-23 | 13 | MIT | OS-neutral SMTP client. Windows-specific notes not fetched | ACTIVE | https://pkg.go.dev/github.com/wneessen/go-mail?tab=versions ; https://github.com/wneessen/go-mail |
| johnfercher/maroto/v2 | v2.4.4 (Oct 22, 2026) | 2026-10-22 | 73 | MIT | OS-neutral PDF generator. Windows notes not fetched | ACTIVE | https://pkg.go.dev/github.com/johnfercher/maroto/v2?tab=versions ; https://github.com/johnfercher/maroto |
| avast/retry-go/v4 | v4.7.0 (Oct 14, 2025) | 2026-11-04 | 9 | MIT | OS-neutral. No release since Oct 2025 (about 13 months) | SLOW | https://pkg.go.dev/github.com/avast/retry-go/v4?tab=versions ; https://github.com/avast/retry-go |
| BurntSushi/toml | v1.6.0 (Dec 18, 2025) | 2026-08-18 | 31 | MIT | OS-neutral TOML parser | SLOW | https://pkg.go.dev/github.com/BurntSushi/toml?tab=versions ; https://github.com/BurntSushi/toml |
| pelletier/go-toml/v2 | v2.4.3 (Jul 5, 2026) | 2026-07-18 | 51 | MIT (LICENSE file fetched; GitHub API reports NOASSERTION) | OS-neutral TOML library | ACTIVE | https://pkg.go.dev/github.com/pelletier/go-toml/v2?tab=versions ; https://github.com/pelletier/go-toml |
| natefinch/lumberjack.v2 | v2.2.1 (Feb 6, 2023) | 2023-02-06 (commit API). GitHub `pushed_at` shows 2024-08-05, which is not a code commit | 104 | MIT | Log rotation library. Rotation on Windows needs the file closed before rename; I did not verify the current Windows behaviour (UNVERIFIED) | **STALE** | https://pkg.go.dev/gopkg.in/natefinch/lumberjack.v2?tab=versions ; https://github.com/natefinch/lumberjack |
| kardianos/service | v1.3.0 (Jul 6, 2026) | 2026-08-29 | 169 | Zlib | Windows service support (SCM). The fetched pages do not state Server 2016 testing | ACTIVE | https://pkg.go.dev/github.com/kardianos/service?tab=versions ; https://github.com/kardianos/service |
| rclone (rclone.exe CLI) | v1.76.0 (Nov 6, 2026) | 2026-11-26 | 1373 (includes PRs) | MIT | **rclone.org/downloads: Windows minimum "10, Server 2016"** (fetched). Server 2016 is supported by the current stable release | ACTIVE | https://github.com/rclone/rclone/releases ; https://rclone.org/downloads/ ; https://github.com/rclone/rclone |
| Inno Setup | 7.1.1 (Oct 28, 2026) | UNVERIFIED (no public VCS/issue tracker fetched) | **UNVERIFIED** (no public issue count found) | Inno Setup License: free to use, modify and redistribute with notices kept (fetched) | Compiler supports "every Windows release since 2009", including Windows 7 and Server 2008 R2 (fetched). This is the installer's own host support; the installed app's floor is set by the app | ACTIVE (on release date) | https://jrsoftware.org/isinfo.php ; https://jrsoftware.org/files/is/license.txt |

## Windows Server 2016 compatibility

- **Go floor for Server 2016:** The official Go wiki states "For Go 1.21 and later: Windows 10 and higher or Windows Server 2016 and higher." (https://go.dev/wiki/MinimumRequirements, fetched). Go 1.20 and earlier still ran on Windows 7, 8, Server 2008 and Server 2012 (per the Go 1.21 release notes and forum summaries, not fetched). **Minimum Go version for Server 2016 is Go 1.21.** Any current release (Go 1.25 and 1.26) keeps this same floor: the wiki has no separate Windows entry for 1.25 or 1.26.
- Go 1.25 release notes (https://go.dev/doc/go1.25): no minimum Windows version change. Go 1.25 is the last release with the broken 32-bit windows/arm port (windows/amd64 unaffected). Go 1.26 notes (https://go.dev/doc/go1.26): the 32-bit windows/arm port is removed; no Windows minimum change.
- CGO on Windows with Go 1.25+ needs a C compiler that supports DWARF 5 (wiki, fetched). Matters only if any dependency uses cgo. The modernc.org/sqlite choice avoids cgo.
- **rclone:** current stable v1.76.0 lists "10, Server 2016" as its Windows minimum (rclone.org/downloads, fetched). The downloads page also notes that the last rclone release for Windows 7 / Server 2008 / Server 2012 was v1.63.1 (search snippet, not fetched directly).
- **Inno Setup 7.1.1:** the compiler supports every Windows release since 2009 (fetched).
- **Practical floor for the stack:** Go 1.21+ and rclone v1.76.0 both work on Server 2016. The Go toolchain can be pinned to the current stable release. Nothing in the fetched sources says a current library here drops Server 2016.

## Unverified items (for follow-up)

- Windows-specific behaviour of gofrs/flock (LockFileEx semantics) and lumberjack rotation on Windows: not fetched.
- Server 2016 test status for any library: no library here has an official Server 2016 test statement; only rclone (downloads page) and Go (wiki) state Server 2016 support.
- Inno Setup open-issue signal and VCS activity: no public tracker found.
- sqlc issue backlog is large (741 open, mostly PRs and issues mixed in one API count); not triaged.
