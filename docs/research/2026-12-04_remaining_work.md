# Remaining work before the first install (2026-12-04)

This list comes from two read-only audits (phases E/F and phase G) and from the builder reports. Nothing here was tested on hardware.

## Phases E and F: weekly check, repair, watchdog, mail

Most of this is built and wired: the weekly full check on the snapshot, check nights, retry, self-repair, the watchdog, the freeze rule, the morning check and the P164 mail rules.

Needed for the first install:
1. **C1 (built on branch `mail-c1`):** warnings are dashboard-only. Today `notify` mails every warning (11 `KindWarning` faults). Only critical faults should mail, plus reports and resolve mails.
2. **P190:** a time-limit night mails only after 3 nights in a row. A builder is running.
3. **R4 in "Verify now":** `core/audit/audit.go` ~344 returns VERIFIED when nothing was compared. A builder is running.
4. **A2 (built on branch `mail-c1`):** a failed critical reminder is retried on every flush. Give it the 30-minute cooldown.
5. **A1 (built on branch `mail-c1`; the test found the bug and it is fixed):** add a restart test showing that an old abandoned run is not mailed again.

Can wait for v1.1: retrying reports and one-off mails (A4).

## Phase G: setup and installer

Today an admin cannot go from a fresh Server 2016 to a running service with only what we ship:
- the Inno Setup script has no wizard;
- `aam install --quiet` fails when there is no `config.toml`;
- the answers file is undocumented;
- no admin password is set at install;
- the install probes are built but not called;
- the doctor has no NAS rows;
- nothing builds the installer;
- RUNBOOK lacks the install commands and the `adopt_target` step after the manual first upload (P194).

Needed for the first install, in order:
1. P193 defaults (a builder is running; includes the `answers.go` NAS default).
2. An admin password in the answers file, or a `--admin-password-file` flag.
3. A clear error for an install without answers; a `--gcs-key-file` flag.
4. Install calls `RunProbes` / `RunGCSProbe`. Advisory (P105); it fails only on a bad key or bucket.
5. Doctor NAS rows (connect, share write, wake-on-LAN, shutdown) and a `first_upload` row.
6. A minimal Inno Setup wizard that writes the answers file and passes `--answers`.
7. `tools/build.ps1 -Installer` (ISCC plus SHA-256).
8. RUNBOOK: the exact install, `set-password`, rclone first upload, `aam decide adopt_target` and doctor pass steps.

Can wait for v1.1: `aam survey` and the settings-page support field.

## Doc conflicts found

- None open. The audit flagged P119 ("serial change blocks"), but P147 replaced it (report, never block), and the code matches P147.

## Trial box (phase H)

Proofs 14, 15 and 17, then the Fable top 5 (`archive/research/2026-12-04_decisions_status.md`), then 14 unattended nights.
