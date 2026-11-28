# 05 - Test strategy and matrix

Status: rev 1, 2026-11-27. Binding for test writers and reviewers. Roles and the frozen-test rule come from `00` section 5;
this file adds layers, tooling, the per-module index and the global rules. The full row-by-row matrix lives in each module
spec's own test table (the spec owns its prefix, `00` section 4); this file indexes them and does not copy rows.

## 1. Layers

| Layer | Name in spec tables | Build tag / run | What it covers | Allowed I/O |
|---|---|---|---|---|
| L-A | `unit` (also `property`, `fuzz`, `golden`) | none; `go test ./...`; runs on Windows and Linux | L0 pure packages (`status`, `faults`, `fy`, `schedule`, `guard`, `verify`, `password`, `rclone` parsers) and pure functions of other packages. Table-driven, edge values listed in the spec row. | none; time is passed in |
| L-B | `component` | none; `go test ./...` | One package with its real collaborators except external tools: real SQLite in `t.TempDir()`, real SMTP test server, `fakerclone`, fake clock, fake NAS dir. | temp dirs, loopback sockets |
| L-C | `integration` (also `integration(trialbox)`, `(VM)`, `(VM share)`, `(owner present)`) | `-tags integration`; Windows Server 2016 VM or the trial box | Real Windows APIs, real `rclone.exe`, real SMB share, DPAPI, SCM, ACLs, real GCS under `aam-v2-test/` (trial box only). | real |
| L-D | `E2E-nnn` (`04_FLOWS.md` s27) | `-tags testseams` (`AAM_FAKE_NOW`, tool path override, loopback NAS); a few need the VM or trial box (E2E-037, 124, 172, 183) | A whole flow through `app` with fakerclone, fake clock and a fake or loopback NAS. | temp dirs, loopback |
| L-E | `LIVE-nn`, `SOAK-nn`, `CHAOS-nn` | trial box; defined in `07` | Release evidence, not part of `go test`. | real |

Rule of placement: a behaviour is tested at the lowest layer that can observe it. L-C and L-D rows exist only for what lower layers
cannot prove (real OS behaviour, wiring, ordering across modules).

## 2. Who writes tests, who writes code

- Test writer (Haiku, agent 1) works from the module spec, `03`, the chunk entry and the spec's test rows only. It never sees or writes the
  production code of that chunk. It runs the tests, proves they fail on the old code (output in the commit body), commits as `M<m>-C<nn>-T`.
- Code writer (Haiku, a different agent) makes the frozen tests pass, commits as `M<m>-C<nn>-C`. It may not edit, skip, weaken or delete any
  test, golden file or fixture. A wrong-looking test is reported; it goes back to the test writer or Opus.
- 2 failed attempts -> freeze, escalate to Sonnet; Sonnet cannot fix or needs an interface change -> Opus (`00` s5.4).
- New cases found later are added as the next number in the owning spec's table (never reused; deleted tests are marked RETIRED) by the
  test writer or Opus, then frozen like any other.
- Scope guard (`00` s5.5) runs before every sub-chunk is accepted: any `_test.go` changed or deleted in a code sub-chunk, any new `t.Skip`,
  `//go:build` tag, `testseams` use or golden change flags it for Opus.

## 3. How to run

All from `v2/`, `CGO_ENABLED=0`.

| Purpose | Command |
|---|---|
| Fast loop for one package | `go test ./internal/<pkg>/...` |
| Everything pure and component (Windows and Linux) | `go test ./...` |
| Race check on concurrent packages (`runner`, `sched`, `notify`, `store`) | `go test -race ./internal/core/... ./internal/notify/... ./internal/store/...` (race needs cgo only on the dev PC; skipped there only by explicit owner note, not by test code) |
| Vet | `go vet ./...` |
| Windows integration (VM) | `go test -tags integration ./internal/<pkg>/...` |
| E2E with seams | `go test -tags testseams ./internal/app/... ./e2e/...` (exact package path fixed by the M1 chunk that creates `testsupport`) |
| Fuzz (schedule grammar) | `go test -fuzz=Fuzz -fuzztime=60s ./internal/core/schedule/` (seed corpus is committed and runs under plain `go test`) |
| Layer-import check | test `PTH-005` (in `go test ./...`) fails on a forbidden import (`01` s2) |
| Milestone close-out | full `go test ./...` + `-tags integration` on the VM + mutation checks (s6) + Opus diff review |

Never run: real NAS shutdown or WoL on the development PC (loopback would power it off); real GCS outside the trial box and `aam-v2-test/`.

## 4. Fake tools and golden logs

- **fakerclone** (`internal/testsupport/fakerclone`, prefix TSU): a small Go program built by the test, selected through the tool-path override
  (testseams). It is driven by a script file (ordered list of expected argv + canned stdout/stderr/exit code/delay) and fails the test on an
  argv mismatch, so the catalogue argv (`03` s13) is pinned by every component test that uses it. It can simulate hang (timeout and tree kill),
  crash mid-output, and truncated JSON lines.
- **Golden logs**: real `rclone` output (JSON `--use-json-log` lines, `--stats`, check and size outputs) captured once on the trial box or
  VM (spikes SPK-nn in `03` s17) and stored under `testdata/rclone/`. They feed the pure parsers (`RCL` unit rows) and fakerclone scripts.
  Hand-written logs are allowed only as additions and are marked as synthetic in the file name.
- **Other fixtures**: `testdata/config/*.toml` (CFG), golden mail/HTML/CSV/PDF-text files (RPT), fault text golden (FLT).
- **Golden rule**: a golden file changes only when the spec changes or a spike result changes it, with an Opus-approved reason in the commit.
  Regenerating a golden to make a test pass counts as weakening (s7).
- **Fake clock**: all time-dependent code takes the time as an argument or through the clock seam; tests use `AAM_FAKE_NOW` or injected
  time, never `time.Sleep` for scheduling decisions.
- No secrets, real passwords, keys or client data in any fixture or golden (public repo).

## 5. Per-module index

Prefix = test ID prefix (`00` s4). Ranges are the lowest and highest IDs present in the spec at rev 1 (numbering has gaps by design; the
ranges are not counts). Count = rows in the spec table. Layers are those named in the spec's rows. Milestones are those named in the rows
(`M0`..`M7`); the exact chunk assignment is in `06_MILESTONES/`.

| Module | Spec file | Prefix | ID range | Rows | Layers used | Milestones |
|---|---|---|---|---|---|---|
| config + secrets | `02_MODULE_SPECS/01_config.md` | CFG, INT-CFG | CFG-001..299; INT-CFG-201..202 | 76 + 2 | unit, component, integration | M0 (most), M1, M2, M3, M4, M5, M6 |
| store | `02_MODULE_SPECS/02_store.md` | STO, INT-STO | STO-001..054; INT-STO-001 | 51 + 1 | component, unit, integration | M0, M1 (most), M2, M5, M6 |
| status | `02_MODULE_SPECS/03_status.md` | STA | STA-001..034 | 34 | unit | M0, M1, M2, M6 |
| faults | `02_MODULE_SPECS/04_faults.md` | FLT | FLT-001..019 | 19 | unit | M1, M2 |
| fy | `02_MODULE_SPECS/05_fy.md` | FY | FY-001..408 | 69 | unit (tables, state machine) | M0, M4 |
| schedule | `02_MODULE_SPECS/06_schedule.md` | SCD | SCD-001..055 | 35 | unit, property, fuzz | M1 |
| runner + maint | `02_MODULE_SPECS/07_runner.md` | RUN, INT-RUN | RUN-001..399; INT-RUN-001..002 | 165 + 2 | component, unit, integration | M0..M4, M6 |
| sched tick | `02_MODULE_SPECS/08_sched_tick.md` | TCK | TCK-001..203 | 36 | component, property | M1 (most), M2, M3, M4, M6 |
| guard + source | `02_MODULE_SPECS/09_guard.md` | GRD, INT-GRD | GRD-001..242; INT-GRD-201..205 | 77 + 5 | unit, component, integration | M2, M4, M6 |
| rclone | `02_MODULE_SPECS/10_rclone.md` | RCL, INT-RCL | RCL-001..100; INT-RCL-001..011 | 100 + 11 | unit, property, component, integration | M0 (most), M2, M3, M6 |
| cloud | `02_MODULE_SPECS/11_cloud.md` | CLD, INT-CLD | CLD-001..018; INT-CLD-001..005 | 18 + 5 | unit, component, integration (trial box, test prefix), acceptance | M0, M2 |
| nas | `02_MODULE_SPECS/12_nas.md` | NAS, INT-NAS | NAS-001..043; INT-NAS-001..009 | 43 + 9 | unit, component, integration (VM share, VM pair, owner present) | M3 |
| verify + audit | `02_MODULE_SPECS/13_verify.md` | VER, INT-VER | VER-001..199; INT-VER-001 | 57 + 1 | unit, component, integration | M2, M3, M6 |
| notify | `02_MODULE_SPECS/14_notify.md` | NTF, INT-NTF | NTF-001..052; INT-NTF-001 | 52 + 1 | unit, component, integration | M1, M2, M3, M4, M6 |
| mail | `02_MODULE_SPECS/15_mail.md` | MAIL | MAIL-001..018 | 18 | unit, component (real SMTP test server) | M1, M6 |
| report | `02_MODULE_SPECS/16_report.md` | RPT | RPT-001..024 | 24 | unit, golden, component | M6, M7 |
| web + password | `02_MODULE_SPECS/17_web.md` | WEB, INT-WEB | WEB-001..902; INT-WEB-001..002 | 185 + 2 | unit, component, integration | M4/M5, M5 (most), M6 |
| cli | `02_MODULE_SPECS/22_cli.md` | CLI | CLI-001..040 | 40 | unit, component | M0, M1 (most), M2, M4, M5, M6 |
| restore | `02_MODULE_SPECS/23_restore.md` | RST, INT-RST | RST-001..019; INT-RST-001..002 | 19 + 2 | component, integration | M6, M7 |
| support bundle | `02_MODULE_SPECS/24_support.md` | SUP | SUP-001..011 | 11 | unit, component | M6 |
| runlog + applog | `02_MODULE_SPECS/25_runlog_applog.md` | LOG | LOG-001..112 | 21 | unit, component | M0, M1 |
| app / lifecycle | `02_MODULE_SPECS/26_app.md` | APP, INT-APP | APP-001..020; INT-APP-001..002 | 20 + 2 | unit, component, integration | M1 (most), M5, M7 |
| clockcheck | `02_MODULE_SPECS/27_clockcheck.md` | CLK, INT-CLK | CLK-001..020; INT-CLK-001 | 20 + 1 | unit, component, integration | M2, M4 |
| paths + buildinfo | `02_MODULE_SPECS/28_paths_buildinfo.md` | PTH, INT-PTH | PTH-001..016; INT-PTH-001 | 16 + 1 | unit, component, integration | M0, M1 |

Prefixes WDG (watchdog, 18), DOC (doctor, 19), SET (setup, 20), WIN (winsys, 21), TSU (testsupport, 29) and INS (installer script, 30): R3: their spec files exist; the specs own their rows and ids (TSU-001..013 fakerclone, TSU-020..025 fakeclock, TSU-030..034 smtpsink, TSU-040..042 tempenv are spec 29's; 06_MILESTONES/M0.md cites those ids). A prefix with no rows yet in its spec may not be claimed as covered (`08_TRACEABILITY.md` lists such rows as OPEN). `INT-WIN-nnn` IDs are also owned by the winsys spec. `PTH-005` is the layer-import check and is
defined in `28_paths_buildinfo.md` (referenced from `02_store.md` and `01` s2).

### End-to-end index (`04_FLOWS.md` s27)

| Range | Flow | Range | Flow |
|---|---|---|---|
| E2E-001..020 | F-NIGHTLY-CLOUD | E2E-125..133 | F-WATCHDOG |
| E2E-021..037 | F-NIGHTLY-NAS | E2E-135..145 | F-NOTIFY |
| E2E-040..059 | F-FY | E2E-150..157 | F-AUDIT |
| E2E-060..065 | F-G1 | E2E-160..164 | F-REPORTS |
| E2E-070..078 | F-TARGET-GUARD | E2E-165..168 | F-MAINT |
| E2E-080..093 | F-G3 | E2E-170..172 | F-RESTORE |
| E2E-095..100 | F-RETRY | E2E-175..183 | F-SETUP |
| E2E-105..113 | F-CATCHUP | E2E-185..190 | F-START / F-STOP |
| E2E-115..124 | F-CRASH | E2E-195..199 | F-UPGRADE / F-ROLLBACK |
| | | E2E-200..205 | F-SETTINGS |
| | | E2E-210..214, 219..220 | F-CLOCK |
| | | E2E-215..218 | F-DB-RESTORE |

185 E2E IDs are used in the flows file at rev 1. Needing the VM or trial box: E2E-037, E2E-124, E2E-172, E2E-183. The milestone of each
E2E row is the milestone that completes the last module the flow needs; `06_MILESTONES/` fixes it.

### E2E id to milestone (GAP-1 fix)

Rule: an E2E row closes in the milestone named in its own `M` column in `04_FLOWS.md` (the milestone that completes the last module the row needs). A flow's "closing milestone" is the highest `M` among its rows; the earlier milestones close the rows tagged with them. Rows tagged `SPK-nn` close with that spike; `M3 (acceptance)` closes with chunk M3-C20. Milestone files do not repeat the ids: each `Mn.md` exit gate includes "all E2E rows tagged `Mn` in `04_FLOWS.md` (this table) green".

| E2E range | Flow | Rows tagged (milestones present) | Closing milestone |
|---|---|---|---|
| E2E-001..020 | F-NIGHTLY-CLOUD | M0, M1, M2, M5 | M5 |
| E2E-021..037 | F-NIGHTLY-NAS | M3, M3 (acceptance), M4 | M4 |
| E2E-040..059 | F-FY | M4 | M4 |
| E2E-060..065 | F-G1 | M2, M4 | M4 |
| E2E-070..078 | F-TARGET-GUARD | M2, M4 | M4 |
| E2E-080..093 | F-G3 | M2, M5 | M5 |
| E2E-095..100 | F-RETRY | M2, M3 | M3 |
| E2E-105..113 | F-CATCHUP | M1, M4, M6 | M6 |
| E2E-115..124 | F-CRASH | M1, M2, M4, M7 | M7 |
| E2E-125..133 | F-WATCHDOG | M1 | M1 |
| E2E-135..145 | F-NOTIFY | M1, M2, M6 | M6 |
| E2E-150..157 | F-AUDIT | M6 | M6 |
| E2E-160..164 | F-REPORTS | M6, M6/M7 | M7 |
| E2E-165..168 | F-MAINT | M1, M4 | M4 |
| E2E-170..172 | F-RESTORE | M2, M5, M6 | M6 |
| E2E-175..183 | F-SETUP | M1, M1 (CLI) / M7 (wizard), M3 | M7 (wizard row E2E-17x; CLI rows M1, M3) |
| E2E-185..190 | F-START / F-STOP | M1 | M1 |
| E2E-195..199 | F-UPGRADE / F-ROLLBACK | M7 | M7 |
| E2E-200..205 | F-SETTINGS | M5 | M5 |
| E2E-210..214, 219..220 | F-CLOCK | M2, M4 (219, 220 = M4) | M4 |
| E2E-215..218 | F-DB-RESTORE | M1 (215..217), M2 (218) | M2 |

F-DB-RESTORE: E2E-215..217 close in M1 (owner chunk M1-C25: app lifecycle step 3 runs `quick_check` and auto-restore, with `store` backup/AutoRestore from M0-C08 and M1 store chunks); E2E-218 (marker adoption after restore) closes in M2 (target guard). The 05 s5 sentence above is therefore satisfied by this table.

## 6. Mutation checks of key conditions

Purpose: prove the tests detect a wrong key condition, not just that they pass. Run by Opus at every milestone close-out (`00` s7) and on every
chunk that touches a key condition.

Procedure for each `MUT-nn`: change exactly one condition in the production code as described, run the listed test set, record that at least one
test fails (the mutant is "killed"), then revert. A surviving mutant means a missing test: a new row is added to the owning spec (s2), frozen, and
the check is repeated. Mutations are done by hand or script on a scratch branch and are never committed.

Mutation operators: flip a comparison (`<` to `<=`, `>` to `>=`), off-by-one on a bound, negate a boolean, swap `&&`/`||`, delete an early return
or a guard check, skip a persisted write, change an order of two steps, replace a constant by a neighbouring value, return the success status
on an error path.

Registry (owned here; a new `MUT-nn` takes the next number; the kill set names the rows of the owning spec and is completed by Opus at M-close):

| ID | Key condition (module) | Mutation | Must be killed by (spec rows) | Milestone |
|---|---|---|---|---|
| MUT-01 | G1: source has at least one real file (guard) | treat an empty or all-excluded source as OK | GRD rows on G1 + E2E-060..065 | M2 |
| MUT-02 | G3: mass-delete cap and percent boundary (guard) | `>` to `>=` and the reverse at the cap and at the percent edge | GRD rows on G3 edges + E2E-080..093 | M2 |
| MUT-03 | target guard: marker missing or id differs blocks (guard) | pass when the marker is absent or the id differs | GRD target-guard rows + E2E-070..078 | M2 |
| MUT-04 | guard verdict order TARGET, G1, G3 (guard/runner) | swap two checks | GRD verdict-order row + RUN rows | M2 |
| MUT-05 | COPY_ONLY never deletes (runner/rclone argv) | build `sync` argv in COPY_ONLY | RCL argv rows + RUN rows | M2 |
| MUT-06 | rclone outcome classification: exit code and log scan (rclone) | exit 9 or log error mapped to success | RCL classification rows | M0 |
| MUT-07 | status taxonomy: which statuses are good, which close incidents (status) | add a failed status to the good set | STA rows | M0 |
| MUT-08 | non-success terminal status must not be recorded as success (runner) | write success on error path | RUN rows + E2E nightly | M1 |
| MUT-09 | schedule due-time math in IST, DST-free edges, midnight and month end (schedule) | off-by-one minute or wrong zone | SCD rows, property tests | M1 |
| MUT-10 | FY derivation at 03-31 / 04-01 boundary (fy) | `>=` to `>` on 04-01 | FY rows + E2E-040..059 | M0 |
| MUT-11 | previous-FY final-run state machine and deadline (fy) | skip the deadline check | FY state rows + E2E F-FY | M4 |
| MUT-12 | cloud verify decision (verify) | treat a diff count > 0 as pass | VER rows | M2 |
| MUT-13 | incident deferral, repeat and RESOLVED (notify) | send first mail while deferred; never close | NTF rows + E2E-135..145 | M2 |
| MUT-14 | config validation bounds (config) | widen a bound by one | CFG edge rows | M0 |
| MUT-15 | secret in config is rejected (config) | accept a secret key | CFG-005 | M0 |
| MUT-16 | web auth, CSRF and decision recording (web) | skip the session check; accept cross-site POST | WEB rows | M5 |
| MUT-17 | catch-up and MISSED counting (sched tick) | count the due row itself | TCK rows + E2E-105..113 | M1 |
| MUT-18 | crash sweep marks orphaned runs (runner/app) | skip the sweep | RUN/APP rows + E2E-115..124 | M1 |
| MUT-19 | retention deletes only what it should (runlog) | purge a newer file | LOG retention rows | M1 |
| MUT-20 | restore never overwrites (restore) | allow an existing target folder | RST rows | M6 |
| MUT-21 | occurrence good = NEWEST row per (occurrence, fy) (runner/notify, 03 s18.1) (R3) | use "every row" so a healed FAILED row stays bad, or use the OLDEST row | RUN/NTF rows + E2E-017, E2E nightly retry rows (healthcheck `/fail` vs `<url>`, NAS Finish after a healed blip) | M3 |
| MUT-22 | adopt of an empty target only with `first_run:<target>` (guard) (R3) | adopt when the flag is absent | GRD target-guard rows + E2E-070, E2E-070b | M2 |
| MUT-23 | time-based no-output stall trip `rclone.no_output_minutes` (rclone) (R3) | compare with `>` the wrong unit, or never trip when no stats line arrived | RCL stall rows + E2E-012b | M0 |
| MUT-24 | audit `--one-way` unless newest backup row is good SYNC with `deletes_held=false` (verify/runner) (R3) | invert the test, or look at the oldest row | VER rows + E2E-154 | M6 |
| MUT-25 | crash-loop guard counts only `crash` rows; rollback and upgrade stops do not (runner) (R3) | count `upgrade`/`stop` rows | RUN sweep rows + E2E-120, E2E-121 | M1 |
| MUT-26 | overdue suppressed only by ACTION incidents with a repeat cadence (watchdog) (R3) | suppress on any open incident | WDG rule-3 rows | M1 |

The registry is the minimum. Opus adds rows when a review finds a condition that no listed mutant covers. A milestone closes only when every
`MUT-nn` whose milestone is at or before it is killed.

## 7. Global rules

1. **No skipped tests.** No `t.Skip`, `t.SkipNow`, commented-out test, `-run` filter in CI, or build tag added to hide a test. Tests that need
   the VM or trial box carry the `integration` tag by design (spec row says so) and are run at milestone close-out; they are never skipped
   on that box.
2. **No weakened assertions.** Removing or loosening an assertion, dropping a case, widening a tolerance, replacing an exact match by a
   substring or `!= nil`, or regenerating a golden without an Opus-approved reason fails review (`00` s5.3).
3. **Every acceptance row has a test ID.** Each acceptance criterion in a chunk (`06`), in `07` and in `08_TRACEABILITY.md` names at least one
   test ID (`<PFX>-nnn`, `INT-<PFX>-nnn`, `E2E-nnn`, `LIVE-nn`, `SOAK-nn`, `CHAOS-nn`). A criterion without one is a plan defect and is
   escalated to Opus; it is not built.
4. **Every catalogue name is tested.** Each status, fault code, config key, constant and argv template in `03` is referenced by at least one
   test row (traceability check in `08`).
5. **Tests fail first.** A new test is accepted only with recorded evidence that it failed on the old code.
6. **Frozen tests.** Only the test writer or Opus changes a test after it is frozen (s2).
7. **Determinism.** No real network (except the named integration rows), no wall-clock sleeps for logic, no dependence on test order,
   `t.TempDir()` for all files, fixed seeds for property and fuzz tests (failing seeds are saved to the corpus).
8. **IDs are never reused.** A deleted test keeps its number, marked RETIRED in the owning spec.
9. **Safety.** No real NAS shutdown or WoL on the development PC; real GCS only on the trial box under `aam-v2-test/`; no secrets or client data
   in fixtures.
10. **Milestone gate.** `go test ./...` green, VM integration green for that milestone, its mutants killed, Opus review recorded.
