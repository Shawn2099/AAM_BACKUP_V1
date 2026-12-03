# Review of GO_ARCHITECTURE_V3: flow, logic and UX

Reviewer: flow/logic/UX pass, 2026-11-27. Scope: every module spec (§15), the end-to-end flows (§6, §7, §9, §10) and the human events (§3), checked against v1 (`core/guards.py`, `core/cloud_sync.py`, `core/lan_sync.py`, `core/tool_runner.py`, `docs/ARCHITECTURE.md` §2-§5 and §10, `REF_V1_FEATURE_INVENTORY.md`).
Owner test applied to everything: CORRECT, ENOUGH (no more than needed), USEFUL to a non-technical firm, mostly AUTOMATED.
Markers: UNVERIFIED = I could not confirm from the docs available here; the M0/M3 spike must check it with `rclone help flags` and a real run on the pinned rclone version.

## 0. Owner decisions applied (from the coordinator, take precedence over the draft)

1. **Mail = Gmail SMTP** (`smtp.gmail.com:587`, STARTTLS, app password, DPAPI-stored) through go-mail. No Graph, no OAuth2, no M365 work. See F24.
2. **Dashboard TLS = one self-signed certificate** that the service generates itself on first start (SAN = server name + current IP). Users click "Advanced > Continue" once per browser. No CA, no `ca.cer`, no GPO, no Caddy, no renewal job. LAN only. See F23.
3. **Simplest possible user flow.** Every step of the draft that asks the user for more than "run the wizard, click through the browser warning once, click one button when a rare alert asks" is flagged below (F22, F24, F25, F41, F43).

---

## 1. Findings table

Severity: BLOCKER = wrong result, data loss or silent missed backup if built as written. MAJOR = wrong status/ordering/noise or a human step that should not exist. MINOR = polish, small gap or over-build.
"V3 §" = the section of `GO_ARCHITECTURE_V3.md` to change.

| ID | Module | Sev | Problem | Fix | V3 § |
|---|---|---|---|---|---|
| F01 | sched / store | BLOCKER | `LastSatisfied(job)` and index `runs_sched(job, scheduled_for)` are keyed by job only. `backup` is one job for two targets (cloud 18:00, nas 01:00). A later NAS row masks an earlier missed cloud occurrence (e.g. server off 00:00-12:00: NAS catch-up writes `scheduled_for=01:00`, so the cloud 18:00 occurrence of the day before is `<= last` and is never run and never marked MISSED). Silent missed backup. | Key everything by `(job, target)`: `LastSatisfied(ctx, job, target)`, index `runs(job, target, scheduled_for)`. Property test must run both targets together. | §5 Store, §6.3, §10.1 |
| F02 | sched / runner | BLOCKER | One occurrence produces up to 3 pass rows (next, current, previous FY), written one after the other by the runner. Pass 1 ends SUCCESS and satisfies the occurrence. A crash during pass 2 leaves pass 2 ABANDONED and pass 3 never created, so the tick sees `due == last` and runs nothing. With pass order "next, current" the **current FY is the one that is lost**. | An occurrence is satisfied only when every pass that `plan` expects for it has a non-ABANDONED row. Write all pass rows as QUEUED up front (same `scheduled_for`, one row per fy). Crash recovery then re-queues only the unfinished passes. | §6.2, §6.3 |
| F03 | rclone flags (NAS) | BLOCKER | `--ignore-case` is missing. v1 NAS leg used it. Source NTFS and the target (Windows/SMB share) are case-insensitive. A case-only rename on the source (`Report.xlsx` to `report.xlsx`) is seen by rclone as "new name + delete old name". On a case-insensitive target the copy overwrites the same file and the delete then removes it. The file is gone from the mirror and sits only in `_versions`. Data-loss path. (The GCS leg is case-sensitive and v1 did not use the flag there.) | Add `--ignore-case` to NAS `sync`, `copy`, `check` (daily, arrival, audit). UNVERIFIED: a Linux/ext4 NAS is case-sensitive; v1 accepted this, keep v1 behaviour and note it in `doctor`. Add a golden/integration test: case rename on source, mirror keeps the file. | §7.3 |
| F04 | sched | MAJOR | First tick after install: `LastSatisfied` is zero, so for every job the "latest occurrence" is in the past and all jobs fire at once: `backup cloud`, `backup nas`, `weekly_audit`, `weekly_report`, `monthly_report`. A cloud backup starts before any seed, the NAS run hits G5/NAS-09, an empty audit and two empty reports are mailed. | Floor `LastSatisfied` at `settings.installed_at` (and at `settings.schedule_changed_at`, see F35). Gate nightly backup and audit for a target until its seed has completed (F22). | §6.3, §10.1 |
| F05 | upgrade / store | MAJOR | Rollback contradicts itself. §6.4 and §10.1: "N+1 refuses a DB with `user_version` greater than it knows". §10.1/§10.3: "additive migrations, so the previous binary still runs on the new schema; `aam rollback` swaps `.prev` files". The previous binary sees a higher `user_version` and refuses to start, so rollback never works. The `config.toml` migration has the same trap (old binary refuses unknown keys of the new schema). | Store `min_reader_version` in `settings` (set by each migration, only raised by a non-additive one). A binary refuses only if `min_reader_version > its own version`. `aam rollback` also restores `config.toml.bak` if the config schema changed. Test: migrate N to N+1, start binary N. | §6.4, §10.1-10.3 |
| F06 | notify | MAJOR | "Incident closes on the next good run of the same target and FY". COPY_ONLY is in the good set, so the night after a G3 ACTION the next run (still COPY_ONLY, deletions still held) closes the incident and sends `[AAM RESOLVED]` while the cleanup is still waiting. Same for LOCKED_FILES with held deletions (F13). A false "all good" mail. | Close rules by incident kind: a G3/COPY_ONLY incident closes only on a SYNC-mode SUCCESS/NO_CHANGES; a BLOCKED incident on a run that passes the same guard; FAILED on any good run. Put the closing set in `status` as `ClosesIncident(kind, status, mode)`. | §7.5, §13.1 |
| F07 | rclone classifier | MAJOR | "exit 7 or the `--max-delete` stop = BLOCKED". rclone exit 7 means ANY fatal error (account suspended, auth/permission fatal, quota) and `--max-delete` is only one cause. A fatal GCS 403 would become BLOCKED, never retried, with a "click to allow cleanup" mail that fixes nothing. v1 detected the backstop from the log text (`cloud_sync.max_delete_reached`). | Exit 7 + log line "max delete" (match v1 `max_delete_reached`) = BLOCKED `AAM-DEL-03`. Exit 7 without it = FAILED with the transport/auth classifier. Add both to the golden-log tests. | §6.5 |
| F08 | rclone flags | MAJOR | `--log-level INFO` (v1 used it) is missing. rclone's default level is NOTICE. The "Copied (new)/(replaced existing)" lines that feed `copied.txt` (NAS arrival hash check, §7.4) are INFO, so the file is empty and the check is silently skipped (false green). Dry-run delete lines (G3 `planned`) are logged as NOTICE; UNVERIFIED whether the `--backup-dir` move variant is also NOTICE. | Pass `--log-level INFO` on sync/copy/dry-run/check, keep `--stats-log-level NOTICE`. Treat "0 delete lines but dry-run summary says deletes" or an empty copied list with transfers>0 as a measurement failure (fail closed). | §6.2 plan, §7.3, §7.4 |
| F09 | verify | MAJOR | LOCKED_FILES flow is broken in `verify`. A locked file is not transferred, so the daily check reports it missing/different with a source mtime older than `sync_started_at`; AF-12 does not excuse it, so the night ends VERIFY_FAILED (category action), overriding the amber LOCKED_FILES. Precedence between PARTIAL/LOCKED_FILES and VERIFY_FAILED is also unspecified. | Verify input excludes `Result.Locked` paths (they are reported as "open files" not failures). Run `verify` only for SUCCESS, NO_CHANGES, LOCKED_FILES; skip for PARTIAL (v1: skipped on time limit), COPY_ONLY runs one-way as now. State the precedence table in §6.2. | §6.2 verify, §7.4 |
| F10 | rclone Tool | MAJOR | Stall detector "no stats line for 30 min" never fires: rclone prints a stats line every `--stats` interval even when nothing moves, so a hung SMB/GCS transfer keeps the queue blocked until the hard deadline (max_hours + 30 min). Also `lsjson`, `size`, `--dry-run`, `check` have no stated timeout; a hung UNC read is not covered by `--timeout` (network backends only). | Stall = stats `bytes`, `transfers`, `checks`, `deletes` all unchanged for `stall_minutes`. Fixed per-step wall timeouts as constants: lsjson 5 min, size 60 min, dry-run 60 min, check = remaining budget. v1 `tool_runner` watched log/byte progress, not line arrival. | §6.5 stall, §6.2 |
| F11 | plan / runner | MAJOR | Pass order is "next FY, current, previous". v1 ran the configured (live) FY first. If the next-FY pass is slow, hits the time limit or crashes (F02), the live FY waits or is skipped. Also `max_hours` is passed per rclone call, so a 3-pass night can run 3 x max_hours (18 h for cloud) and push NAS and audit later; v1 shared one budget per leg from the scheduled start. | Order: current, previous, next. One deadline per occurrence: `remaining = start + max_hours - now` becomes each pass's `--max-duration`; a pass with no time left ends MISSED for that FY (v1 R10). `Validate` warns when `schedule + max_hours` windows overlap (v1 `schedule_problems`). | §6.2 note, §6.3, §7.1 |
| F12 | NAS versions | MAJOR | `--backup-dir <parent>/_versions/<YYYY-MM-DD_HHmm>` has no FY part. Passes of two FYs have the same relative paths (`Clients/ABC/ledger.xlsx`) and two passes starting in the same minute collide; an older version is overwritten. v1 used `<stamp>_<FY>`. | `_versions/<YYYY-MM-DD_HHmm>_<FY>` (whole_drive: `_versions/<stamp>`). Purge walks the `_versions` children only. | §7.3 |
| F13 | audit | MAJOR | `--one-way` is used only after COPY_ONLY. rclone `sync` deletes nothing when the run had any error, so a LOCKED_FILES or PARTIAL night also holds deletions. The Sunday full both-ways check then lists destination-only files and returns VERIFICATION_FAILED, a human-visible false alarm. | `--one-way` (or classify dest-only files as PENDING) when the target's last run is COPY_ONLY, LOCKED_FILES or PARTIAL. State "deletes held" in `runs.detail_json` and read that flag instead of the status. | §7.4 |
| F14 | NAS Finish / audit | MAJOR | "Shut down only if we woke it" loses its meaning across runs. (a) Transport FAILED leaves the NAS up (we woke it). The retry 30 min later or the next night finds it already awake, so `only_if_woken` is false and the NAS is never shut down again (stays on all day, forever if the owner does not notice). (b) "Shutdown once after the last pass, only if every pass was good" does not say what happens when a pass is retried as a separate row. | Persist `nas_woken_by_us` (settings, with timestamp) when WoL succeeded; clear it only after a verified shutdown or when the NAS is seen down. Shutdown criterion: all passes of the **occurrence** (original + retry rows with same `scheduled_for`) are good. The weekly audit uses the same flag. | §6.2 post, §7.4 |
| F15 | notify / alert noise | MAJOR | Noise on self-healing events. (a) A transport FAILED mails immediately, the retry succeeds 30 min later: two mails (FAILED + RESOLVED) for a blip. (b) Windows Update reboot at night: ABANDONED mail at boot, then automatic re-run, then RESOLVED. (c) Server off at 18:00: MISSED mail, then catch-up succeeds. v1 had the same noise; the owner test says a human is needed only when absolutely required. | Deferred terminal mail: while an automatic follow-up is queued (`retry`, `retry_after_crash`, catch-up of the same occurrence), record the event but do not send. Send only if the follow-up ends non-good, is not started within `retry_after + 2 h`, or the crash-loop guard trips. No RESOLVED is sent for an incident that never mailed. | §6.2, §6.3, §7.5, §9.1 |
| F16 | watchdog / upgrade | MAJOR | Watchdog rule 1 starts any STOPPED auto-start service. During `aam drain`, installer stop, binary swap or uninstall the 10-minute task can start the service half-way (mix of old/new files, or a DB migration while the installer copies). | A `run\maintenance.flag` (created by `drain`, `install --upgrade`, `uninstall`; removed by a successful start or after 2 h) makes the watchdog do nothing. Same flag stops the tick from enqueuing. | §7.6, §10.3 |
| F17 | G3 / measure | MAJOR | `rclone size --json` and `rclone sync --dry-run` on a destination prefix that does not exist yet (first night of each new FY, next-FY pass at 12-31, whole new target) can return "directory not found" (exit 3) on object stores. UNVERIFIED for the pinned version. As written, "cannot measure = FAILED AAM-DEL-02" would fail the first run of every FY, a human event. | If the destination measurement returns exit 3 / "directory not found" **and** the parent marker verified in G5, count = 0. Any other error stays fail-closed. Add a fakerclone scenario and the spike. | §6.2 guards, §7.2 |
| F18 | seed / runner / queue | MAJOR | (a) A multi-day seed holds the single heavy worker, so the NAS backup (the fast-restore copy) and the audit do not run for days. (b) Each night the tick enqueues cloud + NAS rows behind the seed (`LastSatisfied` counts QUEUED), so N stale occurrences pile up and run back-to-back at the end. (c) An interrupted seed needs a human click "Resume seed". (d) QUEUED rows swept after a restart become ABANDONED and count toward the "abandoned twice" crash-loop guard though they never ran. | (a) Seed runs in sessions of `seed_session_hours` (default 10, `--max-duration`); a session that ends with files left is status SEED_PARTIAL (attention, no mail) and the runner auto-enqueues the next session at the back of the FIFO, so nightly jobs interleave; the last session writes the baseline (`target_id`) and sends the completion mail. (b) Enqueue coalesces: a new occurrence supersedes a still-QUEUED row of the same `(job, target)` (old row becomes MISSED, note "superseded"). (c) Seed auto-resumes after a crash (no click). (d) QUEUED rows are deleted/superseded by the sweep, only RUNNING rows count as ABANDONED. | §6.1, §6.3, §9.1 seed row, §16 M6 |
| F19 | clock | MAJOR | Clock sanity only detects "behind". A forward jump (dead CMOS battery, VM host sync) is accepted: wrong FY pass set, early next-FY activation. `maintenance` (FY activation, source folder creation, 06:00) does not go through `prepare`, so even the behind check is skipped there. v1 CL7 compared with Google time. | Common `clock.Check()` used by `prepare` and `maintenance`: compare with the `Date` header of an HTTPS HEAD to `storage.googleapis.com` (no new dependency), skew > 10 min = FAILED `AAM-CLK-03`, no FY action; plus the existing behind check. If offline, fall back to behind-check only and say so in the run detail. | §6.2 prepare, §9.1 clock row |
| F20 | decisions | MAJOR | `allow_deletes` is valid only while `planned <= expected` (exact count at mail time). People keep reorganising after a mass delete, so the next dry-run shows 330 vs expected 312, the guard falls back to COPY_ONLY and sends a new ACTION mail: the human must click again. Loop of human events. | At click time show the current planned count N from the newest dry-run; grant `max-delete = N + max(20, 20 %)` (config `guards.decision_tolerance_percent`, default 20, v1 had `approvals.tolerance_percent`). TTL 36 h instead of 24 h (a daily run that slips behind the queue must still see it). Offer "Allow cleanup and run now" as one button. | §7.2 decisions, §8 guards |
| F21 | rclone flags | MAJOR | v1 flags dropped without a reason: `--gcs-no-check-bucket` (a key with object-only rights fails at first upload when rclone checks/creates the bucket; UNVERIFIED which role v2 will create), `--fast-list` (GCS listings), `--cutoff-mode SOFT` (without it `--max-duration` is HARD and aborts in-flight uploads, wasting the partial transfer each night), `--check-first`, `--delete-after` (NAS: copy before deleting; a crash never leaves "deleted but not copied"), `--skip-links` (junctions/reparse points on a whole-drive source), `--gcs-storage-class`, `--buffer-size`, `--error-on-no-transfer` (without it exit 9 never happens, so the "exit 9" row in §6.5 is dead; NO_CHANGES must come from stats only). | Write one table "flag per command" in §7.3 listing every v1 flag kept and why any is dropped. Default to v1 parity; drop only with a test. | §6.5, §7.3 |
| F22 | first run / seed | MAJOR | UX: setup offers "Start first upload now (seed)" and, per the UX doc, "start tonight". "Tonight" runs a normal nightly with `max_hours` 6, so the first nights end PARTIAL (attention mail every night for days), and without a marker G5 gives BLOCKED `AAM-NAS-09` (a human click on the first night). Two code paths for the same thing. | One path: the wizard always starts the seed (F18 sessions). Nightly jobs of a target stay off until its seed is complete. `seed` writes the first marker for an empty target. Auto-init rule for the exceptions: no baseline AND empty target AND no marker = write marker (never when a baseline exists). Progress is INFO, not ATTENTION. | §3, §7.2 G5, §16 M6 |
| F23 | web / setup (owner decision 2) | MAJOR | Draft builds a local CA (10 y), server cert (2 y), exports `ca.cer`, asks about GPO, renews the cert in `maintenance` (§12, D6, §18 Q2, M5). Contradicts the owner decision and is over-built. | Replace with: on first start, if `tls\server.pem/key` is missing, generate one ECDSA P-256 self-signed cert, valid 10 years (UNVERIFIED whether any browser caps a click-through exception; if one does, use <= 825 days and regenerate by `maintenance` only when SAN or expiry changes). SAN = machine name + current IPv4. Private key ACL = service account + SYSTEM. Regenerate only if the SAN set changes; a new cert shows the browser warning again, so `doctor` tells the user to give the server a fixed IP / DHCP reservation. Mail links use the machine name (`https://SERVER:8443`) when it resolves on the LAN, otherwise the IP. Delete: CA, `ca.cer`, renewal job, GPO open question. The wizard's last screen shows the URL and one line: "Your browser will warn once. Click Advanced, then Continue." | D6, §12 Dashboard, §16 M5/M7, §18 Q2 |
| F24 | notify / setup (owner decision 1) | MAJOR | Draft still carries M365/Graph seams, Q8, "M365 SMTP deprecation" rows and a generic `smtp_host`. Gmail specifics are missing. | Wizard pre-fills `smtp.gmail.com`, 587, STARTTLS; the user types only the Gmail address and the app password. Rules: `sender` is forced equal to `smtp_username` (Gmail rewrites other senders); `set-secret` strips spaces from the 16-char app password; reply 535 5.7.8 (revoked or changed password) is permanent: store FAILED, banner "mail is not working: create a new app password", Event Log 2100. The app-password step needs 2-step verification on the Gmail account, so the wizard links one 3-line help page. Recommend the alert recipient be a different address from the sender (UNVERIFIED: whether Gmail notifies a phone for mail sent to itself). Remove D10 M365 note, §13 M365 row and §18 Q8. Gmail limits (about 500 mails/day, 25 MB) are far above our use; `attach_max_kb` 5120 stays. | D10, §7.5 transport, §8 notifications, §13, §18 |
| F25 | restore | MAJOR | UX: the only restore path is `aam restore` on a command line. Restore is the moment a non-technical firm most needs help, and "Restore" is also the proof of the whole product. v1 had a .bat but the v1 operator was the developer. | Minimum, no new UI: (a) NAS restore needs no tool: the mirror and `_versions\<stamp>_<FY>` are normal folders; the dashboard "Restore" page says exactly that, with the UNC paths. (b) For GCS add a Start-menu shortcut "Restore from cloud" that runs `aam restore` interactively (numbered prompts: FY, folder, destination default `C:\Restored\<stamp>`, never overwrite). Keep the guided web UI deferred. | §3 Restore row, §13 |
| F26 | classifier | MINOR | `exit 3 (directory not found)` is grouped with 4/5 as PARTIAL. Exit 3 on sync means the source directory is missing, a real failure (v1 CS3: only 4/5 = PARTIAL). Also the table has no stated order. | Exit 3 = FAILED (`AAM-SRC-01`). State "first matching row wins; the locked-files row is tested before the exit-code rows for exit 1, 2, 5, 6" (UNVERIFIED which exit code a locked source file yields). | §6.5 |
| F27 | decisions | MINOR | "Decision restored to open if the run ends FAILED before any rclone write": how "before any write" is known is undefined (stats may be missing). After a partial delete the re-run sees the shrunk count, may go COPY_ONLY and mail again. | A decision stays bound to the occurrence (`scheduled_for`): the transport retry of the same occurrence may use it; it is USED only when the occurrence ends non-transport-FAILED. | §7.2 decisions |
| F28 | watchdog overdue | MINOR | Stale alert has no suppression when the target already has an open FAILED/BLOCKED incident (v1 C6 skipped it). The same fault mails twice with two keys. | Rule 3: skip while any open incident exists for the target. | §7.6 rule 3 |
| F29 | notify cadence | MINOR | COPY_ONLY ACTION repeats every `repeat_hours` 12: two mails a day while the owner deliberately ignores it ("ignoring is safe"). Alert fatigue trains people to ignore the real ones. | Per-kind repeat: first mail now, then reminders at 1, 3 and 7 days, then weekly (v1 `reminder_days` [1,2,4,7]). CRITICAL stays at 12 h. | §7.5, §8 |
| F30 | NAS partial files | MINOR | `--partial-suffix .aam-partial` plus a full-tree sweep each night: UNVERIFIED flag availability/semantics at the pinned version, and the sweep is a full SMB listing. A plain `sync` already deletes leftover temp names (they are destination-only); only `copy` (COPY_ONLY) and `_versions` need care. | Keep rclone's default suffix, no sweep. The first night the leftovers are deleted by sync and kept in `_versions` (purged at 90 days). If M3 shows junk is large, add the sweep for COPY_ONLY only. | §6.2 prepare, §7.3, §9.1 |
| F31 | GCS env | MINOR | Remote `:gcs:bucket/prefix` (connection string) is configured by `RCLONE_GCS_*` env vars, not `RCLONE_CONFIG_<NAME>_*` (that form belongs to a named remote). UNVERIFIED. | Either use a named remote `aam_gcs` with `RCLONE_CONFIG_AAM_GCS_*` or `RCLONE_GCS_*`; pick one in M0 and test on the real binary. | §5 Target.Remote/Env |
| F32 | faults | MINOR | Guard fault codes are `AAM-NAS-07/08/09/10`; the same guards now protect GCS, so a cloud mail says "NAS". | Rename to `AAM-DST-xx` (map old codes in the traceability doc). | §7.2 |
| F33 | FY retirement | MINOR | `old_year_until` default 04-30: after it the previous FY is not backed up any more and nothing says so. Accounting firms edit last year's files for months (audits, revised returns). v1 had no previous-FY pass at all, so this is better than v1 but still a silent gap. | Default `old_year_until = "03-31"` of the next calendar year (previous FY stays about 12 months). In the weekly audit, check retired FY folders one-way by mtime only (cheap listing) and raise one WARNING "FY25-26 changed after it stopped being backed up; reopen?" (UNVERIFIED need; the owner chooses the default, §18 Q4). | §7.1, §8, §18 Q4 |
| F34 | maintenance / FY | MINOR | Creating `FYxx-yy` + `README_FY.txt` in the source needs write rights on the source parent, but §12 gives the service account read rights only. And a missing current-FY source folder on April 1 (staff did not create it, activation failed) gives FAILED `AAM-SRC-01` + mail for a harmless condition. | Setup grants Modify on the source **parent folder only** (create-folder), or drop auto-creation: a pass whose FY folder does not exist is SKIPPED with an INFO line when the parent exists; a missing parent stays FAILED. Create the current FY folder in `plan` if it is exactly the date-derived FY. | §7.1, §12 |
| F35 | sched / config | MINOR | Changing a schedule in settings (18:00 to 17:00 at 17:30) makes "latest occurrence" = 17:00 today > last, so a run starts right after saving. | Settings save writes `schedule_changed_at`; occurrences earlier than it are treated as satisfied. | §6.3 |
| F36 | startup | MINOR | Boot catch-up may run before DNS/NAS/network are ready: transport FAILED, a mail, a retry. | Service start type Automatic (Delayed Start); tick waits 3 min after service start before enqueuing; `prepare` retries connectivity 3 times 30 s. | §6.4, §12 |
| F37 | upgrade | MINOR | `aam drain --timeout 6h` makes the person running the installer wait up to 6 hours. | Installer: if a job runs, show "A backup is running until about HH:MM. [Wait] [Install now: it restarts automatically]". "Install now" is safe (crash recovery); the interrupted run goes through `retry_after_crash` and must not count toward the crash-loop guard (reason `upgrade`). | §10.3 |
| F38 | notify (who watches) | MINOR | With Gmail broken (revoked app password) or the whole server off, no mail leaves and nobody looks at the dashboard or Event Log. | Onboarding sentence: "If you do not receive Monday's weekly report, call us." Recommend `healthcheck_url` on for managed clients (§18 Q7). Weekly report carries "mail OK" because it arrived. | §7.5, §18 Q7 |
| F39 | web | MINOR | Pages refresh with `<meta refresh>`; a settings or login page that refreshes loses what the user typed. | Refresh only on `/status` and `/runs/{id}` (running). Never on forms. | §4 web, D6 |
| F40 | weekly audit | MINOR | Audit pass set is not stated (v1: next FY first, then configured FY, one wake per leg). `weekly sun 10:00` with 8 h can reach 18:00 and delay the cloud backup (single worker). | State passes = current + next + previous that are active, one NAS wake per audit. Default audit time 06:00 Sunday (done by evening) or accept the delay. | §6.1, §7.4 |
| F41 | setup wizard | MINOR | Owner wants the simplest user flow. The draft asks for MAC, broadcast, two passwords, SMTP host/port/security, firm of keys. | Auto-fill: MAC via ARP (`SendARP`) after pinging the NAS IP, broadcast from the NIC mask, SMTP preset (F24), `public_url` from the machine name. Ask for **one dashboard password**; the second (viewer) password is optional and off by default (it is an advanced screen). Probe shutdown rights; if the NAS is not Windows, set `shutdown.after_backup=false` automatically and say so. | §3 first-time row, §8, §16 M7 |
| F42 | NAS shutdown noise | MINOR | A NAS that cannot be shut down remotely (non-Windows) produces a WARNING "not verified" mail every night. | After 3 consecutive nights of the same shutdown failure, mail once, then show only on the dashboard (INFO). | §6.2 post, §7.5 |
| F43 | decisions | MINOR | Three decision kinds shown as three different buttons (`init_target`, `accept_destination`, `allow_deletes`) make the user think about the guard. | UI: two buttons only, "Trust this destination" (`init_target` + `accept_destination`, same effect: record marker id) and "Allow cleanup". Keep the table kinds. | §3, §7.2 decisions |
| F44 | over-built | MINOR | See §4 list (items to cut or shrink). | See §4. | various |

Counts: BLOCKER 3, MAJOR 22, MINOR 19 (44 findings).

---

## 2. Corrected flows

### 2.1 Scheduler and occurrences (F01, F02, F04, F35, F36)

```text
tick every 60 s  (skipped for 3 min after service start; skipped while run\maintenance.flag exists)
  heartbeat
  for each job spec J and target T (T = "" for report/maintenance):
     due   := LatestOccurrence(spec, now)
     floor := max(settings.installed_at, settings.schedule_changed_at)
     last  := store.LastSatisfied(J, T)  or floor            // occurrence-level, see below
     if due <= max(last, floor): continue
     passes := plan.Passes(config, due.date, db)             // empty for non-backup jobs
     older  := occurrences in (last, due)
     if older not empty: write ONE MISSED row (job, target, scheduled_for=oldest, note=count)
     if a QUEUED row exists for (J,T): mark it MISSED("superseded"); 
     write one QUEUED row per pass (same scheduled_for, one fy per row) in one transaction
     enqueue
  occurrence (J,T,scheduled_for) is satisfied when every expected pass has a non-ABANDONED row
```

Crash recovery: RUNNING rows of a dead boot become ABANDONED (the only rows that count toward the crash-loop guard); QUEUED rows of a dead boot are re-evaluated by the next tick (no ABANDONED, no mail). The unfinished passes get `trigger=retry_after_crash`. A second ABANDONED for the same (occurrence, fy) = no third run, CRITICAL.

### 2.2 Nightly backup job, one target (cloud and NAS) (F07-F12, F14-F17, F21)

```text
job start (heavy worker, flock backup.lock)
  deadline := scheduled_for (or start for manual) + max_hours        // one budget for all passes
  passes   := current, previous (if active), next (if active)          // live FY first
  for each pass p (continue after a failed pass):
    prepare : clock.Check() (behind + forward), rclone version = pinned, runtime disk >= 1 GB,
              Target.Prepare (NAS: WoL if needed, persist nas_woken_by_us, 445 poll, SMB connect,
              1219 once), connectivity retry 3 x 30 s, lsjson --max-depth 1 root (timeout 5 min)
    guards  : G1 (walk), G4 (marker id vs baseline; NAS host not local), G5 (marker),
              destination count via rclone size --json (exit 3 + marker OK = 0)      -> Decide
    plan    : rclone sync --dry-run --log-level INFO  (planned deletes/bytes; empty delete lines with
              non-empty summary = measurement failure)
              NAS: FreeBytes >= planned bytes + min_free_gb
              G3: planned <= allowance -> SYNC (--max-delete allowance)
                  valid decision for this occurrence -> SYNC (--max-delete N)
                  else -> COPY_ONLY (rclone copy), baseline not updated, ACTION mail (deferred rules F15/F29)
    transfer: tx{ consume decision, phase=transfer, sync_started_at }; run rclone with
              --log-level INFO --stats 1m --stats-log-level NOTICE --max-duration <remaining> --cutoff-mode SOFT
              [+ v1 flags per §7.3 table]; NAS also --ignore-case --delete-after --backup-dir
              <root>/_versions/<stamp>_<FY>; stall = no progress counters for stall_minutes
    classify (first match): max-delete log line -> BLOCKED | locked-only errors -> LOCKED_FILES |
              exit 0 + clean -> SUCCESS/NO_CHANGES | 4,5 or errors -> PARTIAL | 10 -> PARTIAL(time) |
              3, 1, 2, 6, 7 (no max-delete line), 8, spawn, stall -> FAILED (+transport class)
    verify  : only SUCCESS, NO_CHANGES, LOCKED_FILES; excludes Locked paths; AF-12; COPY_ONLY one-way
    post    : _versions purge; baseline (SYNC + verified only); close incidents by ClosesIncident
  after last pass: NAS shutdown if all passes of the OCCURRENCE (incl. retry rows) are good
                   and nas_woken_by_us; verify 445 closed; clear flag; failure = INFO after 3 nights
  FAILED with transport fault -> queue ONE retry row (same scheduled_for) after retry_after;
                   terminal mail is deferred until the retry ends (F15)
```

### 2.3 FY passes (F11, F33, F34)

`plan.Passes(date)`: current always; previous while `today <= old_year_until` or no good previous-FY row after the cut-off day; next from `overlap_activate_on` to 03-31. A pass whose FY source folder does not exist: SKIPPED + INFO if the parent exists, FAILED only if the parent is missing; the current FY folder is created in `plan`. The marker stays at the target root.

### 2.4 Seed and first run (F18, F22, F04)

```text
wizard -> doctor green -> write marker on empty targets -> enqueue seed(cloud) and seed(nas)
seed session: rclone copy, --bwlimit timetable, --max-duration seed_session_hours, --cutoff-mode SOFT
  ended with files left -> SEED_PARTIAL (INFO), auto-enqueue next session at the back of the queue
  ended complete        -> baseline written (target_id), seed flag set, "Initial backup complete" mail,
                           nightly jobs of that target switch on
seed interrupted by crash/reboot -> auto re-enqueued (no click)
nightly jobs of a target without a completed seed: not enqueued
```

### 2.5 Alerts (F06, F15, F28, F29)

Event is recorded at once; the mail is sent immediately for CRITICAL/ACTION that have no automatic follow-up. If an automatic follow-up exists (retry, re-run after crash, catch-up) the mail waits for its outcome. RESOLVED only for an incident that was mailed, and per incident kind (`ClosesIncident`). Overdue is skipped while the target has an open incident. COPY_ONLY/ACTION reminders at 1, 3, 7 days then weekly.

### 2.6 Upgrade and rollback (F05, F16, F37)

`aam install --upgrade`: create `maintenance.flag`; if a job runs ask "wait / install now"; stop service; keep `*.prev` and `aam.db` copy; swap; migrate (`min_reader_version` stays); `doctor --quick`; start; remove flag. `aam rollback`: flag, stop, restore `*.prev` (and `config.toml.bak` if the schema changed), start, remove flag.

### 2.7 Weekly audit (F13, F14, F40)

Passes = active current, previous, next; one NAS wake for all passes; shutdown only when `nas_woken_by_us`; `--one-way` when the target's last run held deletions (COPY_ONLY, LOCKED_FILES, PARTIAL).

---

## 3. Human-required events (revised)

"Asked" = the user must act. JUSTIFIED = only a person knows. AUTOMATE = removed or reduced by the fix named.

| # | Event | Asked today (draft) | Verdict | Revised behaviour |
|---|---|---|---|---|
| H1 | First-time setup | Wizard with many fields, CA/GPO question, two passwords | JUSTIFIED but shrink | Fields: source folder, GCS key file + bucket, NAS address/share/user/password, Gmail address + app password, recipients, one password. MAC, broadcast, SMTP host/port, URL are auto (F41, F24). One browser warning click (F23). Ends with `doctor` and seed starts by itself (F22). |
| H2 | "Start tonight" vs "now" choice | Choice offered | AUTOMATE | Removed (F22). |
| H3 | G1 source looks empty | Email + one click | JUSTIFIED | Same. Auto-clears when files return. |
| H4 | G3 over limit | Email + one click, repeated if numbers drift, mail every 12 h | JUSTIFIED, fix loop | Tolerance + 36 h TTL + "allow and run now"; reminders at 1/3/7 d (F20, F27, F29). Ignoring stays safe. |
| H5 | G4 destination changed | One click | JUSTIFIED | Button "Trust this destination" (F43). |
| H6 | G5 marker missing, populated target | One click after checking NAS | JUSTIFIED | Same button. Empty target with no baseline is auto-initialised (F22). |
| H7 | First-ever G5 NAS-09 on empty target | Click | AUTOMATE | Auto-init only when no baseline exists (F22). |
| H8 | Resume interrupted seed | Click "Resume seed" | AUTOMATE | Auto-resume (F18). |
| H9 | Failure that cannot self-heal | Mail with fault code + steps, "Run now" click | JUSTIFIED | Transient blips, reboots and catch-up no longer mail (F15). Mail only after the automatic follow-up failed. |
| H10 | `[AAM RESOLVED]` | Automatic | OK | Only for incidents that were mailed; correct close rules (F06). |
| H11 | FY activation / retirement | Automatic | OK | Folder creation needs source-parent write right in setup (F34). |
| H12 | Restore | CLI only | JUSTIFIED (a person chooses) but make usable | NAS = Explorer copy, cloud = Start-menu shortcut with prompts (F25). |
| H13 | Browser certificate warning | CA import or GPO | AUTOMATE (decision 2) | One "Advanced, Continue" per browser (F23). |
| H14 | Gmail app password revoked | Not described | JUSTIFIED | Banner + Event Log; user creates a new app password via `set-secret` or the settings page (F24). |
| H15 | Upgrade | Wait up to 6 h | AUTOMATE | "Install now" restarts and resumes by itself (F37). |
| H16 | NAS shutdown not possible (non-Windows) | Nightly warning | AUTOMATE | Auto-disable at setup, or mail once after 3 nights (F41, F42). |
| H17 | Clock wrong | Not described | JUSTIFIED | CRITICAL once; fix the server clock (F19). |
| H18 | "Reopen retired FY" warning | Not in draft | JUSTIFIED, rare | One WARNING when an old FY changes (F33). |

Never human (confirmed): retries, WoL, catch-up, crash re-run, NAS shutdown, `_versions` purge, FY activation, report sending, log retention, service restart.

---

## 4. Over-built list (cut or shrink)

1. Local CA + server cert + renewal job + `ca.cer` export (F23): one self-signed cert.
2. Login lockout notice mail after 20 failures per hour: the per-IP limiter is enough on a LAN.
3. `.aam-partial` suffix + nightly full-tree sweep (F30).
4. Separate button per decision kind (F43).
5. Viewer password as a mandatory first-run field (F41).
6. `config_changes` diff rows plus `config.toml.bak.N` plus `config.toml.bak`: keep the last 10 backups, drop the diff table unless the owner wants audit history (v1 had it; baseline does not require it).
7. 15 CLI verbs (§13): keep `install, uninstall, doctor, seed, run, decide, restore, set-secret, set-password, watchdog, support-bundle`; `drain`, `rollback`, `config check`, `mail-test`, `version` can be flags of `install --upgrade`, `doctor` and `--version`.
8. M365/Graph seam text, Q8 (owner decision 1).
9. PDF (maroto) stays only because the baseline requires it; confirm Q1 before M7.

## 5. UNVERIFIED items (to check in the M0/M3 spikes)

- Exit code rclone gives for a locked source file (2, 5 or 6) (F26).
- `rclone size`/`--dry-run` on a missing GCS prefix returns exit 3 (F17).
- Log level of dry-run delete/move lines with `--backup-dir` (F08).
- `--partial-suffix` availability at the pinned version (F30).
- `RCLONE_GCS_*` vs `RCLONE_CONFIG_<NAME>_*` for a `:gcs:` connection string (F31).
- Whether `--gcs-no-check-bucket` is needed for the role the installer documents (F21).
- Browser acceptance limits for a 10-year self-signed cert after a manual exception (F23).
- Gmail: app passwords require 2-step verification, may be disabled by a Workspace admin, and phone notification for mail to self (F24).
- rclone `--ignore-case` on a case-sensitive NAS (F03).
