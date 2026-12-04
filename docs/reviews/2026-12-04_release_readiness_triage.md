# Release-readiness triage, 2026-12-04 17:24 (Fable, 6-minute read of the docs)

Read-only, from docs at 370b323. A quick triage, not a code audit.

**Coordinator correction:** the triage took "no gate met" from `V1_READINESS.md` section 0, which is stale. G7 passed at 2f5baf5 (`tools/ci.ps1` with govulncheck, release build clean, testseams tests); only the real-rclone and `integration` suites remain, and they cannot run on the dev PC while it is the NAS. G8: no open HIGH or MEDIUM finding (`reviews/FINDINGS_TRACKER.md`). Still open: G1 to G6 (lanes, the 14 nights, installs).

## 1. Core in normal conditions

Proven:
- The nightly NAS and cloud copy in year mode, run as the real service on Server 2016, in short cuts of 3 lab days (L00c, L00d, L00e).
- The real bucket: sync, deletions, renames, the quick check, the full check and repair (INT-CLD-006).
- Long paths (f2c57da).
- The silent install and doctor on the trial box.
- The scale test, with no product faults.

Not proven yet:
- The 14 real nights (G4).
- FY current/next and the rollover on a real machine: needs L20c, on a kit from head.
- The upgrade over a running install: the night-7 upgrade.
- The wizard install, uninstall and clean install: after night 14.
- Restore, and the hand first upload with adopt: step 5.
- Proof 5 (NAS wake and shutdown) and proof 15 (watchdog).
- The A1 fix on a box: first shown by L20c or the night-7 build.

## 2. Blockers, ranked

1. **The client has no top-level FY folders** (P241). The client must move to year folders before install.
2. **fix-install-hygiene** must be merged. Then the installer fixes: do not delete the account on a domain controller, and remove the wizard's whole-drive option.
3. **G4:** the real nights, plus the night-7 upgrade.
4. **The weekly check at client size** (P247). Get the upload speed (survey item 12) and time one full check at about 366 GB.
5. **No restore has ever been run.** Run the step-5 scripts on the trial box.
6. **L20c on a kit from head,** to prove the rollover and the A1 fix.

## 3. Edge-case guards

Fix before launch (cheap):
- F-6 message, A10, A7: already in fix-install-hygiene.
- The A1 mail wording: it says "unknown number of files" when the check counted 2.

Accept for v1 (LOW):
- R1-13, R1-15
- R2-10, R2-12
- R4-15
- F-2 to F-5
- B2, B7, B11
- A4, A9, A12
- A11 (already fixed in the branch)

ACL-deny locked files stay untested (F6, P70).

## 4. Missing from the plan

- A fallback if the weekly check never fits the night.
- The cloud first-upload time at the office uplink, and how nightly runs behave while the seed is unfinished.
- An owner, a date and a dry run for the client's move to FY folders, plus a check that Tally still works after the move.
- No numbered step for proof 15 (watchdog) or for real alert, resolved and report mails.
- A pre-install probe of the client's real NAS (SMB version, credentials, wake).
- Dashboard actions checked on the box: settings save, Run now, decisions, report download.
- A minimum soak for the final release binary, which differs from every build tested.
- Stale documents: the HANDOFF file and V1_READINESS section 0.
