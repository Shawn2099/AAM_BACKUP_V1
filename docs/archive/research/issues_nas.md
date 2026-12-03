# Known problems: NAS and external services

Scope: problems in the chosen tools that could affect the backup product, for the NAS (wake, SMB connect, remote shutdown) and external services (Gmail SMTP, Google Cloud Storage, SQLite, DPAPI). Searches were generic; no project or personal details were sent. Each item gives the source, then what it means for us. "Not verified" marks claims not confirmed in a primary source.

Likelihood for us: H / M / L, with the reason.

## Top 6

### 1. Gmail app passwords are revoked when the account password changes

- **Symptom:** every mail (incidents, overdue, test mail) fails with an authentication error after the owner changes the mail account password. Alerts go silent without anyone seeing it.
- **Versions:** all Gmail and Google Workspace accounts.
- **Source:** Google, "Sign in with app passwords": "To help protect your account, we revoke your app passwords when you change your Google Account password." https://support.google.com/accounts/answer/185833
  The same page says app passwords need 2-Step Verification, and the option may not appear for work or school accounts or for Advanced Protection accounts. It also says they "aren't recommended" and suggests "Sign in with Google". No retirement is announced on that page (not verified beyond it).
- **Likelihood: H.** The client owns the mail account and staff change passwords. Mail is the main alert path, so the failure is hard to see.
- **How to test:** on a test Google account with 2-Step Verification, create an app password, send mail, change the password, send again. Expect an auth failure and check that the product reports it on the dashboard.
- **Mitigation:** the dashboard and watchdog must show "mail not sending" itself, not only by mail. Add an external heartbeat (the existing `healthcheck_url`, P61) that the owner watches. Note in the handover: a password change needs a new app password in the config. Later option: OAuth2 (go-mail supports XOAUTH2 per `docs/research/nas_support.md`).

### 2. Error 1312 when a LocalSystem service supplies explicit network credentials

- **Symptom:** `net use /user:` or `New-SmbMapping` with a password fails with "System error 1312 (ERROR_NO_SUCH_LOGON_SESSION)" when run under LocalSystem. A Microsoft Q&A thread reports exactly this for an SSH service running as LocalSystem. https://learn.microsoft.com/en-us/answers/questions/5853837/a-specified-logon-session-does-not-exist-it-may-al (forum thread, not a Microsoft fix)
- **Related:** a Broadcom article links the same error to the policy "Network access: Do not allow storage of passwords and credentials for network authentication". https://knowledge.broadcom.com/external/article/160402/discover-scan-failing-with-system-error.html
- **Versions:** not stated in sources; reports cover Windows Server and client.
- **Likelihood: H.** Our design uses `WNetAddConnection2` as LocalSystem with a saved NAS password. `CONTEXT.md` already records an unresolved 1312.
- **How to test:** on the trial box, run the connect helper as SYSTEM (`psexec -s` or a scheduled task as SYSTEM) with and without that policy. Read the policy with `secedit` or `gpresult`. Also test a dedicated local account as the service identity.
- **Mitigation:** if the test fails, run the connection under a dedicated service account (the earlier design, which the owner moved away from) or use a helper task under that account. The earlier design (`ARCHITECTURE.md` section 2, `setup/account.go`) used a dedicated service account, which is the fallback if LocalSystem cannot connect. Not verified: whether a LocalSystem-specific fix exists for `WNetAddConnection2`.

### 3. Error 1219: one credential set per server

- **Symptom:** the NAS connect fails with 1219 "Multiple connections to a server or shared resource by the same user, using more than one user name, are not allowed". Any other mapping of the NAS with a different account (a staff drive, a scheduled task, a previous failed run) triggers it.
- **Source:** Microsoft Q&A and third-party write-ups describe the error and fix (`net use * /delete`, one credential set). https://learn.microsoft.com/en-us/answers/questions/2189067/multiple-connections-to-a-server-or-shared-resourc ; https://help.pdq.com/hc/en-us/articles/220534747-Multiple-connections-to-a-server-or-shared-resource-by-the-same-user-using-more-than-one-user-name-are-not-allowed
- **Versions:** reports cover XP, 2003 and Windows 10/11 (one Q&A says Windows 11 but not 10; not verified).
- **Likelihood: M.** Staff who map the NAS would trigger it. The product already retries once (`ARCHITECTURE.md` section 7 lists the 1219 retry as part of the connect step).
- **How to test:** map the NAS as a user on the source server, then run the connect as SYSTEM and confirm 1219. Check the product cancels its own connection and retries.
- **Mitigation:** before connecting, delete any existing connection to that host (`net use \\host /delete`) only if it is ours; document that staff must not map the NAS with another account; keep the single retry.

### 4. Remote shutdown of a workgroup server is refused (UAC filtered token)

- **Symptom:** `shutdown /m \\nas /s` returns "Access is denied (5)" even with correct credentials, when the NAS account is a local administrator other than the built-in Administrator.
- **Source:** Microsoft KB 951016 (UAC remote restrictions; `LocalAccountTokenFilterPolicy`). https://support.microsoft.com/help/951016 (read from a search snippet; not fetched). Microsoft's shutdown right: "Force shutdown from a remote system" (default Administrators on stand-alone servers). https://learn.microsoft.com/en-us/previous-versions/windows/it-pro/windows-10/security/threat-protection/security-policy-settings/force-shutdown-from-a-remote-system
- **Versions:** Windows Vista onward, including Server 2016 and Windows 10/11 (per KB 951016; not verified for Server 2016 specifically).
- **Likelihood: H** if the NAS account is a local non-built-in admin; M otherwise. The NAS is a workgroup box and not domain-joined.
- **How to test:** on the trial box (not the NAS), create a local admin test account and run `shutdown /m \\testhost /s /t 0` from a second machine with that account, with the default policy and with `LocalAccountTokenFilterPolicy=1`.
- **Mitigation:** use the built-in Administrator on the NAS (token not filtered), or grant the shutdown right to the account. Setting `LocalAccountTokenFilterPolicy=1` is a security trade-off and needs the owner's decision. Fallback: a scheduled shutdown on the NAS (`schtasks /ru SYSTEM`), with the risk of stopping mid-backup (already in `nas_support.md`).

### 5. Wake-on-LAN after shutdown is not supported by default on Windows 10

- **Symptom:** the NAS does not wake from a magic packet after a normal shutdown, but does after sleep.
- **Source:** Microsoft, "Wake on LAN behavior": in Windows 10 the default shutdown is hybrid (Fast Startup, S4); "WOL from S4 or S5 is unsupported"; "WOL is supported only from sleep (S3), or when the user explicitly requests to enter hibernate". Disable Fast Startup via Power Options, but "We don't recommend that you disable the hybrid shutdown (S4) state." https://learn.microsoft.com/en-US/troubleshoot/windows-client/setup-upgrade-and-drivers/wake-on-lan-feature (KB 2776718; applies to Windows 10 1809/1903 and Windows 7 per the page). The page also says "some systems may support arming Network Interface Cards (NIC) for wake from S4 or S5" depending on firmware.
- **Versions:** Windows 10 (page scope); Windows 11 and Server 2016 not verified. Fast Startup is a client default, so a Windows Server NAS may shut down as classic S5; that is not verified here.
- **Likelihood: H** that WoL from shutdown depends on firmware, NIC and power settings, since our design requires WoL from a full shutdown (`shutdown /m /s`). Not yet tested on any NAS (P63).
- **How to test:** on the NAS, shut down with `shutdown /s`, wait, send the magic packet, time the wake. Repeat with Fast Startup on and off, with NIC "Wake on Magic Packet" and "Allow this device to wake the computer" on and off, and with BIOS "Wake on LAN" and "Deep Sleep" on and off. Log results per combination. Also test after a Windows update and a NIC driver update (reports of WoL breaking after updates: https://community.intel.com:443/t5/Ethernet-Products/I219-V-Wake-On-Lan-no-longer-working/td-p/1589543, forum, not verified).
- **Mitigation:** the owner sets the NAS config to "always on" if WoL from shutdown is not reliable (already an option in `nas_support.md`). Check the BIOS RTC alarm only for a vendor that documents it. Add a doctor check that sends the magic packet and waits for port 445.

### 6. SMB signing and guest-access changes (Windows 11 24H2 and Windows Server 2025)

- **Symptom:** connecting to a NAS that does not sign SMB, or only allows guest access, fails with `STATUS_INVALID_SIGNATURE` (0xc000a000), "The cryptographic signature is invalid", or 0x80070035 and "network path not found". NAS shares may vanish from Network view.
- **Source:** Microsoft Storage team, "Accessing a third-party NAS with SMB in Windows 11 24H2". Signing is required by default on all SMB connections; guest fallback is disabled on Windows 11 Pro (Home still has it). Microsoft's advice is to make the NAS secure, and client workarounds (`Enable insecure guest logons`, signing off) are not recommended. https://techcommunity.microsoft.com/blog/filecab/accessing-a-third-party-nas-with-smb-in-windows-11-24h2/4154300 . Guest-logon policy and Windows Server 2025 changes: https://learn.microsoft.com/en-us/windows-server/storage/file-server/enable-insecure-guest-logons-smb2-and-smb3
- **Versions:** Windows 11 24H2 (Pro and Enterprise) and Windows Server 2025 as client. Windows Server 2016 is not listed as affected (not verified).
- **Likelihood: L to M.** Our NAS is a Windows server (signing works). It becomes M if the NAS is a consumer or third-party NAS, or if the source server or NAS is updated to 24H2 and the NAS has signing off.
- **How to test:** on a 24H2 test client, connect to a non-signing share and to a signing share; check `Get-SmbConnection` (signing) and `Get-SmbClientConfiguration`. Confirm the NAS signs (`Get-SmbServerConfiguration` RequireSecuritySignature).
- **Mitigation:** require SMB signing on the NAS; use credentials, not guest. Do not lower client security. Document it in setup doctor as a check.

## Further items (not in the top 6)

- **Google Cloud service-account key creation blocked.** Google's `iam.disableServiceAccountKeyCreation` (newer `iam.managed.disableServiceAccountKeyCreation`) blocks creating keys; newer organisations may have it enforced by default. Sources: https://docs.cloud.google.com/organization-policy/restrict-service-accounts ; https://cloud.google.com/resource-manager/docs/secure-by-default-organizations . Likelihood: M (depends on the client's Google Cloud org). Test: try to create a key on the client's project. Mitigation: setup reports it; the client's admin adds an exception tag or uses another auth method (not verified which is supported by rclone's GCS backend). Note also that HMAC keys are covered by the same constraint.
- **SQLite and antivirus.** A SQLite forum post reports antivirus real-time scanning on the database directory causing I/O stalls and rollbacks (single anecdote; not verified). https://sqlite.org/forum/info/27728358a2e35f1ad99e7875bfa81d50ab748e04541c582a02cfd66965c0d24f (found in search, not fetched). SQLite's own corruption guide says "It is important that all connections to the same database file use the same locking protocol", that copying a database while open can give a mixed backup, and that a hot journal must stay with its database: https://sqlite.org/howtocorrupt.html . Likelihood: M. Test: exclude the data folder from AV on the trial box and compare a stress run. Mitigation: use `VACUUM INTO` or the backup API for any copy of the database, never a plain file copy while open; keep the journal next to the DB; set a busy timeout.
- **DPAPI LOCAL_MACHINE after restore to another machine.** Microsoft: "decryption usually can only be done on the computer where the data was encrypted", and with `CRYPTPROTECT_LOCAL_MACHINE` "any user on the computer where the encryption was done can decrypt the data". https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata . Restoring the database and secrets on a new server is expected to fail to decrypt; not tested here. Likelihood: M (any server replacement). Test: encrypt on the trial box, copy the blob to a second machine, try to decrypt. Mitigation: the pen-drive plan (P75) must hold the plaintext secrets or a way to re-enter them; setup must check decryption at start and report it.
- **Windows Server 2016 and Windows 10/11 WoL, SMB and UAC behaviour** are not verified for the NAS build; the notes above are from Microsoft pages for other versions unless stated.
