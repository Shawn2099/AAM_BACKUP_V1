# REF: v1 feature inventory (factual reference)

**Status:** reference only, generated from the v1 code on branch `v2-lean` (HEAD of the worktree branch at the start of the task: `6b029c2`). No opinions. Written 2026-11-27.
**Sources read:** `docs/ARCHITECTURE.md` (§4, §5, §10, §9), `models/config.py` (AST), `core/statuses.py` (run through the module), `core/guards.py`, `core/notify.py`, `core/alert_class.py`, the module docstring of every file in `core/`, `flow.py`, `ui.py`, `launch.py`, `serve.py`, `watchdog.py`, `tools/`, `deploy/`.
**Conventions:** `UNKNOWN` = could not be determined from the code read. Names are quoted exactly as in the code. "Y/n" means the value as the code defines it.
**Regeneration:** tables in §1-§3 are produced by a script that parses the source; §4-§5 are written from the source text. Row counts are listed at the end.

---

## 1. Feature and module inventory

Scope: `core/*.py` (every module), the root entry points, `models/config.py`, `tools/`, `deploy/` scripts. Not listed as features: `tests/`, `audit_lab/`, `test_support/` (test-only, per ARCHITECTURE §6), `static/`, `templates/`, `docs/`, `agent_runs/`, `agent_ops/`, `audit/`.

| Name | File | One-line purpose (module docstring / first comment) |
|---|---|---|
| `admin_auth` | `core/admin_auth.py` | Dashboard sign-in and Advanced-settings login (owner 2026-10-15; plan E, 2026-10-18). |
| `alert_class` | `core/alert_class.py` | Which kind of alert is this? (plan docs/PLAN_ALERT_CONTROLS_2026-10-22.md, step A) |
| `app_restart` | `core/app_restart.py` | Restart of the backup service from the dashboard ("Apply changes"). |
| `approvals` | `core/approvals.py` | Human approval of a blocked run (plan §6.2, owner DEC-3) — decision logic. |
| `attention` | `core/attention.py` | What needs a human's attention right now (plan WP9). |
| `audit_pending` | `core/audit_pending.py` | Which audit differences are "waiting for the next backup" and which are really wrong. |
| `backup_repository` | `core/backup_repository.py` | Backup repository — DB write operations for backup results. |
| `budget` | `core/budget.py` | Per-job run budgets and the schedule check (plan WP14, owner decision 2026-10-15). |
| `cloud_preflight` | `core/cloud_preflight.py` | Cloud preflight — two-probe auth & source check before sync. |
| `cloud_reporter` | `core/cloud_reporter.py` | Cloud reporter — rclone native commands for GCS state reporting. |
| `cloud_sync` | `core/cloud_sync.py` | Cloud sync — rclone sync wrapper with temp config and exit classification. |
| `cloud_verify` | `core/cloud_verify.py` | Cloud verification — rclone check --one-way post-sync integrity. |
| `config_edit` | `core/config_edit.py` | Edit config.yaml from the dashboard (owner decision DEC-9, plan 4.7). |
| `config_file` | `core/config_file.py` | The one place that rewrites config.yaml (FY rollover + dashboard settings). |
| `config_help` | `core/config_help.py` | Plain-language names and help for every setting (owner 2026-10-15: |
| `email_compose` | `core/email_compose.py` | Plain-language emails (docs/EMAIL_CONTENT_SPEC.md §3, §7; audit 2026-10-18). |
| `email_samples` | `core/email_samples.py` | One realistic sample of every kind of email, for the owner to review (plan G1). |
| `faults` | `core/faults.py` | Fault codes: one plain-language explanation per known cause |
| `fy_overlap` | `core/fy_overlap.py` | FY overlap helpers (docs/PLAN_BASELINE_OVERLAP_2026-11-23.md, section 2.1). |
| `fy_rollover` | `core/fy_rollover.py` | Fiscal year rollover building blocks (plan WP11, owner DEC-4). |
| `gcs_key` | `core/gcs_key.py` | The Google Cloud service-account key, stored encrypted at rest (plan S3, D-14). |
| `guards` | `core/guards.py` | Data-safety guards (plan §6.3, WP3) — pure decisions, no side effects. |
| `hashing` | `core/hashing.py` | MD5 checksums — compatible with rclone hashsum md5. |
| `health` | `core/health.py` | Pre-backup health checks — source drive, binaries, disk space, clock, GCS key. |
| `integrity` | `core/integrity.py` | Weekly independent integrity audit — read-only deep verification. |
| `lan_preflight` | `core/lan_preflight.py` | LAN preflight: destination reachability and mount marker (plan P1 C8). |
| `lan_sync` | `core/lan_sync.py` | LAN sync - rclone mirror to the NAS share (plan P1). |
| `lan_versions` | `core/lan_versions.py` | NAS versions folder retention purge and size accounting (Phase 1b B6/B7). |
| `logging` | `core/logging.py` | Structured logging via Loguru — rotating daily, 30-day retention. |
| `manifest` | `core/manifest.py` | ManifestDB — SQLite database for file catalog and run history. |
| `messages` | `core/messages.py` | Every sentence a person reads in the dashboard, in one place. |
| `netinfo` | `core/netinfo.py` | The server's own office-network address (plan D1), for the dashboard link in emails. |
| `night_strip` | `core/night_strip.py` | One mark per night for the dashboard's "last N nights" strip. |
| `notify` | `core/notify.py` | One alert path for every notification (plan §5.5, WP8; owner DEC-3). |
| `overdue` | `core/overdue.py` | When is a backup leg overdue? (owner 2026-10-22: alerts must follow the chosen schedule). |
| `password_setup` | `core/password_setup.py` | Set or reset the dashboard / Advanced passwords from the server console (plan E4, E7). |
| `permissions` | `core/permissions.py` | Preflight permission checks (plan WP4, R7; gates CL3, CL13, LA7-LA9). |
| `process` | `core/process.py` | Cross-platform process utilities — PID alive check, lock file helpers, binary resolution. |
| `rclone_config` | `core/rclone_config.py` | Shared rclone temporary config writer — single source of truth. |
| `rclone_errors` | `core/rclone_errors.py` | Classify rclone/transport failures from log text (plan WP7, WP12). |
| `report` | `core/report.py` | Reports — failure alerts, weekly/monthly summaries via email and HTML. |
| `report_period` | `core/report_period.py` | The period a report covers (plan C1): a half-open [start, end) interval in IST. |
| `rollover_journal` | `core/rollover_journal.py` | FY rollover step journal - the vocabulary (plan A, saga pattern). |
| `run_artefacts` | `core/run_artefacts.py` | Per-run artefact store — full tool logs kept for debugging (plan §5.2, WP2). |
| `secret_setup` | `core/secret_setup.py` | Mail password at rest, for the installer and the readiness probe (plan S5). |
| `secrets` | `core/secrets.py` | Secrets encrypted at rest with Windows DPAPI (plan S1, D-14). |
| `services` | `core/services.py` | Windows service control through sc.exe (plan WP13). |
| `shutdown` | `core/shutdown.py` | Remote NAS shutdown via Windows shutdown.exe, with the result verified (plan WP10). |
| `smb_ready` | `core/smb_ready.py` | Shared NAS / SMB readiness check (plan WP10, owner issue 2026-10-14). |
| `source_picker` | `core/source_picker.py` | Advanced Settings: pick the folder that holds the financial-year folders (plan FY-8). |
| `statuses` | `core/statuses.py` | Single source of truth for run / audit status vocabulary (plan §5.3). |
| `support_bundle` | `core/support_bundle.py` | Support attachments of a problem email (docs/EMAIL_CONTENT_SPEC.md §5, |
| `time_utils` | `core/time_utils.py` | Centralized time utilities — single source of truth for all datetime operations. |
| `tool_runner` | `core/tool_runner.py` | One subprocess wrapper for every external tool (plan §5.1). |
| `wol` | `core/wol.py` | Wake-on-LAN — magic packet sending and SMB readiness waiting. |
| `wol_target` | `core/wol_target.py` | Wake-on-LAN target rules shared by the install checks (deploy/install_checks.py) and the Settings save |
| `launch` | `launch.py` | AAM Backup Automation V1 — Dashboard + Scheduler. |
| `serve` | `serve.py` | Prefect 3 deployment entry point for AAM Backup Automation V1. |
| `flow` | `flow.py` | UNKNOWN (not parseable) |
| `ui` | `ui.py` | AAM Backup Automation — Dashboard UI with manual triggers. |
| `watchdog` | `watchdog.py` | AAM Backup Watchdog — Prefect Server health monitor. |
| `collect_config_data` | `collect_config_data.py` | UNKNOWN (no module docstring) |
| `config` | `models/config.py` | Pydantic v2 configuration models for AAM Backup Automation V1. |
| `lab_report` | `tools/lab_report.py` | Turn the audit lab's junit.xml into a short REPORT.md: totals, every failure with its first error line. |
| `__init__` | `tools/livebox/__init__.py` | UNKNOWN (no module docstring) |
| `calendar` | `tools/livebox/calendar.py` | Pure calendar generator for the livebox lanes (plan 2026-11-24, section 2, dc50265 semantics). |
| `churn` | `tools/livebox/churn.py` | Deterministic daily source-folder churn for the live-box lanes (plan section 3). |
| `derive_config` | `tools/livebox/derive_config.py` | Derive the sandbox (livebox) config from the production config dict. |
| `evidence` | `tools/livebox/evidence.py` | Long-term evidence dataset helpers for the livebox harness (see tests/test_evidence_dataset.py for the pinned API). |
| `make_report` | `tools/livebox/make_report.py` | Build REPORT.md (plain language) from live-box test evidence (plan L15). |
| `oracles` | `tools/livebox/oracles.py` | Read-only oracles for a live-box lane (plan LIVEBOX_TEST_PLAN_2026-11-24 sections 1.6 and 2, row L7a). |
| `__init__` | `tools/livebox/overlay/time_machine_pkg/time_machine/__init__.py` | UNKNOWN (no module docstring) |
| `__main__` | `tools/livebox/overlay/time_machine_pkg/time_machine/__main__.py` | UNKNOWN (no module docstring) |
| `cli` | `tools/livebox/overlay/time_machine_pkg/time_machine/cli.py` | UNKNOWN (no module docstring) |
| `rig` | `tools/livebox/rig.py` | Livebox rig (plan LIVEBOX_TEST_PLAN_2026-11-24.md sections 1.3 - 1.7, work package L4a). |
| `run_lane` | `tools/livebox/run_lane.py` | Livebox lane driver (plan LIVEBOX_TEST_PLAN_2026-11-24.md sections 1.5, 1.8, 1.9, 2, 6; row L8). |
| `safety` | `tools/livebox/safety.py` | Livebox safety refusals S1-S15 (plan LIVEBOX_TEST_PLAN_2026-11-24.md, sections 1.8 and 7.1). |
| `__init__` | `tools/livebox/scenarios/__init__.py` | UNKNOWN (no module docstring) |
| `base` | `tools/livebox/scenarios/base.py` | Shared contract for scenario packs (waves 1-4). Plan section 4 (X01-X48). |
| `rclone` | `tools/livebox/scenarios/rclone.py` | rclone LAN scenario pack XR1-XR4 (WS-D D4/D7). |
| `results` | `tools/livebox/scenarios/results.py` | Build a Results object from run_lane evidence, and adapt catalog Scenarios to the run_lane driver. |
| `variants` | `tools/livebox/scenarios/variants.py` | Scenario variants of the plan 2026-11-24 rows X01, X04, X06, X08, X17, X39 (cheap, small, explicit expectations). |
| `w1` | `tools/livebox/scenarios/w1.py` | Wave 1 scenario pack: special days x outages (plan section 4, rows X01-X19). |
| `w2` | `tools/livebox/scenarios/w2.py` | Wave 2 scenarios X20-X33 (plan section 4: guards, approvals, folder states). |
| `w3` | `tools/livebox/scenarios/w3.py` | Scenario pack wave 3 (plan 2026-11-24 section 4, X34-X39): config subsets and concurrency. |
| `w4` | `tools/livebox/scenarios/w4.py` | Scenario pack wave 4 (plan 2026-11-24 section 4, X40-X48: environment and robustness). |
| `spike_clock` | `tools/livebox/spike_clock.py` | L1 spike: prove the time_machine simulated clock (test plan section 1.4). |
| `__init__` | `tools/livebox/tests/__init__.py` | UNKNOWN (no module docstring) |
| `test_audit_spy_expectation` | `tools/livebox/tests/test_audit_spy_expectation.py` | SPY_AUDIT expectation follows the lane config (flow.py _shut_nas_down gate). |
| `test_calendar` | `tools/livebox/tests/test_calendar.py` | Calendar assertions for live-box lane A (plan section 2, L5b). |
| `test_churn` | `tools/livebox/tests/test_churn.py` | Tests for tools.livebox.churn (plan LIVEBOX_TEST_PLAN_2026-11-24 section 3, rows L6a/L6b). |
| `test_churn_mtime` | `tools/livebox/tests/test_churn_mtime.py` | Tests for churn file mtimes vs scheduled job times (WS-D D0 / WS-E E-R1, E-R2). |
| `test_day_overrides` | `tools/livebox/tests/test_day_overrides.py` | Red-first tests: day overrides (cloud_down / clock_unproven) wired end to end, X01 judged by notification kind. |
| `test_derive_config` | `tools/livebox/tests/test_derive_config.py` | Red tests for tools.livebox.derive_config (plan LIVEBOX_TEST_PLAN_2026-11-24.md, section 1.2 and 1.8). |
| `test_driver_evidence` | `tools/livebox/tests/test_driver_evidence.py` | Red-first tests for the driver side of the w1-w4 scenario needs (run_lane.py, scenarios/base.py, scenarios/results.py). |
| `test_evidence_dataset` | `tools/livebox/tests/test_evidence_dataset.py` | Red-first tests for the long-term DATASET the harness produces (new module tools/livebox/evidence.py plus wiring). |
| `test_make_report` | `tools/livebox/tests/test_make_report.py` | Red-first tests for tools/livebox/make_report.py (plan L15). Module not written yet. |
| `test_oracles` | `tools/livebox/tests/test_oracles.py` | Oracle tests for live-box lanes (plan sections 1.6 and 2, L7b). |
| `test_owner_approver_and_rename` | `tools/livebox/tests/test_owner_approver_and_rename.py` | R1 harness side: the simulated owner approves AAM-DEL-01 (opt in) and a churn rename touches a small share. |
| `test_rclone_compat` | `tools/livebox/tests/test_rclone_compat.py` | Compatibility tests for rclone LAN engine in tools/livebox (WS-D D3, D5, D6). |
| `test_realistic_no_internet` | `tools/livebox/tests/test_realistic_no_internet.py` | Realistic no-internet lanes: the dummy service-account key must be well-formed, so rclone's first step is the NETWORK. |
| `test_results` | `tools/livebox/tests/test_results.py` | Tests for tools.livebox.scenarios.results (red-first; module not written yet). |
| `test_review2_evidence` | `tools/livebox/tests/test_review2_evidence.py` | Red-first tests (review round 2): evidence completeness. |
| `test_review2_results` | `tools/livebox/tests/test_review2_results.py` | Red-first tests (review round 2): scenarios.results mail parsing must match the PRODUCT's mail format. |
| `test_review2_runner` | `tools/livebox/tests/test_review2_runner.py` | Red-first tests (review round 2): a real catalog scenario runner. |
| `test_review_fixes_calendar` | `tools/livebox/tests/test_review_fixes_calendar.py` | Red-first tests for the Opus review must-fix items C1, C2 and the tightened calendar counts (lane A). |
| `test_review_fixes_config` | `tools/livebox/tests/test_review_fixes_config.py` | Red-first tests for the Opus review must-fix items D1 and D2 (derive_config). |
| `test_review_fixes_safety` | `tools/livebox/tests/test_review_fixes_safety.py` | Red-first tests for the Opus review must-fix items 1-5 (safety / rig / run_lane). |
| `test_rig` | `tools/livebox/tests/test_rig.py` | Tests for tools.livebox.rig (plan 1.3-1.7, row L4a; work package L4b). Written before the module exists. |
| `test_rig_knobs` | `tools/livebox/tests/test_rig_knobs.py` | Red-first tests for the scenario knobs of tools.livebox.rig.LaneRig (packs w1-w4 call them by these names). |
| `test_run_lane` | `tools/livebox/tests/test_run_lane.py` | Tests for tools.livebox.run_lane (plan 1.5, 1.8, 1.9, row L8). Written before the module exists. |
| `test_s14_with_seams` | `tools/livebox/tests/test_s14_with_seams.py` | S14 (production slot read) must work while the rig seams (clock-proof fake replacing http.client connections) |
| `test_safety` | `tools/livebox/tests/test_safety.py` | Tests for tools.livebox.safety (plan 1.8, rows S1-S15; work package L3b). Written before the module exists. |
| `test_safety_round4` | `tools/livebox/tests/test_safety_round4.py` | Red-first tests (round 4, review 3): box-safety and report-honesty fixes. Written before the code. |
| `test_scenarios_variants` | `tools/livebox/tests/test_scenarios_variants.py` | Tests for tools.livebox.scenarios.variants (X01b, X01c, X04c, X04l, X06w, X08b) and the rig wake-fail knob. |
| `test_scenarios_w1` | `tools/livebox/tests/test_scenarios_w1.py` | Tests for tools.livebox.scenarios.w1 (plan section 4, wave 1, rows X01-X19). Written before the module exists. |
| `test_scenarios_w2` | `tools/livebox/tests/test_scenarios_w2.py` | Tests for tools.livebox.scenarios.w2 (plan section 4, wave 2). Written before the module exists. |
| `test_scenarios_w3` | `tools/livebox/tests/test_scenarios_w3.py` | Tests for scenario pack wave 3 (plan 2026-11-24 section 4, X34-X39). Written before w3.py exists. |
| `test_scenarios_w4` | `tools/livebox/tests/test_scenarios_w4.py` | Tests for tools.livebox.scenarios.w4 (plan section 4, wave 4: X40-X48). Written before the module exists. |
| `test_simclock_loguru_tz` | `tools/livebox/tests/test_simclock_loguru_tz.py` | Harness: SimClock pins loguru's tz lookup so a broken post-2038 local offset (Windows Server 2016 CRT, |
| `test_start_year_progress_flowstate` | `tools/livebox/tests/test_start_year_progress_flowstate.py` | Start-year derived FY leaf, progress.json heartbeat, flow_state in events.jsonl, flow counts in the report. |
| `test_w1_calendar_round4` | `tools/livebox/tests/test_w1_calendar_round4.py` | Red-first tests (round 4): the W1 diagnosis fixes F1-F7 (docs/LIVEBOX_W1_DIAGNOSIS_2026-11-24.md). Written before |
| `preview_emails` | `tools/preview_emails.py` | Send (or save) a sample of every email so the owner can review how they look (plan G2). |
| `seed_test_files` | `tools/seed_test_files.py` | Fill a folder with random test files so a backup run can be checked end to end. |
| `run_step` | `tools/shadow/run_step.py` | WS-F F1: Shadow-trial runner using exact product `build_lan_rclone_command` argv. |
| `test_run_step` | `tools/shadow/tests/test_run_step.py` | Tests for WS-F F1 shadow-trial runner. |
| `01_server_discovery` | `deploy/01_server_discovery.ps1` | ======================================================================= |
| `03_setup_system` | `deploy/03_setup_system.bat` | UNKNOWN (no leading comment) |
| `04_check_readiness` | `deploy/04_check_readiness.ps1` | Usage:  04_check_readiness.ps1 [-ServiceAccount .\aambackup] |
| `05_test_config` | `deploy/05_test_config.bat` | UNKNOWN (no leading comment) |
| `06_install_services` | `deploy/06_install_services.ps1` | Usage:  06_install_services.ps1 [-ServiceAccount .\aambackup] |
| `07_restart_services` | `deploy/07_restart_services.bat` | UNKNOWN (no leading comment) |
| `08_uninstall_services` | `deploy/08_uninstall_services.bat` | UNKNOWN (no leading comment) |
| `09_restore_from_gcs` | `deploy/09_restore_from_gcs.bat` | UNKNOWN (no leading comment) |
| `10_recreate_canary` | `deploy/10_recreate_canary.bat` | UNKNOWN (no leading comment) |
| `11_reset_dashboard_passwords` | `deploy/11_reset_dashboard_passwords.ps1` | UNKNOWN (no leading comment) |
| `12_configure_gcloud` | `deploy/12_configure_gcloud.ps1` | P3-GCP: configure CLOUDSDK_PYTHON for the bundled Google Cloud SDK. |
| `_common` | `deploy/_common.ps1` | Shared helpers for 04_check_readiness.ps1, 06_install_services.ps1 and 11_reset_dashboard_passwords.ps1 |
| `encrypt_secrets` | `deploy/encrypt_secrets.py` | Encrypt the mail password in config.yaml with Windows DPAPI (plan S5). |
| `install_checks` | `deploy/install_checks.py` | Install-time checks that belong to a first install, run by 04_check_readiness.ps1 (plan INSTALL I-3/I-4/I-14, R-1). |
| `lock_gcs_key` | `deploy/lock_gcs_key.ps1` | Usage:  lock_gcs_key.ps1 -KeyPath <file> [-Account <service account>] |
| `probe_mail_secret` | `deploy/probe_mail_secret.py` | Readiness probe for the mail password, run as LocalSystem (plan S5). |
| `probe_service_account` | `deploy/probe_service_account.py` | Readiness probe, run AS the backup service account (plan WP16, 4.5). |
| `read_config` | `deploy/read_config.py` | read_config.py - Lightweight YAML reader for PowerShell scripts. |
| `RUN_GCLOUD_LOGIN` | `deploy/RUN_GCLOUD_LOGIN.bat` | UNKNOWN (no leading comment) |
| `send_test_mail` | `deploy/send_test_mail.py` | Send one real test mail to the alerts AND reports lists (fresh-install plan R-12). |
| `set_dashboard_passwords` | `deploy/set_dashboard_passwords.py` | Set the dashboard and/or Advanced password from the server console (plan E4, E7). |
| `set_mail_password` | `deploy/set_mail_password.py` | Ask for the mail password on this server (hidden) and store it encrypted (fresh-install plan R-10). |
| `test_config` | `deploy/test_config.py` | UNKNOWN (no module docstring) |
| `update_gcloud` | `deploy/update_gcloud.bat` | UNKNOWN (no leading comment) |

---

## 2. Status vocabulary (`core/statuses.py`)

Sources: `RunStatus`, `AuditStatus`, the `_LEGACY_SUCCESS` values. "Category", "Label" and "Meaning" are produced by calling `category()`, `label()` and `describe()` from the module with default arguments (`files_copied=0, files_failed=0, sync_attempted=False`). `SUCCESS_STATUSES` = `CLOUD_COMPLETE`, `CLOUD_NO_CHANGES_COMPLETE`, `LAN_COMPLETE`, `ROLLOVER_COMPLETE` plus the legacy values. `AuditStatus` values are not in `SUCCESS_STATUSES`, so they show "n"; `VERIFIED` is the audit's pass verdict (`AUDIT_VERDICT_STATUSES`).

| Name | Enum / source | Category | Success? (in SUCCESS_STATUSES) | Label | Meaning (describe() text with default arguments, or audit comment) |
|---|---|---|---|---|---|
| `CLOUD_COMPLETE` | RunStatus | `success` | y | Completed | Backup complete - 0 file(s) transferred |
| `CLOUD_NO_CHANGES_COMPLETE` | RunStatus | `no-changes` | y | No Changes | Backup complete - no changes detected |
| `CLOUD_PARTIAL` | RunStatus | `partial` | n | Partial | Backup partial - 0 file(s) transferred, 0 could not be copied |
| `CLOUD_SUSPECT` | RunStatus | `failed` | n | Suspect | Backup did not finish normally - completion unproven, see issue below |
| `CLOUD_FAILED` | RunStatus | `failed` | n | Failed | Backup failed - see issue below |
| `CLOUD_VERIFY_FAILED` | RunStatus | `failed` | n | Size check failed | Backup transferred but the post-sync size check failed - see issue below |
| `CLOUD_SKIPPED` | RunStatus | `skipped` | n | Skipped | Backup skipped |
| `CLOUD_BLOCKED` | RunStatus | `blocked` | n | Blocked - approval needed | Backup blocked before any change - review and approve on the dashboard |
| `CLOUD_SLOT_TIMEOUT` | RunStatus | `failed` | n | Could not start | Backup could not start - another job held the backup slot too long |
| `CLOUD_ABANDONED` | RunStatus | `failed` | n | Abandoned | Backup was interrupted (service stopped) - outcome unknown |
| `CLOUD_MISSED` | RunStatus | `failed` | n | Missed | Backup did not run - the server was off or busy at the scheduled time; the next run continues |
| `CLOUD_RUNNING` | RunStatus | `running` | n | Running | Backup in progress |
| `LAN_COMPLETE` | RunStatus | `success` | y | Completed | Backup complete - 0 file(s) transferred |
| `LAN_PARTIAL` | RunStatus | `partial` | n | Partial | Backup partial - 0 file(s) transferred, 0 could not be copied |
| `LAN_SUSPECT` | RunStatus | `failed` | n | Suspect | Backup did not finish normally - completion unproven, see issue below |
| `LAN_FAILED` | RunStatus | `failed` | n | Failed | Backup failed - see issue below |
| `LAN_SKIPPED` | RunStatus | `skipped` | n | Skipped | Backup skipped |
| `LAN_BLOCKED` | RunStatus | `blocked` | n | Blocked - approval needed | Backup blocked before any change - review and approve on the dashboard |
| `LAN_SLOT_TIMEOUT` | RunStatus | `failed` | n | Could not start | Backup could not start - another job held the backup slot too long |
| `LAN_ABANDONED` | RunStatus | `failed` | n | Abandoned | Backup was interrupted (service stopped) - outcome unknown |
| `LAN_MISSED` | RunStatus | `failed` | n | Missed | Backup did not run - the server was off or busy at the scheduled time; the next run continues |
| `LAN_RUNNING` | RunStatus | `running` | n | Running | Backup in progress |
| `ROLLOVER_COMPLETE` | RunStatus | `success` | y | FY rolled over | Backup complete - 0 file(s) transferred |
| `ROLLOVER_BLOCKED` | RunStatus | `blocked` | n | Blocked - approval needed | Backup blocked before any change - review and approve on the dashboard |
| `ROLLOVER_FAILED` | RunStatus | `failed` | n | FY rollover not finished | FY rollover could not be finished - your data is safe and it is tried again every morning, see issue below |
| `ROLLOVER_RUNNING` | RunStatus | `running` | n | FY rollover running | FY rollover in progress |
| `ROLLOVER_ABANDONED` | RunStatus | `failed` | n | Abandoned | FY rollover was interrupted (service stopped) - it continues at the next morning check |
| `LAN_NO_CHANGES_COMPLETE` | legacy (_LEGACY_SUCCESS) | `no-changes` | y | No Changes | Backup complete - no changes detected [Legacy value that may exist in old run_history rows; never produced now.] |
| `SUCCESS` | legacy (_LEGACY_SUCCESS) | `success` | y | Completed | Backup complete - 0 file(s) transferred [Legacy value that may exist in old run_history rows; never produced now.] |
| `VERIFIED` | AuditStatus | `unknown (not defined for audit statuses)` | n | VERIFIED | Audit verdict: the hash-level check found no difference (AUDIT_VERDICT_STATUSES; not a success status). |
| `VERIFICATION_FAILED` | AuditStatus | `unknown (not defined for audit statuses)` | n | VERIFICATION_FAILED | Audit verdict: a real difference between source and backup (AUDIT_VERDICT_STATUSES). |
| `PENDING_BACKUP` | AuditStatus | `unknown (not defined for audit statuses)` | n | PENDING_BACKUP | Audit verdict: every already-backed-up file matches; some newer files wait for the next backup. Not failure, no email. |
| `AUDIT_INCOMPLETE` | AuditStatus | `unknown (not defined for audit statuses)` | n | AUDIT_INCOMPLETE | The audit could not reach a verdict (network/listing/process error). Never shown as divergence. |
| `NOT_VERIFIED` | AuditStatus | `unknown (not defined for audit statuses)` | n | NOT_VERIFIED | Display-only: no audit row exists for the leg. |

Other status-related sets in the module (exact membership, same file): `PARTIAL_STATUSES` = `CLOUD_PARTIAL`, `LAN_PARTIAL`; `BLOCKED_STATUSES` = `CLOUD_BLOCKED`, `LAN_BLOCKED`, `ROLLOVER_BLOCKED`; `FAILED_STATUSES` = `CLOUD_SUSPECT`, `CLOUD_FAILED`, `CLOUD_VERIFY_FAILED`, `CLOUD_SLOT_TIMEOUT`, `CLOUD_ABANDONED`, `CLOUD_MISSED`, `LAN_SUSPECT`, `LAN_FAILED`, `LAN_SLOT_TIMEOUT`, `LAN_ABANDONED`, `LAN_MISSED`, `ROLLOVER_FAILED`, `ROLLOVER_ABANDONED`; `MISSED_STATUSES` = `CLOUD_MISSED`, `LAN_MISSED` (warning only); `FINAL_COPY_STATUSES` = `CLOUD_COMPLETE`, `CLOUD_NO_CHANGES_COMPLETE`, `LAN_COMPLETE`. `SKIPPED_STATUSES` = `CLOUD_SKIPPED`, `LAN_SKIPPED`. `RUNNING_STATUSES` = `CLOUD_RUNNING`, `LAN_RUNNING`, `ROLLOVER_RUNNING`.

Terminal-status decision: `decide_terminal_status(leg, phase, current, exc_kind)` is the single place that decides a pipeline's final status (`EXC_BLOCKED`, `EXC_PARTIAL`, `EXC_INTERRUPTED`, `EXC_ERROR`).

---

## 3. Config keys (`models/config.py`)

One row per key. Sections are the `AppConfig` fields. Bounds are exactly the `Field(...)` keyword arguments (`ge`, `le`, `gt`, `lt`, `min_length`, `max_length`); "none (no Field)" means the key has no bound in the model. "Extra checks" lists `@field_validator` methods that target the key. Class-level `@model_validator` methods (cross-field checks, not attached to one key): paths: derive_runtime_paths; wol: _mac_required_when_enabled, _verify_window_outlasts_delay; cloud: _bucket_required_when_enabled; schedule: _validate_crons_with_prefect. `StrictModel` sets `extra="forbid"`, so unknown keys are refused (ARCHITECTURE §10 C1).

| Key (section.key) | Type | Default | Bounds (from Field) | Extra checks in models/config.py |
|---|---|---|---|---|
| `paths.source_drive` | `str` | `required (no default)` | none in Field | field_validator source_drive_not_empty |
| `paths.lan_destination` | `str` | `required (no default)` | none in Field | field_validator is_unc_path |
| `paths.runtime_dir` | `str` | `_DEFAULT_RUNTIME_DIR` | none in Field | - |
| `paths.database_path` | `str` | `''` | none in Field | - |
| `paths.log_directory` | `str` | `''` | none in Field | - |
| `paths.gcs_key_path` | `str` | `''` | none in Field | field_validator gcs_key_exists |
| `lan.enabled` | `bool` | `True` | none (no Field) | - |
| `lan.scheduled` | `bool` | `True` | none in Field | - |
| `lan.retry_count` | `int` | `2` | ge=1, le=10 | - |
| `lan.retry_wait_seconds` | `int` | `10` | ge=1, le=300 | - |
| `lan.subprocess_timeout_seconds` | `int` | `14400` | ge=3600 | - |
| `lan.shutdown_after_backup` | `bool` | `True` | none (no Field) | - |
| `lan.shutdown_only_if_woken` | `bool` | `True` | none in Field | - |
| `lan.shutdown_on_all_retries_exhausted` | `bool` | `False` | none in Field | - |
| `lan.max_attempts` | `int` | `2` | ge=1, le=10 | - |
| `lan.retry_delay_seconds` | `int` | `600` | ge=60, le=3600 | - |
| `lan.preflight_retries` | `int` | `1` | ge=0, le=5 | - |
| `lan.preflight_retry_delay_seconds` | `int` | `30` | ge=5, le=3600 | - |
| `lan.transfers` | `int` | `4` | ge=1, le=32 | - |
| `lan.checkers` | `int` | `4` | ge=1, le=32 | - |
| `lan.modify_window_seconds` | `int` | `2` | ge=0, le=10 | - |
| `lan.error_tail_lines` | `int` | `100` | ge=1, le=10000 | - |
| `lan.verify_timeout_seconds` | `int` | `1800` | ge=60, le=14400 | - |
| `lan.rclone_measure_timeout_seconds` | `int` | `1800` | ge=60, le=14400 | - |
| `lan.track_renames` | `bool` | `True` | none in Field | - |
| `lan.preflight_smb_attempts` | `int` | `8` | ge=1, le=60 | - |
| `lan.preflight_smb_wait_seconds` | `int` | `15` | ge=1, le=300 | - |
| `lan.min_free_dest_gb` | `float` | `5` | ge=0, le=100000 | - |
| `lan.arrival_hash_transferred` | `bool` | `True` | none in Field | - |
| `lan.arrival_hash_max_gb` | `int` | `50` | ge=0, le=10000 | - |
| `lan.arrival_hash_timeout_seconds` | `int` | `3600` | ge=60, le=14400 | - |
| `lan.versions_enabled` | `bool` | `True` | none in Field | - |
| `lan.versions_folder` | `str` | `'AAM_versions'` | none in Field | - |
| `lan.versions_retention_days` | `int` | `91` | ge=7, le=3650 | - |
| `lan.versions_purge_timeout_seconds` | `int` | `1800` | ge=60, le=14400 | - |
| `wol.enabled` | `bool` | `True` | none (no Field) | - |
| `wol.mac_address` | `str` | `''` | none (no Field) | field_validator valid_mac |
| `wol.server_ip` | `str` | `''` | none (no Field) | field_validator valid_ipv4 |
| `wol.broadcast_address` | `str` | `''` | none in Field | field_validator valid_broadcast_address |
| `wol.wake_timeout_seconds` | `int` | `900` | ge=60, le=3600 | - |
| `wol.ping_interval_seconds` | `int` | `15` | ge=5, le=120 | - |
| `wol.stability_wait_seconds` | `int` | `90` | ge=0, le=900 | - |
| `wol.smb_connect_timeout_seconds` | `float` | `15` | ge=1, le=120 | - |
| `wol.wake_retry_count` | `int` | `5` | ge=1, le=20 | - |
| `wol.wake_retry_interval_seconds` | `int` | `10` | ge=1, le=120 | - |
| `wol.shutdown_delay_seconds` | `int` | `300` | ge=0, le=3600 | - |
| `wol.shutdown_command_timeout_seconds` | `int` | `120` | ge=5, le=600 | - |
| `wol.shutdown_verify_timeout_seconds` | `int` | `600` | ge=60, le=7200 | - |
| `wol.shutdown_verify_closed_probes` | `int` | `2` | ge=1, le=10 | - |
| `cloud.enabled` | `bool` | `True` | none (no Field) | - |
| `cloud.scheduled` | `bool` | `True` | none in Field | - |
| `cloud.max_duration_seconds` | `int \| None` | `None` | ge=0 | - |
| `cloud.bucket` | `str` | `''` | none (no Field) | field_validator valid_bucket |
| `cloud.project_number` | `str` | `''` | none (no Field) | - |
| `cloud.location` | `str` | `'asia-south1'` | none (no Field) | - |
| `cloud.storage_class` | `str` | `'STANDARD'` | none (no Field) | field_validator valid_storage_class |
| `cloud.bandwidth_limit` | `str` | `'10M'` | none (no Field) | field_validator valid_bandwidth |
| `cloud.retry_count` | `int` | `3` | ge=1, le=10 | - |
| `cloud.subprocess_timeout_seconds` | `int` | `18000` | ge=3600 | - |
| `cloud.max_attempts` | `int` | `3` | ge=1, le=10 | - |
| `cloud.retry_delay_seconds` | `int` | `300` | ge=60, le=3600 | - |
| `cloud.preflight_retries` | `int` | `1` | ge=0, le=5 | - |
| `cloud.preflight_retry_delay_seconds` | `int` | `30` | ge=5, le=3600 | - |
| `cloud.verify_retries` | `int` | `1` | ge=0, le=5 | - |
| `cloud.verify_retry_delay_seconds` | `int` | `60` | ge=5, le=3600 | - |
| `cloud.verify_timeout_seconds` | `int` | `18000` | ge=60, le=86400 | - |
| `cloud.preflight_timeout_seconds` | `int` | `300` | ge=30, le=3600 | - |
| `cloud.probe_retries` | `int` | `2` | ge=0, le=10 | - |
| `cloud.probe_retries_sleep_seconds` | `int` | `5` | ge=0, le=300 | - |
| `cloud.dry_run_timeout_seconds` | `int` | `1800` | ge=60, le=86400 | - |
| `cloud.diff_timeout_seconds` | `int` | `18000` | ge=30, le=86400 | - |
| `cloud.manifest_timeout_seconds` | `int` | `18000` | ge=30, le=86400 | - |
| `cloud.cloud_size_timeout_seconds` | `int` | `300` | ge=10, le=3600 | - |
| `cloud.transfers` | `int` | `2` | ge=1, le=64 | - |
| `cloud.checkers` | `int` | `4` | ge=1, le=64 | - |
| `cloud.modify_window_seconds` | `int` | `2` | ge=0, le=10 | - |
| `cloud.track_renames` | `bool` | `False` | none in Field | - |
| `cloud.verify_recheck_enabled` | `bool` | `True` | none in Field | - |
| `cloud.sync_retries_sleep_seconds` | `int` | `30` | ge=1, le=600 | - |
| `cloud.stats_interval_seconds` | `int` | `60` | ge=1, le=3600 | - |
| `cloud.retries_sleep_seconds` | `int` | `10` | ge=0, le=600 | - |
| `cloud.buffer_size` | `str` | `'64M'` | none in Field | - |
| `cloud.error_tail_lines` | `int` | `100` | ge=1, le=10000 | - |
| `schedule.cloud_cron` | `str` | `'0 18 * * *'` | none in Field | field_validator valid_cron |
| `schedule.lan_cron` | `str` | `'0 1 * * *'` | none in Field | field_validator valid_cron |
| `schedule.weekly_cron` | `str` | `'0 8 * * MON'` | none in Field | field_validator valid_cron |
| `schedule.monthly_cron` | `str` | `'30 8 1 * *'` | none in Field | field_validator valid_cron |
| `schedule.rollover_cron` | `str` | `'0 6 * * *'` | none in Field | field_validator valid_cron |
| `schedule.audit_cron` | `str` | `'0 10 * * SUN'` | none in Field | field_validator valid_cron |
| `schedule.timezone` | `str` | `'Asia/Kolkata'` | none in Field | - |
| `notifications.smtp_host` | `str` | `''` | none (no Field) | - |
| `notifications.smtp_port` | `int` | `587` | none (no Field) | field_validator valid_port |
| `notifications.smtp_username` | `str` | `''` | none (no Field) | - |
| `notifications.smtp_password` | `str` | `''` | none (no Field) | field_validator _decrypt_smtp_password |
| `notifications.sender` | `str` | `''` | none (no Field) | field_validator valid_sender |
| `notifications.recipients` | `list[str]` | `factory list` | none in Field | field_validator valid_recipients |
| `notifications.report_recipients` | `list[str]` | `factory list` | none in Field | field_validator valid_recipients |
| `notifications.send_on_failure` | `bool` | `True` | none (no Field) | - |
| `notifications.weekly_enabled` | `bool` | `True` | none (no Field) | - |
| `notifications.monthly_enabled` | `bool` | `True` | none (no Field) | - |
| `notifications.smtp_security` | `str` | `'auto'` | none in Field | - |
| `notifications.smtp_auth` | `bool` | `True` | none in Field | - |
| `notifications.smtp_timeout_seconds` | `float` | `30` | ge=1, le=600 | - |
| `notifications.retry_attempts` | `int` | `3` | ge=1, le=10 | - |
| `notifications.retry_base_seconds` | `float` | `10` | ge=0, le=600 | - |
| `dashboard.bind_address` | `str` | `'127.0.0.1'` | none (no Field) | - |
| `dashboard.port` | `int` | `8080` | ge=1024, le=65535 | - |
| `dashboard.public_url` | `str` | `''` | none in Field | - |
| `dashboard.firewall_remote_addresses` | `list[str]` | `factory lambda: ['LocalSubnet']` | min_length=1 | field_validator _office_addresses_only |
| `dashboard.stale_grace_hours` | `float` | `2` | ge=0, le=168 | - |
| `dashboard.catching_up_max_days` | `int` | `14` | ge=1, le=365 | - |
| `dashboard.alert_failure_window_days` | `int` | `7` | ge=1, le=90 | - |
| `dashboard.admin_password_hash` | `str` | `''` | none in Field | field_validator _valid_password_hash |
| `dashboard.admin_session_minutes` | `int` | `30` | ge=5, le=480 | - |
| `dashboard.admin_password_min_length` | `int` | `10` | ge=8, le=128 | - |
| `dashboard.login_password_hash` | `str` | `''` | none in Field | field_validator _valid_password_hash |
| `dashboard.rate_limit_window_seconds` | `int` | `300` | ge=10, le=3600 | - |
| `dashboard.rate_limit_triggers` | `int` | `5` | ge=1, le=100 | - |
| `dashboard.rate_limit_logins` | `int` | `10` | ge=1, le=100 | - |
| `dashboard.rate_limit_reports` | `int` | `10` | ge=1, le=100 | - |
| `dashboard.rate_limit_settings` | `int` | `20` | ge=1, le=200 | - |
| `dashboard.rate_limit_decisions` | `int` | `10` | ge=1, le=100 | - |
| `dashboard.session_hours` | `int` | `24` | ge=1, le=168 | - |
| `dashboard.link_cache_seconds` | `int` | `60` | ge=0, le=3600 | - |
| `dashboard.config_refresh_seconds` | `int` | `300` | ge=10, le=3600 | - |
| `dashboard.trigger_wait_seconds` | `int` | `180` | ge=0, le=600 | - |
| `dashboard.history_nights` | `int` | `30` | ge=7, le=90 | - |
| `dashboard.apply_delay_seconds` | `int` | `2` | ge=1, le=30 | - |
| `dashboard.apply_force_exit_seconds` | `int` | `120` | ge=30, le=600 | - |
| `dashboard.apply_block_before_run_seconds` | `int` | `120` | ge=0, le=3600 | - |
| `dashboard.apply_reconnect_timeout_seconds` | `int` | `300` | ge=60, le=1800 | - |
| `dashboard.apply_poll_seconds` | `int` | `3` | ge=1, le=30 | - |
| `maintenance.concurrency_wait_seconds` | `int` | `3600` | ge=1, le=86400 | - |
| `maintenance.sqlite_synchronous` | `str` | `'normal'` | none in Field | - |
| `maintenance.db_retention_days` | `int` | `90` | ge=35, le=3650 | - |
| `maintenance.log_retention_days` | `int` | `90` | ge=1, le=365 | - |
| `maintenance.lock_release_retries` | `int` | `5` | ge=0, le=50 | - |
| `maintenance.lock_release_delay_ms` | `int` | `200` | ge=10, le=5000 | - |
| `maintenance.record_run_retries` | `int` | `3` | ge=1, le=20 | - |
| `maintenance.record_run_retry_delay_ms` | `int` | `200` | ge=10, le=10000 | - |
| `maintenance.tool_poll_seconds` | `float` | `1.0` | ge=0.1, le=30 | - |
| `maintenance.sqlite_busy_timeout_ms` | `int` | `30000` | ge=1000, le=120000 | - |
| `maintenance.sqlite_vacuum_freelist_threshold` | `int` | `10000` | ge=100, le=50000 | - |
| `maintenance.config_backups_keep` | `int` | `50` | ge=5, le=1000 | - |
| `maintenance.config_lock_timeout_seconds` | `int` | `30` | ge=1, le=600 | - |
| `maintenance.config_replace_retries` | `int` | `20` | ge=0, le=200 | - |
| `maintenance.config_replace_delay_ms` | `int` | `50` | ge=10, le=5000 | - |
| `maintenance.abandon_running_after_hours` | `float` | `24` | ge=1, le=168 | - |
| `health.max_clock_skew_seconds` | `int` | `600` | ge=60, le=3600 | - |
| `health.clock_check_timeout_seconds` | `int` | `10` | ge=5, le=60 | - |
| `health.clock_unverified_policy` | `str` | `'warn'` | none in Field | - |
| `health.ntp_server` | `str` | `'time.windows.com'` | min_length=1 | - |
| `health.w32tm_timeout_seconds` | `int` | `30` | ge=5, le=120 | - |
| `health.min_free_source_gb` | `int` | `1` | ge=1, le=500 | - |
| `health.rollover_auth_timeout_seconds` | `int` | `30` | ge=10, le=120 | - |
| `health.rollover_archive_timeout_seconds` | `int` | `3600` | ge=60, le=21600 | - |
| `run_logs.dir` | `str` | `''` | none in Field | - |
| `run_logs.retention_days` | `int` | `90` | ge=7, le=3650 | - |
| `run_logs.compress_after_kb` | `int` | `1024` | ge=0, le=10485760 | - |
| `run_logs.min_free_gb` | `float` | `5.0` | ge=0, le=10000 | - |
| `run_logs.service_log_retention_days` | `int` | `90` | ge=7, le=3650 | - |
| `alerts.repeat_cooldown_hours` | `float` | `12` | ge=0, le=720 | - |
| `alerts.send_decision_needed` | `bool` | `True` | none in Field | - |
| `alerts.send_overdue` | `bool` | `True` | none in Field | - |
| `alerts.send_action_needed` | `bool` | `True` | none in Field | - |
| `alerts.send_resolved` | `bool` | `True` | none in Field | - |
| `alerts.send_info` | `bool` | `True` | none in Field | - |
| `alerts.incident_quiet_days` | `int` | `7` | ge=1, le=90 | - |
| `alerts.stale_repeat_hours` | `float` | `24` | ge=1, le=720 | - |
| `alerts.duplicate_window_seconds` | `int` | `300` | ge=0, le=86400 | - |
| `alerts.body_max_chars` | `int` | `1000` | ge=100, le=100000 | - |
| `alerts.attachments_max_total_kb` | `int` | `5120` | ge=100, le=20480 | - |
| `alerts.attach_file_names` | `bool` | `True` | none in Field | - |
| `alerts.support_log_tail_lines` | `int` | `200` | ge=20, le=5000 | - |
| `guards.max_delete_files` | `int` | `500` | ge=0, le=100000000 | - |
| `guards.max_delete_percent` | `float` | `10` | ge=0, le=100 | - |
| `guards.min_delete_floor_files` | `int` | `20` | ge=0, le=100000 | - |
| `guards.max_source_shrink_percent` | `float` | `20` | ge=0, le=100 | - |
| `guards.forbid_local_destination` | `bool` | `True` | none in Field | - |
| `approvals.expiry_hours` | `float` | `12` | ge=1, le=168 | - |
| `approvals.tolerance_percent` | `float` | `0` | ge=0, le=100 | - |
| `approvals.reminder_days` | `list[int]` | `factory lambda: [1, 2, 4, 7]` | none in Field | field_validator _valid_reminder_days |
| `rollover.source_placeholder_name` | `str` | `'README_FY.txt'` | min_length=1, max_length=100 | field_validator plain_file_name |
| `rollover.create_source_folder_early` | `bool` | `True` | none in Field | - |
| `rollover.archive_alert_after_days` | `int` | `3` | ge=1, le=365 | - |
| `rollover.overlap_enabled` | `bool` | `True` | none in Field | - |
| `rollover.overlap_activate_on` | `str` | `'12-31'` | none in Field | field_validator activation_day_is_a_real_day |
| `audit.checkers` | `int` | `1` | ge=1, le=16 | - |
| `audit.retries` | `int` | `3` | ge=0, le=10 | - |
| `audit.retries_sleep_seconds` | `int` | `10` | ge=0, le=600 | - |
| `audit.modify_window_seconds` | `int` | `2` | ge=0, le=10 | - |
| `audit.detail_max_paths` | `int` | `100` | ge=1, le=10000 | - |
| `audit.backup_first_prompt_minutes` | `int` | `60` | ge=0, le=10080 | - |
| `audit.network_error_patterns` | `list[str]` | `factory list` | none in Field | field_validator valid_regexes |
| `watchdog.prefect_health_url` | `str` | `'http://127.0.0.1:4200/api/health'` | none in Field | - |
| `watchdog.check_interval_seconds` | `int` | `60` | ge=10, le=600 | - |
| `watchdog.failure_threshold` | `int` | `5` | ge=1, le=60 | - |
| `watchdog.request_timeout_seconds` | `int` | `30` | ge=1, le=120 | - |
| `watchdog.backup_wait_interval_seconds` | `int` | `120` | ge=10, le=1800 | - |
| `watchdog.max_deferrals` | `int` | `15` | ge=1, le=1000 | - |
| `watchdog.max_transfer_deferrals` | `int` | `240` | ge=1, le=10000 | - |
| `watchdog.restart_cooldown_seconds` | `int` | `120` | ge=0, le=1800 | - |
| `watchdog.max_starts_per_window` | `int` | `3` | ge=1, le=20 | - |
| `watchdog.start_window_seconds` | `int` | `3600` | ge=60, le=86400 | - |
| `watchdog.stop_pending_timeout_seconds` | `int` | `600` | ge=60, le=7200 | - |
| `watchdog.kill_wait_seconds` | `int` | `60` | ge=5, le=600 | - |
| `watchdog.api_ready_timeout_seconds` | `int` | `300` | ge=30, le=1800 | - |
| `watchdog.service_poll_seconds` | `int` | `5` | ge=1, le=60 | - |
| `watchdog.sc_timeout_seconds` | `int` | `30` | ge=5, le=120 | - |
| `watchdog.log_rotation_mb` | `int` | `10` | ge=1, le=1000 | - |
| `watchdog.healthy_mark_seconds` | `int` | `300` | ge=60, le=3600 | - |
| `watchdog.stale_check_interval_seconds` | `int` | `1800` | ge=60, le=86400 | - |
| `budget.cloud_max_hours` | `float` | `6` | ge=1, le=72 | - |
| `budget.lan_max_hours` | `float` | `4` | ge=0.5, le=72 | - |
| `budget.audit_max_hours` | `float` | `8` | ge=0.5, le=72 | - |
| `budget.cloud_verify_reserve_minutes` | `int` | `60` | ge=0, le=600 | - |
| `budget.lan_post_reserve_minutes` | `int` | `30` | ge=0, le=600 | - |
| `tools.stall_timeout_seconds` | `int` | `1800` | ge=0, le=14400 | field_validator _valid_stall_timeout |
| `tools.rclone_expected_version` | `str` | `'1.74'` | none in Field | - |
| `tools.rclone_version_policy` | `Literal['block', 'warn']` | `'block'` | none in Field | - |
| `tools.rclone_version_timeout_seconds` | `int` | `30` | ge=5, le=300 | - |
| `firm_name (top level)` | `str` | `'AAM Associates'` | none (no Field) | - |

---

## 4. Guards G1-G5 and the gates of ARCHITECTURE §10

### 4.1 Guards (`core/guards.py`)

Shared rules (module docstring): unknown is never safe (an unmeasurable metric BLOCKS); the reason text carries the numbers. `PASS` and `BLOCK` are the only verdicts. The fault code is attached to each BLOCK.

| Guard | Measured by | Exact condition for BLOCK | Fault code on BLOCK | Config keys used | Outcome of a BLOCK |
|---|---|---|---|---|---|
| G1 `G1_SOURCE_HAS_FILES` (`g1_source_has_files`) | `first_regular_file(source, SOURCE_IGNORE_NAMES)`: walk, junctions and symlinks skipped, names `system volume information`, `$recycle.bin`, `recycler`, `recycled`, `desktop.ini`, `thumbs.db`, `.aam_target_mounted` ignored at any depth | no regular file found (empty, folders only, or only ignored entries). An unlistable root raises OSError, and the caller fails closed | AAM-SRC-03 | none (fixed rule) | `*_BLOCKED` row, nothing transferred, approval requested (see 4.3) |
| G2 `G2_SOURCE_SHRINK` (`g2_source_shrink`) | LAN: `robocopy /L` Files Total; cloud: `rclone size <source>` | current count is None: BLOCK (AAM-SRC-05). Baseline None or <= 0: PASS (first run). Otherwise BLOCK when `100 * (baseline - current) / baseline > max_source_shrink_percent` (AAM-SRC-04). Equal or more files: PASS | AAM-SRC-05 / AAM-SRC-04 | `guards.max_source_shrink_percent` (default `20`, bounds: ge=0, le=100) | `*_BLOCKED` |
| G3 `G3_MASS_DELETE` (`g3_mass_delete`) | LAN: count of `*EXTRA File` lines in `robocopy /L`; cloud: `"skipped":"delete"` lines of `rclone sync --dry-run` (rclone size of the destination as the denominator) | planned or destination count None: BLOCK (AAM-DEL-02). Otherwise BLOCK when `planned > max_delete_allowance(dest, max_delete_files, max_delete_percent, min_floor_files)` (AAM-DEL-01). `allowance = max(0, min(max_delete_files, max(min_delete_floor_files, floor(dest * percent / 100))))`. Earlier attempts' deletions are added to both numbers (`already_deleted`) | AAM-DEL-01 / AAM-DEL-02 / AAM-DEL-03 (`backstop_blocked`: the tool's own `--max-delete` stop is always BLOCK) | `guards.max_delete_files` (default `500`, bounds: ge=0, le=100000000), `guards.max_delete_percent` (default `10`, bounds: ge=0, le=100), `guards.min_delete_floor_files` (default `20`, bounds: ge=0, le=100000) | `*_BLOCKED`; cloud sync also gets `--max-delete` = the same allowance |
| G4 `G4_DESTINATION_IDENTITY` (`g4_destination_identity`) | config destination vs `last_success_destination` (same FY); LAN host resolved vs local IPs (`psutil`) | (1) `forbid_local` on and destination IPs None: BLOCK AAM-NAS-01. (2) `forbid_local` on and a destination IP is in the local addresses or is loopback: BLOCK AAM-NAS-07. (3) last-success destination set and, after `/`->`\` and rstrip and lower, differs from the current one: BLOCK AAM-NAS-08. Otherwise PASS | AAM-NAS-01 / -07 / -08 | `guards.forbid_local_destination` (default `True`, bounds: none in Field) | `*_BLOCKED` |
| G5 `G5_CANARY` (`g5_canary`) | `lan_preflight` reports `canary_present` (`.AAM_TARGET_MOUNTED` at destination root is a regular file) | canary True: PASS. canary None (unknown): BLOCK AAM-NAS-01. canary False and destination has files: BLOCK AAM-NAS-10. canary False and destination empty: BLOCK AAM-NAS-09. An approved G5 creates the marker before the mirror | AAM-NAS-01 / -09 / -10 | none (fixed rule) | `LAN_BLOCKED` |
| G6 `G6_FY_ROLLOVER` (`g6_fy_rollover`), not a G1-G5 guard but in the same module (DEC-4) | `kind` from `fy_rollover.detect_rollover`; final status of every enabled leg of the closing FY | `kind != FORWARD` (more than one FY later): BLOCK AAM-ROL-01. Any leg's final status not `is_success`: BLOCK AAM-ROL-02. Otherwise PASS (exactly the next FY and every final backup complete) | AAM-ROL-01 / AAM-ROL-02 | none | rollover is not switched; approval card on the dashboard |

Enforcement: `enforce(leg, results, approved_guards, **record)` logs every result (PASS as info, overridden BLOCK as warning, BLOCK as error). It raises `GuardBlocked` when any BLOCK is not in `approved_guards`. All results are kept in the run row (`extended_metrics.guards`). `GuardBlocked` produces the `*_BLOCKED` row. The approval is checked by the caller (`flow._apply_approval`).

### 4.2 Gates (ARCHITECTURE.md §10)

Each row is copied from §10 (ID, condition, code or check named there). Outcome: the outcome text of the table row where §10 gives one; otherwise the §10 preamble applies: "Fails means the run row gets a failure status, the Prefect run is FAILED and an alert is sent." Rows marked `—` in §10 (the "any G-check blocks" rule) are summarised in 4.3. The "Plan" column of §10 is not included (planned work, not v1 behaviour).

**10.1 Before anything runs (both legs)**

| ID | Exact condition | Outcome |
|---|---|---|
| C1 | `config.yaml` loads and validates: types, ranges, cron, bucket name, UNC path, MAC when WoL on, at least one leg enabled, source/LAN FY folder names match, no 4-digit FY names; unknown keys rejected | agent/flow cannot start |
| C2 | Requested leg is enabled (`mode=cloud` with `cloud.enabled=false` is refused) | refused |
| C3 | Backup slot free: Prefect limit `aam-backup` obtained within `maintenance.concurrency_wait_seconds` (default 3600 s) | run fails; v1 writes no row on timeout (§10 says so) |
| C4 | `backup.lock` not held by another live process (a dead or reused PID is taken over) | run does not start |
| C5 | Earlier `*_RUNNING` rows whose owner `pid:create_time` is gone: marked `*_ABANDONED`, one FAILURE email (at agent start and each pipeline start, `backup_repository.sweep_abandoned_runs`); unreadable owner falls back to `maintenance.abandon_running_after_hours` | row `*_ABANDONED` + email |
| C6 | Watchdog: each enabled leg OVERDUE (now past next scheduled run after last successful START + run budget + `dashboard.stale_grace_hours`) gives one `stale:<leg>` ACTION_REQUIRED email; skipped while a failure/action mail about the latest owed run was SENT/SUPPRESSED; repeats at most per `alerts.stale_repeat_hours` | `stale:<leg>` email |

**10.2 Cloud leg: must pass to START the sync**

| ID | Exact condition | Outcome |
|---|---|---|
| CL1 | Source path exists (`health.check_source_drive`) | `CLOUD_FAILED` (health error) |
| CL2 | Source has at least one real file at any depth (guard G1) | `CLOUD_BLOCKED` |
| CL3 | Source readable: root listable and first byte of first real file reads (`permissions.probe_source_read`) | fail (`CLOUD_FAILED`) |
| CL4 | Free space on source drive >= `health.min_free_source_gb`; skipped if unmeasurable | fail |
| CL5 | rclone binary found (`deploy\bin` first, then PATH) | fail |
| CL6 | GCS key file exists and is not empty | fail |
| CL7 | Clock within `health.max_clock_skew_seconds` of Google time, else of `w32tm /stripchart` against `health.ntp_server`. SKEWED fails. UNVERIFIED: `health.clock_unverified_policy` = `warn` (default, runs) or `block` (fails) | SKEWED: fail. UNVERIFIED: per policy |
| CL8 | Preflight probe A: source exists and can be listed (`cloud_preflight`); empty = warning only; task retried once after 30 s | fail if unlistable |
| CL9 | Preflight probe B: `rclone lsjson --max-depth 0 aam_gcs:<bucket>/<FY>` exits 0 within `cloud.preflight_timeout_seconds` | fail; cause named via `rclone_errors` |
| CL10 | Command builder re-checks source has a real file (`guards.require_source_files`) | ValueError, sync does not start |
| CL11 | Source `rclone size` not shrunk more than `guards.max_source_shrink_percent` vs last success of same FY (G2) | `CLOUD_BLOCKED` |
| CL12 | Planned deletions from `rclone sync --dry-run` (within `cloud.dry_run_timeout_seconds`) <= `guards.max_delete_files` and <= `guards.max_delete_percent` of destination (G3); retries count earlier deletions. Exit 7 from the real sync: re-measure, then BLOCKED, never retried | `CLOUD_BLOCKED` |
| CL12a | Bucket/prefix unchanged since last success of same FY (G4) | `CLOUD_BLOCKED` |
| CL13 | Cloud write permission: `rclone touch` + `rclone deletefile` of `<bucket>/_aam_preflight/probe_<run_id>` if `cloud.write_probe_enabled` | `CLOUD_FAILED` |

**10.3 Cloud leg: must hold for the run to count as SUCCESS**

| ID | Exact condition | Outcome |
|---|---|---|
| CS1 | rclone exit 0 gives `CLOUD_COMPLETE`. Exit 9 gives `CLOUD_NO_CHANGES_COMPLETE` only when final stats show 0 transfers, deletes, deleted dirs and renames; otherwise `CLOUD_COMPLETE` | status as stated |
| CS2 | No ERROR/CRITICAL lines in the final attempt (after rclone's last `Attempt k/N failed`, excluding its `succeeded` notice), no plaintext `Failed to ...`, and final `stats.errors` = 0 | exit 0 becomes `CLOUD_SUSPECT`; exit 9 becomes `CLOUD_FAILED` |
| CS3 | Exit 4 or 5 gives `CLOUD_PARTIAL`; exit 10 (`--max-duration`) gives `CLOUD_PARTIAL` with verify skipped; exits 1/2/3/6/7/8/other, timeout or spawn error give `CLOUD_FAILED` | as stated |
| CS4 | Up to `cloud.max_attempts` attempts, `cloud.retry_delay_seconds` apart, only for exit 1/4/5 not fatal in final stats, with known deletions, delay that fits budget, guards re-measured. SUSPECT, timeouts and exits 2/3/6/7/8 run once | retries or stop as stated |
| CS5 | Size check passes (V1, see 10.6) | evidence gate D3 |
| CS6 | Post-sync diff (`rclone check --combined --size-only`) completed (exit < 2) with 0 missing and 0 size-changed files | evidence gate fails: `CLOUD_VERIFY_FAILED` + alert |
| CS7 | Bucket listing (`rclone lsjson -R`) and size query (`rclone size`) both succeeded | `CLOUD_VERIFY_FAILED` + alert if not |
| CS8 | Final status is `CLOUD_COMPLETE` or `CLOUD_NO_CHANGES_COMPLETE` | terminal policy (D5): otherwise the flow raises (FAILED in Prefect) |

**10.4 LAN leg: must pass to START robocopy**

| ID | Exact condition | Outcome |
|---|---|---|
| LA1 | CL1, CL3, CL4 for the source (health checks); CL2 as G1 in `lan-guards` | `LAN_FAILED` / `LAN_BLOCKED` as the check defines |
| LA2 | robocopy binary found | fail |
| LA3 | NAS awake (only if `wol.enabled`): TCP 445 answers within 5 s, else magic packet x `wol.wake_retry_count`, then poll 445 every `wol.ping_interval_seconds` up to `wol.wake_timeout_seconds`, then `wol.stability_wait_seconds` | fail if not reached |
| LA4 | NAS host answers TCP 445 (`lan_preflight._is_smb_reachable`: hard-coded 2 s x 4 tries, about 15 s) | fail |
| LA5 | Mount canary `<dest>\.AAM_TARGET_MOUNTED` exists at destination root and is a regular file (G5) | `LAN_BLOCKED` + approval |
| LA6 | `robocopy /L /MIR /BYTES` dry-run exits < 8 within `lan.dry_run_timeout_seconds`; listing kept (`/UNILOG`) and used for the summary and `*EXTRA File` count; preflight retried once after 30 s | fail |
| LA7 | Destination writable: create, write, read back, delete `.aam_write_probe_<run_id>` at NAS root, run after the guards | `LAN_FAILED` naming the fix |
| LA8 | Service account holds `SeBackupPrivilege` when `lan.use_backup_mode` (`/ZB`), checked by `permissions.check_backup_privilege` before the dry-run | `LAN_FAILED` with the secpol fix |
| LA9 | Free space on NAS >= `/L` Bytes Copied + `lan.min_free_dest_gb` | `LAN_FAILED` with the numbers |
| LA10 | Source (`/L` Total) not shrunk (G2); planned deletions (`/L` `*EXTRA File` lines) within limits (G3); destination unchanged and not this machine (G4) | `LAN_BLOCKED` |
| — | Pre-sync destination snapshot (`lan_snapshot_before_task`): a failed walk = unknown destination count | `LAN_FAILED` |

**10.5 LAN leg: must hold for the run to count as SUCCESS**

| ID | Exact condition | Outcome |
|---|---|---|
| LS1 | robocopy ran to completion: log ends with the job summary (`Files :` row and `Ended :` line) | otherwise `LAN_SUSPECT`, even with exit 0-3 |
| LS2 | Exit code has no bit 16 (fatal) and no bit 8 (copy errors) | bit 16: `LAN_FAILED`; bit 8: `LAN_PARTIAL` |
| LS3 | Exit 0-7 and summary FAILED column = 0 and no `** FAILED:` lines | `LAN_COMPLETE` (exit 4-7 = mismatches/extras, logged as an anomaly) |
| LS4 | Exit code is a real integer (bool, None or timeout is not) | `LAN_FAILED` |
| LS5 | Up to `lan.max_attempts` attempts, `lan.retry_delay_seconds` apart, only for `LAN_FAILED` that is not a timeout, with known deletion count and a delay that fits budget; G1-G5 and access probes re-run before a repeat. `LAN_SUSPECT` runs once. Hard timeout `lan.subprocess_timeout_seconds` | retry or stop as stated |
| LS6 | Final status is `LAN_COMPLETE` | terminal policy (D5) |

Not a gate (ARCHITECTURE §10.5): post-sync snapshot or DB record failure does not fail the run (metrics skipped, logged CRITICAL). NAS shutdown only after `LAN_COMPLETE` and `lan.shutdown_after_backup` and `wol.enabled` (or after PARTIAL/FAILED if `lan.shutdown_on_all_retries_exhausted`); the result is verified by port 445 closing.

**10.6 Verification**

| ID | Exact condition | Outcome |
|---|---|---|
| V1 | Cloud size check after every cloud sync: `rclone check --one-way --size-only --checkers 4` exit 0 and rclone's `0 differences found` line and no `Failed to check` and no ERROR lines | evidence gate passes; else `CLOUD_VERIFY_FAILED` |
| V2 | Weekly cloud integrity audit: `rclone check` with MD5 hashes, both directions, `--checkers 1`, timeout `cloud.verify_timeout_seconds`. VERIFIED only if exit 0/1, diff written, completion summary present, no read-error lines, summary count consistent with diff, and 0 missing + changed + extra files (canary ignored) | VERIFIED; network/listing errors become `AUDIT_INCOMPLETE`; differences go through `core/audit_pending` (PENDING_BACKUP or VERIFICATION_FAILED) |
| V3 | Weekly LAN integrity audit: after WoL, `rclone check` source vs NAS UNC with MD5, timeout `lan.subprocess_timeout_seconds`, then shutdown | same as V2 |
| V3a | Nightly LAN transfer hash check: `rclone check --one-way --files-from-raw` on the `Copied (...)` paths (MD5), via `decide_lan_arrival`; skipped when `arrival_hash_transferred` is false, 0 copies, or byte total unknown or above `arrival_hash_max_gb` | outcome per `decide_lan_arrival` (UNKNOWN in detail, not read) |
| V4 | Result storage: one `integrity_audits` row per leg; no row = NOT_VERIFIED | display |

**10.7 FY rollover (daily 06:00 check)**

| ID | Exact condition | Outcome |
|---|---|---|
| R1 | Source path ends in a 2-digit FY folder (for example `FY26-27`), whichever legs are on (config load refuses otherwise). NAS path must end in the same FY folder while the NAS leg is on | config refused |
| R2 | Rollover when the source FY differs from the FY of today (IST, April 1 boundary) and classification is exactly the next FY on a proven clock. Clock behind: CLK-03; unproven: ROL-03; more than one FY ahead: G6 approval card | stop as stated |
| R3 | Final backup of closing FY succeeds on every enabled leg (cloud COMPLETE or NO_CHANGES, LAN COMPLETE) and G6 passes | step fails (ROL-01/02), retried daily |
| R4 | Archive old FY in GCS (gcloud, key as a file, ARCHIVE class) | failure = ROL-05 WARNING, retried daily, ACTION_REQUIRED after `rollover.archive_alert_after_days` |
| R5 | New source FY folder and placeholder; NAS folder and mount marker; `config.yaml` switched by compare-and-set under the config lock | failure before switch = ROL-04 ACTION_REQUIRED; NAS off does not stop switch |
| R6 | Each step state persisted in `rollover_journal`; crash swept as ABANDONED; INFO email says "nothing to do" only when every step is finished | — |
| R7 | New local FY folder created before final backups (`rollover.create_source_folder_early`, default on), only for exactly the next FY on a proven clock | daily mail (AAM-ROL-06) until switch; RESOLVED mail after |
| R8 | Settings never change the FY (409 from `config_edit._refuse_fy_change`); a finished rollover is never re-run when paths are restored (`rollover:reentered:<fy>`) | refused |
| R9 | Activation: next FY added on or after `rollover.overlap_activate_on` (IST), only for NONE or FORWARD classification on a proven clock; creates SOURCE folder and placeholder only; record `overlap:<fy>` written last | INFO mail once; AAM-ROL-07 on failure |
| R10 | Overlap passes: every next-FY pass passes all gates §10.1-10.6 for its own FY (G1-G5 with `guard_baseline(leg, fy)`) within the leg's shared run budget | budget used up gives `<LEG>_MISSED` for that FY |
| R11 | Final-copy rule for the April switch: a leg counts when a run row has `mode` = leg, `guards.fy` = closing FY, `started_at` >= 1 Apr 00:00 IST, and status in `FINAL_COPY_STATUSES` | a leg not counted blocks G6 (forced switch needs typed `APPROVE`) |
| R12 | Manual-only legs (`scheduled: false`): no cron, no overdue or catching-up item, no watchdog mail; April: needs one manual final copy | `<LEG>_MANUAL_FINAL_NEEDED` |

### 4.3 Blocks that are not a gate row

- Any G-check BLOCK (ARCHITECTURE §10.2, the `—` row): the run is a `*_BLOCKED` row with the guard record in `extended_metrics.guards`, nothing transferred, ONE approval request and ONE "ACTION REQUIRED - open the dashboard" email (`core.notify`, key `blocked:<leg>`, cooldown). Approving on the dashboard re-runs the pipeline with `approval_id`; `approvals.tolerance_percent` allows numbers within that tolerance of the approved ones.
- Approval is "used up atomically (`mark_approval_used`) before any transfer" (ARCHITECTURE §4 row A).
- Decision points D1-D11 (ARCHITECTURE §4) are not repeated here; see that file.

---

## 5. Alert classes, cooldown and follow-up rules (`core/notify.py`, `core/alert_class.py`)

### 5.1 Alert classes (`core/alert_class.classify(kind, key)`)

`classify` decides by `kind` first, then by key prefix. Message text is never used. An unknown kind is `action` (fail closed).

| Kind (AlertEvent.kind) | Key prefix | Class | Switch (config key, default) | Email wording the class covers (LABELS) |
|---|---|---|---|---|
| `RECOVERED` | any | `resolved` | `alerts.send_resolved` (default `True`, bounds: none in Field) | "'resolved' emails" |
| `INFO` | `test:` | `test` | none: always sent | Settings "Send test email" |
| `INFO` | `password:` | `security` | none: always sent (not switchable) | password-changed notice |
| `INFO` | any other | `info` | `alerts.send_info` (default `True`, bounds: none in Field) | "information emails (new financial year)" |
| `FAILURE` or `WARNING` | any | `failure` | `notifications.send_on_failure` (default `True`, bounds: none (no Field)) | "problem and warning emails" |
| `ACTION_REQUIRED` | `blocked:` | `decision` | `alerts.send_decision_needed` (default `True`, bounds: none in Field) | "'a backup is waiting for your decision' emails" |
| `ACTION_REQUIRED` | `stale:` | `overdue` | `alerts.send_overdue` (default `True`, bounds: none in Field) | "'backup overdue' emails" |
| `ACTION_REQUIRED` | any other | `action` | `alerts.send_action_needed` (default `True`, bounds: none in Field) | "'action needed' emails (financial year, safety check, service problems)" |
| anything else | any | `action` | `alerts.send_action_needed` | fail-closed default |

Key prefixes registered in `KNOWN_PREFIXES`: `backup:`, `missed:`, `nas_shutdown:`, `recovered:`, `blocked:`, `stale:`, `rollover:`, `audit:`, `watchdog:`, `password:`, `test:`, `approval:`, `rclone_version`. `is_enabled` treats a missing config attribute as on. A switched-off class is recorded as `DISABLED`, and the dashboard still shows the problem.

Failure delay: `core/alert_class.py` docstring says the class decides "whether the failure delay may apply". No implementation of a failure delay was found in `core/notify.py` or in a grep of `core/` for `delay`: the behaviour is UNKNOWN.

### 5.2 Delivery outcomes recorded in `notifications`

`SENT`, `SENT_PARTIAL` (accepted for some addresses, refused for others: a delivered status), `FAILED`, `SUPPRESSED`, `DISABLED`. `DELIVERED_STATUSES` = `SENT`, `SENT_PARTIAL`. Every outcome is recorded by `ManifestDB.record_notification`. `notify()` never raises.

### 5.3 Cooldown, duplicate window and incident rules

| Rule | Exact condition (from code) | Config key (default) | Result |
|---|---|---|---|
| Repeat cooldown | a prior delivered mail with the same incident (same key, same fault code, not escalated, no RECOVERED since) created within `cooldown_h` hours, where `cooldown_h = event.cooldown_hours` if set, else the global value; `cooldown_h > 0` | `alerts.repeat_cooldown_hours` (default `12`, bounds: ge=0, le=720) | `SUPPRESSED` ("same alert already sent ...") |
| Duplicate window | `event.kind != RECOVERED` and `duplicate_window_seconds > 0`; a prior delivered mail of the same key with kind rank >= this kind, not closed (`_incident_closed` false), in the same incident group, created within the window | `alerts.duplicate_window_seconds` (default `300`, bounds: ge=0, le=86400) | `SUPPRESSED` ("duplicate alert already sent ...") |
| Kind rank (escalation) | `INFO` 0, `WARNING` 1, `FAILURE` 2, `ACTION_REQUIRED` 3. A higher-ranked kind for the same key is "escalated" | none | escalation starts a new cooldown window and is threaded to the earlier mail |
| Fault-code change | a different `fault_code` from the last delivered mail | none | starts a new window (not suppressed) |
| RECOVERED | `kind == RECOVERED`: "same" is the last delivered mail if no later RECOVERED in the group; threading root is the open problem's thread | none | RESOLVED mail is threaded (`In-Reply-To`, `References`) to the incident's first mail |
| Incident closed (`_incident_closed`) | by mode: `cloud`/`lan` a later successful leg run (`leg_success_after`, FY-aware); `audit` a later VERIFIED audit; `watchdog` a later healthy watchdog check; `rollover_files` config points at the key's FY; other modes: the key's latest mail is older than `incident_quiet_days` days. On error the incident stays open | `alerts.incident_quiet_days` (default `7`, bounds: ge=1, le=90) | a closed incident starts a new cooldown window |
| Stale repeat | `stale:` mails repeat at most once per this many hours | `alerts.stale_repeat_hours` (default `24`, bounds: ge=1, le=720) | ARCHITECTURE §10.1 C6 |
| Incident group | `event.mode`, or `<mode>:<FY>` for a next-FY overlap pass | none | one FY never closes the other |
| Fallback notice (D1) | building the alert fails (DB, compose, bundle): a short plain notice is sent; the cooldown for it is process-local (in memory) | `alerts.repeat_cooldown_hours` | `SUPPRESSED` if repeated inside the window |
| Recipients | `audience` `alerts` (`notifications.recipients`), `reports` (`notifications.report_recipients`), or `both` (de-duplicated union). An empty list falls back to the other list, with a note | none | no addresses at all = `FAILED` |
| Attachments | ladder full, then report-only (no `.zip`), then none; a 552/554 or a hang-up during DATA drops one rung and resends | `alerts.attachments_max_total_kb` (default `5120`, bounds: ge=100, le=20480) | `attachments_rung` stored |
| Retries | SMTP via tenacity: attempts and back-off; 5xx replies are permanent and not retried | `notifications.retry_attempts` (default `3`, bounds: ge=1, le=10), `notifications.retry_base_seconds` (default `10`, bounds: ge=0, le=600) | `FAILED` after the last attempt |

Other alert settings in the same section, for reference: `alerts.body_max_chars` (default `1000`, bounds: ge=100, le=100000), `alerts.attach_file_names` (default `True`, bounds: none in Field), `alerts.support_log_tail_lines` (default `200`, bounds: ge=20, le=5000).

Approval reminders use `approvals.reminder_days` (default `factory lambda: [1, 2, 4, 7]`, bounds: none in Field); the rule that uses it is in `core/approvals.py` (not read for this table: UNKNOWN in detail).
