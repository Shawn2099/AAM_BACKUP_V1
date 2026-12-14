# Site Rehearsal 2026-12-14 (dev PC, no real Google, no administrator)

An end-to-end rehearsal of the client site visit (P304 flow) on the dev PC, branch `2.1.1-fixes`, base commit `ecbbd7d9`. Everything that can run without a real Google account and without administrator rights was run. Fixes are in the same commit as this page (decision P305).

## What was built

- `dist\aam.exe` with `tools\build.ps1 -Version 2.1.2-reh` (head `ecbbd7d9`, rclone v1.76.1 pinned; `THIRD_PARTY_LICENSES.txt` unchanged).
- The installer with ISCC `/DPrefillTest=1` (no administrator question, `/DUMPPREFILL` switch) into `%TEMP%\aam_reh`. The release compile (no PrefillTest) also passes (prefill test, case G).
- The AAM Support Kit with `tools\support_kit\build_kit.ps1 -SetupExe <PrefillTest exe> -OAuthClient <dummy JSON in %TEMP%> -OutRoot %TEMP%\aam_reh\out -NoZip -AllowDummy` (since P308 a dummy client needs `-AllowDummy`). No OAuth client, key or values file was left in the repo.

## The values files (made with the real writers)

- **Cloud:** `AAM Cloud values.txt` from the real writer `ValuesText` of `tools/cloudsetup` (test `TestRehearsalValuesFile`, runs only with `AAM_REHEARSAL_OUT=<folder>`). The plan has the key path of ANOTHER PC (`C:\Users\support\Desktop\AAM_Support_Kit\sole-copy-aam-key.json`); the file holds only the file name:

```
AAM Cloud values (made 14-12-2026 15:24 on DESKTOP-N7II2M6)
Firm Name: Sole Copy & Co
Cloud Storage Name: sole-copy-abc123
Folder In The Cloud Storage: main
Cloud Key File: sole-copy-aam-key.json
Email Service: Gmail
Email Server Name: smtp.gmail.com
Email Port: 587
Email Account: aam.sender@gmail.com
App Password: (paste the app password. It is not saved here.)
Alerts Go To: owner@example.in
```

- **NAS:** `NAS - Windows 10 and 11.cmd /preview LocalSubnet <log in TEMP>` on this PC, with the test answers Y (Wake-on-LAN) and Y (shutdown). Real card values of this PC:

```
AAM NAS values (made 14-12-2026 15:22:55.94 on DESKTOP-N7II2M6)
NAS Path: \\DESKTOP-N7II2M6\aam_backup
NAS User: DESKTOP-N7II2M6\aambackup
NAS Password: (type the password you chose. It is not saved here.)
NAS Turns On By Itself: Yes
NAS MAC Address: 6C:4B:90:25:70:5F
NAS Broadcast Address: 10.255.255.255
NAS IP Address: 10.10.151.53
NAS Shuts Down After Backup: Yes
```

- **Key:** a dummy JSON shaped like a service-account key (`type`, `project_id`, `private_key_id`, `private_key`, `client_email`, ...), never committed.

## Scenarios (`/DUMPPREFILL`, every field checked against FIELD_NAMES.md)

| Case | Set-up | Result |
|---|---|---|
| (a) normal flow | Kit folder: Cloud values + key; NAS values in `NAS\` | PASS. All 16 boxes filled as in the files: Firm Name, Cloud Storage Name, Folder, Cloud Key File = `<kit>\sole-copy-aam-key.json`, Gmail / smtp.gmail.com / 587, Email Account, Alerts Go To, NAS Path, NAS User, shutdown Yes, MAC, broadcast. Sender Address and Reports Go To empty (not written). No password in the dump. |
| (b) Cloud Setup ran elsewhere | Same files in `...\b other PC\Kit copy (2) on E\` (spaces, brackets) | PASS. Key found by name next to the installer in the new folder. |
| (b2) values file has the full path of the other PC | `Cloud Key File: C:\Users\support\Desktop\AAM_Support_Kit\sole-copy-aam-key.json` | PASS after the fix: the file of that name next to the installer is used. (Before: the box stayed empty unless the one-key fallback rescued it.) |
| (b3) named key missing, one other key there | `Cloud Key File: old-name-aam-key.json`, folder has `sole-copy-2-aam-key.json` | PASS: the single `*-aam-key.json` is used. |
| (c) only the JSON | Key only | PASS after the fix. Key box filled; note: `Found the key file sole-copy-aam-key.json (no values file).` / `Cloud Storage Name: type it. It is in AAM Cloud values.txt or in the Cloud Setup summary.` (Before: "No values files found: type the values by hand" while the key box was filled, and nothing said where the cloud storage name is.) |
| (d) stale NAS values in both places | Old file of another client (40 days old) in the kit root, new one in `NAS\` | PASS. The newer (NAS folder) is used; the note names the file and says the older one was not used. Reverse case (d2) also PASS. Same file time: the NAS-folder file is used and the note does not say "newer" (prefill test F4). |
| (e) no files | Nothing | PASS. All boxes empty (Gmail is the default service as before); note `No values files found: type the values by hand`, exactly as before. |

Committed regression cases: `tools/installer_prefill_test.ps1` (new F4, H1, H2, C note, D note): 33 of 33 pass.

## Screenshots (real wizard, PrefillTest build, no administrator)

Driven by Win32 messages (WM_SETTEXT, BM_CLICK) and captured with PrintWindow, case (a) with the NAS name changed to `NAS-PC` (see finding 4). Folder `docs/ui/installer/prefill_2026-12-14/`:

- `01_firm_and_cloud.png`: the first question page with the `Filled from` lines.
- `02_cloud_key.png`
- `03_email_server.png`
- `04_email_account.png`
- `05_email_recipients.png`
- `06_nas.png`
- `07_nas_wake.png`
- `case_c_json_only_01_firm_and_cloud.png`
- `case_d_stale_nas_01_firm_and_cloud.png`
- `case_e_no_files_01_firm_and_cloud.png`

Every label reads well. Nothing is cut off after fix 1. The Cloud Key File box shows the end of a long path (the file name), which is normal for an edit box.

## Cross-check of labels

Installer box (without the hint in brackets) = values-file label = FIELD_NAMES.md = START HERE.html table (made from FIELD_NAMES.md by build_kit), for all of: Firm Name, Cloud Storage Name, Folder In The Cloud Storage, Cloud Key File, Email Service, Email Server Name, Email Port, Email Account, App Password, Sender Address, Alerts Go To, Reports Go To, NAS Path, NAS User, NAS Password, NAS MAC Address, NAS Broadcast Address.

- Cloud Setup screen: READY block (`InstallerValues`): Cloud Storage Name, Folder In The Cloud Storage, Cloud Key File (full path). Mail step: Email Server page, Email Account, App Password, Sender Address (leave empty), Alerts Go To: identical. Cloud Setup never writes Reports Go To.
- Cloud Setup summary file: the same READY block. Its mail lines said "E-mail account: ..., test mail sent to ..."; fixed to `Email Account:`, `Alerts Go To:` and `App Password: NOT saved`.
- NAS file screen block: identical to its values file (NAS Path, NAS User, NAS Password, NAS Turns On By Itself, NAS MAC Address, NAS Broadcast Address, NAS IP Address, NAS Shuts Down After Backup). `tools/nas_prepare_test.ps1` checks this by machine (181 pass, 2 skipped for administrator).
Known, documented difference (not renamed): the values line `NAS Shuts Down After Backup` fills the tick box `Shut The NAS Down After Its Backup`; `NAS Turns On By Itself` has no box (it decides whether the wake boxes are filled); `NAS IP Address` has no box (information only). FIELD_NAMES.md and the NAS screen say so.

## Product check: the product works without the kit files

Trace: wizard `BuildAnswersJson` (`gcs_key_file` = the kit path, `cloud_bucket`, `cloud_prefix`, `nas_path`, `nas_username`, `nas_wake_mac`, `nas_wake_broadcast`, `nas_shutdown_after_backup`, passwords) -> `aam install --answers` -> `setup.ReadAnswers` -> `Answers.LoadKeyFile` reads the key into `GCSKeyJSON` -> `Answers.ApplySecrets` writes `gcs_key_json`, `smtp_password` and `nas_password` into `secrets.dpapi` -> `Answers.Apply` writes config.toml. config.toml has no key path (the product reads the key only from the secrets store).
New test `TestSiteFlowKitFilesNotNeededAfterInstall` (v2/internal/setup/site_flow_test.go): installs with the wizard's JSON shape and the rehearsal values, then DELETES the kit folder, then checks config.toml (bucket, prefix, NAS path, user, MAC, broadcast, shutdown; no kit path, no key, no password) and secrets.dpapi (key, app password, NAS password). PASS, with `TestInstallKeyFileStored`, `TestInstallWithNASAnswers`, `TestReadAnswersKeyFile`, `TestInstallerWizardKeysMatchAnswers`, `TestInstallerWizardJSONShape`, `TestP291_DefaultTimesChangeNothing`, `TestAnswersNAS*`.

## Findings and fixes

1. **The `Filled from` note was cut off** (ScaleY(32), two lines; with both files it needs three, with the stale-NAS note five). Fixed: one line per file, shorter notes, note height ScaleY(96). Before: `%TEMP%` screenshot showed the NAS line cut after "15:22:55.94 on".
2. **Key path depended on the path Cloud Setup saw** for a full path in the values file. Fixed: the key is found by file name next to the values file, then next to the installer; then the full path; then the one-key fallback.
3. **Only the JSON: contradicting note** and no hint where the cloud storage name is. Fixed (case c).
4. Not a bug: NAS values made on the main server itself are refused on the NAS page ("This path is on the main server. The backup must go to a different computer."). The real NAS is another PC, so the screenshots use `NAS-PC`.
5. **Cloud Setup final screen**: new line `If you install on another PC: copy BOTH <key>.json and AAM Cloud values.txt into the AAM Support Kit folder on the main server.` When the output folder is not the kit folder (fallback `Desktop\AAM Kit Output`), it names both files and says to copy them next to `3 - Install AAM Backup.cmd`; it no longer claims they are next to the installer.
6. Cloud Setup summary mail lines used other words than the installer ("E-mail account", "test mail sent to"): fixed.
7. Reviewer items in the same batch: CLEAN UP.cmd hardened (refuses UNC and mapped drives, `pushd`, full-path deletes, checks each delete, counts, `Nothing was found`, also deletes `*-aam-setup-summary.txt`; new test `tools/support_kit/cleanup_test.ps1`, 8 pass); pen-drive wording: the backup key copy lives in `AAM Keys (keep safe)` outside the kit, in every text; clipboard calls locked to one OS thread and the sequence number checked again after OpenClipboard; SIGTERM (console closed) cancels the wait and clears the clipboard (by code reading: `WaitAndClearClipboard` selects on the context; not tested live); `*-aam-setup-summary.txt` in .gitignore and in the kit stray-file checks; equal NAS file times do not say "newer"; a live mapped-drive case in `tools/nas_prepare_test.ps1` (passed with `R:`).

## How to run it again

1. `tools\build.ps1 -Version <v>`; ISCC `/DPrefillTest=1 /DMyAppVersion=<v> /DDistDir=<repo>\dist /O%TEMP%\aam_reh /FAAMBackupSetup-<v>`.
2. `tools\support_kit\build_kit.ps1 -Version <v> -SetupExe %TEMP%\aam_reh\AAMBackupSetup-<v>.exe -OAuthClient <dummy JSON in TEMP> -OutRoot %TEMP%\aam_reh\out -NoZip -AllowDummy`. (Since P309 there is no OAuth client: use `-TestGcloudDir <dir>` from `tools\support_kit\make_fake_gcloud.ps1` instead of `-OAuthClient` and `-AllowDummy`.)
3. Cloud values: in `tools\cloudsetup`, `AAM_REHEARSAL_OUT=%TEMP%\aam_reh\src` and `go test -run TestRehearsalValuesFile -v .`
4. NAS values: `"NAS - Windows 10 and 11.cmd" /preview LocalSubnet "<folder in TEMP>\NAS Prepare.log"` (with `AAM_NAS_SELFTEST_WOL=Y` and `AAM_NAS_SELFTEST_SHUT=Y`); the values file is next to the log.
5. `tools\site_rehearsal\rehearse_prefill.ps1 -NasValues <that file> [-Version <v>]`: the scenario dumps.
6. `tools\site_rehearsal\installer_screenshots.ps1 -Kit <a case folder whose NAS values name another PC> -OutDir <folder>`.
7. Tests: `tools\installer_prefill_test.ps1`, `tools\support_kit\cleanup_test.ps1 -Kit <kit>`, `tools\nas_prepare_test.ps1`, `go test .` in tools\cloudsetup, `tools\ci.ps1`.

## Test results (this run)

- `tools\installer_prefill_test.ps1`: 33 pass (both ISCC compiles: PrefillTest and release).
- `tools\support_kit\cleanup_test.ps1`: 8 pass (including a UNC start and a live mapped-drive start).
- `tools\nas_prepare_test.ps1`: 181 pass, 0 fail, 2 skipped (administrator only); the new mapped-drive case passed live with `R:`.
- `tools\cloudsetup`: `go vet`, `go test` pass.
- `tools\ci.ps1` (vet, livebox vet, all v2 tests, govulncheck): passed.

## Only provable live

- Real Google sign-in and the Google pages (Terms of Service, billing, the project, cloud storage, service account and key, the app password pages and the SMTP test mail).
- The NAS administrator steps on old Windows (Server 2008, 2012, Windows 7 and 8): user, share, icacls, firewall, secedit right, Fast startup. Here only the version gate and `/preview` ran.
- Wake-on-LAN and remote shutdown on real hardware (card, BIOS, `shutdown /m` with the right alone).
- SmartScreen on the unsigned installer and AAMCloudSetup.exe from a pen drive or Google Drive download.
- The real install with the service, the Test Cloud / Send Test Email / Test NAS buttons against real endpoints (needs administrator and real accounts).
