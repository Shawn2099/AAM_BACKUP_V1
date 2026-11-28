# ERRATA_RESOLUTIONS - decisions on spec-writer flags

Rule: data safety wins, no new features. `03` is edited in place (tagged `[ER-nn]`); module specs follow 03 where they differ
(spec owners reconcile; the "Files" column lists what to change). Status: RESOLVED, or OWNER-CONFIRM (plan follows the decision until the owner answers).

| ID | Decision | Files to edit | Status |
|---|---|---|---|
| ER-01 (EC-GRD-1) | `--max-delete N = allowance + moves` (cloud) / `allowance` (NAS); with a decision: `remaining_cap + moves` (cloud) / `remaining_cap` (NAS). The real command can never delete more real files than G3 allowed. 03 s18.6 steps 6-7 edited; supersedes the "expected + allowance" wording of E-12(b) and 04 s29 E-01/E-02. (R3: 04 s18.6 mirror, s29 E-01/E-02 and 07 LIVE-32 now say this; 09_guard ~253-258 must match.) | 03 s18.6 (done), 04 (done R3), 07 (done R3), 09_guard s6.4 (spec owner), 10_rclone row 6 | DECIDED 2026-11-28 (OWNER_DECISIONS #1; experiments T-ER01) |
| ER-02 | Every CLI verb except `version` needs elevation (Root ACL is Administrators/SYSTEM only); not elevated = exit 3. Start-menu restore shortcut runs elevated (G-20). (R3: 03 s15 verb table now carries the elevation column; `aam run` exit 1 "already queued".) | 03 s15 (done, general note), 22_cli, 23_restore, 24_support | RESOLVED |
| ER-03 | Reader-version refusal = exit 6 (Event Log 1901); exit 5 stays "config invalid"; (R3) database unrecoverable after failed auto-restore = exit 7 (Event Log 1902), never 5 or 6. | 03 s3.8, s15 (done), 22_cli, 26_app | RESOLVED |
| ER-04 | New classifier row 11a: exit 1/6 whose transport fault is a fatal class (CLD-03..07, NAS-03, DST-11) = FAILED, never PARTIAL, no retry. | 03 s5 (done), 10_rclone classifier, 11_cloud, 12_nas | RESOLVED |
| ER-05 | Row 14 marker write passes `--gcs-no-check-bucket` for gcs (spec 10 PROPOSED-ADD accepted; SPK-12 verifies). One function `MarkerPath(kind, root)` builds the path: `/` for gcs, `\` for the NAS path. | 03 s13.2 row 14 (done), 10_rclone s15 Q1 (closed), 12_nas | RESOLVED |
| ER-06 | Config save order: write the `config_changes` DB row first, then atomic rename; if the rename fails append a second row `rename_failed`. History may show an unapplied change, never hide an applied one. | 01_config (save), 02_store | RESOLVED |
| ER-07 | `weekly_audit` is one job row per enabled target (cloud, then nas); jobs key `weekly_audit:<target>` (G-12). | 03 s18.2 (done), s18.11, 08_sched_tick job table | RESOLVED |
| ER-08 | TARGET-guard incident keys use fy `-` (target-wide). | 03 s7.2, s7.3 (done), 09_guard, 14_notify | RESOLVED |
| ER-09 | Decision effects (retire, extend, adopt, allow) are applied by one L3 function `runner.ApplyDecision`; web and CLI call it; store only inserts. | 03 s3.3 (done), 02_store, 07_runner, 17_web, 22_cli | RESOLVED |
| ER-10 | Closed incidents, terminal decisions, `config_changes` purged after `RetentionDays`; open ones never. Incidents get a `job` column (run_failed with empty target). | 03 s3.4, s9 (done), 02_store, 14_notify | RESOLVED |
| ER-11 | Tick skips when `due <=` last scheduled row; light jobs write no MISSED rows (gap rule only backup, weekly_audit); FY deadline actions run only when the clock is OK, or UNVERIFIED and plausible (EC-CLK-1 DECIDED 2026-11-28: SKEWED, and UNVERIFIED that fails the plausibility check, give none; folder creation may also run on UNVERIFIED). | 03 s18.2, s18.7 (done), 08_sched_tick, 05_fy | RESOLVED |
| ER-12 | `deletes_held` true for everything except SYNC + SUCCESS + 0 errors; audit incident closes per audit occurrence (FAILED > INCOMPLETE > close); audit Finish shuts the NAS if `shutdown_after_backup` and `nas_woken_by_us`; `StepLimitCheck = max(remaining, StepLimitCheckMin=10 min)` capped at `deadline_at + HardKillGrace`. | 03 s3.6, s9, s7.3 (done), 13_verify, 07_runner, 12_nas | RESOLVED |
| ER-13 | `extend_final` / `retire_folder` only for `Prev(fy.Of(now))`; otherwise refused, no row (G-14). | 03 s3.3 (done), 05_fy, 17_web, 22_cli | RESOLVED |
| ER-14 | Target interface: `DestIsLocal(root)` exists on the NAS target; `Finish` returns `(FinishResult, error)`; callers treat error as "not verified", never fatal. | 12_nas, 07_runner, 26_app | RESOLVED |
| ER-15 | The 4 flow CONFLICTs (04 s29 E-08, E-09, E-10 and the second E-10 use) take G-14, G-15, G-16: see 03 s7.3 note and ER-13. G-15(c): superseded-row follow-up = new occurrence's row of the same fy, else no deferral. | 03 s7.3 (done), 04_FLOWS (already applies), 14_notify | RESOLVED |

## OWNER-CONFIRM
- ER-01: DECIDED 2026-11-28 (OWNER_DECISIONS #1): G3 `--max-delete` formula as planned; experiments T-ER01 before production (stricter than 03's original; a folder rename above the allowance on cloud still passes via `moves`).
- EC-CLK-1 (R3): DECIDED 2026-11-28 (OWNER_DECISIONS #2): UNVERIFIED clock takes the deadline action only when the plausibility check passes (27 s6.1 step 6); otherwise fail closed.
- GAP-2 daytime bandwidth limit, GAP-4 suppress overdue while seeding: DECIDED 2026-11-28 (OWNER_DECISIONS #3, #4): config pass-through only; overdue suppression later (backlog B-1).
- Who provisions the Windows Server 2016 VM and the NAS test rig: DECIDED 2026-11-28 (OWNER_DECISIONS #6): the SSH test server.
