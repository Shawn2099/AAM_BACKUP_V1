# AAM Backup v2 (Go) - Build Plan: START HERE

Status: build plan, rev 1, 2026-11-27. Written by the lead planner (Opus).
Binding architecture: `docs/v2-lean/GO_ARCHITECTURE_V3.md` **rev 3** (R3: the ERRATA entries and the review-round fixes are folded into it; rev 3 supersedes every other architecture or review doc; the surviving reference docs are `GO_SPIKE_RESULTS.md`, `M0_SPIKE_RESULTS.md`, `REF_V1_FEATURE_INVENTORY.md`, `DESIGN_DECISIONS.md`).
Where this plan's `03` and a module spec disagree, `03` wins; where `03` and the architecture disagree, `ERRATA.md` (kept as the audit trail, with its R3 section) says which and why.

Test machine: the trial box, the VM and the test server are one machine. See the "Test machine" section of `OWNER_DECISIONS_2026-11-28.md` (decision 13).

---

## 1. What this plan is

A complete, step-by-step plan to build AAM Backup v2: one Windows service (`aam.exe`) that mirrors one
source folder of an accounting firm's Windows Server 2016 to one Google Cloud Storage bucket (cloud leg)
and one Windows NAS on the LAN (nas leg) using `rclone.exe` v1.76.0, with safety guards, a scheduler,
an email path (Gmail SMTP), a small HTTPS dashboard, reports, and an installer.

The plan is written so that **any engineer or AI agent, including a small model working on one small
chunk, can build the product without guessing**. Every behaviour, state, flag, status, config key,
error code, file path and acceptance criterion is named in one place and referenced everywhere else.

No code listings are given. Signatures, field lists and tables are.

---

## 2. Reading order

| Order | File | Read it when |
|---|---|---|
| 1 | `00_README_START_HERE.md` (this file) | always, first |
| 2 | `03_DATA_AND_FORMATS.md` | always: the catalogue of every name (statuses, fault codes, config keys, constants, tables, files, argv) |
| 3 | `01_REPO_LAYOUT.md` | before you create or touch any file |
| 4 | `02_MODULE_SPECS/NN_<module>.md` | the spec of the module your chunk touches, plus the specs of the modules it calls |
| 5 | `04_FLOWS.md` | to see where your module sits in an end-to-end flow |
| 6 | `05_TEST_STRATEGY_AND_MATRIX.md` | test writers: always. Code writers: the rows of your chunk |
| 7 | `06_MILESTONES/Mn_*.md` | your chunk: exact files, LOC, tests, acceptance |
| 8 | `07_ACCEPTANCE_AND_RELEASE.md` | milestone close-out, live-box runs, release |
| 9 | `08_TRACEABILITY.md` | reviewers: proves nothing is orphaned |
| 10 | `09_DEPENDENCIES.md` | before adding or upgrading any import or tool |
| 11 | `ERRATA.md` | when an older doc says something different (it also lists the R3 resolutions and owner confirmations) |

**Catalogue rule.** Names are defined only in `03_DATA_AND_FORMATS.md` (statuses, reasons, fault codes,
config keys, constants, settings keys, tables, file paths, Event Log IDs, rclone argv, incident keys,
spike IDs). Module specs, flows, tests and milestones **reference** those names and never invent new
ones. A builder who needs a new name stops and escalates to Opus (section 6).

---

## 3. Glossary

| Term | Meaning |
|---|---|
| **leg / target** | One backup destination. Exactly two exist: `cloud` (GCS bucket) and `nas` (Windows SMB share). The word "leg" is used in prose, `target` in code, DB and config. |
| **source** | The one folder on the server that is backed up (`source.path`). In `fy` mode it is the parent of the `FYyy-yy` folders. |
| **mode** (source) | `fy` (one pass per active financial year folder) or `whole_drive` (one pass over the whole source). |
| **FY** | Indian financial year, April 1 to March 31, named `FYyy-yy`, e.g. `FY26-27` = 2026-04-01 .. 2027-03-31. Derived from the IST date. |
| **pass** | One rclone mirror of one FY folder (or the whole source) to one target. One `runs` row per pass. |
| **occurrence** | One due instance of a job for a target: the key `(job, target, scheduled_for)`. A backup occurrence has 1-3 passes. |
| **expected passes** | The passes an occurrence must run, fixed when its QUEUED rows are written. |
| **job** | `backup`, `weekly_audit`, `weekly_report`, `monthly_report`, `maintenance`. |
| **heavy worker** | The single goroutine that runs `backup` and `weekly_audit`, one occurrence at a time, FIFO. |
| **light worker** | The single goroutine that runs reports, maintenance and deferred notifications. |
| **tick** | The 60-second wall-clock loop that writes the heartbeat and enqueues due occurrences. |
| **phase** | The step of a pass: `prepare`, `guards`, `plan`, `transfer`, `verify`, `post`. |
| **guard** | A safety check that can stop a pass: G1 (source has a real file), target guard (G4+G5: marker), G3 (mass delete). |
| **marker** | The file `.AAM_TARGET_MOUNTED` at a target root that proves it is the right destination. |
| **adopted marker id** | The marker id this install trusts for a target, stored in `settings`. |
| **decision** | A human choice recorded by an admin dashboard session: `allow_deletes`, `adopt_target`, `retire_folder`, `extend_final`. |
| **SYNC / COPY_ONLY** | Transfer mode: `rclone sync` (mirror, deletes allowed up to a cap) or `rclone copy` (no deletes). |
| **first-upload state** | A target that has never had a good run. Runs use a 10 h session cap and do not mail on PARTIAL. |
| **incident** | One open problem keyed by `incident_key`; it may be mailed, repeated, and closed with RESOLVED. |
| **deferral** | Holding an incident's first mail while an automatic follow-up (retry, re-run, catch-up) may still heal it. |
| **H-event** | A human-required event, H1-H19 (architecture section 3). |
| **F-finding** | A flow-review finding F01-F44 (cited as `F<nn>` in GO_ARCHITECTURE_V3 rev 3 and in 04; the review document itself was deleted in R3). |
| **R-edit** | A simplification edit R1-R29 (cited as `R<nn>` in GO_ARCHITECTURE_V3 rev 3; the review document was deleted in R3). |
| **OD** | Owner decision OD1-OD5 (architecture section 18). |
| **SPK** | A spike task that must prove an UNVERIFIED fact (catalogue in `03` section 17). |
| **fakerclone** | A tiny Go test program that pretends to be `rclone.exe` (`internal/testsupport/fakerclone`). |
| **testseams** | Build tag that enables test-only seams (`AAM_FAKE_NOW`, tool path override, loopback NAS). Never in a release build. |
| **trial box** | The production-trial Windows Server 2016 (`ssh innoviztawinserver2016`). |
| **Haiku / Sonnet / Opus** | The model tiers used to build (section 5). |

---

## 4. ID schemes (who owns which IDs)

| ID form | Example | Owned (defined) by | Others may |
|---|---|---|---|
| Status `UPPER_SNAKE` | `COPY_ONLY` | `03` section 4 | reference |
| Fault code `AAM-<AREA>-<nn>` | `AAM-DST-10` | `03` section 6 | reference |
| Config key `section.key` | `nas.max_hours` | `03` section 8 | reference |
| Constant `CamelCase` | `RetryAfter` | `03` section 9 | reference |
| Settings key | `fy_state:<target>:<fy>` | `03` section 3.7 | reference |
| Event Log ID | `2003` | `03` section 12 | reference |
| Spike `SPK-nn` | `SPK-09` | `03` section 17 | reference; spike tasks are scheduled in `06` |
| Unit/component test `<PFX>-<nnn>` | `GRD-014` | the module spec whose prefix it is (table below) | reference |
| Windows integration test `INT-<PFX>-<nnn>` | `INT-WIN-003` | the module spec whose prefix it is | reference |
| End-to-end test `E2E-<nnn>` | `E2E-021` | `04_FLOWS.md` | reference |
| Mutation target `MUT-<nn>` | `MUT-07` | `05_TEST_STRATEGY_AND_MATRIX.md` | reference |
| Live-box test `LIVE-<nn>`, soak `SOAK-<nn>`, chaos `CHAOS-<nn>` | `LIVE-04` | `07_ACCEPTANCE_AND_RELEASE.md` | reference |
| Chunk `M<m>-C<nn>` | `M2-C07` | `06_MILESTONES/` | reference |
| Errata `E-<nn>` | `E-12` | `ERRATA.md` | reference |

**Test prefixes per module** (the spec file that owns the prefix in brackets):

| Prefix | Module (spec) | Prefix | Module (spec) |
|---|---|---|---|
| CFG | config (01) | VER | verify (13) |
| STO | store (02) | NTF | notify (14) |
| STA | status (03) | MAIL | mail (15) |
| FLT | faults (04) | RPT | report (16) |
| FY | fy (05) | WEB | web (17) |
| SCD | schedule (06) | WDG | watchdog (18) |
| RUN | runner (07) | DOC | doctor (19) |
| TCK | sched tick (08) | SET | setup (20) |
| GRD | guard (09) | WIN | winsys (21) |
| RCL | rclone (10) | CLI | cli (22) |
| CLD | cloud (11) | RST | restore (23) |
| NAS | nas (12) | SUP | support bundle (24) |
| LOG | runlog + applog (25) | APP | app / service lifecycle (26) |
| CLK | clockcheck (27) | PTH | paths + buildinfo (28) |
| TSU | testsupport (29) | INS | installer script (30) |

Numbering inside a prefix is sequential from 001 and never reused. A deleted test keeps its number,
marked RETIRED in the owning spec.

---

## 5. Rules for builders (binding: owner rules of 2026-11-24, CLAUDE.md)

### 5.1 Roles and model split

| Role | Model | Does | Never does |
|---|---|---|---|
| Planner / reviewer | Opus | owns this plan, the catalogues (`03`), interfaces, test matrices; reviews every Part; runs mutation checks | builds chunks |
| Fixer | Sonnet | fixes what testing finds; takes escalated chunks; writes the milestone chunk breakdown if asked | changes an Opus-defined interface, signature, data shape, schema or frozen format |
| Builder | Haiku | builds ONE small chunk (one function or one narrow behaviour, a few files, one commit) | works on more than one chunk at a time; touches files outside the chunk's list |
| Test writer | Haiku (separate agent) | writes the chunk's tests from the spec + matrix rows only; proves they fail on the old code | writes the production code of the same chunk |
| Code writer | Haiku (separate agent) | makes the frozen tests pass | edits, weakens, skips or deletes the frozen tests |

### 5.2 Small chunks

- Every chunk in `06_MILESTONES/` names: exact files (create/modify), approximate LOC, spec sections, test IDs,
  Given/When/Then acceptance, dependencies, and builder instructions.
- A chunk is at most about 150 production LOC and 250 test LOC. Bigger work is split before it is assigned.
- Each chunk is **two sub-chunks**: `M<m>-C<nn>-T` (test writer) first, then `M<m>-C<nn>-C` (code writer).
- One commit per sub-chunk. The commit message cites the chunk ID, the spec section and the test IDs.

### 5.3 Tests first, frozen tests

1. The test writer reads only: the module spec, `03`, the chunk entry, and the test-matrix rows.
2. The test writer runs the tests and records that they **fail** on the current code (output pasted in the
   commit body). A test that passes before the code exists is wrong and is reported to Opus.
3. The tests are then **frozen**. The code writer must not edit them. If a test looks wrong, the code writer
   stops and reports it; the test goes back to the test writer or to Opus.
4. A test is "weakened" if any assertion is removed or loosened, a case is removed, a `t.Skip` or build tag
   is added, a tolerance is widened, or a golden file is regenerated without an Opus-approved reason.
   Any of these fails the review.

### 5.4 Escalation

| From | To | When |
|---|---|---|
| Haiku code writer | Sonnet | the frozen tests still fail after **2** attempts. Freeze the chunk at once (no third try, no workaround) and hand Sonnet the failing output. |
| Sonnet | Opus | Sonnet cannot fix it, **or** the fix needs a change to an interface, signature, data shape, schema, catalogue name or frozen format defined by Opus. |
| anyone | Opus | a needed name is missing from `03`; a spec contradicts `03`, a flow or an owner decision; a chunk is too big. |

Nobody below Opus changes an Opus-defined interface, schema, catalogue entry or frozen format
(`03` section 2 lists the frozen formats).

### 5.5 Scope guard

- Before a sub-chunk is accepted, run `git diff --stat` against the chunk's start commit and compare it with
  the chunk's file list and LOC estimate.
- **Flag for Opus review** if: any file outside the list changed; production LOC > 1.5x the estimate;
  any test file changed in a code sub-chunk; any `_test.go` deleted; any `t.Skip`, `//go:build` tag or
  `testseams` use added to a test; any golden file changed; `go.mod`/`go.sum` changed outside a chunk that
  says so.
- A flagged sub-chunk does not count as done until Opus has reviewed it.

### 5.6 Other binding rules

- Reliability over speed; no guesses. If an action could cause a wrong result or data loss, the code fails
  closed (FAILED or BLOCKED), records why, and asks a person only for the H-events.
- Every operator tunable is a config key (`03` section 8) with default and bounds; everything else is a
  named constant (`03` section 9). No literal at a call site.
- Only the libraries and tools in `09_DEPENDENCIES.md`. A new dependency needs the owner's approval.
- Never run a real NAS shutdown or WoL against this development PC (loopback would power it off). Real NAS
  shutdown tests only on the Windows VM share or with the owner present.
- Real GCS only on the trial box, only under a test prefix (`aam-v2-test/...`), only in the milestones that say so.
- The repo is public: no secrets, keys, real passwords or client data in commits, logs, goldens or fixtures.

---

## 6. How to run a chunk (checklist for an orchestrator)

1. Pick the next chunk whose dependencies are done (`06_MILESTONES/Mn_*.md`).
2. Spawn the **test writer** (Haiku) with: the chunk entry, the module spec, `03`, the matrix rows.
3. Check: the tests compile, fail for the right reason, and are inside the chunk's files.
4. Spawn the **code writer** (a different Haiku agent) with: the chunk entry, the module spec, `03`,
   the frozen tests. It may run `go test` as often as it likes; it gets 2 attempts to make them green.
5. Run the scope guard (5.5). Run `go vet ./...` and the package tests.
6. Commit. Tick the chunk in the milestone file's checklist.
7. At the end of each milestone: full `go test ./...`, the Windows integration suite for that milestone,
   Opus diff review with mutation checks (`05` section 6), box deploy, evidence note (`07`).

---

## 7. Definition of done

**A chunk is done when:**
1. Its test sub-chunk was committed first and failed on the old code (evidence in the commit body).
2. Its code sub-chunk makes those tests pass without changing them.
3. `go build ./...`, `go vet ./...`, and `go test ./<its packages>/...` pass on Windows and (for pure
   packages) on Linux.
4. The scope guard is clean or Opus approved the flag.
5. It uses only names from `03` and imports allowed by `01` section 4.

**A milestone is done when:**
1. Every chunk is done.
2. `go test ./...` passes; `go test -tags integration ./...` passes on the Windows Server 2016 VM for that
   milestone's INT tests.
3. The milestone's mutation targets (`05` section 6) are killed by the tests.
4. The live-box acceptance steps for that milestone (`07`) pass on the trial box, with evidence.
5. Opus reviewed the full milestone diff and recorded the verdict in the session doc.
6. Every SPK scheduled in that milestone has a recorded result; any result that changes a spec has been
   applied by Opus to `03`/`02` before the next milestone starts.

**The product is done (release) when** `07` section 6 (go/no-go) is all green, including the 2-week soak.

---

## 8. File index of this plan

```text
docs/v2-lean/plan/
  00_README_START_HERE.md          this file
  01_REPO_LAYOUT.md                file tree, package rules, how to add/remove a leg/guard/notifier/report/verb
  02_MODULE_SPECS/                 one spec per package (NN_<name>.md, 30 files)
  03_DATA_AND_FORMATS.md           THE catalogue: schema, config, statuses, faults, files, argv, spikes
  04_FLOWS.md                      every end-to-end flow as numbered steps + E2E test IDs
  05_TEST_STRATEGY_AND_MATRIX.md   test pyramid, fakerclone, fixtures, full matrix, mutation targets
  06_MILESTONES/M0..M7_*.md        ordered chunks per milestone
  07_ACCEPTANCE_AND_RELEASE.md     system acceptance, live-box script, soak/chaos, go/no-go, rollback
  08_TRACEABILITY.md               v1 features, must-haves, H-events, F/R items -> spec + tests + milestone
  09_DEPENDENCIES.md               every library and tool: version policy, license, wrapper file
  ERRATA.md                        conflicts and errors found in earlier docs
  OWNER_DECISIONS_2026-11-28.md    binding owner answers (override any OWNER-CONFIRM in the plan)
```
