# Livebox harness port to Go (v3-go), plan 2026-11-29

Owner go (2026-11-29): port the Python livebox harness (`rclone-go` branch, `tools/livebox/`) to drive the Go product, then run S14 (14-day smoke) first and A2R (728-day lane) second on the Server 2016 box. Staging only under `C:\AAMLivebox`, production at `C:\AAMBackup` untouched. A2R starts only if S14 has FAIL == 0.

## Why a port, not a run
The Python harness (rig.py 1216 lines, run_lane.py 2281, oracles 659, calendar 538, churn 335, evidence 554, scenarios) patches Prefect flows in process with `time_machine`, seams into Python modules, and drives NSSM services. None of that exists in the Go product. Nothing of it can be pointed at `cf32331`.

## What Go already has (reuse, do not rewrite)
- In-process composed app: `app.compose`, real scheduler `App.Sched.Tick`, real runner (`c20cRunUntilTerminal`), see `v2/internal/app/e2e_report_test.go` rig.
- `testsupport`: `tempenv` (real SQLite, fake clock), `fakeclock`, `smtpsink` (AUTH, STARTTLS), `fakerclone`, `fakewin`, `diskfree`.
- Real rclone v1.76.0 at `v2/third_party/rclone/v1.76.0/rclone.exe` with a local-backend remote as the "GCS" (same as Python `variant=local`).

## Design
New integration-tagged package `v2/internal/livebox` (build tag `livebox`, so it never runs in the normal suite):
1. `calendar.go`: port of `calendar.py` (pure; box crons cloud 02:01, rollover 06:00, Sunday audit 08:00, weekly 08:00, monthly 08:30, LAN 21:01, status 09:00 and 23:30; events, expected run rows, expected mails per day).
2. `churn.go`: port of `churn.py` (deterministic source churn per day, mtime-normalised).
3. `lane.go`: lane runner. Per simulated day: set fakeclock, apply churn, `Sched.Tick` at each event time, run to terminal, record evidence. Flags: `--stamp --start --days --retention-days --approve-del-after-days --root`.
4. `oracles.go`: port of `oracles.py` checks against the Go store and mail sink (run history vs calendar, mail classes M1..M5, no `AAM_versions` inside a mirror root, orphan rclone == [], no-change LAN night has transfers == 0, audit PASS on Sunday).
5. `safety.go`: port S1..S15 that still apply (lane root under `C:\AAMLivebox`, never production roots, argv inside lane, no real SMTP, no real shutdown or WoL, free space >= 50 GB on the box, S14 reads no production state because Go product has no Prefect slot: replace with "no AamBackup service touched").
6. `cmd`: `livebox.exe` built with `GOOS=windows GOARCH=amd64 -tags livebox`, run on the box via `box_run.ps1` equivalent.
7. Evidence + report: JSONL per day plus `make_report` equivalent (markdown), pulled to `agent_runs/livebox_<stamp>/`.

Lanes in scope for this port: S14 (14 days from 2026-12-25, activation, Sunday audit, 1 Jan monthly) and A2R (728 days, retention 730, approve-del-after-days 3). Scenario pack (X01, X04l, XR1-4 ...) is out of scope until S14 and A2R pass.

## Chunks (per agent-build-process-rules: small chunks, tests and code by different agents, Opus matrix first)
1. Opus: test matrix + mapping table Python check ID -> Go oracle (one doc). Includes which Python checks have no Go equivalent and why.
2. Haiku A: `calendar.go`. Haiku B (different agent): its tests, golden-compared against Python `calendar.py` output for S14 and A2R (generate the golden once with the Python generator, commit as JSON).
3. Same split for `churn.go`, `oracles.go`, `safety.go`.
4. Sonnet: `lane.go` + `cmd`, wiring to the e2e rig.
5. Dry run locally on a 3-day lane, then S14 on the box (Haiku agent runs, per CLAUDE.md "Haiku agents for box runs"), then A2R if FAIL == 0.
6. Opus final review, findings classified expected/harness/product, appended to the newest session doc and DECISIONS_LOG.

## Constraints
- Never shut down or restart the box or this PC; no WoL, no real shutdown: spies only.
- Local C: has about 1.1 GB free; build one package at a time, build on this PC, scp binary to the box. A2R evidence size must be estimated first (the box needs >= 50 GB free).
- Real GCS is not used in these lanes (local backend), so no cloud prefix risk.
- Real code, no faking in production code; fakes live in the harness only.

## Open questions for the owner
- Is a local-backend remote acceptable for A2R (Python harness did the same), or do you want real GCS test prefixes for S14 only?
- Box free disk for A2R evidence (Python A2R size was ? , check `REPORT_LIVEBOX_A2Y26_2026-11-25.md`).
