# AAM Backup 2.1: wording rules and glossary (owner decisions 2026-12-05)

Standard: ASD-STE100 (Simplified Technical English), applied for a NON-TECHNICAL reader.

## The reader
An office person who knows only three things: **the main server**, **the NAS**, **the cloud**.
Everything must be easy for them. No jargon without a plain explanation.

## Hard rules
1. Name the destination. Say **the NAS** or **the cloud** for anything about one of them.
   When a text means both, write **destinations (NAS and cloud)**. Use "destination" alone only where the sentence already names which.
2. **the main server**: the machine that runs AAM Backup (not computer, PC, machine, box, host).
3. **email** (not mail, e-mail). "email address".
4. **check**: the comparison of the backup with the files ("weekly check", "daily check"). No "audit" in user text. One exception (P282): "Audit Trail", the name of the page that shows who did what.
   Button: **Verify now**. ("Check now" stays only for the settings test button that tests the NAS, cloud and email connections.)
5. **problem**: something wrong. Use "fault" only next to an AAM-xxx code ("Fault code AAM-NAS-01"). No "incident" in user text.
6. **backup**: the job (noun). **copy**: the verb ("AAM Backup copies the files"). One saved state on a destination: "the backup on the NAS".
7. **AAM Backup**: the program, ALWAYS the full name, never bare "AAM" (owner 2026-12-05: AAM = Abic & Mani, the client firm). Bare "AAM" only inside fault codes (AAM-NAS-01), the exe/CLI name (aam.exe, `aam status`) and Windows service names. Avoid "the service", "the tool", "the app". Exception: Windows service names/steps that the IT person must type.
8. **folder** (not directory). **financial-year folder** first time, then "FY folder" with its name (e.g. "FY26-27").
9. **log in / log out** (not sign in).
10. **Press** a button, **Choose** from a list, **Type** text. Quote the button text exactly as it is on the page.
11. **turn on / turn off** for devices (NAS, main server) and for settings. **start / stop** for backups and AAM Backup.
12. **old versions**: earlier copies of changed or deleted files kept on the NAS.
13. **time limit**: the latest time a backup may run.
14. Words to avoid -> use: ensure -> make sure; initiate -> start; utilize -> use; abort/terminate/kill -> stop; refused -> did not accept; prior -> before; via -> through; sufficient -> enough; unable to -> cannot / could not; elevated/elevation -> administrator rights; probe/canary -> check/test; configuration -> settings; credentials -> user name and password; may (possibility) -> can; should (instruction) -> must, or state the fact.
15. Technical words allowed only for the IT person and only with a plain reason next to them: rclone, SMB, TLS, SMTP, port, prefix, bucket, marker, Wake-on-LAN. Example: "AAM Backup could not connect to the email server (SMTP port 587)."

## Names and casing (owner 2026-12-05, P280)
- Names, headings, menu items, buttons, labels, table headers and status chips: **Title Case**, for example
  "Run Backup Now", "Verify Now", "Backup History". No ALL CAPS.
- Full sentences, also a hero or problem title that is a sentence, stay in sentence case. A sentence that names a
  button or page spells it exactly as on the page.
- As a name or heading: **Main Server**, **NAS**, **Cloud** (no "The"). In a sentence: "the main server",
  "the NAS", "the cloud".
- Roles: **Admin** and **User**. Never "viewer" or "view only" in text that people see.
- Buttons are now "Run Backup Now", "Verify Now" and "Check Now" (this replaces the spelling in the rules above).

## STE sentence rules
- Steps: max 20 words, one instruction per sentence, imperative ("Turn on the NAS."). Descriptive: max 25 words.
- Active voice with a subject: "AAM Backup could not copy 3 files." not "3 files could not be copied."
- Simple tenses only. Avoid -ing forms. Keep articles (a, the).
- No phrasal verbs or idioms (switch on, go on, put back, set up, run out of, wipe, hung).
- Warnings first, with the reason: "Do not turn off the main server during the backup. Files can be lost."
- Max 6 sentences per paragraph. No semicolons joining two facts or instructions: make two sentences.
- No "(s)" plurals: "1 file" / "3 files".
- Say what to do, then what happens: "Turn on the NAS. AAM Backup copies the files in the next backup."
- Never "tonight" (P212): say "in the next backup".

## Never change
Fault codes, placeholders (%s, {{.X}}, {target}...), config keys, form field names, CLI verbs and flags, exit codes,
strings parsed by scripts or the installer (see the audit files: iss:2256/2259 upgrade.go:453-454, restore "Done. N files restored to",
`aam decide` "Saved", the `aam check` tab format). If such a string must change, change both sides in the same commit.

## Proposal files (session scratch, may be gone; this glossary wins)
ste_mails_faults.md, ste_dashboard.md, ste_cli_installer.md in this folder. Where they disagree with this glossary, this glossary wins.
