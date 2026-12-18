# Progress: the live pick-up page

## 2026-12-18 10:00: QC of the 2d6a1d56 build passed; open issues deferred (owner); staging holds the release candidate

- **QC passed:** `tools\ci.ps1` on 2d6a1d56; build stamp clean; kit checks; trial box upgrade pre and post checks; dashboard login, Settings, doctor (0 FAIL); near-schedule runs 09:47 cloud (run 33) and 09:48 NAS (run 34) SUCCESS on 2.1.2, 0 errors; schedule back to 21:45 / 21:46.
- **Owner decision (2026-12-18): do not fix the open GitHub issues now.** Triage at 207d3f1d: still open #142 (incident reopen overwrites the old row), #63 (NFC/NFD look-alike names, parked), #147 partly (one SYS-03 key for both destinations), #148, #149 (overdue mail and card text), #150 (week strip shows Failed after a later success), #145, #141, #143, #146 (low); #151 to check in the DB first. Fixed already: #60, #100, #49, #51, #152, #153, #116.
- **Release path (owner):** `staging` holds the 2.1.2 release candidate (2d6a1d56 plus docs). When the real night runs pass (P293), merge `staging` into `main`, tag, and deploy. Not yet done: the combined Opus review of P315 (with the next batch), the owner rehearsal with the kit, AUD-01 closes after the Saturday 19 Dec NAS full check.

## 2026-12-18 09:22: 2.1.2 rebuilt from 2d6a1d56 (P315 overdue text) and installed on the trial box

- **Build** (`tools\build.ps1 -Version 2.1.2 -Installer`, clean tree, `aam version`: 2.1.2 commit 2d6a1d56): `dist\AAMBackupSetup-2.1.2.exe` SHA256 23132CFAD969D34679E59DFC4A36AD03889C8C70F0970CC1C03973715C31971C, `dist\aam.exe` B44A952EB3BF6A5217EA0C296616D90345B640EAA9E5EF1DDBF3108695E06EFA, `dist\AAM_Support_Kit_2.1.2.zip` (125 MB) 498CA53112B169BD10DA539AF585F8264C8CE394779983BEFA818AF97637D1E3; the kit build's Cloud Setup and gcloud checks passed. This replaces the 970e52ed build (moved to `dist\prev_970e52ed\`). `tools\ci.ps1` passed on 2d6a1d56.
- **Trial box upgraded** 2.1.2 (970e52ed) to 2.1.2 (2d6a1d56) with `upgrade_real_night7.ps1 -AnyTime -ReplacePrev -AcceptOpenIncidents -MorningCheckDone`: all pre and post checks PASS. Evidence `C:\aam_trial_evidence\night7_upgrade_20261218_092027`. Open: only AAM-AUD-01 (NAS, repaired by the Saturday full check). The 07:00 SYS-03 closed by itself.
- **Night count:** tonight (2026-12-18) is night 1 on this build.

## 2026-12-18 09:00: trial box upgraded to 2.1.2 (owner: "upgrade that pc"); 2.1.1-fixes to staging

- `tools\ci.ps1` passed on 5f7e519d (the code is the same as 970e52ed; only docs changed after it).
- NAS near-schedule run 08:51 (2.1.1) SUCCESS: the dev PC had 18 GB free. DST-11 closed (good_run). Times set with the new `tools/trial/fresh_install/dash_set_times_at.ps1` (Settings form as Admin), then set back to 21:45 / 21:46.
- **Real upgrade 2.1.1 to 2.1.2** with `upgrade_real_night7.ps1 -AnyTime -ReplacePrev -AcceptOpenIncidents -MorningCheckDone`: all pre and post checks PASS (installer exit 0; aam.exe 6B41CC1C...6651; .prev = 2.1.1; service, watchdog task and 8443 the same; config and secrets unchanged; doctor as SYSTEM no FAIL; no new incident). Evidence `C:\aam_trial_evidence\night7_upgrade_20261218_085215`.
- NAS Verify Now on 2.1.2 (run 32): AUDIT_FAILED, AAM-AUD-01, 1 file (`Nair Textiles .../GST Returns/Reconciliation Dec 254.msg`, md5 differs: the N1 final test). As designed it only reports; the NAS full-check backup on Saturday 19 Dec repairs it. Still open: AUD-01 and the 07:00 SYS-03 morning notice.
- Not changed yet (owner to agree, UI text): the overdue row says "Make sure that the main server stays on at night" also when the server was on and the runs failed for another reason (here DST-11). `web/view.go` rule 4 comes before the fault rules.
- Night count: the first night on 2.1.2 is tonight (2026-12-18).

## 2026-12-18 morning: trial box nights 1-4 checked (read-only); NAS failed on 2 nights because the dev PC disk was full

- Trial box: 2.1.1, service running, up since 2026-12-14 14:15. **Cloud SUCCESS** all 4 nights (14, 15, 16, 17 Dec).
- **NAS: SUCCESS on 14 and 16 Dec, FAILED on 15 and 17 Dec**, AAM-DST-11 at the guard stage: the NAS (dev PC DESKTOP-N7II2M6, share `aam_nas` = `C:\AAM_NAS`) had 3.4 GB free, and the guard requires a 5 GiB minimum (`guard.MinFreeNASBytes`, P207). Nothing was copied, so no data was damaged. The program did what it is designed to do. Cause: the dev PC's C: drive (222 GB) is almost full. On 18 Dec 08:30 it had 18 GB free; the free space changes with the owner's other work on that PC.
- Mails were correct and are expected: a DST-11 mail at 21:46 on each failed night, then AAM-SYS-03 "backup overdue" at 07:00 the next morning. AUD-01 (NAS) is still open from the 14 Dec final tests.
- **P293 night count:** nights 2 and 4 are not clean (NAS). The failures come from the test NAS, not from AAM. The owner decides whether to count them or to restart the count.
- Fix on the test side, not in code: keep more than 5 GiB free on the dev PC C: (or move the `aam_nas` share to a disk with space).
- Dev PC cleanup on the same day: 24 clean, pushed desktop worktrees were removed (branches kept). `aam_rc`, `aam_rc211`, `aam_rclone` (an old v1 Python worktree whose main repo `aam_backup\.git` is gone), `aam_backup` and `aam_ste_audit` were moved to `C:\Users\malliath\aam_archive`. Only `aam_rclone_go` and `aam_ui_design` (branch `2.1.1-fixes`, the 2.1.2 builds in `dist`) are left on the desktop. The `AAMTrialCompare` task runs from `aam_ui_design`.

## 2026-12-15 early: fault injection on the support kit, and the code fixes of the docs audit (P312, branch `2.1.1-fixes`)

- **Fixed (each with a test):** (1) `0 - CHECK THIS KIT.cmd` from a kit folder with `^` skipped every SHA256 check (a false KIT IS READY) and with `%` could not read the free space: the path is only `!KIT!` now, never through `call` (8cdfa6a7). (2) A changed file name in SHA256SUMS.txt left that file unchecked: now `[CHANGED]` (500b720b). (3) A kit path with `;` or `%s` made the sign-in use the default browser: a copy of the exe in the session folder is used (9fa42302). (4) Installer pre-fill: UTF-16 values files, empty or unusable files, and the reason for an empty key box (583e27d2, f346ac32). (5) The NAS files did not start from a kit folder with `^` or `%` (249f744c). (6) The NAS input checks ran the text after a typed `&` as a command (a pipe): `a&echo aambackup` passed as a login name; now read from a file (9bb1818a). (7) Docs audit: Cloud Setup keeps the app password in memory only and C + Enter copies it again during the last wait; the people question comes first; Email Account page; "cleared below" only when copied; the NAS file says drag the values file; installer hints name the real dashboard sections; `doc_texts_test.ps1` runs in `build_kit.ps1` and `tools\ci.ps1` (2fd144e1).
- **Tried and OK as is:** spaces, `& ( ) '`, non-ASCII, a deep path, a subst drive and a write-denied kit folder (CHECK THIS KIT says READY; `-check` OK); corrupted installer, exe, gcloud zip, CHECK file and SHA256SUMS hash; values files with BOM, LF or CR only, tabs, missing labels, `&` in Cloud Key File, a key renamed " (1)", NAS values in the kit root; `-prepare-google-tools` killed at 56% and run again (the `t-<pid>` folder is replaced, `-check` OK), two at once (the second waits, both OK); the real gcloud session with TEMP in a folder with spaces, `( ) &` and non-ASCII (5 of 6 runs passed; the one failure was not captured and did not come back).
- **Not tried:** a full disk (a VHD needs an administrator); `runas` as a non-admin (this session is not elevated: every run was a non-admin run); closing the console window at each prompt by hand (the Go tests cover end of input and Ctrl+C). A kit folder named with a word between two `%` signs (`%TEMP%`) cannot start any `.cmd`: Windows changes the path first; card row added.
- **Tests (dev PC):** `go vet` Windows and Linux, with and without `testseams`: clean; `go test -count=3` in `tools/cloudsetup` ok (78 s), with `testseams` ok (61 s). `check_kit_test.ps1` all passed (test kit), `cleanup_test.ps1` all passed, `problem_card_test.ps1` all passed, `doc_texts_test.ps1` all passed, `installer_prefill_test.ps1` all passed, `nas_prepare_test.ps1` (not admin) 195 passed, 2 skipped (admin only). `tools\ci.ps1`: passed (vet, livebox vet, tests, govulncheck: no vulnerabilities; doc_texts_test).
- **2026-12-15, P314 (paths cleaned, commit 970e52ed): this build replaces the one below. Rehearse with this kit.** Owner confirmed the UI ("this looks fine") and chose no new Browse button; instead every typed or pasted path is cleaned (slashes, closing slash, Explorer quotes, NAS path without `\\`) in Settings, the setup answers and the installer. `tools\ci.ps1` passed; `installer_prefill_test.ps1` all passed (new case P). **Built:** `dist\AAMBackupSetup-2.1.2.exe` SHA256 20D4F64A3BF7C59C1900585877509DA61D0AAA48E168AECFB16BCF857689E646, `dist\aam.exe` 6B41CC1C9AF6FF9C20E3D7D609101117A86CB78E9EB8DB9245CB6841A36C6651, `dist\AAM_Support_Kit_2.1.2.zip` (125 MB) EC8BE27847E9FEB80B526F61647F40FBE18527749E0D32064017B6EFEA86817D; extracted, the kit holds this installer and says KIT IS READY. Trial box: night 1 (2.1.1) cloud and NAS SUCCESS; "Not protected" only from the open test problems (DEL-01 x2, AUD-01).
- **Built (code commit 2fd144e1, no tracked file changed):** `dist\AAMBackupSetup-2.1.2.exe` SHA256 097F1A046F80194090C33899D71D44A5BAE7AC49C1393598593E53DC68776C90, `dist\aam.exe` B8B47990F5D4F11C1A6E0AB09DCBB8B5E01D0B2F23D90C9E698681B6F9800D5B, `dist\AAM_Support_Kit_2.1.2.zip` (125 MB) CAEEB75EE72776A73187D631049C9C8B51AC42BBD0598E8DE12DC2FF074EF9DF (kit `AAMCloudSetup.exe` 23EB23A09DC2966C5A0123EA111664023F4C0F8EC976B78BFB043635C9EC63A7). Built in 170 s. Extracted to a new folder: `0 - CHECK THIS KIT.cmd` says KIT IS READY. This replaces the P311 and P313 builds.

## 2026-12-14 late night: review of the 2.1.2 main program and the 2.1.1 to 2.1.2 upgrade (P313, branch `2.1.1-fixes`)

- **Fixed (commit 7330fbf4):** (1) the watchdog's database reads after a fast open could still use the whole 3-minute pass, so the SYS11 mail of the third database timeout could fail on the expired deadline (P306's 14:33 mechanism one step later). The database part of a pass now ends 45 s before the pass (`DeliverReserve`). Two new rig tests (a hanging read, a hanging open) mail SYS11 on the third pass; both fail without the fix. (2) An upgrade left the old `{app}\tools\nas_prepare_windows.ps1` next to the new NAS batch files; `[InstallDelete]` removes it. (3) New test: the 2.1.1 migrations are pinned by SHA256, and a 2.1.1 database with users, roles and settings opens as the service and as a tool with nothing changed. P298, P302, P306/P307 web and `aam status` wiring checked: no other faults.
- **Upgrade 2.1.1 to 2.1.2:** no schema, config, secrets, setup-upgrade or app code changed since v2.1.1 (only texts), so the upgrade runs the same code as the upg9 rehearsal. Watchdog state: new keys `db_timeouts`/`db_timeout_since`; 2.1.1 reads the state with plain `json.Unmarshal`, so a rollback ignores them. Dashboard open during the upgrade: the page fails for the service restart only; the session key is in the secrets file and revoked sessions are in the database, so logins survive. A running backup: cut as ABANDONED "upgrade" and retried (TestI4_UpgradeOverRunningBackup; upg9 S5).
- **Tests:** `tools\ci.ps1` passed (vet, tests, govulncheck clean) and `go vet -tags livebox` clean, in a clean worktree of 7330fbf4; goldens unchanged.
- **Built (clean worktree of 7330fbf4):** `AAMBackupSetup-2.1.2.exe` SHA256 6E96A4936AB7AA4303B44FE044041888AC3D2ACFCE07C423B1C197848B18C7CE, `aam.exe` SHA256 3C24AA9BF8D77A178B05B2A0DB07CB455CFEC9D92B8D13E97E267FB0E3539D5A, kept in `dist\review-7330fbf4\`. It does not include the uncommitted P312 installer pre-fill work: rebuild from the final head.
- **Only provable on the trial box or at the rehearsal:** a real 2.1.1 to 2.1.2 upgrade (service stop and start, `aam.exe.prev`, rollback, firewall rule, TLS certificate, scheduled task, users still log in); that the old NAS script is removed; the watchdog on a really saturated disk.

## 2026-12-14 last: final review of the support kit before the owner rehearsal (P311, branch `2.1.1-fixes`)

- **Fixed (each with tests):** (1) closing the Cloud Setup window with X could leave the client's Google sign-in in `%TEMP%\aam-gcloud-*`, and a reused process ID kept such a folder "in use" for ever: now an owner lock per session, a short revoke on window close, `AAMCloudSetup.exe -clean-sign-ins`, and `CLEAN UP.cmd` runs it (without the exe it deletes the folders). (2) No Chrome and no Edge: the tool used the default browser (not private); now it stops with the fix. Behaviour change: Server 2016 and 2019 have no Edge out of the box (only Internet Explorer, where the Google sign-in does not work anyway), so check the server's browser before the visit, or run Cloud Setup on a laptop and carry the key file and AAM Cloud values.txt. (3) A wrong PC clock showed "sign-in expired" (a loop); now its own problem "clock". (4) The key file was readable by the saving user only; an installer run as another administrator could not read it: Administrators are granted too. (5) P302 misses: Test Cloud, the install report, before_you_start.txt, the dashboard destination decision, a Settings message and `aam doctor` said "bucket". (6) `CHECK THIS KIT` and `CLEAN UP` broke on a kit path with `&` (an unquoted echo ran the rest as a command); launchers use full quoted paths. (7) "about 1-3 minutes" everywhere; START HERE typo and clean-up lists; clipboard and network texts.
- **Tests (dev PC):** `go vet` Windows and Linux, with and without `testseams`: clean. `go test -count=3` in `tools/cloudsetup` ok (54 s), with `testseams` ok (57 s). `tools\ci.ps1`: passed (65 packages ok); `go test ./internal/web/` again after the dashboard text fix: ok. `check_kit_test.ps1` 25/25, `cleanup_test.ps1` 12/12, `problem_card_test.ps1` 4/4 (test kit with a fake gcloud, kit path with spaces, brackets and `&`). `installer_prefill_test.ps1`: all passed. `nas_prepare_test.ps1` (not admin): 185 passed, 0 failed, 2 skipped (admin only).
- **Built (commit ceddfbe0, clean, in a separate worktree because uncommitted edits of another session were in `CHECK_THIS_KIT.template.cmd` and `check_kit_test.ps1`):** `dist\AAMBackupSetup-2.1.2.exe` SHA256 F0AE11BDA7AA7AA5CE1C33B4FB76812D3676E5BF8915702174DC72D25983D44A. `dist\AAM_Support_Kit_2.1.2.zip` (125 MB) SHA256 71217BBD11429942D10EDD46E30322B534AAED657551AD82B402E365F32D81B9; the build gate prepared the tools in 95 s (91 to 118 s over three builds). `tools\ci.ps1` passed on 930cfdf3 (the last code commit). **This dist kit is older than P312 (8cdfa6a7) and the Cloud Setup and installer edits after it: before the rehearsal, build the kit again from the final head in a clean worktree, run CHECK THIS KIT on the extracted zip (KIT IS READY) and record the new SHA256 values.** Extracted to a new folder: `0 - CHECK THIS KIT.cmd` says KIT IS READY.
- **Only the owner rehearsal can prove:** that gcloud's Python 3.14 starts on a real Windows Server 2016 (its imports show nothing newer than Windows 10 1607: evidence, not proof); the unpack within the 260-character limit where long paths are off (the dev PC has them on); the closed-window test (rehearsal step 3: no `aam-gcloud-*` left after CLEAN UP); the real Google texts for a wrong clock; an installer run as another administrator account reading the key; plus the P310 and P309 items below.

## 2026-12-14 later: the kit carries gcloud as one zip; Cloud Setup unpacks it on the PC (P310, branch `2.1.1-fixes`)

- **What changed:** the kit's `gcloud\` folder holds only Google's pinned zip, unchanged (kit 24 files, 138 MB, zip 125 MB; was 34,000 files, 420 MB). The first time on a PC, AAM Cloud Setup checks the zip's SHA256 against the pin built into it and unpacks it into `%LOCALAPPDATA%\AAMCloudSetup\gcloud-595.0.0` (fall-back `C:\AAMgcloud\gcloud-595.0.0` when the path is too long for gcloud's deepest file or not writable): `Preparing Google tools (one time, about 1-2 minutes)... N%`. Later runs reuse a complete copy (marker, file count and bytes, `gcloud version`); a broken copy is unpacked again. New flags `-prepare-google-tools`, `-remove-google-tools`, `-tools-dir`; `-check` checks the zip only. `CLEAN UP.cmd` removes the tools. CHECK THIS KIT: the gcloud folder holds exactly the zip, kit path limit 150, 2 GB free on the system drive. Decision: P310 in `docs/DECISIONS.md`.
- **Tests (dev PC):** `go vet` (Windows and Linux, with and without `testseams`) clean; `go test -count=3` in `tools/cloudsetup` ok (55 s), with `-tags testseams` ok. New `tools_test.go`: first unpack, reuse, 8 kinds of broken copy, wrong or missing zip, bad names in the zip, low space, remove, two windows at once, lock of a killed process, stop in the middle, long path. Real smoke test with the real zip (`AAM_TEST_GCLOUD_ZIP`): first preparation 42.6 s, reuse 5.5 s, nothing written outside our folders. `check_kit_test.ps1` 24/24 (test kit), `cleanup_test.ps1` all pass (also: Y removes the prepared tools, N keeps them), `problem_card_test.ps1`, `installer_prefill_test.ps1`, `nas_prepare_test.ps1` (184 passed, 2 admin-only skips), `tools\ci.ps1`.
- **Real kit:** `build_kit.ps1 -Version 2.1.2` built in 85 s (its gate prepared the tools in a temp folder in 43 s, ran `-check` and `gcloud version`, removed them). The zip extracted to a new folder says KIT IS READY; `AAMCloudSetup.exe -prepare-google-tools` from it: 95 s first time into `%LOCALAPPDATA%\AAMCloudSetup`, 5.7 s reuse; `-remove-google-tools` removed it.
- **Only the owner rehearsal can prove:** the unpack time with the antivirus of a real server (step 2 now asks to write it down), a non-admin user, the `C:\AAMgcloud` fall-back on a locked-down server, plus the P309 items below.

## 2026-12-14 late: AAM Cloud Setup on gcloud, the one place for the client's Google side (P309, branch `2.1.1-fixes`)

- **What changed:** AAM Cloud Setup no longer has an OAuth client of ours. It drives Google's own gcloud (595.0.0, pinned in `tools/cloudsetup/gcloud.pin`), which the kit carries in `gcloud\` (34,291 files, 380 MB; the kit is 420 MB, the zip 135 MB). The owner's step "make the OAuth client" is gone: build the kit and do the rehearsal. Menu after sign-in: 1 Set up a new client (as before, plus the label `aam=backup` and a delete-protection lien, then people), 2 People (viewer = objectViewer + legacyBucketReader, admin = storage.admin, on the cloud storage only), 3 Backup key, 4 Check and repair (with space used and a rough cost), 5 Budget alert, 6 Sign out and clean up. Each run has its own gcloud settings folder in TEMP; it is revoked and deleted at the end, after an error and on Ctrl+C. Docs: `docs/handover/CLOUD_SETUP_TOOL.md` (rewritten), `OWNER_REHEARSAL.md` (step 1 is now the kit build; new step 3 people, key, repair, budget).
- **Kit:** `build_kit.ps1` downloads the pinned zip once into `tools\support_kit\gcloud_cache\` (gitignored; the dev PC has it), checks its SHA256 every build, writes `GCLOUD_FILES.txt` and a licence note, and gates on `AAMCloudSetup.exe -check`. `-AllowDummy` and `oauth_client.json` are gone; `-TestGcloudDir` (with `make_fake_gcloud.ps1`) makes a TEST KIT that is never READY. CHECK THIS KIT counts the gcloud files, runs `-check` (all SHA256, version, gcloud starts; 13 s on the dev PC), fails a kit path over 100 characters, and knows `AAM Cloud people.txt` and `AAM Cloud Setup.log` (CLEAN UP.cmd deletes them).
- **Tests (dev PC):** `go vet` and `go test` in `tools/cloudsetup` pass except the two real-clipboard tests (`TestCopySecretAndClear`; `TestClearLeavesOtherContent` when run alone), which fail the same way on the old HEAD b95e8dd5 in this agent session (the clipboard reads empty; the clipboard code is unchanged): environment, not this change. Re-run them in a normal desktop session. A fake gcloud proves the commands and flags of each action, error mapping, idempotence, cleanup after errors, no secret in log or screen, unchanged values labels. Real smoke test (`AAM_TEST_GCLOUD=<kit>\gcloud`, `TestRealGcloudRunsIsolated`): `gcloud version`, `config list` and `config get account` run in the private folder and nothing is written outside it. The real kit says KIT IS READY. `check_kit_test.ps1` 19/19 (test kit), the real kit and its unpacked zip say KIT IS READY (13 s and 29 s), `cleanup_test.ps1`, `problem_card_test.ps1`, `installer_prefill_test.ps1`, `nas_prepare_test.ps1` (184 passed, 2 admin-only skips), `tools\ci.ps1`. Python's `webbrowser` hands the sign-in URL to our exe through `BROWSER` (a path with spaces, a URL with `&`): proved with the bundled Python.
- **Only the owner rehearsal can prove:** the real sign-in through gcloud in the private window and Google's texts on it; the revoke at Google (Google Cloud SDK gone from myaccount permissions); the real "not a Google account" answer; that a viewer sees the cloud storage in the console and cannot delete; the lien through the Resource Manager API with gcloud's token; the budgets API and its quota project; the key test as the service account through the credential-file override; the 15-minute sign-in on a slow line.

## 2026-12-14 night: kit safety layer (P308, branch `2.1.1-fixes`)

- **New in the kit:** `0 - CHECK THIS KIT.cmd` (run at home before leaving and again on site; must say KIT IS READY), `Docs/OWNER_REHEARSAL.html` (one-time home rehearsal, linked from START HERE as "Before your first client visit") and `Docs/SITE_PROBLEM_CARD.html` (offline card of every error text with its fix, linked first). `AAMCloudSetup.exe -check` reports the built-in sign-in ID without network. `build_kit.ps1` refuses a dummy OAuth client unless `-AllowDummy`, and a stale problem card.
- **Tests (all pass on the dev PC):** `tools\support_kit\check_kit_test.ps1 -Kit <kit>` 14/14 (dummy NOT READY, real-shaped ID READY, changed file, missing file, lost SHA256SUMS line, changed Cloud Setup exe, leftovers then CLEAN UP then READY, extra file, missing sign-in ID, Zone.Identifier, UNC, `!` in the path); `problem_card_test.ps1`; `cleanup_test.ps1`; `installer_prefill_test.ps1`; `nas_prepare_test.ps1` (181 passed, 2 admin-only skips); `go test` in `tools\cloudsetup`.
- **Next for the owner:** make the real OAuth client, build the real kit, then do `docs/handover/OWNER_REHEARSAL.md` once. Only that rehearsal proves the real Google sign-in, the e-mails, the NAS file as administrator on old Windows, Wake-on-LAN and shutdown, SmartScreen and the real Mark of the Web, and certutil on the Windows used.

## 2026-12-14 evening: 2.1.2 candidate and AAM Support Kit finished (branch `2.1.1-fixes`)

- **State:** everything for the client site visit is built and verified on the dev PC. Owner flow P304: copy the kit to the main server, run AAM Cloud Setup there (or on another PC, then copy BOTH the key `.json` and `AAM Cloud values.txt` into the kit folder), run the right NAS file on the NAS from a pen drive or local disk, bring `AAM NAS values.txt` back into the kit's `NAS` folder, run the installer: it fills every field except the source folder, the two passwords, the dashboard Admin and times. `CLEAN UP.cmd` afterwards. The product does not need the kit files after install (`TestSiteFlowKitFilesNotNeededAfterInstall`).
- **Built:** `dist\AAMBackupSetup-2.1.2.exe` (SHA256 4A5E1EEE67BCC992FF4C3C1FE63385B9B61B1F685964092F18E12999BB8ED2E8, rebuilt after the NAS remote-shutdown fix (b2f39e4e; owner admin live test 217/218, the one fail a test wording)). Not installed anywhere; not tagged. The kit is built with `tools\support_kit\build_kit.ps1 -Version 2.1.2` once `tools\cloudsetup\oauth_client.json` (our real Google sign-in ID, owner makes it once: `docs/handover/CLOUD_SETUP_TOOL.md`) is in place.
- **Reviews:** two combined Opus reviews (GO after fixes) and an Opus site rehearsal (`docs/ui/SITE_REHEARSAL_2026-12-14.md`, screenshots in `docs/ui/installer/prefill_2026-12-14/`). Tests: `tools\installer_prefill_test.ps1`, `tools\support_kit\cleanup_test.ps1 -Kit <kit>`, `tools\nas_prepare_test.ps1` (2 admin-only skips), `go test` in `tools\cloudsetup`, `tools\ci.ps1`.
- **Only provable live (owner rehearsal before the first client):** real Google sign-in and pages, app password and test mail; NAS admin steps (run `tools\nas_prepare_test.ps1` once as admin; old Windows on a real NAS); Wake-on-LAN and remote shutdown on real hardware; SmartScreen on the unsigned exe and .cmd files.
- **2.1.2 contents:** P298 dashboard link "Open Cloud Storage In Google"; P302 "cloud storage" wording; installer pre-fill (P304, P305); NAS files (P301, P303); Cloud Setup (P297, P299, P300); P306 and P307 (SRC-05 stays red). The `dist` installer above includes them. **Still to fix before 2.1.2 ships:** nothing known. Fixed by P306: the false "Am I protected? No / does not copy your new files" headline after DEL-01 (notice faults now make the row amber: "needs your attention"), and the watchdog's AAM-SYS-11 for a database that did not answer in time on a saturated disk (now only after 3 timeouts in a row or 30 minutes; open limit 90 s). The kit is built from that installer once the real OAuth client is in place. The trial box still runs 2.1.1: tonight its NAS keeps AAM-AUD-01 open (red, not a notice), so even on 2.1.2 the box would read "A backup has a problem" until the NAS full check repairs the file.
- **Trial box:** domain controller of ad.innoviztatechnologies.com (P295), still 2.1.1 (53ac7b74), night 1 of P293 runs 21:45/21:46 with 3 open problems left by the final tests.

## 2026-12-14: review fixes for the support kit, the NAS files, the installer pre-fill and Cloud Setup (branch `2.1.1-fixes`)

- **Version:** 2.1.1 is released (tag v2.1.1). P298, P302 and everything after it are **2.1.2**. `tools\build.ps1` and `tools\support_kit\build_kit.ps1` have no default `-Version` (it is mandatory): the next build from this branch is `-Version 2.1.2` (or `2.1.2-rc1`). Never build this HEAD as 2.1.1. Nothing was built or installed on the trial box for these fixes.
- **Kit and installer:** the kit copies an explicit list of NAS files and fails when a `*.log` or `*values.txt` is in `v2\installer\tools\nas\`; `aam.iss` lists the same files. `CLEAN UP.cmd` in the kit deletes the values files, the key file and `NAS Prepare.log` (Y/N) and clears the clipboard. `.gitignore` covers the kit output, the values files, `*-aam-key.json` and `NAS Prepare.log`.
- **Installer pre-fill:** `Filled from` shows each file's title line ("made date on PC"); with two NAS values files the newer by file time is used and the note says so. `/DUMPPREFILL` exists only in a `/DPrefillTest=1` build.
- **NAS files:** they stop when started from a network share or mapped network drive, or from a path with `!`. `/preview` without a log writes to `%TEMP%`. The folder-rights message now says only what was checked.
- **Cloud Setup:** the app password goes to the clipboard through the Win32 API with the history and cloud-clipboard opt-out formats, and is cleared on Enter, Ctrl+C and exit. The output folder is probed before the sign-in. If the key file cannot be saved, the key is deleted in Google again. Sign-in timeout 15 minutes.


## 2026-12-14 12:30: 2.1.1 released; fresh install on the trial box; night count starts tonight (P293)

- **Release:** 2.1.1, built from commit 53ac7b74. `AAMBackupSetup-2.1.1.exe` SHA256 69F378F8F0C4442A894F7D67F66DF9FF57A12F50389A92072D6101B591C35B70; `aam.exe` SHA256 BF4BC0E49EF5B818B696E61C80273A80937890873BDAE2F147F2268A186ED489. Tag v2.1.1, GitHub release, merged 2.1.1-fixes -> staging -> main.
- **Checks before release:** CI and govulncheck clean; combined reviews GO after fixes; manual-resolution end-to-end tests (docs/ui/MANUAL_RESOLUTION_CHECK_2026-12-14.md, 3 bugs found and fixed); installer final (docs/ui/INSTALLER_2026-12-14.md, P291 Backup Times pages, P292 NAS help and helper script).
- **Fresh click-through install on the trial box** (owner: uninstall, keep the data, install through the wizard): run 1 failed at the source-parent icacls (it walked all of E:\, root cause fixed in 53ac7b74); run 2 PASSED. Test cloud, Send Test Email, Test NAS passed; both near-schedule runs SUCCESS; times set back to 21:45 / 21:46 in Settings. Evidence: C:\aam_trial_evidence\fresh_install_20261214_1055\; result sheet docs/ui/FRESH_INSTALL_2026-12-14.md. The old rc4 data is kept in that folder (old_install, old_programdata_moved).
- **New dashboard Admin password** of the trial box: only on the box, C:\v2trial_stage\fresh_secrets\admin_password.dpapi (LocalMachine DPAPI). The owner can set their own with `aam set-password admin`.
- **Night count (P293):** night 1 = 2026-12-14. 3 clean nights -> beta testers; 14 clean nights -> client.
- **Known, not blocking:** the uninstall-leftover fix is not yet seen on a real uninstall; PowerShell 5.1 on Server 2016 cannot TLS-handshake the dashboard (browsers can); Settings warns that the 21:45 cloud (7 h) and 21:46 NAS (3 h) runs can overlap (the trial schedule, as before); after the planned DC promotion the dashboard certificate needs remaking (doctor flags it).

## Session end, 2026-12-14: 2.1.1 UI finished, pick up here (branch `2.1.1-fixes`, local, not pushed)

- UI state: W1 to W5 of `docs/ui/FINAL_UI_PLAN.md` are done (P286, P287). Zoho-inspired look on all pages except the Dashboard (unchanged); top menu stays; Settings in 7 sections with one Save bar and one "Look At These Settings" list whose lines name their section; theme cookie; new Backup History and Backup details; Confirm page names the decision. Last commits: `07f7ddac` (Look list, CHK-01 text), `e6b9c9b5`. Gates: build, vet, livebox vet and `go test ./...` pass.
- Dependencies updated 2026-12-14 (P288, branch `2.1.1-deps`): Go 1.27.5, x/crypto 0.61.0, x/sys 0.51.0, sqlite 1.64.0, rclone v1.76.1 (new pinned `rclone.exe` under `v2\third_party\rclone\v1.76.1\`, not in git).
- Build 2.1.1-rc4 done 2026-12-14 from clean commit `ac37e6c7` (branch `2.1.1-fixes`, pushed; release-review Shoulds closed, see `docs/ui/RELEASE_REVIEW_2026-12-14.md`), Go 1.27.5, rclone v1.76.1: `dist\aam.exe` 22458368 bytes, SHA256 `6acf623e1d7363ae557c3cb38c477e2d4651a19ea5a1e8378213de0580d22e1b`; installer `dist\AAMBackupSetup-2.1.1-rc4.exe` 29190840 bytes, SHA256 `E3081D9EB7E0547D88166601599ADF27CB75BC1EC38FA1401A7EAE3F7FEBC54F`. `aam version`: `aam 2.1.1-rc4 (commit ac37e6c7, built 2026-12-14T05:48:34+05:30) (expected rclone v1.76.1)`. Command: `.\tools\build.ps1 -Version 2.1.1-rc4 -Installer`. Not installed anywhere.
- Build done 2026-12-14: `dist\aam.exe` 2.1.1-rc2 built with Go 1.27.5 (`GOTOOLCHAIN=go1.27.5`) from commit `fc1cf00a` (worktree was dirty: the stamp says `-dirty`), 28059648 bytes, SHA256 `D93925EA6C16D04E34A523337C2CBE6EA57F4F08F650B1157458B54C9DE3EBF5`. `tools\ci.ps1` passed in full (vet, livebox vet, tests, govulncheck: no vulnerabilities). rclone.exe v1.76.0 (SHA256 `ACD80683E23151E93BBE0D6FFA74D26E542EC510332F630BEECB9944F8D1A623`) was copied from `aam_rclone_go` to `v2\third_party\rclone\v1.76.0\`; it is git-ignored (`*.exe`), never commit it. Command: `.\tools\build.ps1 -Version 2.1.1-rc2`.
- UI review rounds done: W5 combined review (`docs/ui/W5_REVIEW_2026-12-14.md`); user-POV review (`docs/ui/USER_REVIEW_2026-12-14.md`) and its fixes (F1-F14, F17-F20, F22-F23, F25, D1, D3); last batch: D2 ("Needs Action" chip for red caused by an open incident, P287 item 8) and F16/D4 (fault steps say Backup History, no "on the dashboard" after Run Backup Now).
- Next 2: install on the trial box only with the owner's OK. Ask the owner before push and before the rc build.
- Trial box random churn (`tools/trial`, W8): scheduled tasks `AAMTrialChurn`, `AAMTrialManifest` and `AAMTrialCompare` (07:30) on the dev PC change the source files at random each day and compare the next morning. See `tools/trial/RANDOM_CHURN_README.md`.
- On 2026-12-14 the FY folder of the trial source was trimmed to 76.6 MB (note in the churn README).
- Not touched: untracked `ui_audit_*`, `stitch_*` and `docs/ui/tools/__pycache__`.


## 2026-12-14: upgrade rehearsal harness fixed, rerun on the trial box (lab only)

- Runs: `C:\aam_lab\upg7` (2026-12-05, S5 harness FAIL), `C:\aam_lab\upg8` (06:05, rc1 `f1c75c08` to rc4 `ac37e6c7`, 3 FAIL, all harness), `C:\aam_lab\upg9` (06:23, same kits, fixed scripts in `C:\v2trial\upg9\`). Kits: `C:\aam_upg7_kits\A` (rc1 lab build, rclone 1.76.0), `\B` (rc4 lab build, rclone 1.76.1).
- Root cause 1 (S5 "did not reach RUNNING with rclone copying"): `Get-UpgRcloneProcs` returned `@(...)` from a function, so one rclone became a bare CimInstance and `(...).Count` was `$null` in Windows PowerShell 5.1; `$null -gt 0` is false. The lab backup runs exactly one rclone. Proof: probe on `C:\aam_lab\upg9_probe` (detached worker, Administrator, session 0, elevated) logged every 3 s: DB-copy read saw `RUNNING`, CIM saw the rclone with the right `ExecutablePath` and `ParentProcessId`, but the helper count stayed empty. After the fix, the same call against the live rclone gave 1 (and 0 for another folder). The DB read, WAL copy and token were fine. The same bug made the "no rclone running" check of `upgrade_real_night7.ps1` fail open for one rclone; fixed by the same change (`return , $p`; callers use plain `(...).Count`, never `@(...)`).
- Root cause 2 (S4/S6 "config.toml kept"): the harness rewrote the lab config with CRLF (`Set-CloudBwLimit`); `aam rollback` re-saves it through `config.Save` (LF). Content identical. The harness now writes LF, UTF-8 without BOM, so the strict hash check is meaningful. Secrets hash check unchanged.
- Commit `b578ed6c` (`tools/trial/upgrade_common.ps1`, `upgrade_rehearsal.ps1`). No product code changed.
- Final run `upg9`: 64 checks, 61 PASS, 2 NOTE, 1 FAIL. S0 to S4, S6, S7, S8 all PASS (config and secrets kept in S3 to S6, aam.exe.prev kept after the failed upgrade, real install fingerprint unchanged at the end). S5 pre-check PASS (run 4 RUNNING, rclone copying, bwlimit 1M), upgrade exit 0 in 48 s, config and secrets kept, cloud copy matches the source.
- S5 I4 NOTE: "the product did NOT wait: the run was cut (ABANDONED, reason upgrade) (I4); upgrade took 48 s" (run 4 started 06:28:35, ended 06:29:15). The product queued its own retry (run 5, trigger retry, reason upgrade).
- S5 FAIL (closed 2026-12-14: lab stand-in artifact, not a product fault): the follow-up run 5 ended `PARTIAL` (status_reason errors, fault AAM-RUN-02), not SUCCESS: 84 files copied, 5 rclone errors. 4 were `Couldn't delete: remove ...\cloud\FY26-27\Clients\Beta\beta_0NN.bin.<hash>.partial: The system cannot find the file specified.` (stale `.partial` temp files left by the killed rclone of run 4 in the local-disk cloud stand-in), then "not deleting directories as there were IO errors". Data end state is fine: cloud copy matches the source, no `.partial` left, the next runs (S6 id 6, S7 id 7) ended SUCCESS no_changes. Mechanism, proved: the lab `aam_gcs:` remote is a local-disk folder, so rclone writes its default `name.<8 hex>.partial` temp files there; the cloud argv sets no `--partial-suffix` (`rclone/argv.go`, NAS only). The retry uploads the same file under the same partial name and renames it into place, then its sync tries to delete the leftover it had listed: already gone, error. The run 5 transfer log holds exactly these 4 delete errors, the follow-on "not deleting directories as there were IO errors" and the summary line; nothing else. Real GCS uploads make no partial objects. The NAS has the same mechanism and already handles it: `.aampartial` suffix plus the cleanup before each NAS sync (`rclone/partials.go`, 2026-12-04 partial-leftovers experiment). The judge stays as is. The real upgrade runs with the service idle (pre-check: no RUNNING or QUEUED row, no rclone), so it never cuts a run.
- Evidence: `C:\aam_trial_evidence\upg7_rehearsal_20261214_0633` (upg9), `..._20261214_0613` (upg8); probe `C:\aam_lab\upg9_probe\probe.tsv`. Lab services removed (data kept).
- Empty `crash-*.txt` files (`upg8 ...061045-8612`, `upg9 ...063136-2468`): benign. Each rc4 service start opens one for Go fatal output (`app/lifecycle.go`) and prunes earlier empty ones; the stamps are the rc4 service start after the S6 failed upgrade. The S7 rollback put back rc1, which predates the crash file and does not prune, so the last one stays. Nothing raises an alarm from these files (readers: prune, log purge, support bundle only).
- Real upgrade (rc1 to rc4) dry-run 06:38: only NO-GO is the 10:00 to 12:30 window. `upgrade_real_night7.ps1` gained `-ReplacePrev` (second upgrade: build A already has an `aam.exe.prev` from the 2.0.x upgrade; the old `.prev` files are kept in `<evidence>\pre\old_prev\`). Last night's nas (id 99) and cloud (id 98) runs SUCCESS, no open incident.
- **Real trial install upgraded to 2.1.1-rc4 on 2026-12-14 08:56 to 08:58 (owner: "Install now"; run with -AnyTime -ReplacePrev).** All pre and post checks PASS: installer exit 0; aam.exe = rc4 `6ACF623E...2E1B`; aam.exe.prev and rclone.exe.prev = rc1 build; service Running, LocalSystem, Auto (delayed), watchdog task and 8443 listener as before; heartbeat after the upgrade; maintenance.flag gone; config.toml and secrets.dpapi unchanged; doctor as SYSTEM no FAIL; no new incident. Old 2.0.x `.prev` files kept in `pre\old_prev\`. Evidence `C:\aam_trial_evidence\night7_upgrade_20261214_085624`. The 14-night count restarts tonight (2026-12-14, cloud 21:45, NAS 21:46): night 1 on rc4; check the next morning.

## 2026-12-08 23:58: trial box upgraded to 2.1.1-rc1 (owner: do it now)

- Share recreated (UAC, `recreate_dev_nas_share.ps1`). Schedule restored from the 5 Dec `.orig`. Near NAS run 23:43 BLOCKED AAM-DST-09 (empty place, correct); `aam decide adopt_target --target nas --yes` (decision 1); near run 23:53 SUCCESS, 291 files on the NAS; NAS-01, NAS-07, DST-09 closed.
- Old `aam.exe.prev` (from the 2.1 upgrade) moved to `aam.exe.prev.rc2upg-20261208_235452`. Upgrade with `-AnyTime -AllowNightWindow -MorningCheckDone -PostRun -AcceptOpenIncidents` (only AAM-SYS-03 overdue open; closes at the next morning check): all pre and post checks PASS, evidence `C:am_trial_evidence
ight7_upgrade_20261208_235505`. DB schema 6; users: Admin (Admin). Manual NAS and cloud backups SUCCESS on 2.1.1-rc1. Schedule cloud 21:45, NAS 21:46. The 14-night count restarts on 2.1.1-rc1 with the night of 9 Dec.
- Dashboard: https://10.10.153.208:8443 (the box name does not resolve from the dev PC), log in as Admin with the trial admin password.
- Seen: before the upgrade `aam status` showed "nas ... Protected (red)" for a moment after the NAS run while incidents were open; check that colour on 2.1.1.

## 2026-12-08 23:50: UI merged, 2.1.1-rc1 staged, trial NAS lost (branch `2.1.1-fixes`)

- PR #139 (`ui-2.1.1-design`) merged into `ui` (`f1c75c08`). Bug fixes go on `2.1.1-fixes` (cut from `ui`).
- Build **2.1.1-rc1** from clean `f1c75c08`: installer SHA-256 `9984346E9A7E6CD9272186E2CFA97BDEEA83969EC592A8322B6BED688D19BFB8`, aam.exe `1fb005dd57f391406a4c815b0ec378535eee2581c4184d197aa29d5ff72ecb65`. Staged on the box: `C:\v2trial_stage\AAMBackupSetup-2.1.1-rc1.exe`, scripts in `C:\v2trial\upg211\`. Not installed yet.
- Trial box state (read-only check): real install still 2.1.0-rc2; source, DB, daily DB copies, config intact; cloud SUCCESS every day. NAS failed 6 Dec (port 445 closed) and 7-8 Dec (Win32 67, AAM-NAS-07): the owner deleted the dev PC's `aam_nas` share and `C:\AAM_NAS` by hand (dev PC restarted 7 Dec 12:27). `C:\AAMLivebox` is also gone. The program reported it correctly (status red, open problem). All box lanes and the scale test had finished on 4-5 Dec, nothing purged. The schedule was never put back after 5 Dec: still cloud 19:22, NAS 16:08.
- rc2 evidence check (read-only, DB + logs, 5-8 Dec): no product fault. Every scheduled run recorded, no misses or stuck rows; NAS-01 (6 Dec) and NAS-07 (7 Dec) ACTION mails SENT, 8 Dec SUPPRESSED by P164; overdue NAS CRITICAL mail SENT 7 Dec 07:02 (watchdog), weekly reminder due 14 Dec; weekly checks verified (NAS 5 Dec, cloud 6 Dec, 0 differences); weekly report SENT 7 Dec 08:00; maintenance and DB copies daily; cloud 290 files, verify Pass. Open for the owner: no new mail on later days of a NAS outage (P164) - keep?
- Next (owner OK'd the deploy): owner runs `tools\trial\recreate_dev_nas_share.ps1` elevated on the dev PC; near-schedule NAS run on rc2 blocks AAM-DST-09 (empty place) -> approve in the dashboard -> NAS SUCCESS (full copy); then from 06:00 the upgrade (`upgrade_real_night7.ps1 -AnyTime -MorningCheckDone -PostRun`, dry run first); then schedule back to 21:45/21:46 and the 14-night count restarts on 2.1.1.

## 2026-12-06: UI 2.1.1, errors, forms, limits (branch `ui-2.1.1-design`, not pushed)

- Done: failure screens filled and fitted to the role (P283), form errors next to the field, cooldowns for Check Now and Send Test Email, one restart per press, route test per role and an end-to-end button test, report status page shows the requested run (P284), `go vet -tags testseams` passes.
- Next: browser click test with `docs/ui/ANTIGRAVITY_UI_CHECK_PROMPT.md` (restart the demo on port 8477 first, it runs old code).
- Open: AAM-SRC-05 has no button to clear the notice (the step says send it to support).

## Session end, 2026-12-05 16:40 IST: pick up here (check about 17:40)

The owner paused the session for about an hour. Two things to check when you come back, judged from real evidence only (disk, logs, DB rows, mails), never from simulator verdicts.

**1. 2.1 trial tests D1 to D2 on the trial box (rc2, commit `b7fce4ef`)**
- A background agent from the main session runs them (plan: `docs/TRIAL_2_1_PLAN.md`). At 16:40 it was on T6 (a file deleted, moved or changed on the NAS; the next backup must heal it). Done before that: NAS prepare (15:17), T2 wrong Gmail app password, break, observe and restore (15:20 to 16:00), new near schedule (16:02). The 16:08 cloud run ended SUCCESS, 0 open problems.
- Still to run: T6, the T3 retest (port in use: check it really blocked the port), T8b real cloud block (**write down the fault code and the email text**: the simulator gave CLD-04, maybe an artefact), the T2 rerun.
- Evidence: `ssh innoviztawinserver2016`, folder `C:am_trial_evidence	21_*` (newest first); `aam.exe status`; app log and DB on the box; NAS side `C:\AAM_NAS2trial` on the dev PC; the test mailbox.
- **Hard rule: by 20:30 the normal schedule is back (cloud 21:45, NAS 21:46)**, with `tools/trial21/t21_schedule.ps1 -Action Restore`, then a service restart while nothing runs (config is read only at start). If the agent's session was closed, the agent is gone: check `aam.exe status` "next due" and restore it yourself. Tonight's real night is the final confirmation.
- Then: if a real fault shows (for example a wrong cloud outage code or mail), fix the cause, build rc3, re-test on the box. If not, rc2 is the 2.1 release candidate. Tomorrow: morning check, merge `2.1-w2` into `2.1`, final 2.1.0 build, Fable final verification.

**2. Scenario lanes on the dev PC (queue `C:\AAMLivebox\queue_20261205_151151`, finished 15:29)**
- Six lanes: s1_normal, s236_faults, s5_nasloss (with tamper), s7_fychange, s9_whole, s8_oddnames. `queue.log` says "ERROR / did not run (exit 1)" for all: wrong label (fixed in PR #134). Exit 1 = the simulator checks said FAIL; the lanes ran 2 to 4 minutes each.
- Evidence per lane: `C:\AAMLivebox\q1_<lane>\<lane>\ev\` (`snapshots.jsonl`, `manifests\<day>\*.csv`, `diff.txt`, `timings.jsonl`, `summary.json`), S5 tamper log in the queue folder. Earlier reading: source = NAS = cloud by sha256 except the expected file edited after its year closed. Confirm per lane and list any real product fault.

**Other state**
- UI/UX design: `docs/UI_DESIGN_PROMPT.md` on branch `ui` (PR #137). The owner starts a separate design session with it. Keep `ui` synced by merging `2.1-w2` into `ui` (not a fast-forward any more).
- 2.1.1 scope: section "Release 2.1.1 (planned)" below and P279.


## 2.1 status (X1)

- Wave 1 is merged into 2.1 (PR #93).
- Wave 2 PRs are open into `2.1-w2`: #87 (K1), #91 (U1), #94 (M1), #95 (T1), #103 (I1), #104 (Z1), #105 (I2), #106 (K2), #107 (U2), #108 (Z2), #109 (LB).
- The X1 documents (DECISIONS P261 to P271, PRD, ARCHITECTURE, RUNBOOK, UI, install checklist) are on branch `x1-docs`. They describe wave 2 as built in those PRs: the code is not on this branch until they merge. The wizard (Z1, Z2) has only been compiled, never run.
- Still stale in code, not documents: `nasInstallerNote` in `web/h_settings.go` (says to run the installer again to change the backup mode).

Last updated 2026-12-04 17:40 by the main session (session ended on the usage limit). A new session reads this page first, then `CONTEXT.md`.

State of the code: branch `aam-rclone-go`, head after `22cf15d`. CI was green at `370b323`; the later commits are docs only. Release checks (G7) pass. No HIGH or MEDIUM finding is open (G8). Open gates: G1 to G6 (lanes, the 14 nights, installs). Feature freeze is in force (P217).

## Session end, 17:40: pick up here

1. **fix-install-hygiene: merged** as `a577d2f` (head 20613aa, with the IP-host fix 469b76f after the Fable review). CI was green on the branch. After the merge, vet and the tests of nas, setup, web, support, cli, doctor and paths pass. A full `tools/ci.ps1` on the main branch is still to run, before 21:45 or tomorrow.
2. **Owner decisions 18:xx (P248):**
   - Installer fix, Fable-reviewed: never delete any account. The installer creates none (Local System), so drop the `AamBackupSvc` delete from install/upgrade (`setup/legacy.go`) and uninstall (`setup/uninstall.go`); report it only.
   - The whole-folder or drive option **stays** (intended feature). No change.
   - The 14-night trial already runs all production features (NAS, GCS, real mail, watchdog task, reports, weekly check).
   - The restore trial and the clean-install, Defender and DC tests go **last**, after all dev work.
2b. **Pilot release: APPROVED (P249), install Mon 2026-12-07.** Plan: `docs/PILOT_PLAN.md` (Fable, in progress). Original proposal: pilot install at the client around 2026-12-06/07; final v1 after the 14 nights (~2026-12-18), shipped as an upgrade.
   - Day 1: A1 mail fix, remove the account delete, full CI, Fable review. Rebuild the kit from head, run L01, and a short whole-folder lane if the client uses that mode (P241 said it was untested).
   - Suggested: one quick restore of a few files before the client relies on it, even though the full restore trial is last (P248).
   - Install day: run doctor at the client (`nas_connect`) as the NAS probe. Tell the client the first cloud copy may take days (cloud timing comes from tomorrow's scale steps).
   - Owner questions: go for the pilot? Year folders or whole-folder mode at the client?
2a. **Fri 20:25: PILOT BUILD 2.0.1 made from `aam-rclone-go` 1ec326d** (all pilot branches + review fix-ups merged; combined Fable review `reviews/2026-12-04_pilot_combined_review.md`: no BLOCKER; SHOULDs S1-S7 fixed; CI + sim tests green).
   - `dist/AAMBackupSetup-2.0.1.exe` SHA-256 `CB0868BF5F17436C554D4DAA000C73403396BF4F09B98533BC7C1103606D273F`; `dist/aam.exe` SHA-256 `6e055349e08884ea1eb941a645c26c6557ecf6794f37c482638e1df538ba386e`. (The string `NetUserDel` in aam.exe is Go's own Windows API name table, not product code.)
   - Lab kit lab-1ec326d on the box: `C:am_labkit_PILOT_L01` (lane L01, 14 days) and `C:am_labkit_PILOT_LW1` (lane L53W1 whole-folder, 4 days), both via `box_lane_l20.ps1` (hold 22:30 until the real night ends). Launched 20:27.
   - L20b day 11 cloud PARTIAL: stand-in artefact (local-backend dir chtimes error -> unknown line -> fail-safe PARTIAL); real GCS has no dirs; not a pilot issue. Harness fix later: `--create-empty-src-dirs` for the local cloud stand-in only.
   - **Trial-box upgrade moved to Sat 2026-12-05** (owner, 20:40, after a check: tonight was refused by `upgrade_real_night7.ps1` for good reasons: 10:00-12:30 window, needs a SUCCESS night first, no lanes on the box, rehearsal first). Sat 07:00 night-1 morning check; 07:30-09:00 rehearsal (`upgrade_rehearsal.ps1`, kits A and B=1ec326d); 10:00-12:30 real upgrade to 2.0.1 with the script (pause L01 if still running); rollback ready until 13:00. Pilot build then runs real nights Sat and Sun.
   - **Sat upgrade staged on the box (Fri 20:47):** `C:\v2trial_stage\AAMBackupSetup-2.0.1.exe` (SHA-256 CB0868BF...D273F), kits `C:\aam_upg7_kits\A\aam.exe` (lab-45bbd4d, B0D39B28...) and `C:\aam_upg7_kits\B\aam.exe` (lab-1ec326d, A557F60D...) each with rclone, scripts in `C:\v2trial\upg7\`. `-NewAamSha256` = 6e055349e08884ea1eb941a645c26c6557ecf6794f37c482638e1df538ba386e.
   - **Fri 21:00 version check on the box: all correct.** Real install = 2.0.0 (45bbd4d, hash 198B5AA6..., upgrade Sat); L20b = lab-85870eb (old kit, finishing); scale = lab-c1dc96f (old kit, speed unaffected by pilot fixes); L01 and L53W1 = lab-1ec326d (A557F60D..., = pilot 2.0.1 code), service bins in C:\aam_sim\<lane>\bin match. L53W1 day 1 DAY OK.
   - **L01 was stopped at 20:54 by the harness's L20 2 GB lane cap** (lane data 6.5 GB; local lane). Harness fix 3eb5ebe (cap only for remote-NAS lanes); only `aamsim.exe` replaced in `C:\aam_labkit_PILOT_L01` (old kept as `aamsim.exe.pre3eb5ebe_*`; aam.exe unchanged); L01 resumed 20:58 (`--resume`).
   - **Fri 21:10 finding SCM-1 (HIGH), fixed 7524fd6 (Fable short review: MERGE):** owner saved schedules (cloud 21:13, nas 21:20 for tonight's test) and pressed dashboard Restart; the service exited code 9 but x/sys reported SERVICE_STOPPED with exit 0, so the SCM RESTART recovery never fired (also for crash exits 1/5/6/7/8). Started by hand 21:12:58. Fix: winsys no longer forwards StateStopped; x/sys reports the returned code. **Pilot build becomes 2.0.2** (after 00:30 or Sat early: full CI, also `StartService` to treat 1056 already-running as success, build, lab kit, restage on the box, re-hash `-NewAamSha256`). Real-box proof after the Sat upgrade: dashboard Restart -> while stopped `sc queryex` WIN32_EXIT_CODE 1066 / SERVICE_EXIT_CODE 9, new PID within ~70 s; control `sc stop` -> exit 0, no restart. Owner question: repeated Restarts in 24 h come back after 60 s, 5 min, 15 min, then the watchdog (~16 min): accept and document?
   - Tonight's trial runs: cloud backup 21:15 (slot 21:13), manual weekly checks cloud + NAS 21:19 (owner, dashboard Run now), NAS backup slot 21:20. Results: run 3 cloud backup SUCCESS (7 files); run 4 cloud audit VERIFIED; run 5 NAS audit AUDIT_FAILED 8 differences (ran before the NAS backup; 7 pending from the 16:00 churn), AAM-AUD-01 ACTION mail SENT; run 6 NAS backup SUCCESS (churn copied, renames moved, versions kept); run 7 NAS audit (owner, 21:29) VERIFIED 0 differences, incident closed `audit_ok`, RESOLVED mail SENT. Full alert -> heal -> resolved cycle proven on the real install. Set schedules back to 23:00 afterwards (owner, dashboard; no Restart).
   - **Fri 21:35-21:37 TRIAL BOX UPGRADED TO 2.0.2 (owner fast-forward; rehearsal skipped by owner):** `upgrade_real_night7.ps1 -AnyTime -MorningCheckDone -Confirm` (c53e8d4/-AnyTime also accepts today's SUCCESS rows), installer 559653C9...B629, aam.exe e4d32101...2230; all pre and post checks PASS; evidence `C:\aam_trial_evidence\night7_upgrade_20261204_213524`. LongPathsEnabled=1. **SCM-1 proven on the box 21:38:** dashboard Restart -> STOPPED WIN32_EXIT_CODE 1066 / SERVICE_EXIT_CODE 9, System event 7031 "terminated unexpectedly ... corrective action 60000 ms", RUNNING with new pid 2684 at 21:39:14 (61 s). RUNBOOK wording to fix: Windows logs 7031, not "service-specific error 9".
   - Next: judge L01 and L53W1; Sat quick restore check (-RealCloud, aam-v2-test-restore prefix); go/no-go Sun 17:00.
2c. **Pilot work in flight (Fri 20:00), plan `PILOT_PLAN.md`, decisions P248-P250:**
   - `fix-pilot-small` (534137a, pushed, go test ./... green): A1 count in mails (CHK-01, AUD-01, RUN-02, SRC-03) and P248 never delete an account (DeleteLocalUser removed).
   - Agents running: `pilot-whole-folder` (T3, Sonnet), `pilot-harness` (T4, Sonnet), `pilot-docs` (T5/T8 + PILOT_PLAN for P250 + wizard rehearsal, Sonnet), `pilot-stale` (T7, Haiku); scale cloud steps started early on the box (Sonnet, branch scale-test).
   - **Fri 20:15: all pilot branches written and pushed:** `fix-pilot-small` 534137a, `pilot-source-change` fc3a932 (P251: dashboard refuses a missing source folder; new path used without restart), `pilot-whole-folder` 17658b1 (tests + lane L53W1, `docs/experiments/LW1_README.md`), `pilot-harness` eb03ed6, `pilot-docs` a7cd82b, `pilot-stale` 42d02fa. Targeted tests passed; full `go vet ./...` + `go test ./...` owed Sat 08:00 per branch. The combined Fable review was started Fri ~20:15 (output: branch `pilot-review`, `docs/reviews/2026-12-04_pilot_combined_review.md`).
   - Scale: `audit_nas` (weekly NAS check) took 184 min for 434,000 files / 25 GB; cloud steps started 19:53 at BelowNormal, run overnight, expected end Sat ~08:00-10:00; the Sat 08:00 task is disabled (scale-test 2506774).
   - Then: the combined review's fixes, batch merge, CI, build 2.0.1, L01, W1, quick restore check, Sun trial-box upgrade to the pilot build (through the setup exe), go/no-go Sun 17:00; the fresh wizard rehearsal is after the pilot (P251).
3. **Release-readiness triage:** `reviews/2026-12-04_release_readiness_triage.md`.
   - **Owner said yes (17:45)** to all of these; do them next: fix the A1 mail wording ("unknown number of files" when the check counted 2).
   - Add the plan gaps to the 14-night test: watchdog (proof 15), real alert/resolved/report mails, dashboard actions.
   - Add a client-NAS probe and the FY-folder move date and owner to the client survey.
4. **Tonight:**
   - L20b ends around 19:00 to 20:30 (day 5 of 14 done at 17:09). Triage it on files and run statuses; days 1 and 4 have known, fixed causes.
   - The scale weekly NAS audit should end around 19:45.
   - Real night 1 is at 23:00.
   - No dev-PC Go builds from 21:45 to 00:30.
5. **Tomorrow:** the next steps below.

Decisions today: P246 (only the current FY folder, and the next one when P243 holds) and P247 (no P210 speed-ups; the weekly check at the client's size is the open risk).

## Right now

| What | Where | Status file | Ends | How to stop |
|---|---|---|---|---|
| L20b, stage-1 rerun of the two-year lane, lab days 1 to 14. Kit `lab-85870eb`, so it does NOT have the afternoon fixes | Trial box `innoviztawinserver2016`, detached since 14:15 | `C:\aam_sim\L20b\launcher\L20b_two_year_remote_status.txt` | Still in lab night 5 at 17:07 (mail down 12 h by design; the scale audit shares the disk). Day 14 expected about 19:30 to 20:30. Holds 22:30 to 03:00 | Write `C:\aam_sim\L20b\stop.request` (see `experiments/L20_README.md`, "Pause, resume, stop"). Never `cleanup --purge` |
| Scale test P210, branch `scale-test` (`bea6a42`, pushed, not merged). Weekly NAS audit running since 16:48 (expected end about 19:45) | Trial box, `E:\aam_scale` | `E:\aam_scale\launcher\status.txt` | Hard stop 21:50 tonight. Cloud steps from 2026-12-05 08:00 by task `AamLab_SCALE_launcher_am` | Write `E:\aam_scale\stop.request`; `Disable-ScheduledTask AamLab_SCALE_launcher_am` to cancel tomorrow's start (scale-test branch `experiments/SCALE_README.md`) |
| Branch `fix-install-hygiene`: P245 long paths in the installer and doctor, NAS user `HOST\user` (F1), queued-retry block (F2), A10, A11, A7 | Dev PC | The agent's report | Still being built | Not by hand; the coordinator merges it after the gates |
| 14-night real test (gate G4), service `AamBackup` | Trial box | Morning check list in `experiments/2026-12-04_trial_14night_deploy.md` | Night 1 is tonight, 2026-12-04 23:00. Nights run to about 2026-12-18 | Do not stop or restart it in the night window |

L20b so far (status file, read 15:50): day 1 DAY DIFF (finding A1, fixed since); days 2 and 3 DAY DIFF only on RESOLVED mails (extra mails; under the owner's rule these are notes now, but L20b runs the older judge); day 4 DAY INVALID (clock seam, fixed since; false AAM-CLK-03). The periodic evidence copies at 15:45 and 16:15 failed with Win32 1219 (two user names to the dev PC share); the copies at 14:45, 15:15 and from 16:45 on worked.

## Just finished (merged and pushed on `aam-rclone-go` this afternoon, with their hashes)

| Commit | What |
|---|---|
| `cf782d0` (`5820e8f`) | `proof-real-bucket`: INT-CLD-006 real-bucket core path passes (sync, deletions, tracked rename, quick check, full check, repair, clean recheck; proofs 7, 14, 17). Test and docs only |
| `f2c57da` (`c61c7d6`, `4fdce15`) | `proof-long-paths`: paths of 259 to 400 characters pass end to end (Server 2016 mode included). Test and docs only |
| `4e4c867` | `client-install-pack`: survey pre-filled from the client report (figures only), year-folders guide, install-day checklist, prerequisites in line with P234 to P240 |
| `21119f9`, `11fab33`, `2f5baf5` | Owner decisions P241 to P243 (year folders required, program data out of scope, FY concept only), P244 (upgrade does not wait for a running backup), P245 (installer enables Windows long paths; doctor reports it) |
| `abd8384` (`55ded6f`, `2b4131c`, `ce739d4`) | `g8-r6-r8-i4`: R6 no longer applies (test), R8 fixed, I4 upgrade runs the quick doctor (wait waived, P244), flaky H2 test fixed. G8 has no HIGH or MEDIUM open |
| `98ac6af` (`198c900`, `74ceb09`) | `trial-restore-adopt`: detached scripts for the restore trial and the hand-first-upload and adopt trial. Written, not run (`TRIAL_RESTORE_ADOPT_README.md`) |
| `666589c` (`d783212`) | `g7-release-checks`: CI and govulncheck pass; release build has no lab code (0 hits); testseams tests pass. G7 checks pass on the dev PC |
| `f82aec1` (`76712d1`, `648b2b6`, `f9e7445`) | `install-docs-fixes`: install path corrected after the Fable read; build stamps commit and date into `aam version` |
| `7ca32e2` (`0b7214b`) | `fix-lab005-flake`: LAB005 and the tick-done test no longer count real time between two clock samples (test only) |
| `71966a5` (`38fc085`, `f91aaac`) | `upgrade-night7`: UPG-1 fixed (a failed upgrade keeps the last good `aam.exe.prev`); night-7 rehearsal and real upgrade scripts with go/no-go and rollback (`NIGHT7_UPGRADE_README.md`) |
| `370b323` (`7ba3e72`, `d59082b`) | `fix-core-lows`: R1-12 fixed (a failed year-name write stops the pass before copying; a stop there ends ABANDONED); B9, R1-14 pinned by tests (already fixed); B4 source junction copied, year-folder junction fails closed |

Earlier today (before the handoff): fix-clock-pb `3623446`, sim-honesty-f1-f8 `d2112b3`, and the list in `STATUS.md`, top section.

## Release 2.1.1 (planned)

Scope set by the owner on 2026-12-05 (P276). Not in 2.1; 2.1 is waves 1 and 2, the wording pass and fixes only.

Owner's 2.1.1 list (2026-12-05). 2.1 already did the WORDING (ASD-STE100 rewrite, one word list); 2.1.1 is mostly STRUCTURE and DESIGN.

1. Design step first, before code: mock-ups of the dashboard home, one sample email and one sample report, based on `docs/CLIENT_SCENARIOS.md` and the client's first 1-2 weeks on 2.1; owner approves, then build.
2. Email content and structure: shorter, most important line first, one layout for all emails, fewer emails per problem. (Wording done in 2.1.)
3. Dashboard simplification and UI/UX: fewer pages, one clear "Am I protected?" view, advanced settings hidden; new design. (Wording done in 2.1.)
4. Report format and content: one-page summary, a section per destination (NAS and cloud), the who-did-what record. (Wording done in 2.1.)
5. User accounts made by the admin, plus an audit trail of who did what, shown to the admin and in weekly/monthly reports.
6. Consistent names for settings keys, form fields and CLI flags (user text is already consistent in 2.1); rename with a migration so old config files still load. Last, because it is the riskiest and the client does not see it.
7. Alert when the Gmail app password stops working (today only the dashboard and event log show it).
8. #23: an "off" value for early next-year folder activation.
9. Leftover year row after a mode switch sends AAM-SYS-13 "unexpected error" (`v2/internal/core/runner/pipeline.go:303-312`). Give it its own plain reason, not mailed.
10. A night missed because the server was off gets the AAM-RUN-03 "time limit" title (`v2/internal/notify/notify.go:618-622`, faultCodeForRun). Use AAM-RUN-06 or a "server was off" code when `!schedule.QueuedInTime`. Mind P201 and P225 (night counting).
11. `aam status` shows "next due <tomorrow>" during the 3-minute startup grace when a catch-up is pending. The wording is misleading; say that a catch-up is pending.
12. Email review of the 2026-12-05 scenario runs: two mails with the same subject per event (one per year folder): put the year in the subject or merge per destination.
13. A NAS repaired by the next backup (files deleted, moved or changed on the NAS) sends nothing. The weekly report gives the total count of files the NAS backup had to copy or fix, with their locations (folder paths) if possible. It does not need to tell a repair from a staff change.
14. "The NAS did not start" mail: keep the NAS IP address (owner: showing it is fine). The AAM-CLD-04 cloud-key mail names a support command (aam set-secret); move that command to a support note.
15. Check on the trial box which mail a real cloud outage sends: in the simulator a removed bucket folder gave AAM-CLD-04 "Cloud key missing or invalid" (likely a simulator artefact; see also #33).

Owner 2026-12-05: all items above are in scope for 2.1.1, together with the UI/UX layout and content work (see P279).

Order: 2, 3, 4, 5, 6 (by what the client sees most). Start after the client has used 2.1 for 1-2 weeks.

## Next steps (the owner's order)

| # | Step | Who | Exit evidence |
|---|---|---|---|
| a | On a domain controller, do not delete the `AamBackupSvc` domain account (report it instead; P248). The wizard's "whole folder or drive" option **stays** (P248, supersedes the removal in P241); the pilot starts in FY mode (P249). The client install uses the wizard (P250); the fresh wizard rehearsal is after the pilot on the formatted trial server (P251; `WIZARD_REHEARSAL.md`). Pilot plan: `PILOT_PLAN.md` | Agent, Fable review | Account fix merged with tests; Sunday upgrade ran through the setup exe |
| b | Triage L20b tonight, on files and statuses (not on mails alone) | Main session or an agent, read-only first | Row 2 below |
| c | Scale results and the P210 speed-up decision (being read now) | Main session | Decision written into `DECISIONS.md`; scale write-up (row 3) |
| 1 | Morning check of real night 1 (2026-12-05) | Main session or an agent, read-only | The deploy doc's checklist ticked in `experiments/2026-12-04_trial_14night_deploy.md`; both destinations SUCCESS |
| 2 | Triage L20b on files and statuses (not on mails alone); judge what was a product fault and what a stale expectation | Opus agent, Fable review | A triage note under `reviews/`, tracker rows updated |
| 3 | Scale test write-up `experiments/2026-12-05_scale_test.md` (still a skeleton). Findings so far: F1 (Win32 1312 with a bare user name; `HOST\user` works), F2 (a QUEUED retry row blocks a foreground run) | Agent, after the cloud steps finish | Write-up with timings from `E:\aam_scale\evidence\collect\timings.md`; branch merged after review |
| 4 | New kit, rebuilt from the current head (the kit `lab-600998f` at the scratchpad is older), then L01 canary, then stage 2 as new lane L20c from day 1 (14 days, then extend to 731) | Agent builds the kit; main session approves each extension | Kit on the box; L01 passes; L20c day table judged |
| 5 | Restore trials and hand first upload, then adopt (`aam decide adopt_target`) | Agent | Write-up in `experiments/`; gaps 5 and 14 of `V1_READINESS.md` closed |
| 6 | Night-7 upgrade of the 14-night install, about Thu 2026-12-10, 10:00 to 13:00 (P216) | Main session, with the owner's rules for the box | Upgrade log; nights before and after both count (G4, G6) |
| 7 | L02 and L00 (by the pass rule of `ACCEPTANCE.md` 6a) | Agent | Passed lanes recorded |
| 8 | After night 14: clean install on the trial box, Defender scan, then the domain-controller test (P237, P238, P209) | Main session | Install and scan write-ups; DC test write-up |
| 9 | Final build, release checks (G7), client install with proof 5 (NAS wake and shutdown) last (P235) | Main session | `RUNBOOK.md` followed; gates met |

Findings R6, R8, I4 and G8 are merged (`abd8384`, tracker updated in `ce739d4`).

## Open questions for the owner

For the client (survey, before install): their report (June 2026) shows no top-level year folders on D: (year-style names sit 2 or more levels down, 79% of files under them) and about 366 GB, 15 times the scale test's bytes (`experiments/2026-12-04_client_shape.md`). Year mode needs `FY…` folders at the source root: the move to year folders (P173) must be done before install (P241). Confirm with the client.

Settled (P246): the program backs up only the current FY folder, plus the next one when the P243 condition holds; nothing else. Older years (`Archive`) are a manual job outside the program.

Settled (P247): neither P210 speed-up is built for v1 (they save about 73 s a night). Open risk: the weekly full check at the client's 366 GB is not proven to fit the night (extrapolated 1.5 to 5.5 h); an unfinished check is retried the next night (P224). Watch it on the first client weeks; the office upload speed (survey item 12) is still needed for the cloud.

For the owner: while the service is stopped, should a manual `aam run` take over a queued retry (F-6)? Today it is refused with a clear message until the service starts. Not built (P217).

For the owner, low priority: was P201 (the morning check is per open year; mail detail) the owner's own decision? DECISIONS.md marks it "derived, not asked".

## Rules

- **Reviews (owner, 2026-12-04):** one combined Fable review for a batch of fixes, not one per fix; merge the batch after it. At most one short follow-up combined review if it finds issues.

- v1 feature freeze: fixes and proofs only (P217).
- Core first, keep it simple (P230 and the owner's rule of 2026-12-04: duplicate mails are fine, the core backup comes first).
- Long runs are detached, with a status file, a stop file and resume. Never delete evidence or logs (owner rule); copy evidence first.
- The trial box is quiet from 22:30 to 03:00 (the real 23:00 night, with the dev PC as the NAS). No Go builds or tests on the dev PC from 21:45 to 00:30. Keep the dev PC `C:` above the 5 GiB floor.
- Box restarts are allowed when a step needs them, never in the night window (P238). The 14 nights restart only for a fix in the nightly path (P239).
- The client report is local only; nothing from `docs/client server evidance/` is committed (P236).
- A Fable review comes before merging fixes that tests found (P230 to P232). Root causes, not patches.
- Docs agents in the main checkout commit only; the coordinator pushes after the gates.
- Edit UTF-8 docs with an editor or Python, never PowerShell 5.1 `Get-Content`/`Set-Content` (it corrupts non-ASCII).

## Where to look

| For | Read |
|---|---|
| Background, working agreements, test machines | `CONTEXT.md` |
| Client usage scenarios (owner's words, 2.1) | `CLIENT_SCENARIOS.md` |
| Owner decisions (P1 to P245) | `DECISIONS.md` |
| Detail of the current state, merge lists | `STATUS.md`, top sections |
| Order of the remaining work | `PLAN.md` section 0 |
| Fable plan of 2026-12-04, pending items | `reviews/2026-12-04_fable_plan.md` |
| Open findings | `reviews/FINDINGS_TRACKER.md` |
| Gates, lane set, pass rule | `ACCEPTANCE.md` sections 2 and 6a; `V1_READINESS.md` |
| Two-year lane: paths, pause, resume | `experiments/L20_README.md` |
| Scale test | `experiments/SCALE_README.md` (on branch `scale-test`) |
| 14-night test, morning check | `experiments/2026-12-04_trial_14night_deploy.md` |
| Simulator | `HARNESS.md` |
| Earlier handoff (history) | `HANDOFF_2026-12-04.md` |
| Box paths | Lane L20b `C:\aam_sim\L20b`, kit `C:\aam_labkit_L20b`; stage-1 evidence `C:\aam_sim\L20` and `\\DESKTOP-N7II2M6\aam_nas\aam_sim_L20_evidence`; scale `E:\aam_scale`; real install evidence `C:\aam_trial_evidence` |

## How to update this page

Every session that changes state updates the top sections ("Right now", "Just finished", "Next steps") and the "Last updated" line in the same commit. Move finished items from "Right now" to "Just finished", and drop old "Just finished" rows into `STATUS.md`. Keep the top on about one screen.

## Older notes (history)

The text below is the former content of this file (a hand-over of 2026-12-03). It is history, not the resume point.

### Build progress and hand-over (updated 2026-12-03, late)

> History only (written 2026-12-03). The live state is the top of this page.

This file is the place to resume from if the session ends. Branch `aam-rclone-go`, all commits pushed. Target: Windows Server 2016 only for version 1. Decisions are in `DECISIONS.md` (through P157), the design in `ARCHITECTURE.md` (draft 7 marks), the plan in `PLAN.md`, the simulation in `SIMULATION.md` and `HARNESS.md`, UI work deferred to `UI.md` (rows 1 to 42).

#### Latest state (2026-12-03, second session). This section overrides the older sections below

Pushed on `aam-rclone-go` (verified: build, vet, livebox vet, full `go test -timeout 8m ./...`, 41 packages):

| Piece | Where |
|---|---|
| One mail per fault, resolve mail, 7-day reminder for critical only; large deletion one mail per night it happens (P164) | `notify` |
| AAM-CHK-01 closes only on a later clean full check | `core/status/closes.go`, `notify.go` passes the fault code |
| Destination off / manual-only, weekly report: off since, 14 days unchecked, open faults (P165). Values `manual`/`off` provisional (P180) | `core/schedule/mode.go`, `config/destmode.go`, `sched`, `runner`, `report`, `watchdog` |
| Clock verdict for version 1 (P188: one read-only rule on every server; never changes the time). Wired on branch `clock-wiring` (not merged): `core/clockwatch` shared by `sched`, `runner`, `maint`; offline runs; pause and one critical mail (AAM-CLK-03) only when behind the last known good time or more than 1 h off internet time; 5 to 59 min off runs with no mail; certificate-date error = clock far off; 10-minute rule replaced | `core/schedule/clock.go`, `core/clockwatch`, `clockcheck/check.go` |
| Doctor checks: time source, shadow storage placement and free space, AD database and SYSVOL not inside the source | `doctor/checks_host.go`, `winsys/adpaths*.go`, `winsys/disk*.go` |
| rclone: `--check-first` removed; `--track-renames` on GCS too (P174) | `rclone/argv.go` |
| Research and experiments: domain controller, VSS writers (ClientAccessible = "No writers"), track-renames local and GCS | `research/2026-12-03_domain_controller.md`, `experiments/2026-12-03_*` |
| Read-only follow-up survey for the client (P172) | `tools/survey/aam_survey2.ps1` |

Decisions this session: P171 to P180.

Running or next, in order:

1. Harness install hook (agent on a worktree branch) then the 3-day cut of L00 on the trial box with the real lab build.
2. Flag tuning on the trial box, NAS side running (`experiments/2026-12-03_flags_tuning_nas.md`); GCS side next (fast-list memory, transfers, buffer size, `--gcs-bucket-policy-only`). Candidates from research: NAS `--transfers 2`, `--multi-thread-streams 0`; GCS `--transfers 3`, `--buffer-size 16M`. Keep the `hash` rename strategy.
3. Wire the clock verdict into `sched`/`runner`: built on branch `clock-wiring` to P188, to review and merge. Build-lead choices there: a pause ends only on internet time agreeing (or, for "behind last good", the clock no longer behind); purge, self-repair and year steps keep needing a confirmed clock. Still open: queued rows of a paused run end MISSED at their budget deadline (due + max hours), not at 06:00 (ARCHITECTURE s3 d6); the 06:00 window end and "budget from actual start" are not built yet.
4. P175: retry a pass once from the live drive when the snapshot is lost.
5. P159: names ending in a dot or space are skipped and listed in one mail.
6. P165 leftovers, decided as P183: built on branch `dest-off-leftovers` (not merged). At switch-off one mail AAM-DST-14 lists the destination's open faults (`sched/destoff.go`, `notify/destoff.go`; retried every 30 minutes until sent; no first mail or 7-day reminder for an off destination's faults); dashboard prompt P8 and decision `close_off_faults` (web and `aam decide`, word CLOSE) close them with note `dest_off_approved`, no RESOLVED mail; a QUEUED backup or Verify now of an off destination ends MISSED `dest_off` without running or mailing (`runner/destoff.go`), and such rows are left out of the hero colours, the 30-night strip and the report's nights and exceptions (`status.EndedDestOff`); the dashboard shows the off destination grey, "Off since <date>", outside the overall answer; the monthly report already shared the weekly lines (test added). Names `dest_off`, `close_off_faults`, AAM-DST-14 are provisional (P180).
7. Wording and settings standardisation discussion with the owner (P180).
8. Once, `go test ./...` hung in `internal/rclone` (process idle 9 minutes, passed alone in 2 s and in the next full run). Watch for a flaky test; always run with `-timeout`.

#### Working rules (owner)

- The main session plans, orchestrates and verifies. Opus and Sonnet agents build; Sonnet and Haiku agents run experiments. Tasks are split small (15 to 45 minutes), four or five agents at a time, at most two on the trial box.
- Each piece is verified by the main session (`go build ./...`, `go vet ./...`, tests of the touched packages, real-rclone suite where relevant), then committed by file name and pushed.
- Trial box `innoviztawinserver2016`: full freedom, but never restart or shut down it or the development PC. Old `AamBackup` service may be stopped if needed.
- Never send wake or shutdown to the development PC. Small uploads only to the bucket.
- The SMTP password and the GCS key never go into the repo, documents or chat (P150). `docs/experiments/2026-12-03_existing_install_survey.md` stays uncommitted.
- Only snapshots the program recorded are ever deleted (P151).

#### Done and pushed (newest first)

| Commit | Piece |
|---|---|
| `017eb64` | Harness H2: the product honours the lab settings file in `testseams` builds only (`internal/lab`); release build proven to ignore it |
| `a387c7b` | Clock pause mail texts; "Verify now" does not run on an unconfirmed clock; reports and incident closing count the in-run full check; livebox expects no scheduled audit rows |
| `ce4e501` | Run pipeline proven with real VSS on the trial box (report in `experiments/2026-12-03_pipeline_real_vss_trialbox.md`) |
| `4832856` | Phase C: time share between years, alternating year order, clock pause (rows stay queued, retried every 5 minutes), retry of an unfinished full check (P120) |
| `23cdf7a` | Weekly audit job no longer scheduled; "Verify now" reads its own snapshot; `verify.FullCheckDue` |
| `42385be` | Harness H3: actors, time and mail stand-ins, NAS actor, controller, cleanup ledger; dry 3-day cut ran on the trial box |
| `ed203bf` | Mail for large deletion (AAM-DEL-01), changed source drive (AAM-SRC-05), no snapshot for 3 nights (AAM-SNP-01), skipped files for 3 nights (AAM-LCK-01, one mail per run) |
| `8440189` | Phase B part 2: new run pipeline in `core/runner`, flow trace (`flowtrace`), skipped-paths record (migration 005) |
| `ec4f7f4` | Documents: P152 to P157, architecture, status table |
| `a4f4dce` | Snapshot layer (`winsys` VSS, `core/snap`, migration 003); watchdog review fixes A to L and N (migration 004) |
| `1747a21` | Phase B part 1: rclone log evidence, rerun rule, exclude list, deletion counts |
| `04d6328` | Fix-ups: line endings, livebox build, doctor heartbeat, watchdog mail texts |

All four agents below were told to wrap up at 20:45 on 2026-12-03 because the session limit was near: leave the tree building, clean the trial box, report. Check the trial box for leftovers before new work (`aam_lab_*` and `aam_piperoot_exp` tasks, `E:am_lab`, `C:am_lab`, `aam_sim` folders, shadow copies).

#### In progress when this was written (work is uncommitted in the tree)

| Task | Files it owns | State |
|---|---|---|
| Whole-drive source fix: rclone cannot list the root of a snapshot device path, so a source such as `E:\` fails in the sync. Agent is testing a link or device alias on the trial box and fixing it in the snapshot layer | `winsys/snapshot_alias*.go`, `winsys/dosdevice_*.go`, `winsys/snapshot*.go`, `core/snap/snap.go`, `core/snap/alias_test.go`, `core/runner` read path | Running |
| Harness install hook: `aamsim run` installs and drives the real lab build (was stand-in only); then a 3-day cut of L00 on the trial box with the real product. Told to wrap up before any box work | `cmd/aamsim*`, `internal/sim/*`, small changes in `setup`, `cli` | Wrapping up |
| Flag experiments E1 to E14 subset, E16 (Tally-style write), E17 (backup privilege) on the trial box | `docs/experiments/scripts/flags/*`, report `docs/experiments/2026-12-03_rclone_flags_trialbox.md` | Running |
| Scheduler after a forward clock jump; AAM-CHK-01 must close only on a clean check | `core/sched`, `core/schedule`, `core/status`, `core/faults`, `notify` tests | Running |

To resume after a break: run `git status`, build and test from `v2/`. If the tree builds and tests pass, the uncommitted work of a finished agent can be reviewed and committed by the file groups above. If a group does not build, finish or revert that group only.

#### Next, in order

1. Verify and commit the four tasks above.
2. Install hook in the harness for the real lab build (after H2), then the demo lane L00 on the trial box: 500 files of 1 to 5 MB, 14 lab days, 4 staff, expected against actual report.
3. Remaining clock items: a certificate-date error from the time check counts as a wrong clock (`clockcheck/check.go` `fetchDate`); the "clock is back" mail; the runner raises AAM-CLK-03 without its variables; on a clock that cannot be checked the NAS is woken before "Verify now" is refused.
4. Remaining phases, one small task per package: year handling (final pass, retire, year folder problems), mail and reports round, installer and upgrade, `aam survey`.
5. Lanes by group on the trial box (demo, outages, NAS off, clock faults, two-year variants), then the soak and release gates G1 to G8 in `ACCEPTANCE.md`.
6. Decide rclone flags from the experiments (`--check-first`, `--max-backlog`, track-renames) and write them into `ARCHITECTURE.md`.

#### Known open points

- Snapshot lost mid-run ends FAILED with reason `snapshot_lost` and no rerun (seen on the trial box).
- `min_reader_version` was not raised for migration 004; an older binary in a rollback would wipe mail claims.
- AAM-SVC-01 text only roughly fits a service stuck while starting.
- Third heartbeat reader in `web/h_health.go`.
- Stopping the runner just after an audit row ends can lose its incident.
- Trace gaps: S0 (scheduler) and W1 to W4 (watchdog) are not written. Trace files are purged after 90 days with the run logs (core/maint/housekeeping.go purgeOld, TraceDir).
- Whole-drive mode: a test-write file whose delete failed sits inside the synced tree.
- Harness: login clash on the NAS could not be produced (error 1312); operator actor never run against a real dashboard.
- Build-lead choices the owner may overrule: P152 to P157; 3 nights without a snapshot before a critical mail; 5 minute recheck during a clock pause; "Verify now" refused on an unconfirmed clock; support list as config key `notifications.support`.
- From the client for final acceptance: the real NAS for wake and shutdown, server facts through the survey, a Tally installation or sample data.

#### Harness install hook: not built, what it needs (from reading the code, 2026-12-03)

No file was changed and nothing was done on the trial box for this task.

- Product change in `setup`: add the NAS fields to `setup.Answers` (`answers.go`): path, user name, password, schedule, max hours, wake MAC and broadcast, shutdown after backup. Today an answers file cannot set up a NAS.
- Cleanup ledger: accept the lab service, the watchdog task, the dashboard firewall rule and the event source. The ledger guard accepts only names starting with `aam_sim_`; the product names them `AamLab...` and `AAM Lab Dashboard ...`.
- Bucket key: `set-secret` checks the key looks like a service-account key, so the harness must generate a fake one in that shape (never a real key).
- Install: run `aam install`, `set-secret` and `set-password` with `AAM_LAB_FILE` set; pass secrets with `--file`, the admin password on standard input. The watchdog task gets `--lab-file <path> watchdog`.
- `key_removed` event: there is no way to remove a stored secret; add one or mark the event "not available".
- Then the 3-day cut `L00c_demo_cut.toml` on the trial box with the real lab build.

Built 2026-12-03 (branch of the install-hook agent, not yet run on the trial box): answers NAS fields (`setup/answers.go`); ledger kinds for the lab service, task, dashboard rule and event source, exact lab names only (`sim/ledger`); fake bucket key (`sim/fakekey`); install driver (`sim/labinstall`, `cmd/aamsim/install_windows.go`, `aamsim run --aam <lab aam.exe> --rclone <rclone.exe>`); `key_removed`/`key_restored` marked not available. Still needed before the 3-day cut:

- Fixed on branch `harness-unblock` (2026-12-04, not merged): (1) `config.DefaultEnv` drops 192.0.2.x from the local addresses only in a lab build with `nas_local_ok` (`config/config.go`, `dropLabNASAddrs`); a release build still refuses it (test). (2) The judge, the `versions_unwritable` event and the NAS folder setup use `labfile.Plan.VersionsFor(mode)`: inside `nas.path` in year mode, share root in whole mode. (3) Answers keys `cloud_max_hours` and `nas_retention_days` (zero keeps config's defaults; NAS defaults now read from `config.DefaultNAS`); the lab install sets them from the lane's budgets (or window end) and `retention_days`. Config has no window or check-day keys: a run ends at start plus max hours, and check nights are fixed (NAS Saturday, cloud Sunday), so a scenario's `window` and `check_days` are not installed.

#### State at the end of the session (2026-12-03, about 21:00). This section overrides "In progress" above

The working tree is clean; everything is committed and pushed. Only `docs/experiments/2026-12-03_existing_install_survey.md` is left uncommitted on purpose.

| Commit | Piece | State |
|---|---|---|
| `876190a` | Whole-drive source at a drive root: the snapshot is read through a DOS device name (`winsys/snapshot_alias.go`, `dosdevice_windows.go`) | Local tests pass. On the trial box cases 1, 2, 7, 8 pass again; the whole-drive pipeline case 6c must be re-run once (a test-only path bug was fixed after its last run) |
| `901602f` | Clock that was ahead: pure rules (`core/schedule/clockahead.go`) and store helpers, status reason `clock_ahead` | NOT wired into the scheduler. The wiring and its tests are kept as text in `docs/wip/`. Open decision: with the wiring, a backward clock jump of 48 hours queues the weekly report, monthly report and maintenance jobs again (existing test `TestTCK010_020`). One new test (two-year jump) has an assertion bug |
| `9ec4dfc` | rclone flag experiments on the trial box: report, scripts, raw output | The agent was stopped early. Read `experiments/2026-12-03_rclone_flags_trialbox.md` to see which results are valid, then decide the flags |

Not started: AAM-CHK-01 must close only on a clean check (`core/faults/catalog.go` near line 248, `core/status/closes.go`); the harness install hook (section above).

First thing next session: check the trial box for leftovers of the flag experiments (`aam_lab_*` scheduled tasks, `E:\aam_lab`, `C:\aam_lab`, rclone processes) and remove them; confirm `AamBackup` is running.

#### Flag experiments: final summary from the agent (cut short)

Valid results (timings indicative only, another job ran on the box):

- E16: a file held open exclusively and grown in place is stale in a VSS snapshot too. rclone sees the old size and time, copies nothing and exits 0. Only a flush or a close updates it. A snapshot does not make such files (Tally-style) current. Needs a design answer.
- E17: with SeBackupPrivilege enabled, rclone reads files whose permissions deny access, on the live drive and from a snapshot. A snapshot read without the privilege was not tested.
- E1: with `--check-first`, 12,106 old copies moved to `_versions` before the first copy; after a cut-off 12,002 changed files were missing from main until one normal rerun repaired it. No adopt or reject decision yet.
- E3: `--track-renames` keeps `_versions` empty on renames (0 MB against 4,000 MB), no timing difference. The `modtime` strategy safety test did not run: do not adopt `modtime`.
- E4/E7: files or folders whose names end in a dot or a space are never copied; the run exits 1 and deletions are blocked. Precomposed and decomposed twin names collapse into one file. Needs a product answer (report such names clearly).
- E5/E9: after a kill the next sync exits 1 with `.partial` move errors, but the result ends correct.

Not run: E2, E1 variants b to d (so nothing on removing `--check-first` or on `--max-backlog`), E6, E10, E11/E13, E14, E4b. E8, E12, E15 need the real bucket.

#### Owner decisions at the end of the session (P158 to P166): work they create

First tasks next session, before the stopped ones where they overlap:

1. Clock redesign (P166, replaces the pause built in `4832856` and the unwired scheduler work in `docs/wip/`): trust the Windows clock; saved last known good time; jump detection against running time; internet check with 5 minute tolerance; `w32tm /resync` when in doubt; pause and mail only if still wrong; offline with nothing wrong runs; scheduler queues nothing while the clock is judged wrong. Research facts: a standalone Server 2016 syncs weekly from time.windows.com, the time service is stopped at boot on a workgroup machine, `/resync` needs administrator rights, Windows does not auto-correct beyond 15 h (or 48 h, Microsoft tables disagree), no source for resync exit codes (use `/nowait` then query state).
2. Mail policy (P164): one mail per fault at start, one at resolve, open faults in the weekly report, reminder every 7 days for critical faults only. Remove the 3-day large-deletion mails and other repeats in `notify`.
3. Names ending in a dot or space (P159): skip, mail the list, do not fail the run or block deletions.
4. Destination off or manual-only (P165): no checks or missed mails when disabled, weekly report says it is off; manual run does the full check when the last is 7 or more days old; weekly report warns after 14 days unchecked.
5. Tally-style open files (P158): accepted; the report should say the backup holds data as of the last save. Test with real Tally data when the owner provides it.
6. Bucket experiments E8, E12, E15 with the key from the Python deployment, small data (P163). Whole-drive mode waits (P161). Real NAS last (P162).

#### Client server survey (P167)

Files in `docs/client server evidance/` are NOT committed (client host name, users, addresses). Year-folder mode stays first: the client will move to top-level FY folders. To plan: D: has only about 52 GB free (snapshot storage); domain controller (time sync care); 434,000 files, 2 cores; Tally, Winman, Access data; the one-time move of old data into year folders (large deletion notice, re-copy or `--track-renames`).

Owner, later the same day (P168 to P170): this server is the real version 1 target, a production domain controller: nothing may destabilise it; web research on domain-controller risks (time sync, snapshots, shadow storage) was started. Old years go to one archive folder, uploaded once in bulk and not part of the nightly backup (needs design). One year folder until 31 December, two from 1 January. Plan for rename tracking and low free space on D:. Install only after the client has moved to the new layout.
