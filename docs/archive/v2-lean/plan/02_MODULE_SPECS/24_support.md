# 24 internal/support - "aam support-bundle": one zip for the owner, secrets removed

## s1 Purpose and scope

Builds `aam-support-YYYYMMDD-HHmmss.zip` for troubleshooting (architecture s11, R-razor KEEP). It is for the
owner/support only and is **never attached to alert mails** (razor: alert mails carry no attachments). It must
work when config or DB are broken (that is when support is needed).

## s2 Files

`internal/support/bundle.go`, `internal/support/bundle_test.go` (SUP-*).

## s3 Public API

```go
type Options struct{
    OutDir string         // "" = paths.Paths.SupportDir() (28)
    NoFileNames bool      // R3: skip every entry that lists client file/folder names (s6 step 3.9, s11); CLI `--no-filenames`
}
type Env struct{ Paths paths.Paths; Now func() time.Time; Doctor func(ctx context.Context) []doctor.Check
    Secrets func() (map[string]string, error)
    Store func(ctx context.Context) (*store.DB, error)  // R3: cli passes `store.Open(ctx, OpenOptions{Mode: store.ModeTool, ...})`: quick_check only, NEVER auto-restore, never moves/creates a file (support must not repair or alter what it is asked to examine)
    RcloneVersion func(ctx context.Context) (string, error); Log *slog.Logger }
func Build(ctx context.Context, e Env, o Options) (path string, err error)
```

Required (R3, owner names): doctor (19) `Run(ctx, d, quick=true)` wrapped by `Env.Doctor`; store (02) `SettingsWithPrefix(ctx, "")` (empty
prefix = every setting), `ListRuns(ctx, RunFilter{Limit: 200})`, `OpenIncidents(ctx, nil)`, `ListConfigChanges`, `ListNotifications`;
secrets (01) raw values for scrubbing; rclone (10) the row-1 version call via `Env.RcloneVersion`; winsys (21) `OSVersion()`,
`ComputerNames()`; buildinfo `String()`; paths (28) `SupportDir()`, `SupportZip(at)`, `LogsDir()`, `RunLogsDir()`.

## s4 Data owned

Writes `Root\support\aam-support-YYYYMMDD-HHmmss.zip` (03 s10.1) or `<OutDir>\...`. Reads everything else; never writes DB/config.

## s5 States and transitions

None.

## s6 Algorithms

0. (R3, ER-02) The caller (cli) has already required elevation: `Root` is unreadable otherwise. `Build` opens the DB through
   `Env.Store` in **ModeTool (read only in effect: no AutoRestore, no migration, no file moved)**; it never repairs anything.
1. Name = `aam-support-<IST now YYYYMMDD-HHmmss>.zip` (`SupportZip(now)`); create OutDir if missing; write to `<name>.tmp`, rename at the end.
2. Load secret values for scrubbing (`smtp_password`, `nas_password`, `session_key`, and the `private_key` and
   `private_key_id` fields of `gcs_key_json`). Failure -> no scrubbing list, note it in `manifest.txt`.
3. Entries (each written with Deflate). **R3: a zip lists entries in the order they were written, so "written last but listed
   first" is impossible and is dropped: `manifest.txt` is the LAST entry (it needs every entry's size and skip reason); readers open it by
   name. Entries are written in this priority order, so a size-cap stop (step 5) loses the least valuable ones:**
   1. `versions.txt` first of the content entries (see 2.), then the rest in order below; `manifest.txt` last.
   2. `versions.txt`: aam Version/Commit/BuildDate, Go version, `RcloneVersion` pinned and the `rclone version`
      output (error text if it fails), OS version, machine name.
   3. `doctor.txt` + `doctor.json` from `doctor.Run(ctx, quick=true)` (panic/timeout -> error text).
   4. `config.toml` and `config.toml.bak` redacted (s6.1); missing -> noted.
   5. `secrets.txt`: for each secret name "set"/"not set"; for `gcs_key_json` also `client_email`. Never values.
      `secrets.dpapi` itself is never included.
   6. `settings.json`: all settings rows; `admin_hash`, `viewer_hash` replaced by "set"/"not set".
   7. `runs_recent.json` (newest 200 rows) and `incidents_open.json`. DB open failure -> noted, steps continue.
   8. Logs: `logs\aam-*.jsonl` and `logs\watchdog-*.jsonl` whose file date is within the last
      `SupportBundleDays` IST days (today included), newest first, under `logs/`.
   9. Run folders: the newest `SupportBundleRunFolders` rows (by id) with a non-empty `run_dir` that exists;
      every file under `run_logs/<day>/<folder>/`. DB unavailable -> the newest folders by name. **Client file names (R3):** the
      files `copied.txt`, `locked.txt`, `diff.txt` and the rclone step logs (`*.rclone.jsonl`, `commands.jsonl` argv) list real client
      file and folder names (clients of the accounting firm). With `Options.NoFileNames` (CLI `--no-filenames`) those files are
      skipped (manifest line "skipped: file names") and so are `run.jsonl` lines of event `copied`; without it they are included,
      `manifest.txt` carries the line `contains_client_file_names: yes|no`, and the CLI prints on every run: "This bundle can
      contain the names of client files and folders. Send it only to support." (PROPOSED-ADD flag; NEEDED FROM OWNER: 03 s15 `support-bundle` row.)
   10. `manifest.txt` (LAST, R3): every entry, its size, and every skip/truncation reason.
4. Every text entry passes through the scrubber. **R3 (FIXLIST S) scrubbing is on the encoded forms too**: for each secret value
   `v` (length >= 8) the scrubber replaces every occurrence of ALL of: `v` raw; `v` JSON-escaped (what `json.Marshal` produces, so a
   PEM `private_key` appears with literal `\n`, `\"`, `\\`, and `<`, `>`, `&`); `v` with real newlines replaced by `\n`
   literal or `\r\n`; `v` URL-query-escaped; and EACH LINE of a multi-line value (>= 8 chars) separately (logs may cut a PEM
   into lines). Backstop regex independent of the secret list: `-----BEGIN [A-Z ]*PRIVATE KEY-----` up to
   `-----END [A-Z ]*PRIVATE KEY-----` in raw or `\n`-escaped form -> `<redacted>`. Replacement text `<redacted>`. The scrubber
   runs over every entry including `.jsonl` logs, JSON dumps and manifest.
5. Size cap: a file larger than `SupportBundleFileTail` is included as its last `SupportBundleFileTail` bytes
   with a first line `...truncated, original size N bytes`. Before adding an entry, if bytes written so far +
   the entry's (possibly truncated) size > `SupportBundleMaxBytes`, skip it and note "skipped: size cap".
6. Close zip, fsync, rename; log `support_bundle` with path and size; return the path.

### s6.1 Config redaction (pure)
Line-based over the TOML text: a line whose key (left of `=`) is in the 03 s8 secret-key list
(`password`, `smtp_password`, `nas_password`, `gcs_key`, `gcs_key_json`, `session_key`) gets value
`"<redacted>"`; `healthcheck_url` keeps scheme and host and becomes `https://<host>/<redacted>`. Everything else
is unchanged (paths and addresses are needed for support).

## s7 External commands and system calls

`rclone version` (03 s13 row 1, via rclone package; 30 s); file reads; zip write. Nothing else.

## s8 Config keys and constants used

`SupportBundleDays` (7), `SupportBundleRunFolders` (10), PROPOSED-ADD `SupportBundleMaxBytes` (25 MiB),
`SupportBundleFileTail` (2 MiB); `notifications.healthcheck_url` (redaction).

## s9 Logging and events

`support_bundle` (PROPOSED-ADD event name). No Event Log, no mail.

## s10 Failure behaviour

| Failure | Behaviour |
|---|---|
| Crash mid-write | only `<name>.tmp` remains; not a valid bundle; next run writes a new name |
| Clock jump | file name and log window follow the clock |
| Runtime disk full | write error -> tmp removed, error returned (cli exit 1) |
| SMB flap / rclone hang | not used except `rclone version` with its 30 s limit |
| DB locked/busy | busy_timeout; failure noted in manifest, bundle still written |
| Config invalid | raw file still redacted and included (that is the point) |
| Secrets unreadable | `secrets.txt` says "unreadable (AAM-SYS-14)"; scrubbing list empty, noted |

## s11 Security notes

No secret values, no `secrets.dpapi` (R3: a DPAPI machine blob is decryptable by any local account, 21 s6.4, so the file never leaves its ACL'd
folder), no password hashes. Scrubber is defence in depth (secrets are never in
logs or argv by design). The bundle is written under `Root\support` (restricted ACL) by default. **Client file names are
exposed** by run-folder files unless `--no-filenames` is used (s6 step 3.9); the owner decides what is sent to whom. A
`--out` folder outside `Root` has whatever ACL that folder has: the CLI prints the final path.

## s12 Must NOT be in this module

Sending the bundle anywhere (never attached to alerts; `notify` cannot import `support` by layer rule), log
rotation, doctor checks.

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| SUP-001 | component | Full bundle | temp env with config, DB, logs 10 days, 15 run folders | entries of s6 step 3; logs only 7 newest days; 10 newest run folders | M6 |
| SUP-002 | unit | Log day boundary | files for today-6 / today-7 IST | included / excluded | M6 |
| SUP-003 | unit | Config redaction | `smtp_password = "x"` line, healthcheck URL | `"<redacted>"`, `https://hc-ping.com/<redacted>` | M6 |
| SUP-004 | component | No secrets anywhere | secrets planted in a log line | no secret bytes in any entry; no `secrets.dpapi`; hashes shown as set | M6 |
| SUP-005 | component | Size cap | cap small in test | later entries skipped and listed in manifest | M6 |
| SUP-006 | component | Tail truncation | 3 MiB log | last 2 MiB + header line | M6 |
| SUP-007 | component | Broken DB | corrupt aam.db | bundle written, manifest notes DB error, run folders by name | M6 |
| SUP-008 | component | Broken config | invalid TOML | included redacted | M6 |
| SUP-009 | component | Secrets unreadable | | secrets.txt says unreadable | M6 |
| SUP-010 | component | Atomic write | fail during write | no final zip, tmp removed, error | M6 |
| SUP-011 | unit | Not imported by notify/mail | `go list -deps` | `aam/internal/support` absent from notify's deps | M6 |
| SUP-012 | unit | JSON-escaped PEM scrub (R3) | log line holding `"private_key":"-----BEGIN PRIVATE KEY-----\nMIIE...\n-----END PRIVATE KEY-----\n"` (escaped), the same raw multi-line, and one PEM line alone | none of the key bytes in any entry; backstop regex also hits when the secret list is empty | M6 |
| SUP-013 | component | manifest is last (R3) | | `manifest.txt` is the last zip entry and lists every other entry | M6 |
| SUP-014 | component | read-only DB open (R3) | corrupt `aam.db` with a good `.bak-*` present | bundle written; `aam.db` untouched, no file moved/restored, no `aam.db.corrupt-*` created | M6 |
| SUP-015 | component | `NoFileNames` (R3) | run folder with `copied.txt`, `locked.txt`, `diff.txt`, `transfer.rclone.jsonl` | skipped and listed; without the option included and manifest says `contains_client_file_names: yes` | M6 |

## s14 Mutation-check targets

`SupportBundleDays` window boundary (SUP-002); run folder count (SUP-001); size-cap comparison (SUP-005);
hash replacement (SUP-004).

## s15 UNVERIFIED items and open questions

PROPOSED-ADD 03 s9 `SupportBundleMaxBytes` = 25 MiB, `SupportBundleFileTail` = 2 MiB; event `support_bundle`.
Open: old bundles in `Root\support` are not purged by anyone (suggest maintenance purges them with `RetentionDays`).
