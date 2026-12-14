# Domain-controller test of AAM Backup 2.1.1 on the trial box: plan (2026-12-14)

Status: PREPARED, NOT RUN. Decision P294 (`DECISIONS.md`): promote the trial box to the first domain controller of a new forest **ad.innoviztatechnologies.com**, NetBIOS **INNOVIZTA**; one restart allowed; the 14-night count continues if the night runs are clean (P219).

Written from read-only checks of the box on 2026-12-14 12:50 to 13:10 IST (nothing was changed; one 1 KB script was copied to `C:\Windows\Temp` and deleted again) and from the code. Scripts: `tools/trial/dc_promotion/` (all default to a dry run; none was executed). Evidence of the run goes to `C:\aam_trial_evidence\dc_promotion_<date>\` on the box.

## 1. Box facts (read-only, 2026-12-14 12:50)

| Item | Value |
|---|---|
| Edition | Windows Server 2016 Standard, 10.0.14393, last boot 2026-11-23 |
| Computer name | NetBIOS **INNOVIZTA-SERVE** (15 characters), DNS host name **innovizta-server** (16 characters). `innoviztawinserver2016` is only the ssh alias on the dev PC. |
| FQDN after promotion | **innovizta-server.ad.innoviztatechnologies.com**, not `innoviztawinserver2016....` |
| Workgroup | WORKGROUP, DomainRole 2 (standalone server) |
| NIC | Realtek PCIe GbE, `Ethernet` (index 5), MAC 6C:4B:90:25:70:51, 100 Mbps |
| IP | **DHCP**: 10.10.153.208, mask **255.0.0.0 (/8)**, gateway 10.10.10.100 (it is also the DHCP server), lease 14-12 06:20 to 15-12 06:20, DNS 8.8.8.8 and 8.8.4.4 |
| Second adapter | `Tailscale` (up), 169.254.83.107, no gateway, IPv6 DNS fec0:... |
| Local accounts | Administrator (the only member of Administrators), aambackup, AamBackupSvc, AamLabSCALEnas, AamLabSCALESMKnas, shawn, solecopytest, Guest and DefaultAccount (disabled). The dev-PC NAS user `DESKTOP-N7II2M6\aambackup` is on the dev PC, not here. |
| Disks | one 1.8 TB disk: C: 1462 GB (1116 free), E: 200 GB (157 free, the source `E:\v2trial_source`), F: 200 GB (130 free), D: no media |
| Roles | AD-Domain-Services, DNS, RSAT-AD-Tools, RSAT-ADDS, RSAT-DNS-Server: all **Available** (not installed). Both can be installed from the local image. |
| Pending reboot | none (CBS and Windows Update flags false; only installer leftovers in PendingFileRenameOperations) |
| Time | Zone India Standard Time; W32Time running; source time.windows.com, stratum 5, last sync 12:50 |
| Product | `aam 2.1.1 (commit 53ac7b74)`; service `AamBackup` Running, Automatic, **LocalSystem**; dashboard on 0.0.0.0:8443 |
| Tasks | `\AAM\Watchdog` (SYSTEM, every 10 min plus 5 min after boot); `AAMTrialChurn` Disabled; `AAMTrialManifest` Ready, next 21:40; `AAMTrialDoctor` Ready (no trigger); old lab tasks Disabled or Ready |
| Lab leftovers | services `AamLab_SCALE`, `AamLab_SCALESMK`, `AamF4Rig` (LocalSystem), shares AamLab_*_nas, `aam_test`, `mtech`, `SoleCopyTest`, `BackupDest` |
| Config (names only) | NAS `\\DESKTOP-N7II2M6\aam_nas\v2trial`, user `DESKTOP-N7II2M6\aambackup`; SMTP smtp.gmail.com:587; GCS bucket aam-backup-demo-innovizta; schedule cloud 21:45, NAS 21:46 |
| Name resolution now | DESKTOP-N7II2M6 resolves to 10.10.151.53 (not through 8.8.8.8: it is LLMNR or NetBIOS, Google DNS does not know it). Firewall profile Private; sshd rules apply to all profiles. |
| Dashboard certificate | self-signed, CN innovizta-server, SAN `innovizta-server` and `10.10.153.208`, valid to 2036-12-14 |
| Access | ssh alias uses the IP 10.10.153.208 and user Administrator with a key in `C:\ProgramData\ssh\administrators_authorized_keys` |

## 2. What the product does on a domain controller (code)

- `winsys/adpaths*.go` reads three registry values (`NTDS\Parameters`: "DSA Database file", "Database log files path"; `Netlogon\Parameters`: "SysVol"). Doctor row `dc_paths` (`doctor/checks_host.go`): FAIL if the AD database, its logs or SYSVOL are inside the backup source, or the source is inside them. Not a DC: "this is not a domain controller" (PASS). DC with no paths found: WARN. Defaults are `C:\Windows\NTDS` and `C:\Windows\SYSVOL`; the source is `E:\...`, so PASS. The scripts pin the AD paths to `C:\Windows` for that reason (never put them on E:).
- Time (P166, P171, P188): `DomainRole` 4 or 5 is detected for reporting. The product never changes the clock on any server; on a DC the time_source row warns "The time server of the domain has no internet time source. Ask an administrator to set one." when the domain time server has no external source. The first DC is the PDC emulator and by default **free-runs on its own clock** until a person sets a source: step 05 sets `time.windows.com` (an OS setting, not a product action).
- The "look-alike" wording in the code (`core/fy/resolve.go`) is about financial-year folder names, not about the DC.
- P248: the product never deletes a Windows account (it only reports a service account it finds). Relevant because the promotion itself deletes every local account except Administrator.
- Secrets use machine DPAPI (`winsys/dpapi_windows.go`, `CRYPTPROTECT_LOCAL_MACHINE`). Promotion keeps the machine key, so `secrets.dpapi` and the `fresh_secrets\*.dpapi` files stay readable.
- Dashboard logins are the product's own users in its database; Windows accounts are not used.
- The certificate (`web/tls.go`) is made only when none exists or it is unreadable, mismatched, the wrong key type or expired. **The SAN is not checked** and the product never changes a good certificate. Doctor `tls_cert` warns "The certificate does not have the name of the main server in its SAN" when the FQDN is not in it (and for a missing IPv4). So after the promotion the SAN will lack the FQDN and doctor will WARN. The way to remake it: move `tls\server.crt` and `server.key` aside and restart the service (step 07).
- Verbs for the checks: `aam doctor`, `aam status`, `aam check --only mail,nas,gcs` (one line per check: id, PASS/WARN/FAIL/NOT_TESTED, message, fix; the mail group sends a test email; needs no rights and writes nothing), `aam run backup --target nas|cloud` (Run Backup Now: it queues, the service starts it within about a minute).

## 3. Risks and mitigations

| # | Risk | Effect on AAM Backup | Mitigation (script) |
|---|---|---|---|
| 1 | **Local accounts are deleted at promotion.** Only Administrator survives (it becomes the domain Administrator with the same password; the domain password policy then applies at the next change). | The service is LocalSystem and the NAS user is on the dev PC, so the product is not affected. Lost: the lab local users (AamLab*nas, aambackup, AamBackupSvc, shawn, solecopytest), so the lab shares `AamLab_*_nas`, `SoleCopyTest`, `aam_test` and anything that logs in as those accounts stop working; orphan SIDs in file ACLs. | **Owner decision D1.** Pre-check lists the accounts; the other agent's scale test must be finished first (gate in 02, 03 and 04). |
| 2 | **Computer name longer than 15 characters** (DNS name `innovizta-server`, NetBIOS cut to `INNOVIZTA-SERVE`). | The forest prerequisite test may fail or warn. A rename needs its own restart (a second restart). | 03 runs `Test-ADDSForestInstallation` (no change) before anything irreversible. If it fails on the name: stop, **owner decision D2** (rename to at most 15 characters, second restart). |
| 3 | **Static address.** Lease comes from the router (10.10.10.100) and may be handed to another device once it is static. | A DC address clash would break everything. | 02 makes the current lease static (same IP, /8 mask, gateway, DNS), saves the old settings, tests the gateway, DNS and the NAS port, and goes back to DHCP by itself on failure. **Owner decision D3**: reserve 10.10.153.208 for MAC 6C:4B:90:25:70:51 in the router, or exclude it from the pool. Doctor's "DHCP address" warning ends. |
| 4 | **DNS.** The box starts its own DNS server and uses it. Forwarders 8.8.8.8 and 8.8.4.4 (the current servers) are set after the restart. | SMTP (smtp.gmail.com) and GCS (storage.googleapis.com) resolve through the forwarders (root hints stay as a fallback). | 05 sets forwarders, the DNS client to its own IP, DNS listen address to the LAN IP; checks both names. |
| 5 | **The dev PC name `DESKTOP-N7II2M6`** resolves today by LLMNR or NetBIOS. A single-label name asked of the DC's DNS gets the suffix `ad.innoviztatechnologies.com`, then is forwarded; Google DNS cannot answer it. The SMB client falls back to LLMNR and NetBIOS, which should still work (same subnet). | NAS runs would fail with AAM-NAS-01/07 if neither works. | 05 tests it; `-AddNasHostRecord` adds an A record in the AD zone (stale if the dev PC address changes; the dev PC is DHCP). `aam check --only nas` in 06 and a real NAS run prove it. Fallback outside the product: a `hosts` line. |
| 6 | **SMB signing / NTLM policy** of a DC (Default Domain Controllers Policy) | The box is the SMB client to a workgroup dev PC with an explicit user; client signing is not forced by default. Should work. | Proven by `check nas` and a real NAS run; if it fails, read the SMB client log before changing any policy. |
| 7 | **Tailscale adapter** (169.254.x, IPv6) | A DC registers all its addresses in DNS; clients and the DC itself could resolve the name to the wrong address. | 02 turns off DNS registration for non-LAN adapters; 05 limits the DNS server to the LAN IP. |
| 8 | **Time.** First DC = PDC emulator, free-running clock. | The product's clock rule (P188) pauses runs only if the clock is behind the last good time or more than 1 hour off internet time. A free-running clock takes weeks to drift that far, but a DC with no external source is the client's warning too. | 05 sets `time.windows.com` and checks the source. |
| 9 | **Dashboard certificate** has no FQDN in the SAN. | Doctor WARN (not a fault). The dashboard still works by IP or by `innovizta-server`. | 07 remakes it (service restart, only when quiet); old pair kept; `-Rollback` puts it back. The browser needs to trust the new self-signed certificate once. |
| 10 | **ssh and the restart.** After promotion `Administrator` is the domain Administrator and the firewall profile becomes Domain. | Remote access could fail after the restart. | sshd rules are for all profiles; the key file is `administrators_authorized_keys` (works for the domain Administrators group). The promotion runs detached and writes its own log. Fallback: console or RDP at the box. Test the ssh login first thing after the restart. |
| 11 | **The service restart (the promotion restart) while a run is active** | An abandoned run (the product records ABANDONED and retries), a scale-test or restore-test result spoiled. | Every changing step calls `Assert-Quiet`: refuses when a backup row is RUNNING or QUEUED, rclone or a CLI aam.exe is running, a test script, Defender scan or robocopy is running, an AAM or lab task is running, or `maintenance.flag` exists. Plus the manual gate `-OtherTestsFinished`. |
| 12 | **Mail during the outage.** The watchdog (boot trigger +5 min) and the product's own checks may see a short gap. | A late-run or system mail is possible. P229 accepts duplicate or late mail; restarts are normal (P219). | Finish before 21:00 so no scheduled run is in the window; look at open incidents after (06). |
| 13 | **VSS.** The product makes a ClientAccessible shadow copy of E:. A DC adds the NTDS and DFSR writers on C:. | The research of 2026-12-03 found "No writers" for ClientAccessible, and USN rollback comes only from restoring a snapshot of AD, which the product never does. Shadow storage of E: is on E: (max 20 GB). | The first real runs in 06 prove the snapshot; `vssadmin list writers` is recorded. |
| 14 | **Trial tasks** (`AAMTrialManifest`, `AAMTrialDoctor`, `AAMTrialChurn`) run as SYSTEM and use local paths. | None expected; they do not use local accounts. | Check `Get-ScheduledTask` results after the restart (06 does the doctor one). |
| 15 | **Time to finish.** DC first boot ("applying computer settings") can take 10 to 25 minutes. | Overrun into the 21:00 limit. | See timing. The scripts refuse to start a changing step after 17:30. |
| 16 | **No real undo.** Demotion removes the domain but does not bring back the deleted local accounts. | See D1. | Rollback section. |

## 4. Steps and expected output

Run from the dev PC, repo root, one step at a time, **dry run first** (no `-Execute`): `sh tools/trial/dc_promotion/run_remote.sh <script> [args]`. This copies the scripts (flat) to `C:\v2trial_stage\dc` on the box and runs one step there. Every step prints and logs lines `PASS/WARN/FAIL/INFO id detail`.

| Step | Script | Changes | Expected output |
|---|---|---|---|
| 1 | `01_precheck.ps1` | writes `state.json` and evidence only | `PRECHECK OK (valid for 45 minutes)`. Refuses (exit 1) when busy, after 17:30, with a pending reboot, not a standalone server, no DNS servers on the NIC, C: under 10 GB free. Prints the static plan (10.10.153.208 /8, gw 10.10.10.100, forwarders 8.8.8.8, 8.8.4.4). |
| 2 | `02_static_ip.ps1 -Execute -OtherTestsFinished` | NIC settings; DNS registration of Tailscale | `STATIC IP OK`; ssh may stall for a second. Reverts to DHCP on any failed test. |
| 3 | `03_install_features.ps1 -Execute -OtherTestsFinished` | installs AD DS, DNS and tools (no restart) | `FEATURES INSTALLED, PREREQUISITES PASSED`. Warnings about the DNS delegation (public parent zone) and the weak local-administrator note are expected. Any failure: stop. |
| 4 | `04_promote.ps1 -Execute -OtherTestsFinished` | **promotes and restarts the box** | `launched detached`. Log `04_promote_child.log`; the ssh session drops at the restart. DSRM password file written, never shown. Back in 10 to 25 minutes (`ssh` works again). |
| 5 | `05_post_promotion.ps1 -Execute` | forwarders, DNS client, time source | `POST-PROMOTION OK`; DomainRole 5; services NTDS, DNS, Netlogon, ADWS, KDC Running; SRV records resolve; `dcdiag /q` empty (re-run after 10 minutes if it complains right after boot). Add `-AddNasHostRecord` only if the dev PC name does not resolve. |
| 6 | `06_post_checks.ps1` | none (reads; sends one test email) | `POST-CHECKS OK` with WARN only on the certificate SAN. Rows: service Running as LocalSystem, watchdog Ready, heartbeat fresh, doctor as SYSTEM without FAIL (the DC row says the database and SYSVOL are not in the source), `aam check` mail, NAS and cloud PASS, FQDN resolves, port 8443 reachable on the FQDN. |
| 7 | `07_remake_cert.ps1 -Execute` | restarts the service; new certificate | `CERT REMADE`; new SAN holds `innovizta-server.ad.innoviztatechnologies.com`. |
| 8 | `06_post_checks.ps1 -RunBackups` | two Run Backup Now (NAS, then cloud) | `run_nas` and `run_cloud` PASS: row SUCCESS (or SUCCESS with no changes). Then no new open incident (`aam status`). |
| 9 | Dashboard check from the dev PC | none | `curl.exe -vk --resolve innovizta-server.ad.innoviztatechnologies.com:8443:10.10.153.208 https://innovizta-server.ad.innoviztatechnologies.com:8443/` shows the certificate with the FQDN in the SAN and the login page. The owner can log in as Admin (password in `fresh_secrets\admin_password.dpapi`, or `aam set-password admin`). Windows PowerShell 5.1 on Server 2016 cannot do the TLS handshake with the dashboard (known), so the browser or curl on the dev PC is the proof. |

Read the DSRM password only if needed: on the box, elevated, `Add-Type -AssemblyName System.Security; [Text.Encoding]::UTF8.GetString([Security.Cryptography.ProtectedData]::Unprotect([IO.File]::ReadAllBytes('C:\v2trial_stage\fresh_secrets\dsrm_password.dpapi'),$null,'LocalMachine'))`. Do not paste it into chat or a log.

## 5. Timing (today, 2026-12-14, IST)

The test must be finished, verified and clean before **21:00**. The next real runs are cloud 21:45 and NAS 21:46 (night 1 of the count), the manifest task at 21:40.

| Time | What |
|---|---|
| now to the go | the other agent finishes the restore, Defender and scale tests; owner answers D1 to D3 |
| T+0 (start no later than 17:00) | steps 1 to 3 (about 20 minutes) |
| T+0:20 | step 4 starts; promotion about 10 to 20 minutes; restart; first boot 10 to 25 minutes |
| T+1:15 | steps 5 and 6 (about 15 minutes), 7 (5 minutes) |
| T+1:40 | step 8 (the two runs: the source is small, 77 MB; allow 20 minutes) and step 9 |
| T+2:15 | clean: PASS rules below checked. Latest start 17:00 gives a finish about 19:15, leaving 1h45 before 21:00 for a rollback. The scripts hard-refuse a changing step after 17:30. |

If by 19:30 the box is not verified, take the rollback decision (section 7) rather than go on.

## 6. What counts as PASS

All of:
1. `06_post_checks.ps1 -RunBackups` ends with no FAIL: service Running as LocalSystem, watchdog task Ready with a fresh heartbeat, `aam doctor` as SYSTEM with no FAIL, `aam check --only mail,nas,gcs` all PASS (the test email arrives), the NAS run and the cloud run both end SUCCESS.
2. Doctor rows: `dc_paths` PASS (AD database, logs and SYSVOL are under `C:\Windows`, outside `E:\v2trial_source`); no "DHCP address" warning; the certificate row has no SAN warning after step 7; the time_source row has no "no internet time source" warning.
3. The dashboard answers on `https://innovizta-server.ad.innoviztatechnologies.com:8443` with the FQDN in the certificate SAN, and the product's own login works.
4. No new open incident and no ABANDONED run caused by the restart (a single run ABANDONED reason `restart` before 21:00 would be noted, not failed, if a retry succeeded).
5. `dcdiag /q` clean (or only the known first-boot items, clean at the second run), `Get-ADDomain` returns ad.innoviztatechnologies.com / INNOVIZTA.
6. Next morning (night 1): the 21:45 cloud and 21:46 NAS runs SUCCESS with no incident, the 07:30 compare finds no difference.

FAIL (stop and decide): a product FAIL that is caused by the domain (name resolution, SMB, TLS, clock), or a run that does not end SUCCESS. Record the fault code and the mail, then fix the cause, not the test.

## 7. Rollback (`08_rollback.ps1`)

When to use:
- Steps 1 to 3 failed (nothing irreversible yet): `08_rollback.ps1 -RestoreIp -Execute` only if the network change was left half-way (02 reverts itself).
- Step 4 failed before the restart: the box stays a standalone server; fix the reported prerequisite or restore the IP.
- After the promotion, when the product cannot be made to pass by 19:30, or the NAS cannot be reached in a way a host record or hosts line does not fix: demote with `08_rollback.ps1 -DemoteDc -ConfirmDemote DEMOTE-INNOVIZTA -Execute` (`Uninstall-ADDSDomainController -LastDomainControllerInDomain -DemoteOperationMasterRole`). This is the **second restart**; the box becomes a workgroup server. Then `-RestoreIp -Execute` (DHCP again) and `06_post_checks.ps1`. Demotion deletes the domain, not the product; the deleted local accounts do not come back, and Administrator gets a new generated password at `fresh_secrets\local_admin_after_demote.dpapi` (machine DPAPI, same read command as the DSRM one).
- Only the certificate is wrong: `07_remake_cert.ps1 -Rollback -Execute`.

The 21:45 and 21:46 runs of tonight must not be missed: if the rollback is needed after 19:30, tell the owner before it starts, because it takes about 30 minutes with the restart.

## 8. Owner decisions needed

- **D1.** The promotion deletes the local accounts aambackup, AamBackupSvc, AamLabSCALEnas, AamLabSCALESMKnas, shawn and solecopytest and breaks the lab shares that use them. Accept? (The product is not affected.)
- **D2.** If the prerequisite test refuses the 16-character name `innovizta-server`: allow a rename to at most 15 characters (a second restart) or stop.
- **D3.** The router (10.10.10.100) must keep 10.10.153.208 for this box: reserve it for MAC 6C:4B:90:25:70:51, or exclude it from the pool. Without it the static address can clash.
- **D4.** Name: confirm that the FQDN is `innovizta-server.ad.innoviztatechnologies.com` (the task text said `innoviztawinserver2016`, which is only the ssh alias).
- **D5.** Whether to leave the DC in place after the test (the client's server is a DC) or demote it again; the 14-night count assumes it stays.
