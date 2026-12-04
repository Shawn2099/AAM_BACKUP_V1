# AAM Backup: build plan (draft 1, 2026-12-03)

How `ARCHITECTURE.md` (draft 6) is built. Decisions are in `DECISIONS.md` (P117–P122 belong to this plan). Paths are under `v2/internal/`.

**Target (P140):** version 1 is built and proven for Windows Server 2016 only. Windows 10 and 11 get no build work, tests or proofs in version 1; on them the program is unsupported, not blocked.

**Fresh install (P148):** old databases and installs are not carried over. No effort goes into converting data from earlier builds; the existing install on the trial box may be removed and replaced. Database changes during the build still go in as numbered migrations, so that upgrades work from version 1 onwards, but they do not have to handle every old state.

**Experiments (P141):** Sonnet or Haiku agents run experiments on the trial box or the development PC; the main session reads and checks their reports.

## 0. Plan from 2026-12-04: remaining work to the v1 release

This section is the current plan. It replaces the order table in section 7 and the phase order in section 2 for what is left. The order is the owner's. Feature freeze is in force (P217): each step is a fix or a proof, never a new feature. State of each step: `STATUS.md`, top section. Findings: `reviews/FINDINGS_TRACKER.md`. Gates: `ACCEPTANCE.md` section 2.

| # | Step | What it is | Gate | Depends on |
|---|---|---|---|---|
| 1 | Review fixes | Merge `p211-p212-fixes` (P211 to P215), `fix-pipeline-r1` (R1-1 to R1-9), `fix-upgrade-path` (R4-1, R4-2, R4-5), `fix-store-growth` (R3-1 to R3-9). Then the held clock and year fixes R2-1 to R2-5, after P215 is merged. Each fix has a test that fails on the old code. Update the tracker at each merge | G8 | — |
| 2 | Night-7 upgrade | Upgrade the running 14-night install once, around night 7, to the build with P211 to P215 (P216). First upgrade over a running service on Server 2016. The nights before and after both count | G4, G6 | 1 (the build with P211 to P215) |
| 3 | L20: 14-day stage, then two years | The combined lane on the real NAS share (P204). First a 14-day stage; when it judges clean, extend to 731 lab days. It holds at 22:30 until the real 23:00 runs end. Evidence is copied off the box and never cleaned up | G3 | — (branch `l20-two-year`) |
| 4 | Scale test | On the trial box with local stand-ins for NAS and cloud, at the client's file count, about 434,000 files (P210). After L20 is launched. The two speed-ups (partial-file scan only after a crashed run; reuse of destination listings) are decided after it | — (`V1_READINESS.md` gap 6) | 3 launched |
| 5 | Restore and hand-first-upload trials | Restore a whole year folder from the NAS and from the cloud with `aam restore` (P214); one file and one older version by hand. Hand first upload with rclone, then install, then `aam decide adopt_target` (P194, P196) | — (gaps 5, 14) | 1 |
| 6 | Short lanes | L00 (14 lab days, real NAS share), L01 (14), L02 (10), by the pass rule of `ACCEPTANCE.md` section 6a. A denied file must be exercised (P70) | G2 | 1 |
| 7 | Release checks | Release build ignores lab settings; `go vet`, tests with the real rclone, `govulncheck`; licences file regenerated. Running now; rerun on the final build | G7 | 1 for the final run |
| 8 | Domain-controller test | Promote the trial box to a domain controller and test there. Only after the 14 nights and the two-year lane (P209) | — (gap 18) | 2, 3, and the 14 nights ended |
| 9 | Client prerequisites | The follow-up survey (`CLIENT_FOLLOWUP_SURVEY.md`, P172); the client's move to year folders (P173); shadow storage placed on another drive (P175) | — | client |
| 10 | Client install | `RUNBOOK.md` | — | all gates; 9 |

**In parallel:** front-end work with Google Stitch, on the `ui` branch, after the feature-freeze work. It does not block the steps above.

**Running through all of it:** the 14 real nights (G4), started 2026-12-04, to about 2026-12-18. A morning check each day (`experiments/2026-12-04_trial_14night_deploy.md`).

**Not placed in this order:** `V1_READINESS.md` section 6 lists further gaps that block v1 (watchdog proof 15, dashboard checklist, weekly check and repair on the real destinations, offline and NAS-off nights, snapshot trouble, antivirus on the unsigned build). Those that L20 carries are shown by step 3 (P204); the owner has not placed the others.
