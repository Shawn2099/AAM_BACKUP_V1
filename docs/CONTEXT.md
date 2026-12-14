# Context: read this first

Background and working agreements, so they need not be repeated. Requirements are in `PRD.md`, owner decisions in `DECISIONS.md`, design in `ARCHITECTURE.md`, build phases in `PLAN.md`, the simulation harness in `HARNESS.md` and its inputs, flow, outputs and situations in `SIMULATION.md`, UI changes for the next round in `UI.md`, the test and acceptance matrix in `ACCEPTANCE.md`, current state and known faults in `STATUS.md`. Last updated 2026-12-04 (pointers under "Where things stand"; the rest is of 2026-12-03).

## The client

- A chartered accountancy (CA) firm with clients in India and in the US.
- Indian work follows April to March; US work follows the calendar year. Staff save **everything inside the April–March `FY…` folders**, and will be trained to keep doing so. There are no separate calendar-year folders.
- January to March, both the current and the next FY folder are in use. After 1 April staff do not use the old year's folder (P111).
- The data drive is chosen at install (P234; the client report shows `D:`). The server is a Windows Server 2016 domain controller and a file share used from staff PCs. The client stays on Server 2016 (P101), although its extended support ends 13 January 2027 (Microsoft's listed end).
- Use is mostly in the daytime; at night about nine times out of ten nobody is working. Tally being open at midnight is unlikely.
- The client server is **restarted often and is not always on**, so its uptime may be short (owner, 2026-12-04, P219). The program must be correct after any restart or long off period: missed nights, a run cut by a restart, catch-up, the watchdog, and boot-time values that come from uptime.
- About 200 GB per year; about 10 GB changes per day; under about 1 GB would change during a backup run (owner's estimates, not measured).
- The NAS is a second Windows server on the same network, normally switched off.
- Firm staff receive the mails and call us. We support by remote desktop. The client owns the bucket and the mail account.

The client is the first use case. **The application must work on any supported server** (P64).

## The product

- Core first: automatic backup to NAS and cloud, and the year rollover. It must work every time, and later parts are built on it.
- It should resolve most problems itself.
- Use existing libraries and tools; do not reinvent them (P81).
- The owner prefers simple designs. A mechanism is added only when it is shown to be worth its cost and to work.

## Open files

The first idea was no VSS: a locked file is picked up by a later night. Decided 2026-12-03: use VSS with the drive itself as fallback (P69), and skip whatever still cannot be read (P70).

## Working agreements

- Agree requirements and architecture before changing code.
- Prove behaviour by experiment or a verified source; say what is unproven.
- Roles (P126, P141): the main session plans, orchestrates and verifies; Opus and Sonnet subagents build and test; Sonnet or Haiku subagents run experiments on the trial box or the development PC. Haiku is also used for research.
- Version 1 targets Windows Server 2016 only (P140).
- Replies: plain, short, with a recommendation.
- Commit and push regularly on `aam-rclone-go`, each commit a verified piece (P133). Branch and author rules are in `../AGENTS.md`.

## Test machines

- Trial box: Windows Server 2016, reached with `ssh innoviztawinserver2016`. `E:` and `F:` are empty test drives.
- The owner gave full freedom on this box on 2026-12-03 (P132), including restarts when a step needs one (P238, replaces P143). The development PC is not restarted either.
- It runs an older AAM backup service, which may be stopped or killed when tests need it (P144). Its settings give the real bucket, SMTP login and NAS location, which may be used for tests (P145, P146). Lab work stays in `aam_lab` folders with lab names and cleans up after itself.
- The development PC is the NAS of that install and may be used as the real NAS for tests. Never wake it or shut it down.
- Keep uploads to the real bucket small; never put secrets in the repository, documents or chat.
- We have **no access to the client's server**. No second machine for NAS wake and shutdown tests yet (P63).
- Experiment reports are in `experiments/`. The locked-file and VSS experiments finished on 2026-12-03 and the box was cleaned up.

## Where things stand

- Requirements at draft 12, architecture at draft 6 (with the final stack and the edge-case rules), plan at draft 1, runbook at draft 2.
- The locked-file and VSS experiments are finished (`experiments/2026-12-03_locks_vss.md`). They answered the VSS questions on space, failure behaviour and leftovers.
- Tool research was written by a small model; only what `research/VERIFIED.md` confirms counts. The raw reports are in `archive/research/`; `research/mcp.md` and `research/code_signing.md` are unverified notes for v2.
- The build started on 2026-12-03 (P122), with phase A and the watchdog of `PLAN.md`. Progress is in `STATUS.md`.

### Pointers added 2026-12-04

| For | Read |
|---|---|
| The live pick-up page: what runs now, next steps, rules (read first) | `PROGRESS.md` |
| Current state: what runs, what passed, what is in flight | `STATUS.md`, top section |
| Order of the remaining work to release | `PLAN.md` section 0 |
| Owner decisions of 2026-12-04 | `DECISIONS.md` P199 to P217. Key ones: P204 lane set, P205 and P206 bucket policy with no program gate, P207 and P208 waivers, P209 domain controller later, P210 scale test, P211 to P215 last changes, P216 mid-trial upgrade, P217 feature freeze |
| Every open review finding and its fix branch | `reviews/FINDINGS_TRACKER.md` (the four reviews are beside it) |
| The real 14-night test: how it was installed, where its logs are, the morning check | `experiments/2026-12-04_trial_14night_deploy.md` |
| The two-year lane L20 | `experiments/L20_README.md`, to be written by branch `l20-two-year` (not written yet on 2026-12-04) |
| Readiness audit and gap list | `V1_READINESS.md` |
| Questions for the client | `CLIENT_FOLLOWUP_SURVEY.md` |
| What the client must provide, the install-day checklist and the handover | `CLIENT_PREREQUISITES.md` |

Changed on the trial box on 2026-12-04, against "Test machines" above: the older AAM install was moved aside (`C:\ProgramData\AAM_pre_v1_20261204`, `C:\Program Files\AAM Backup_pre_v1_20261204`) and the v2 release build is installed for the 14-night test. Lab lanes keep their own names and folders. **Never delete logs or evidence on the trial box** (owner rule, 2026-12-04). The 14-night test is no longer only an idea ("Ideas raised" below): it is agreed (P138, P199) and running.

## Still to be settled

- The questions in `SCENARIOS.md`, "Owner decisions needed".
- Run-time budgets inside the 7-hour window; set during the build.

## Ideas raised, not decided

- A small script run once on the NAS to do its manual setup steps.
- About two weeks unattended as the test for "version 1 is done".

## To be checked when we can

- NAS wake, shutdown and connection on real servers (an unresolved Windows error 1312 was seen before).
- Free space and existing Windows snapshots on the client's server.
- Office upload speed, which decides how long the first upload takes.

- 2026-12-14: the client uses Zoho every day. The UI (except the Dashboard layout and animation) and the reports follow Zoho UX patterns and look, so the screens feel familiar. See docs/ui/ZOHO_CASE_STUDY.md.

- 2026-12-14: branch flow. Push work branches to GitHub regularly. A finished branch goes by pull request into `staging` (made from `main` on 2026-12-14; the old `development` branch is stale and not used). `staging` goes to `main` only when the owner is fully satisfied. 2.1.1 is PR #154 (2.1.1-fixes to staging), draft until the manual click-through test passes.
