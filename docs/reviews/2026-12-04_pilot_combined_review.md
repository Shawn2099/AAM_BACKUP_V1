# Pilot batch: combined review (2026-12-04)

The one combined review of the pilot fixes before the batch merge into `aam-rclone-go`. Read-only: branches were read with `git diff` and `git show`, merges were simulated with `git merge-tree`. **No Go build and no test was run** (the dev PC is the NAS of the real night). Every statement about tests below is from reading the code, not from a run. The full CI on the merged head is still owed (Saturday).

Base: `origin/aam-rclone-go` is now `8ef9392` (docs only after `672ae7a`). Rules read: `CLAUDE.md`, `AGENTS.md`, `PILOT_PLAN.md` (on `pilot-docs`), DECISIONS P217, P241, P245 to P251.

Classes: **BLOCKER** = fix before the merge. **SHOULD** = fix before the pilot build on Saturday. **LATER** = after the pilot.

## 1. Verdict

**No BLOCKER. The six branches can be merged in the order of section 4.** Eight SHOULD items, most of them documents and tests. The main one: `pilot-docs` was written before P251 and still makes the fresh wizard rehearsal a gate before Monday; and the checklist does not require a filled silent-install answers file as the fallback.

| Branch | Head | Verdict |
|---|---|---|
| `fix-pilot-small` | `534137a` | Merge. Product code is right. S3, S4 |
| `pilot-source-change` | `fc3a932` | Merge. Product code is right. S5, S6 |
| `pilot-whole-folder` | `17658b1` | Merge. Tests and a lane only |
| `pilot-harness` | `eb03ed6` | Merge. Harness only. S7 |
| `pilot-docs` | `a7cd82b` | Merge fifth, with a P251 fix-up commit. S1, S2 |
| `pilot-stale` | `42d02fa` | Merge last. Two text conflicts with `fix-pilot-small` (section 4) |

## 2. Checks asked for

### 2.1 P248: can any code path delete an account? No

- `winsys.DeleteLocalUser` and the `NetUserDel` call are removed (`winsys/user_windows.go`, `winsys/fakes_other.go`). `setup.WinOps` has no account method any more (`setup/install.go`), so setup cannot ask for a delete even by mistake.
- The two callers are gone: `setup/legacy.go` (`RemoveStale`) and `setup/uninstall.go:67` (purge).
- A search of the whole `fix-pilot-small` tree for `NetUserDel`, `DeleteLocalUser`, `Remove-LocalUser`, `net user ... /delete`, `Remove-ADUser`, `dsrm` finds nothing in `v2/internal`, `v2/cmd/aam`, `v2/installer` or `tools/client`. The Inno script `v2/installer/aam.iss` runs no account command.
- Three deleters remain; none is the product and none is in the release build:
  - `v2/cmd/aamsim/internal/win/objects_windows.go:156` (`Remove-LocalUser`, simulator only, refused unless the name is a lab name);
  - `tools/harness/nas_warm_probe/cleanup.ps1:9` (a probe's own test user);
  - `docs/experiments/scripts/flags/e17.ps1:68` (an old experiment script).
- A second search for commands built from separate arguments (`"/delete"`, `"user",`, `"localgroup"`, `"net"` or `"net.exe"` as a program) in `v2/internal` and `v2/cmd/aam` finds only Go's `net` package imports.
- The only account call left in the product is `UserExists` (`NetUserGetInfo`, read only).

### 2.2 A1 mail counts: right, and wired through the real caller for two of four codes

- `notify.raiseForRun` calls `runCountVars` (`notify/notify.go:456`); the new file is `notify/runvars.go`.
- The JSON shapes it reads match the writers: `verify.DailyVerdict` has no JSON tags, so `Fault` and `Failing` are right; `full_check.check_fails` and `remaining` match `verify/fullcheck.go:125-126`; `audit.differences` matches `core/audit/audit.go:504`; the G1 verdict `metrics.dest_files` matches `guard/g1.go:70`.
- A missing count keeps the old honest text ("an unknown number of"), so a mistake here cannot make a mail worse than today.
- Layering: `notify` already imports `config`, `faults` and `store`. No new package, no change to the import tables needed.

### 2.3 P251 source change: the live path is right

- The dashboard save ends in `App.SetConfig`, which swaps the live pointer (`app/app.go:343`). Every component gets the getter `a.Config` (`app/app.go:133, 211, 233, 242, 260, 299`, `app/web_wiring.go:24`), and the runner reads it at the start of each run (`core/runner/pipeline.go:174`). Nothing keeps the old source path.
- `source.path` is a risky key (`config/diff.go:147`), so the save is refused with 409 while a backup or weekly check runs.
- The new 422 check is `web/h_settings.go:546-553`.

### 2.4 Layering, feature freeze, security

- **Layering:** no branch adds a package or a new import edge in product code.
- **Feature freeze (P217):** A1 is a bug fix. P248 is decided. Whole-folder, harness and stale branches are tests, harness and documents. The one new behaviour is the 422 refusal of a missing source folder; it is small and follows from P251, but it is not written in DECISIONS (S5).
- **Security:** no client name, host, address or secret in any added line. The only host name in added lines is the dev PC share in the lane files (the existing convention; not client data). The restore test prefix is now `aam-v2-test-restore...`, and `Test-LabPrefix` refuses anything else. Nothing touches the real install.

## 3. Findings

### BLOCKER

None.

### SHOULD (before the pilot build on Saturday)

**S1. `pilot-docs` contradicts P251 (fresh wizard rehearsal is after the pilot, on the formatted trial box).** Fix in one commit on top of `pilot-docs`:

| File:line (on `pilot-docs`) | Says | P251 says |
|---|---|---|
| `docs/PILOT_PLAN.md:10` | "a wizard rehearsal is a gate" | not a pilot gate |
| `docs/PILOT_PLAN.md:122` | checklist A: wizard rehearsal done, gate 8 | remove |
| `docs/PILOT_PLAN.md:169`, `:280` | the rehearsal is never run on the trial box | it is run there, after the owner formats it |
| `docs/PILOT_PLAN.md:175` | T9 "hard gate before Monday" | after the pilot |
| `docs/PILOT_PLAN.md:222` | Sunday 12:00 to 16:00 slot for the rehearsal | drop the slot |
| `docs/PILOT_PLAN.md:249` | gate 8 "Wizard rehearsal passed" | replace: the Sunday upgrade ran through the setup exe (the wizard's upgrade path) |
| `docs/PILOT_PLAN.md:267` | risk row: gate 8 before Monday | risk stays, mitigation is the fallback of S2 |
| `docs/PILOT_PLAN.md:295` | open question "which machine" | answered: the trial box, after the format |
| `docs/INSTALL_DAY_CHECKLIST.md:12` | "Wizard rehearsal done" before the day | remove |
| `docs/INSTALL_DAY_CHECKLIST.md:45` | "not yet shown on a machine until gate 8" | "not yet shown on a machine: the client install is its first run" |
| `docs/WIZARD_REHEARSAL.md:1`, `:11`, `:53`, `:60`, `:79` | gate 8; impossible on the trial box; owner question; list handed over before Monday | rehearsal after the pilot, on the formatted trial box |
| `docs/PROGRESS.md:66` | "rehearse it first"; exit evidence "wizard rehearsal passed" | drop both |

Also add where the plan lists what is tested before the pilot: the source folder is selectable in the wizard and changeable on the dashboard (P251), with the tests of `pilot-source-change`.

**S2. The checklist has no filled silent-install answers file as the fallback.** `docs/INSTALL_DAY_CHECKLIST.md:17` says "the answers file, or the wizard values on paper". After P251 the wizard's fresh-install pages run for the first time at the client, so the fallback must be ready. Change to:

- both: the wizard values on paper **and** a filled answers file (from `docs/answers.sample.json`), kept on the pen drive only, never on the server until it is needed. `aam install` zeroes and deletes the file when it reads it, so the master copy stays on the pen drive;
- a step for the failure case: if the wizard fails after it has written `config.toml`, running the setup exe again upgrades and shows no pages, and it refuses `/ANSWERS`. The fallback is then `aam.exe install --answers <file> --quiet --report <file>` run directly (it rewrites `config.toml` and the secrets, P197). If no `config.toml` was written: `AAMBackupSetup-<version>.exe /VERYSILENT /SUPPRESSMSGBOXES /ANSWERS=<file>`;
- `:71` "Answers file gone" stays, and applies to the fallback file too.

**S3. On a domain controller the P248 report line may not appear.** `setup/legacy.go:161-163` (`usesLegacyAccount`) removes only a leading `.\` before it compares. On a domain controller a service's account is normally read as `DOMAIN\AamBackupSvc`, which does not match, so no "left in place" line is printed. Nothing is deleted either way, so this is not a safety fault. Two ways, pick one:

- compare the part after the last `\` (a few lines and one test row; report only); or
- leave the code and write in the checklist that the line may be missing on a domain controller, and that the `net user AamBackupSvc` check before install is the record.

Related owner note: the P211 stale-service removal and the P248 line have never run on a real machine. Lab builds skip them and `Upgrade` does not call them, so their first real run is the client's domain controller. `RemoveStale` only ever touches the six fixed service names and the one task, and only when proven AAM Backup.

**S4. A1 tests reach the real caller for CHK-01 and SRC-03 only.** `core/runner/a1_chk01_count_test.go` runs the runner into the real notifier. AAM-AUD-01 and AAM-RUN-02 are covered only by hand-fed rows (`notify/runvars_test.go`). The project rule is to check what the real caller passes. Add one test each (an audit that ends AUDIT_FAILED through `core/audit`, a PARTIAL row with `runs.errors` through the runner). Also `a1_chk01_count_test.go:91-94`: the G1 test does not check the number, it only logs the body; assert the count. A failure here falls back to the old wording, so this does not block.

**S5. Source change: one test and three written notes are missing.**

- `core/runner/p251_source_change_test.go:47` changes `g.cfg.Source.Path` in place; the app swaps a pointer. The wiring is right by reading (2.3), but no test goes dashboard save, real `App.SetConfig`, next run. Add one composed-app test.
- The 422 rule is new behaviour. Write one line under P251 in `DECISIONS.md`: the dashboard refuses a changed source folder that does not exist; a folder that cannot be checked (drive error) is still accepted with the warning.
- Write in the checklist or handover what a source change does, because the dashboard does not say it:
  - a move to another volume sends one critical AAM-SRC-05 mail ("The source drive has changed"); the run goes on;
  - a new source with a same-named year folder that holds fewer files is mirrored: the missing files are removed from the backup (kept in `_versions` and as old cloud versions for the keeping period; AAM-DEL-01 reports it, it does not hold it). An empty folder is blocked by G1;
  - install's grant on the source's parent folder is not applied again for the new path.
  - Advice: the client calls us before changing the source folder.

**S6. Conflicts between `fix-pilot-small` and `pilot-stale`** in `docs/CLIENT_PREREQUISITES.md` and `docs/RUNBOOK.md`. Resolution in section 4.

**S7. `pilot-harness` loose ends.**

- `v2/internal/sim/scenario/l20_test.go:20` (`L20Files`) and `v2/internal/sim/rehearse/rehearse_test.go:49` list L20 and L20b only. Add `L20c_two_year_remote.toml`. The tests that read every scenario file (`scenario_test.go:29`, `rehearse_test.go:120`) do load L20c and LW1, but the L20 calendar checks (fault codes, stage-1 mix, years) and the L20 rehearsal do not run on L20c.
- `docs/experiments/TRIAL_RESTORE_ADOPT_README.md:80` still says the real-bucket prefix must match `aam_lab_trial_[a-z0-9_]+`. The script now requires `aam-v2-test...`. Fix the sentence.
- `tools/harness/l20_calendar.py:80`: the moved morning-check mail is written `"AAM-SYS-03"` (required) for 2026-12-10, but `"~AAM-SYS-03"` (optional) in the four other moved rows, and it was optional before the move. Moving the row is supported by the L20b evidence; making it required is a judge change. Use `~` there too, or record why this one is required.
- `L20b_two_year_remote.toml` was not regenerated, so it no longer equals the generator's output. L20b is a finished lane; say in `L20_README.md` that it is kept as run.

**H3 note, no finding.** `win.WNetUser` now wraps the Windows error (`"Win32 %d: %w"`, `v2/cmd/aamsim/internal/win/wnet_windows.go:49, 62`) so `errors.Is` can see 1219 and 85. No code in `v2` or `tools` reads the old text form `Win32 N (text)`. The connection that was not made by the evidence copy is not dropped afterwards, which is right.

**S8. Full CI is owed.** `go vet ./...`, the livebox and sim vets, `go test ./...` and the sim tests were not run on any merged head. `tools/ci.ps1` on the merged head is the gate before the build.

### LATER

- `config/config.go:216`: `PathExists` is `os.Stat`, so the dashboard accepts a path that is a file, not a folder.
- AAM-SRC-03 now prints the source root for `{source}` ("D:\ has no files"), but in year mode it is the year folder that is empty. The text is older than this fix; before the fix it printed "the backup source folder".
- `setup/legacy.go:50` and `:146`: an old `AamBackup` service and a stale service on the legacy account give two identical `legacy_service_account` lines in one report.
- On a 422 the page shows the new error and the old warning ("does not exist now") for the same field.
- `docs/ARCHITECTURE.md` (lines changed by `pilot-stale`) names `setup/account.go`, which does not exist.
- When the trial box is promoted to a domain controller, the simulator's `New-LocalUser` and `Remove-LocalUser` (`aamsim`, lab names only) need a look before any lane runs there.
- `tools/trial/trial_lib.ps1`: the `-notmatch '^v2trial'` part of `Test-LabPrefix` can no longer be reached; harmless.

## 4. Merge order and conflicts

Simulated in this order on `8ef9392` with `git merge-tree`; steps 1 to 5 are clean, step 6 conflicts in two files only.

1. `fix-pilot-small`
2. `pilot-source-change`
3. `pilot-whole-folder`
4. `pilot-harness`
5. `pilot-docs` (with the S1 and S2 fix-up commit)
6. `pilot-stale`

Conflicts at step 6:

| File | Hunk | Take |
|---|---|---|
| `docs/CLIENT_PREREQUISITES.md` | "An older AAM Backup install", first bullet and the `net user AamBackupSvc` bullet | `fix-pilot-small` (ours) for both. It says what the report prints and why. Optional: keep `pilot-stale`'s last sentence "the server may be a domain controller" |
| `docs/RUNBOOK.md` | the "Install removes stale services (P211)" bullet | `fix-pilot-small` (ours). It quotes the real report line and covers upgrade, uninstall and purge |

`docs/PILOT_PLAN.md` and `docs/experiments/NIGHT7_UPGRADE_README.md` are touched by both `pilot-docs` and `pilot-stale` and merge by themselves. `pilot-stale`'s other files (`ARCHITECTURE.md`, `archive/HANDOFF_2026-12-04.md`, `V1_READINESS.md`) have no second writer.

The test code of branches 1 to 4 was not compiled together. `fix-pilot-small` changes the shared runner rig (`pipeline_rig_test.go`, a new `mails` field) and removes `fakeWin.deleted`; the other branches' new tests use only helpers that exist on the base, by reading. CI on the merged head proves it.

## 5. What Saturday's tests must cover

1. `tools\ci.ps1` on the merged head (vet, livebox vet, sim vet, tests, sim tests, govulncheck). Not before 08:00.
2. The new tests by name, read in the output: `TestA1_*` (3), `TestRunCountVarsFromRecordedRow`, `TestStaleLegacyAccountOnlyReported`, `TestUninstallPurgeKeepsAccounts`, `TestReportTakeover`, `TestP251_*` (4), `TestPipeNotify_WholeModeLargeDeletionRaisesDEL01`, `TestP219_WholeModeRestartAfterCutRun`, `TestFaultTitlesDestinationForms`, `TestLogonEvidenceShareReusesExistingConnection`, `TestMailLabelTitleDest`, `go test ./internal/paths/` (import rule).
3. The tests added for S4 and S5, if done.
4. `tools\trial\trial_selftest.ps1` (the new prefix rule).
5. `python tools/harness/l20_calendar.py` output compared with the committed L20 and L20c files (no difference); `aamsim validate` on L20, L20c and LW1.
6. Build 2.0.1 with `tools\build.ps1`; the release binary has no lab code; `strings`-style check that `NetUserDel` is not in `aam.exe`.
7. L01 on the pilot kit, then LW1 (kit built after H1, because LW1 judges two AAM-DEL-01 titles with a destination).
8. In a lane or the lab install: a real AAM-CHK-01 or AAM-SRC-03 mail read by eye, with a number in it.
9. Lab install: change the source folder on the dashboard to a missing folder (refused), to an existing one (saved, no restart notice), then one run reads the new folder; and to a folder on another drive (one AAM-SRC-05 mail).
10. A silent install from a filled answers file on a lab machine or lab instance, so the fallback of S2 is known to work with the pilot build. Then the same file through `aam install --answers` on an installed instance.
11. Sunday: the quick restore check with `-RealCloud` under `aam-v2-test-restore...`; the trial-box upgrade through the setup exe (the wizard's upgrade path, P251).
12. Confirm on the pilot build that a night inside the first upload sends no mail, the 07:00 morning check (AAM-SYS-03) included; the checklist promises this to the client.

## 6. Go or no-go inputs for Sunday 17:00

- CI green on the merged head; pilot build hash recorded.
- S1 and S2 in the documents; a filled answers file on the pen drive.
- S3 decided (code or checklist line).
- L01 and LW1 read; a whole-mode fault does not block (the client starts in year mode).
- The owner knows: the wizard's fresh-install pages and the P211 removal run for the first time on the client's domain controller.
