# M0 spike results (rclone and filesystem facts, spare box)

Date: 2026-11-27. Operator: Claude agent, via `ssh innoviztawinserver2016`.
Scope: local, synthetic-data spikes only. No real GCS, no NAS, no reboot/shutdown/WoL,
no change to `C:\AAMBackup`, `C:\BackupAgent`, Aam* services, scheduled tasks, firewall,
registry, users or groups. No secrets or config.yaml read.

Work area on the box: `C:\aam-v2-spike` (created by this spike). Folders: `bin\`, `logs\`.
Synthetic data (`data\`) and the download staging folder (`dl\`) were deleted at the end.
Logs were kept in `C:\aam-v2-spike\logs\`.

Method note: the remote shell is Windows PowerShell 5.1. Piping a multi-line script over
stdin silently ran nothing for some scripts. The working method was:

```
iconv -f UTF-8 -t UTF-16LE script.ps1 | base64 -w0  ->  ssh innoviztawinserver2016 "powershell -NoProfile -EncodedCommand <b64>"
```

PowerShell 5.1 needed `[Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12`
before `Invoke-WebRequest` could reach downloads.rclone.org.

---

## Step 0: recon (read-only): PASS

Commands: `$env:COMPUTERNAME`; `Get-CimInstance Win32_OperatingSystem`; `$PSVersionTable`;
`Get-PSDrive -PSProvider FileSystem`; `Get-Service Aam*`; `Test-NetConnection downloads.rclone.org -Port 443`.

- Host: `INNOVIZTA-SERVE`
- OS: Microsoft Windows Server 2016 Standard, build 14393 (version 10.0.14393)
- PowerShell: 5.1.14393.5066
- Free disk: C: 1334.3 GB, E: 199.7 GB, F: 199.9 GB, D: 0 (no media)
- Services (names and status only):
  - AamBackupAgent: Running
  - AamPrefectServer: Running
  - AamWatchdog: Running
  - AamChaosAgent: Stopped
  - AamChaosServer: Stopped
  - AamF4Rig: Stopped
- Internet: `downloads.rclone.org:443` TcpTestSucceeded = True

Note for the owner: this box is not idle. `AamBackupAgent`, `AamPrefectServer` and
`AamWatchdog` are running, so it is the production-trial box, not a pure spare. Nothing
was changed on them.

## Step 1: rclone v1.76.0 binary: PASS

Commands:

```
Invoke-WebRequest -Uri https://downloads.rclone.org/v1.76.0/rclone-v1.76.0-windows-amd64.zip -OutFile C:\aam-v2-spike\dl\rclone-v1.76.0-windows-amd64.zip
Get-FileHash <zip> -Algorithm SHA256
Expand-Archive ... ; copy rclone.exe to C:\aam-v2-spike\bin\rclone.exe
C:\aam-v2-spike\bin\rclone.exe version
```

Output (trimmed):

```
zip sha256: 8B4FD2737ADE4E70C057EF4A49DEB7CFFE94B0FB9D7587C189D149823F21A1DC
rclone v1.76.0
- os/version: Microsoft Windows Server 2016 Standard 1607 (64 bit)
- os/kernel: 10.0.14393.5125 (x86_64)
- os/arch: amd64
- go/version: go1.27.3
```

- The `SHA256SUMS` fetch returned no matching `windows-amd64.zip` line, so the zip hash
  was NOT verified against the published checksum. **UNVERIFIED** (hash recorded above
  for re-checking).
- No need to fall back to `C:\AAMBackup\deploy\bin\rclone.exe`; the download worked.
- rclone found no config file (`Config file ... not found - using defaults`). No config
  was read.

## Step 2: `--partial-suffix` flag: PASS (yes)

Command: `rclone help flags` (then grep for `partial`).

Output (trimmed):

```
      --partial-suffix string    Add partial-suffix to temporary file name when --inplace is not used (default ".partial")
```

Result: **yes**, v1.76.0 lists `--partial-suffix` (default `.partial`).
Note: `rclone help flags copy` printed no matching line. This form was not confirmed to
work, so the global listing is the evidence. The step 6 partial file name
(`big.bin.<hash>.partial`) also shows the suffix in use.

## Step 3: locked source file: PASS (behaviour recorded)

Setup: `ok.txt` and `locked.txt` in `data\s3src`. `locked.txt` was held in a background
job by `[IO.File]::Open(path,'Open','ReadWrite','None')` (FileShare.None) for 75 s.
The precheck confirmed the lock was active (`The process cannot access the file ... because it is being used by another process`).

Command: `rclone copy <src> <dst> --use-json-log --log-level INFO --log-file step3_locked.json`

Result:
- **Exit code: 1**
- `ok.txt` copied, `locked.txt` not copied. dst contained only `ok.txt` (14 bytes).
- rclone retried the locked file 3 times, then reported it as an error.
- Key JSON log lines (trimmed):

```
{"level":"error","msg":"Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process.","object":"locked.txt"}
{"level":"error","msg":"Attempt 1/3 failed with 1 errors and: failed to open source object: The process cannot access the file because it is being used by another process."}
{"level":"notice","msg":"Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process.","source":"cmd/cmd.go:334"}
```

- The log text is the Windows text for Win32 error 32 (sharing violation). The numeric
  code "32" does not appear in the log. **UNVERIFIED** as a literal "error 32" string.
- After the job was stopped, the lock was released (`post: lock released`).

## Step 4: case-only rename: PASS (observed), but the rename did NOT happen

Setup: src `report.txt`; dst `Report.txt`, same content. Both on `C:\aam-v2-spike\data`
(NTFS, same volume). Fresh dst for each run.

Commands:

```
rclone sync <src> <dst> --log-level INFO --log-file step4a.log          (4a: no flag)
rclone sync <src> <dst> --ignore-case --log-level INFO --log-file step4b.log   (4b)
```

| Run | dst before | dst after | exit |
|---|---|---|---|
| 4a, no flag | `Report.txt` | `Report.txt` | 0 |
| 4b, `--ignore-case` | `Report.txt` | `Report.txt` | 0 |

Log in both runs (trimmed):

```
INFO  : report.txt: Updated modification time in destination
INFO  : There was nothing to transfer
Checks: 1 / 1, 100%, Listed 2
```

Findings:
- On this Windows NTFS volume, rclone treated `report.txt` and `Report.txt` as the same
  file, with or without `--ignore-case`. Nothing was copied or deleted, and the stored
  name stayed `Report.txt`. There was no data loss in either run.
- So this test shows the case-only mismatch is not destructive here, but it does not
  show that a rename happens. Why rclone matched them without the flag (most likely a
  case-insensitive local backend on Windows) is **UNVERIFIED**. It was not tested on a
  case-sensitive target.
- The `--ignore-case` flag had no visible effect in this test.

## Step 5: exit codes: PASS (all three recorded)

| Case | Command (key args) | Exit | Key log text |
|---|---|---|---|
| 5a: 5 planned deletions, limit 1 | `sync <src> <dst> --max-delete 1` | **7** | `extra2.txt: Deleted`; `extra1/3/4/5.txt: Got fatal error on delete: --max-delete threshold reached`; `Cancelling sync due to fatal error: failed to delete 4 files` |
| 5b: nonexistent source | `sync C:\aam-v2-spike\data\does-not-exist <dst>` | **3** | `Failed to sync: directory not found` |
| 5c: no-change sync | `sync <src> <dst>` (identical) | **0** | `There was nothing to transfer` |

Findings:
- `--max-delete 1` lets exactly one deletion through, then cancels the whole sync and
  leaves 4 files in dst. Exit 7 is the observed value. That exit 7 means "fatal error" in
  rclone's exit table was not checked against the docs, so the label is **UNVERIFIED**.
- The safety limit works as a hard stop. The sync does not finish partially without
  reporting it.

## Step 6: stall signal (throttled copy, 40 s): PASS

Setup: one 200 MiB file (200 * 1024 * 1024 bytes, from `fsutil file createnew`).

Command:

```
rclone copy <src> <dst> --bwlimit 1M --use-json-log --stats 10s --log-level INFO --log-file step6_stall.json
```

Started as a process, stopped after 40 s (`Stop-Process -Force`). The process had exited.

Stats lines (one JSON `stats` object per interval):

```
2026-11-27T17:51:36 bytes=11530240 transfers=0 speed=1164629 elapsed=10.0
2026-11-27T17:51:46 bytes=22016000 transfers=0 speed=1102365 elapsed=20.0
2026-11-27T17:51:56 bytes=32501760 transfers=0 speed=1076786 elapsed=30.0
```

- Stats were written every 10 s, and `bytes` grew every interval. This supports a
  stall detector based on the `bytes` delta between stats lines.
- A line at the 40 s mark was not seen before the kill. Whether one would appear just
  before the kill is **UNVERIFIED**.
- The partial file at kill time was `big.bin.<hash>.partial`, 41,938,944 bytes. This
  matches the bandwidth limit (about 1.1 MiB/s).
- `stats` JSON field names: `bytes, checks, deletedDirs, deletes, elapsedTime, errors, eta, fatalError, listed, renames, retryError, serverSideCopies, serverSideCopyBytes, serverSideMoveBytes, serverSideMoves, speed, totalBytes, totalChecks, totalTransfers, transferring, transfers, transferTime, updatedDirs`.
- Stall-relevant fields: `bytes` (progress), `speed` (bytes/s), `transfers` / `totalTransfers` (completed files), `transferring` (in-flight files), `elapsedTime`, `fatalError`, `retryError`.
- Pause behaviour was not tested, as the step asked.

## Step 7: `rclone check --one-way --combined`: PASS

Setup: src `a.txt` (same), `b.txt` (different), `c.txt` (only in src). dst `a.txt`, `b.txt`
(different content), `extra.txt` (only in dst).

Command: `rclone check <src> <dst> --one-way --combined - --log-level INFO --log-file step7_check.log`

Output:

```
+ c.txt
* b.txt
= a.txt
exit: 1
NOTICE: Failed to check with 2 errors: last error was: 2 differences found
```

- Symbols observed: `=` (same), `*` (different), `+` (only in src).
- `extra.txt` (only in dst) was NOT reported under `--one-way`, so `-` was not exercised.
  The `-` and `!` symbols are **UNVERIFIED** here.
- Exit code 1 when differences exist.

---

## Summary table

| Step | Result | Key fact |
|---|---|---|
| 0 recon | PASS | Server 2016 build 14393, PS 5.1; Aam* running: BackupAgent, PrefectServer, Watchdog; rclone host reachable |
| 1 rclone | PASS | v1.76.0 runs on this build; zip SHA256 recorded, published checksum UNVERIFIED |
| 2 partial-suffix | PASS (yes) | `--partial-suffix` listed in `rclone help flags`, default `.partial` |
| 3 locked file | PASS | Exit 1; log: "being used by another process"; other files still copied |
| 4 case rename | PASS (observed) | No rename, no data loss with or without `--ignore-case`; rclone matched names |
| 5a max-delete | PASS | Exit 7; one delete, then cancelled; 4 files left |
| 5b missing source | PASS | Exit 3, "directory not found" |
| 5c no change | PASS | Exit 0 |
| 6 stall | PASS | Stats every 10 s; `bytes` grows each interval |
| 7 check | PASS | Symbols `=`, `*`, `+`; exit 1 on differences |

## Cleanup and state

- Deleted: `C:\aam-v2-spike\data` (all synthetic test data) and `C:\aam-v2-spike\dl` (zip staging).
- Kept: `C:\aam-v2-spike\bin\rclone.exe` (v1.76.0) and `C:\aam-v2-spike\logs\` (step3_locked.json, step4a.log, step4b.log, step5a.log, step5b.log, step5c.log, step6_stall.json, step7_check.log).
- No rclone processes left running. The lock job was removed.
- Services: unchanged (read-only checks only).
- Nothing in the local repo was edited except this file. Not committed.

## Open items (UNVERIFIED)

1. Published `SHA256SUMS` match for the rclone zip (hash recorded, not confirmed).
2. The literal Win32 "error 32" code in the locked-file log (only the message text was seen).
3. Why the case-only test did not change dst (likely a case-insensitive local backend on Windows).
4. Exit code 7 and 3 labels against rclone's documented exit table.
5. Whether a stats line is written at the moment of kill (step 6).
6. The `-` (only in dst) and `!` (error) symbols in `rclone check --combined`.
