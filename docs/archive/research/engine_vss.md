# Research: backup engine and snapshots (VSS, rclone, alternatives)

Scope: replace custom code in the backup engine and snapshot handling with existing tools. Each claim has a source. "Not verified" means I could not confirm it from a source in this run. Date of research: 2026-12-03.

Local evidence: `docs/experiments/2026-12-03_locks_vss.md` (lab results on the trial box, Windows Server 2016). Used below as "lab".

## 1. Snapshot creation and deletion on Windows

| Candidate | Replaces | OS support | Licence | Maintenance | Verdict | Reason |
|---|---|---|---|---|---|---|
| WMI `Win32_ShadowCopy.Create` / `Remove` (Root\CIMV2) | Our snapshot create/delete code | Learn lists "Minimum supported client: None supported", "Minimum supported server: Windows Server 2003" ([source](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/vsswmi/win32-shadowcopy)). The Create method page has the same signature and return codes ([source](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/vsswmi/create-method-in-class-win32-shadowcopy)). Lab: Create with `'ClientAccessible'` worked on Server 2016 as Administrator (rv 0, 2.7 s); other contexts (`Backup`, `FileShareRollback`, `AppRollback`, `ClientAccessibleWriters`) returned rv 5; LOCAL SERVICE failed with "Initialization failure" (lab, section B). | OS component, no licence cost | Microsoft Learn pages are archived ("previous-versions") | **USE** | The only documented programmatic route; it is what the lab proved on Server 2016. Use `ClientAccessible` only, and run as an administrator account. |
| `vssadmin create shadow` / `delete shadows` / `list shadows` | Same as above, if we shell out | Learn table for `delete shadows`, `list shadows`, `list writers` etc. says "Client and Server" ([source](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/vssadmin)). The `create shadow` page could not be fetched (404), so its client availability is **not verified**. A Dell guide shows `vssadmin create shadow /for=C:\` run as a client test, but names no edition ([source](https://www.dell.com/support/kbdoc/en-lt/000031318/troubleshooting-backup-failures-due-to-vss-issues)). | OS component | Microsoft Learn (current) | **MAYBE** | Works on Server 2016 (lab). Text output parsing is fragile. Use it only as a fallback if WMI is unavailable, or for `delete shadows` cleanup. |
| `diskshadow` (interactive / script) | Same as above, plus expose | Learn says Administrators membership is the minimum; no client/server statement on the page ([source](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/diskshadow)). The `Applies to` line was not visible, so client support is **not verified**. | OS component | Microsoft Learn (updated 2025-10-22) | **NO** | A second interpreter with its own script file and output parsing, with no gain over WMI for our case. Lab: a volatile snapshot with no shadow-storage association was stored on C: and was unbounded; it was still present 3-4 min after a force-kill (lab, B-lifetime). |
| `wmic shadowcopy` | Same | Removed from current Windows 11 builds; the support article says the removal shipped in the August 2026 preview for 24H2/25H2, and other sources say September 2026 ([source](https://support.microsoft.com/help/5067470)). WMI itself is unaffected. | OS component | Deprecated since 2016 | **NO** | Gone on new clients; deprecated on servers. Do not build on it. |
| PowerShell (`Get-CimInstance`/`Invoke-CimMethod` on Win32_ShadowCopy) | Our Go WMI code | Same WMI class, so same support limits. Not verified separately. | OS component | Ships with Windows | **NO** | Same WMI call from Go, without a shell layer. |
| `github.com/mxk/go-vss` v1.2.1 (pkg.go.dev, published 2026-03-04) | Our Go wrapper around WMI (`Create`, `Remove`, `List`, `Get`, `Link`, `SplitVolume`) | Windows (rendered for windows/amd64). Server 2016 not stated. | MPL-2.0 ([source](https://pkg.go.dev/github.com/mxk/go-vss)) | README: "The current v1 API is stable and production-ready." 26 commits on `main`; no GitHub releases listed ([source](https://github.com/mxk/go-vss)). | **MAYBE** | Small and directly on WMI, so it removes our wrapper code. Check before use: that `ClientAccessible` is the only context it passes, the error codes, and that it runs on Server 2016 (not verified). MPL-2.0 is file-level copyleft; keep the notice. |
| `tailscale.com/util/winutil/vss` | Same | Windows COM wrappers; licence and Create/Delete functions **not verified** here ([source](https://pkg.go.dev/tailscale.com@v1.18.1/util/winutil/vss)) | Not verified (repo is Tailscale's) | Not verified | **NO** | Internal package of another module; using it pulls a large dependency for a small job. |
| `github.com/8ugMak1r/go-vss` | Same | Not verified | Not verified | Not verified | **NO** | Licence and maintenance unknown. |
| `restic` `--use-fs-snapshot` (Windows VSS) | Our VSS step, and the engine | Restic reads files from a VSS snapshot per volume ([source](https://restic.readthedocs.io/en/stable/040_backup.html)). Admin rights and Windows versions **not verified** on that page. | Not verified in this run | Not verified | **NO** | Replaces the engine, not just the snapshot step. The product is built on rclone, so this would be a second engine. Its VSS code is a useful reference only. |

**Client versus server summary.** The WMI class page says "None supported" for clients ([source](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/vsswmi/win32-shadowcopy)). This is a documentation statement, not a test. Whether Win32_ShadowCopy.Create or vssadmin create works on Windows 10/11 client SKUs is **not verified**. Our target list includes Windows Server 2016 (tested in the lab) and Windows 11 (the dev machine), so the client question matters only for the dev machine. Test it there before relying on it.

**No `--vss` flag in rclone.** A search found no built-in VSS option. The rclone community guidance is to create the snapshot yourself before running rclone ([source](https://forum.rclone.org/t/how-to-enable-vss-for-rclone-on-windows/11675), not verified in full).

**Lab findings that shape the design** (from `docs/experiments/2026-12-03_locks_vss.md`):
- VSS reads locked files but does not bypass ACL deny (lab, section 5). Keep the skip logic.
- Shadow storage: an explicit maximum below 300 MB was rejected (100 MB, exit 2); four concurrent creates gave 2 successes and 2 rv 9 (lab, B4). Set the association explicitly rather than relying on the default.
- Stopping the VSS service made Create throw "Initialization failure" (lab). The watchdog must handle this as a failure, not a success.

## 2. rclone features

| Feature | Replaces | Source | Verdict | Reason |
|---|---|---|---|---|
| `rclone check --combined FILE`, `--differ`, `--missing-on-dst`, `--missing-on-src`, `--one-way`, `--download`, `--size-only`, `--checkfile` | Our hash-check bookkeeping and `copied.txt` comparison (`rclone/argv.go`) | Flags and symbols (`=`, `*`, `+`, `-`, `!`) listed at [rclone check](https://rclone.org/commands/rclone_check/). Default compares sizes and hashes (MD5/SHA1). The page does not say whether remote-to-remote uses hashes without `--download` (not verified). The `?` symbol is not documented. | **USE** | Gives per-file status in a file we can parse. Keep our own logic for "skipped" and "excluded" lists, which rclone does not know about. |
| `copy`/`sync --backup-dir` | Our handling of files changed or deleted at the source (P24) | "any files which would have been overwritten or deleted are moved in their original hierarchy into this directory" ([source](https://rclone.org/docs/)) | **USE** | Keeps superseded copies on the destination. Verify the dated-folder naming needed by P24 is ours to add (not verified in rclone). |
| `--max-duration` with `--cutoff-mode HARD\|SOFT\|CAUTIOUS` | Our time-window stop | "Rclone will stop transferring when it has run for the duration specified." ([source](https://rclone.org/docs/)) | **USE** | Replaces the stop logic for the 7-hour window. Test the cutoff modes (not verified in this run). |
| `--use-json-log` / `--log-format` | Parsing rclone text logs | "This switches the log format to JSON." ([source](https://rclone.org/docs/)) | **USE** | Structured output for the run records. |
| `--retries`, `--low-level-retries` | Our retry loop around rclone | `--low-level-retries`: "This controls the number of low level retries rclone does." ([source](https://rclone.org/docs/)). `--retries` text was not reached in this run (not verified). | **USE** | Built-in retry; keep our outer retry for whole-run failures. |
| `--check-first` | Our ordering of comparisons before transfers | "Makes rclone finish all file comparisons before it starts any transfers." ([source](https://rclone.org/docs/)) | **MAYBE** | Useful for a dry comparison phase; test the time cost on 200 GB. |
| `--bwlimit` | Nothing needed now | "This option controls the bandwidth limit." ([source](https://rclone.org/docs/)) | **MAYBE** | Only if the office upload needs a cap. |
| rc API (`rclone rcd`, `job/status`, `core/stats`) | Our progress polling | Started with `--rc`; default `localhost:5572`; auth flags `--rc-user`/`--rc-pass`; "API access is effectively shell access" ([source](https://rclone.org/rc/)) | **MAYBE** | Good for the dashboard; only on loopback with auth. Adds a listening port on the server. |
| SMB backend (`smb:`, go-smb2) | Our access to the NAS over the UNC path | Uses go-smb2; NTLM default; anonymous login not allowed ([source](https://rclone.org/smb/)). Hashes and Windows-server support **not verified**. | **MAYBE** | We reach the NAS by UNC path. Test the SMB backend only if the NAS needs different credentials from the service account. |
| `--exclude-if-present`, `--filter-from` | Our exclude rules | Not verified in this run (filter page not fetched). | **MAYBE** | Test before relying on it. |
| `bisync` | Not considered | Excluded by brief. | **NO** | Two-way sync is not needed for a one-way mirror. |

## 3. Recommendation

1. Snapshots: write a thin layer over `go-vss` (or direct WMI) that uses only `ClientAccessible`, runs as Administrator, sets the shadow-storage association explicitly, and treats Create errors as FAILED. Check `go-vss` against the points in section 1 before adopting it.
2. rclone: use `check --combined` and `--differ` for verification; `--backup-dir` for superseded files; `--max-duration` for the window; `--use-json-log` for run records; built-in low-level retries.
3. Test on Windows 11 client and on Server 2016 before deciding whether a client fallback is needed.

## 4. Gaps (not verified)

- Whether `vssadmin create shadow` and `Win32_ShadowCopy.Create` work on Windows 10/11 client SKUs.
- `go-vss` behaviour on Server 2016, and its full API.
- Restic's VSS requirements and licence; Kopia (not researched).
- rclone `--exclude-if-present`, `--filter-from`, `--retries` default, `--order-by`, `--track-renames`.
- rclone check behaviour for remote-to-remote hashes without `--download`.
