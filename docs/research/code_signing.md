# Code signing without paying: research note

Scope: a private (closed-source) Go Windows service plus an Inno Setup EXE installer that bundles rclone.exe. Hand-installed at one client business in India via RDP. Targets Windows Server 2016 through Windows 11. Concerns: SmartScreen warnings and antivirus false positives.

Sources were checked on 2026-12-03. "not verified" means no source was found for the claim.

## Key findings

- **Azure Artifact Signing (the cheapest real option) is closed to India.** Individuals: USA and Canada only. Organizations: USA, Canada, EU, UK. Source: https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/code-signing-options and https://learn.microsoft.com/en-us/azure/artifact-signing/faq (the FAQ points to the prerequisites page for the country list). Price about $9.99/month per the first page.
- **Free OSS signing (SignPath Foundation) excludes this project.** Requires an OSI-approved license and no proprietary components: https://signpath.org/terms (marked as draft by the source).
- **Self-signed certs are not trusted by default.** Microsoft: "not trusted by Windows by default and will trigger a strong SmartScreen block" until installed as a trusted root: https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/code-signing-options
- **Signing does not give instant SmartScreen trust.** Reputation is per file hash and per publisher certificate. Unsigned files start at zero for every new version. Signed files with a consistent identity let reputation carry over: https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation
- **EV no longer bypasses SmartScreen.** Same source as above.
- **No manual SmartScreen submission for consumer endpoints.** Microsoft says reputation builds through download volume (same SmartScreen page). Enterprises may submit via https://www.microsoft.com/wdsi/filesubmission.
- **False positives on Defender Antivirus:** submit to Microsoft Security Intelligence (https://aka.ms/wdsi). As a temporary mitigation, create a file allow indicator or an antivirus exclusion: https://learn.microsoft.com/en-us/defender-endpoint/defender-endpoint-false-positives-negatives
- **Windows 11 Smart App Control** blocks unsigned executables that lack positive reputation, and this applies to all executables, not only downloads (SmartScreen page, tip). Whether it accepts a private-CA signature: not verified.
- **Mark of the Web:** downloaded files carry Zone.Identifier and SmartScreen checks apply to them. Unblock-File removes that stream: https://learn.microsoft.com/en-us/PowerShell/module/microsoft.powershell.utility/unblock-file?view=powershell-7.4 . Microsoft's Attachment Manager note says to unblock only files from trusted sources: https://support.microsoft.com/en-us/help/883260 (search snippet only, not opened).
- **AppLocker publisher rules** apply only to digitally signed files, and an internal certificate can be used for this: https://learn.microsoft.com/en-us/windows/security/application-security/application-control/app-control-for-business/applocker/understanding-the-publisher-rule-condition-in-applocker
- **WDAC signer rules work only with RSA** (https://technet.microsoft.com/itpro/windows/keep-secure/deploy-code-integrity-policies-policy-rules-and-file-rules, search snippet). Relevant if a private CA is used.

## Options

| Option | Cost | Eligibility (this project, India) | SmartScreen effect | Antivirus effect | Effort | Verdict |
|---|---|---|---|---|---|---|
| Private CA (own root), installed in Trusted Root and Trusted Publishers on the client machine | Free (time only) | Yes, technically | Machine with the root installed: effect not verified. Other machines: same as unsigned | Not a fix for AV heuristics; not verified | Medium (create CA, sign with signtool, install root on one machine via RDP) | Viable for one client machine, after testing on a VM |
| No signature, deliver with SHA-256 hash, Unblock-File after verified transfer | Free | Yes | "Windows protected your PC" warning, bypassable with Run anyway (Learn page) | None | Low | Acceptable only as a fallback; Win11 Smart App Control may block outright |
| Defender exclusions and WDSI false-positive submission | Free | Yes | None | Helps for the specific file; submission status and turnaround not verified | Low to medium | Do regardless, as a complement |
| SignPath Foundation (OSS) | Free | No: requires OSI license, no proprietary code | n/a | n/a | n/a | Not eligible |
| Certum Open Source certificate | EUR 25 gross per the shop page (one-year validity per a search snippet, not on the page) | Open-source only; closed-source eligibility not stated; hardware card reader required | Standard reputation rules apply (per Microsoft's general guidance); not verified for Certum | Not verified | Medium | Not for closed source; verify with Certum before any use |
| Azure Artifact Signing | About $9.99/month | No for India | n/a | n/a | n/a | Not eligible |
| Commercial OV certificate from a CA | $150 to $300 per year (Learn page) | Yes, worldwide per Learn page; India-specific vetting not verified | Reputation builds over time, same as above | Not verified | Medium (HSM or token needed per CA/Browser Forum rule, per Learn page) | Best paid fallback |
| Sigstore | Free | Not a Windows trust root; no source found showing Windows or SmartScreen trusts Sigstore signatures | None (not verified) | None | n/a | Not usable for Windows trust |
| WDAC or AppLocker | Free | Works only with signed files or hash rules | Not a SmartScreen control | Enforcement tool, not a fix | Medium to high | Relevant only if the client enforces application control; needs a signature or hash rules |

## Recommendation

For one client machine at zero cost: create a private CA, sign the EXE and service binary with signtool, install the CA root on the client machine's Trusted Root and Trusted Publishers stores, publish the SHA-256 of each file, and submit the binaries to Microsoft via WDSI if flagged. Test the SmartScreen and Smart App Control behavior on a Windows Server 2016 VM and a Windows 11 VM first, because the SmartScreen effect of a locally trusted root is not verified. Keep the CA's private key secured. If the client later needs more machines or Win11 Smart App Control to accept the binaries, buy a commercial OV certificate (about $150 to $300 per year).

## Caveats

- The private CA trust grant is a security decision: anyone holding the CA key can sign code the client machine trusts.
- Smart App Control behavior with private-CA signatures is not verified.
- Certum's closed-source eligibility and the India vetting for commercial CAs are not verified.
