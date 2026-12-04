# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

@AGENTS.md

## What this is

AAM Backup v2: one Windows service (`aam.exe`, Go module `aam` in `v2/`) that mirrors a source folder to a NAS (SMB) and a Google Cloud Storage bucket using a pinned `rclone.exe` v1.76.0. It adds safety guards, financial-year handling (Indian FY, April–March, IST), email alerts, reports and an HTTPS dashboard. Targets: Windows Server 2016 and Windows 10/11. Ransomware protection is out of scope.

## Commands

Run Go commands from `v2/`.

```powershell
go test ./...                                             # unit and component tests (fake rclone/NAS/cloud/mail)
go test ./internal/core/guard/                            # one package
go test ./internal/core/audit/ -run TestAuditNothingToDoVerified -v   # one test
go test ./internal/paths/                                 # includes the import-layer rule (PTH-005)
go vet ./...
go vet -tags livebox ./internal/livebox/ ./internal/app/  # tagged files are skipped by plain vet
go test -tags livebox ./internal/livebox/                 # tests of the simulator's own parts
```

From the repo root:

```powershell
.\tools\ci.ps1      # vet, livebox vet, tests, govulncheck if installed
.\tools\build.ps1   # dist\aam.exe (windows/amd64, CGO off); also regenerates the tracked dist\THIRD_PARTY_LICENSES.txt
```

- `build.ps1` needs `v2\third_party\rclone\v1.76.0\rclone.exe` (not in git).
- Golden files: `-update` rewrites them (refused when `CI=1`). Only packages that import `testsupport/goldens` or define the flag accept it.
- Tests needing real things are gated and otherwise skip or are not compiled: build tag `integration` (network, GCS, NAS; `AAM_INT_*` / `AAM_TEST_*` variables, listed at the top of each test file), or `AAM_TEST_RCLONE=<path to rclone.exe>`.
- Build tag `testseams` enables the `AAM_HOME` and `AAM_TOOL_RCLONE` overrides on Windows. Release builds must ignore them.
- `internal/rclone/locked_proof_windows_test.go` (gated by `AAM_TEST_RCLONE`) is the real-rclone proof of P70: an exclusively opened or byte-range-locked source file is skipped and named, deletions and other files go on, and the pass ends SKIPPED_FILES. It passes. It runs the product's own pass pieces, skip rerun included, on the live drive. ACL deny is not tested (F6). Older findings: `docs/archive/LOCKED_FILES_PROOF.md`.

### Live-box simulator

A multi-day simulation of the real composed app: `TestLiveboxLane` in `internal/app/livebox_*_test.go`, with helpers and oracles in `internal/livebox`. It is selected by `-lb.*` flags (`-lb.lane`, `-lb.stamp`, `-lb.days`, `-lb.root`, default `C:\AAMLivebox`) and skips when `-lb.lane` is empty. `tools/livebox_go/box_run.ps1` runs the compiled test binary detached on the trial box. It must never touch `C:\AAMBackup` (production).

## Architecture

`cmd/aam` calls `cli`, which dispatches verbs and enters service mode through `app`, the composition root.

**Layers, imports go downward only** (enforced by `internal/paths/imports_test.go`; a new package must be added to its tables):

- L0 pure (no I/O, no `time.Now()`; time is passed in): `buildinfo`, `core/{status,faults,fy,schedule,guard,verify,target}`, `password`
- L1 platform: `paths`, `winsys`, `applog`, `runlog`, `config`, `secrets`, `store`, `mail`, `clockcheck`, `source`
- L2: `rclone`, `cloud`, `nas`
- L3, in this order (earlier never imports later): `notify`, `report`, `core/audit`, `core/maint`, `core/runner`, `core/sched`
- L4, in this order: `doctor`, `setup`, `restore`/`support`, `web`/`watchdog`, `app`, `cli`

**Each external thing has one owner package**: SQLite and all SQL in `store`; Windows APIs and system tools in `winsys`; starting rclone in `rclone`; SMTP in `mail`; TOML in `config`; PDF in `report`. `testsupport/...` is imported only from tests and `testseams` builds.

**Run flow.** There is no scheduler library: `core/sched` ticks every minute, compares each `(job, target)`'s latest due time with the `runs` table, and queues or records MISSED. `core/runner` executes an *occurrence* `(job, target, scheduled_for)` as 1–3 *passes* (one per active FY folder, one run row each). It takes measurements, `core/guard.Decide` (pure) chooses the mode, the target (`cloud` or `nas`) runs rclone, and verification follows. `notify` turns finished rows into incidents; it is the single path to mail.

Rules that follow from this design:

- Business decisions belong in the pure L0 packages (table-tested); L3 only gathers facts and applies results.
- A missing guard measurement means FAILED, not "assume fine".
- Unit tests that hand-feed inputs can hide broken wiring between `runner` and `notify`; check what the real caller passes.

## Documents

- **Read `docs/PROGRESS.md` first** (the live pick-up page: what runs now, next steps, rules), **then `docs/CONTEXT.md`**: client background, working agreements, test machines and open questions. Then `docs/DECISIONS.md`, `docs/PRD.md`, `docs/ARCHITECTURE.md`, `docs/STATUS.md`.
- When the owner decides or explains something new, write it into these documents in the same session.
- All earlier documents were archived on 2026-12-03 as stale: `docs/archive/`. They are source material only, **not binding**.
- The owner's newest decisions win. The code is the record of current behaviour, not of intended behaviour.
- Code comments such as "13 s6.4" refer to spec 13, section 6.4, in `docs/archive/v2-lean/plan/`; `D-nnn` entries are in `docs/archive/decisions/DECISIONS_LOG.md`.
- The archived plan docs mention a `v2-lean` branch and a v1 Python tree; this branch has neither. Follow the branch rules above.
