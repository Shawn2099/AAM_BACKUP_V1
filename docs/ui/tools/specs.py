"""Write docs/ui/SCREEN_SPECS.md and check its screen words against the glossary.

Usage (from the repository root): python -I docs/ui/tools/specs.py
Lines that start with "> " are words on the screen. Fault wording is read from the catalog.
"""
import datetime
import re

CAT = open("v2/internal/core/faults/catalog.go", encoding="utf-8").read()
PHRASE = dict(re.findall(r'(phrase\w+)\s*=\s*"([^"]*)"', CAT))
MOCK = {"source": "D:\\", "target": "NAS backup", "fy": "FY26-27", "last_good": "30 Nov, 21:52", "nas_host": "192.168.1.20",
        "count": "12", "dest": "\\\\nas\\backups", "free": "40 GB", "needed": "65 GB", "days": "4", "when": "1 Dec",
        "faults": "The NAS did not start", "allowance": "500", "top_folders": "Clients\\2026, Scans",
        "paths": "Tally\\data\\Company.900, Accounts\\Book1.xlsx", "deadline": "30 April", "folder": "FY26-27",
        "folders": "FY26-27, FY 2026-27", "missed": "1", "gb": "182 GB", "skew": "2 days ahead", "when_": "",
        "version": "v1.70.0", "port": "8443", "period": "the week of 23 Nov"}


def unq(s):
    return s.replace('\\"', '"').replace("\\\\", "\\")


def fault(code, **over):
    i = CAT.index(f"Code: Code{code},")
    block = CAT[i:CAT.index("Vars:", i)]
    values = {**MOCK, **over}
    fill = lambda t: re.sub(r"\{(\w+)\}", lambda m: values[m.group(1)], t)
    field = lambda n: fill(unq(re.search(n + r':\s*"((?:[^"\\]|\\.)*)"', block).group(1)))
    steps_src = block[block.index("Steps: []string{") + 16:block.rindex("}")]
    steps = []
    token = r'((?:phrase\w+|`[^`]*`|"(?:[^"\\]|\\.)*")(?:\s*\+\s*(?:phrase\w+|"(?:[^"\\]|\\.)*"))*)'
    for expr in re.findall(token, steps_src):
        parts = re.findall(r'phrase\w+|`[^`]*`|"(?:[^"\\]|\\.)*"', expr)
        steps.append(fill("".join(PHRASE[p] if p.startswith("phrase") else p[1:-1] if p[0] == "`" else unq(p[1:-1]) for p in parts)))
    num = re.sub(r"(?<=[A-Z])(?=[0-9])", "-", code)
    out = [f"> Card title: {field('Title')}", f"> What happened: {field('What')}", f"> Is data at risk? {field('Risk')}"]
    out += [f"> Step {n}: {s}" for n, s in enumerate(steps, 1)]
    return out + [f"> Fault code AAM-{num}"]


def q(*lines):
    return ["> " + x for x in lines]


S = []


def screen(sid, title, mock, body, notes=""):
    S.append((sid, title, mock, body, notes))


NAV = "Dashboard · Backup history · Problems · Restore · Reports · Settings · Log out"
SAFE2, ATT, BAD = "Your files are safe in 2 places", "Your files are safe, but something needs your attention", "AAM Backup does not copy your new files. Do the steps below."
NASOK = "The NAS: Safe. Last good backup: Last night, 21:52. Next backup: 5 Dec, 21:45."
SPACE = "NAS space: 1,200 GB free of 4,000 GB. Old versions use 300 GB."
CLOK = "The cloud: Safe. Last good backup: Last night, 22:04. Next backup: 5 Dec, 21:46."
BTN = "Buttons on each destination card: Run backup now. In More details: Verify now."

screen("D1", "All good", "Sat 5 Dec 2026", q(NAV, SAFE2, "You do not need to do anything.", "The main server · D:\\ · FY26-27 · 14,820 files in the last backup",
       "AAM Backup copies only FY folders.", NASOK, CLOK, "Last weekly check: 28 Nov. All files are the same.", "Next weekly check: 5 Dec.", SPACE,
       "This week", "Recent backups · See all backups", "Reports · Download weekly report · Download monthly report · Send report now") + [BTN],
       "Base layout for every dashboard state.")
screen("D2", "Two FY folders", "Thu 14 Jan 2027", q(SAFE2, "FY26-27 · 14,820 files in the last backup", "FY27-28 · 120 files in the last backup"), "Joined wires.")
screen("D3", "NAS did not start, 4 nights", "Sat 5 Dec 2026", q(ATT, "The NAS backup failed for 4 nights. The cloud backup is good.", "Needs your action") + fault("NAS02") + q("Run backup now", "The NAS: Failed. Last good backup: 30 Nov, 21:52.", CLOK),
       "NAS branch red with the word Failed. Same layout for AAM-NAS-01, 03, 04, 07 and AAM-DST-12, 13.")
screen("D4", "Cloud failed, then solved", "Thu 3 Dec 2026", q(ATT) + fault("CLD01", last_good="1 Dec, 22:04") + q("Run backup now", "After the next good backup:", SAFE2, "Solved: The cloud backup works again since 3 Dec, 22:04."), "Two views. Same layout for AAM-CLD-02 to 07.")
screen("D5", "Main server was off", "Fri 4 Dec 2026", q(ATT, "The main server was off. AAM Backup missed 1 backup.") + fault("RUN06") + q("Run backup now", "This week: Thu · Failed"), "")
screen("D6", "Clock wrong", "Sat 5 Dec 2026", q("Backups are paused", "The clock of the main server is wrong. Paused since 4 Dec, 18:10.", "Next clock check: 5 Dec, 10:15.", "2 backups wait for the clock.", "When the clock is correct: Backups started again at 10:15.") + fault("CLK03"),
       "Variant AAM-CLK-02 (cannot check the clock). Wires grey. Run backup now says the backup waits for the clock.")
screen("D7", "1 April", "Thu 1 Apr 2027", q(SAFE2, "FY26-27: The last backup runs in the next backup. AAM Backup then closes this folder and keeps it safe.", "FY27-28", "After it succeeds: FY26-27 · Closed, kept safe"), "Closed folder grey, no wire.")
screen("D8", "Old year held", "Mon 3 May 2027", q(ATT, "Needs your action") + fault("FY01", target="NAS backup", last_good="31 Mar, 21:52") + q("Try for 7 more days", "Accept and stop backing up this folder", "Variant when the folder is empty:") + fault("FY04"), "Confirm step before each button.")
screen("D9", "Backup runs now", "Sat 5 Dec 2026", q("Backup runs now", "The NAS · FY26-27 · Started 21:45 · Copies files", "The cloud · Waits. It starts after the NAS.", "Do not turn off the main server during the backup."),
       "The page loads again every 30 seconds. Verify now variant: The weekly check runs now.")
screen("D10", "First copy", "Sat 5 Dec 2026", q("The first backup runs now", "The first backup can take several nights. This is normal.", "The cloud · 64 GB of 182 GB copied", "Then:") + fault("RUN07", target="cloud backup"), "Needs data the program may not have: bytes copied so far.")
screen("D11", "NAS off, cloud manual only", "Sat 5 Dec 2026", q("Your files are safe in 1 place", "The NAS: Off since 1 Dec.", "The cloud: Manual only. AAM Backup copies to the cloud only when you press Run backup now.") + fault("DST14") + q("Close these problems"), "If neither destination has a recent backup, use the not safe headline.")
screen("D12", "Whole folder", "Sat 5 Dec 2026", q(SAFE2, "The main server · D:\\Data · 14,820 files in the last backup", "AAM Backup copies the whole folder."), "No FY rows, one wire start.")
screen("D13", "Files not backed up", "Sat 5 Dec 2026", q(ATT) + fault("LCK01") + fault("NAM01", count="2", paths="Scans\\bill. , NUL") + q("Files skipped because they were open", "File · First night · Last night") + fault("SNP01", days="3"), "Show 10 paths, then: and 5 more.")
screen("D14", "Email does not work", "Sat 5 Dec 2026", q("Email does not work. Gmail did not accept the app password.", "Backups continue. This dashboard shows every problem.", "Make a new app password. Open Settings.", "Open Settings", "3 emails wait to be sent", "4 Dec, 22:10 · [AAM Backup ACTION] The NAS did not start", "Outside watch: last signal 4 Dec, 22:05") + fault("MAIL01"), "Second banner text: AAM Backup could not send email since 3 Dec. (AAM-MAIL-02)")
screen("D15", "First run", "Sat 5 Dec 2026", q("Nothing is backed up yet", "The first backup starts at 21:45. You can also press Run backup now.", "No backups yet."), "Empty This week and Recent backups.")
screen("D16", "Phone", "Sat 5 Dec 2026", q("Same words as D3."), "390 wide, one column, wires hidden, compact menu.")
screen("D17", "Source folder problem", "Sat 5 Dec 2026", q(BAD, "The backup that you have stays safe.") + fault("SRC01") + q("Run backup now", "Variants:") + fault("SRC02") + fault("SRC03") + q("Stop backing up this folder (keep the backup)"), "Both branches red.")
screen("D18", "Changed drive or destination", "Sat 5 Dec 2026", q(ATT) + fault("SRC05") + q("I changed the drive") + fault("DST09") + q("Use this destination") + fault("DST08") + q("Use this destination") + fault("DST07") + fault("DST10") + fault("DST15"), "No button on DST-07 and DST-10. Confirm step before each button.")
screen("D19", "NAS full", "Sat 5 Dec 2026", q(ATT) + fault("DST11") + q("Run backup now", "NAS space: 40 GB free of 4,000 GB. The NAS is 99% full.", "At 80%: The NAS is 80% full. Make more free space.", "Variant:") + fault("NAS05"), "80% warning shows on the NAS card.")
screen("D20", "Check problem", "Sat 5 Dec 2026", q(ATT) + fault("CHK01") + q("Run backup now") + fault("AUD01") + q("Verify now", "Variants:") + fault("CHK02") + fault("AUD02", target="NAS"), "Link to the file list in Backup history.")
screen("D21", "FY folder missing or doubled", "Sat 5 Dec 2026", q(BAD) + fault("FY05") + fault("FY06") + q("Stop backing up this folder (keep the backup)", "Variants (next folder cannot be made):") + fault("FY03", fy="FY27-28") + fault("SRC04", fy="FY27-28"), "Not safe only when no other FY folder is backed up.")
screen("D22", "Backup not complete", "Sat 5 Dec 2026", q(ATT) + fault("RUN02") + q("Run backup now", "Variants:") + fault("RUN01") + fault("RUN03") + fault("RUN04") + fault("RUN05"), "")
screen("D23", "Backup overdue", "Sat 5 Dec 2026", q(BAD, "Last good backup: 6 days ago.") + fault("SYS03", last_good="29 Nov, 21:52") + q("Run backup now"), "")
screen("D24", "Program or main server problem", "Sat 5 Dec 2026", q(ATT) + fault("SYS05") + fault("SYS13") + fault("SYS14") + fault("TOOL01") + fault("TOOL02") + fault("TOOL03") + fault("TOOL04") + fault("SYS15") + fault("SVC03") + q("Banner:") + fault("SYS10", when="3 Dec"), "One card at a time. Headline not safe if no destination has a good recent backup.")
screen("D25", "Backups stopped", "Sat 5 Dec 2026", q("Backups are stopped", "AAM Backup makes no new backups. Call support.") + fault("SYS11") + fault("SYS12") + fault("SVC01"), "Mostly email only: the dashboard may not start. Confirm with the build.")
screen("D26", "Many files deleted", "Sat 5 Dec 2026", q(ATT) + fault("DEL01"), "A notice, no approval button.")

screen("P1", "Problems", "Sat 5 Dec 2026", q("Problems", "Needs your action", "The NAS · FY26-27 · Since 1 Dec", "What happened · What AAM Backup did · What you must do", "Press this button?", "Yes, do this · No, go back", "Log in as an admin to press this button.", "Closed in the last 30 days"), "One card per open problem, worst first. Buttons as on D8, D11, D17, D18.")
screen("P2", "No problems", "Sat 5 Dec 2026", q("Problems", "No problem is open.", "Closed in the last 30 days", "The NAS did not start · 1 Dec to 3 Dec · Solved"), "")
screen("H1", "Backup history", "Sat 5 Dec 2026", q("Backup history", "All · The NAS · The cloud", "Date and time · Destination · FY folder · Kind · Result · Problem", "4 Dec, 21:45 · The NAS · FY26-27 · Backup · Safe", "No backups yet."), "Kinds: Backup, Weekly check. Result words as in SCENARIOS section 2.")
screen("H2", "Backup detail", "Sat 5 Dec 2026", q("Backup 214", "Safe", "The NAS · FY26-27", "Started 4 Dec, 21:45 · Ended 21:52", "42 files copied · 1.3 GB", "Daily check: All files are the same.", "Files skipped because they were open", "Files that are different", "This backup started late.", "Backed up without a snapshot", "What happened · Is data at risk? · What to do", "AAM Backup could not read the details of this backup."), "No Cleanup or Plan for deleted files sections (old data).")

screen("S1", "Settings", "Sat 5 Dec 2026", q("Settings", "AAM Backup saves nothing unless every field is correct.", "Firm: Firm name",
       "Files to back up: Source folder · Browse for a folder · Source mode (read only)", "Financial year: Back up the next FY folder from · Turn off the early next FY folder · Last day for the old FY folder",
       "Backup to the cloud: On · Manual only · Off · Cloud bucket name · Folder in the bucket (prefix) · Backup days (Mon Tue Wed Thu Fri Sat Sun) · Backup time · Time limit (hours) · Bandwidth limit · I turned on bucket versioning",
       "Backup to the NAS: On · Manual only · Off · NAS folder path · NAS user name · Backup days · Backup time · Time limit (hours) · Bandwidth limit · Keep old versions (days) · Turn on the NAS before the backup (Wake-on-LAN) · Wake-on-LAN MAC address · Wake-on-LAN broadcast address · Turn off the NAS after the backup",
       "Night window: Night window starts · Night window ends", "Weekly check and reports: Weekly check nights (read only) · Weekly check: time limit (hours) · Send the weekly report · Send the monthly report",
       "Email: Email server (SMTP host) · Email server port (SMTP port) · Email server user name · Sender address · Alert recipients · Report recipients · Support email addresses · Nights at the time limit before an email · Large deletions: send an email at · Outside watch address (for the IT person)",
       "Network: Proxy", "Dashboard: Dashboard address (host:port) · Public address", "Save settings",
       "Gmail app password: set / not set · New app password · Save app password", "NAS password: New NAS password · Save NAS password", "Google Cloud key: Key file (.json) · Upload key",
       "My password: New password · Repeat the new password · Change password", "Users · Who did what", "Check now · Send test email · Restart AAM Backup",
       "Type a time from 18:00 to 23:30.", "This change is not in use yet. Restart AAM Backup.", "Restart AAM Backup now"),
       "Advanced fields closed inside fold-outs. Each field keeps today's hint. Weekly check rule: if its night is not ticked, it runs with the next ticked day.")
screen("S2", "Settings helpers", "Sat 5 Dec 2026", q("Choose a folder", "Use this folder · Up one level · All drives · Back to the settings", "No folders inside this one.", "Result of the check", "Check · Result · What was found · What to do", "Test email sent.", "AAM Backup does not restart while a backup runs."), "Viewer cannot open.")
screen("R1", "Restore", "Sat 5 Dec 2026", q("Restore", "These are instructions. This page does not change any file.", "Restore from the NAS", "The backup of FY26-27 is in this folder: \\\\nas\\backups\\FY26-27", "Open File Explorer on an office computer. Paste the path in the address bar.", "Copy the files that you need into a new folder.", "Do not copy over your files before you check them.", "Restore from the cloud", "On the main server, open Start > AAM Backup > Restore from cloud.", "To restore one file or an older version, call support."), "Keep today's old-version folder explanation. Hide a section for a destination that is off and has no backup.")
screen("RP1", "Reports", "Sat 5 Dec 2026", q("Reports", "Send report now", "Weekly · 23 Nov to 29 Nov · Open · PDF · CSV", "Monthly · November 2026 · Open · PDF · CSV", "No weekly period has ended yet.", "AAM Backup sent the report.", "AAM Backup could not send the report."), "")
screen("RP2", "Weekly report", "week 23 to 29 Nov 2026", q("Weekly report, 23 Nov to 29 Nov", "All backups were good.", "or: 2 problems need your attention.", "The NAS · FY26-27: Last good backup · Good nights 7 · Failed nights 0 · Last check: All files are the same.", "Files that AAM Backup copied or fixed: 3", SPACE, "The NAS is 80% full. Make more free space.", "Open problems · Solved problems", "Who did what", "AAM Backup did not record a NAS backup in this period. Call support now."), "Monthly uses the same layout.")
screen("RP3", "Report PDF", "same", q("Same words as RP2."), "A4, readable in black and white.")
for sid, title, subj, extra in (("E1", "Problem email", "[AAM Backup ACTION] The NAS did not start", fault("NAS02") + q("Open the AAM Backup dashboard", "If you do not get the weekly report on Monday, call us.", "Other tags: [AAM Backup CRITICAL] · [AAM Backup WARNING]")),
                                ("E2", "Solved and information email", "[AAM Backup RESOLVED] The NAS did not start", q("The problem is solved.", "What was wrong · First reported · Fixed by", "Open the AAM Backup dashboard", "Information: [AAM Backup INFO] The first full backup is complete")),
                                ("E3", "Report email", "[AAM Backup REPORT] Weekly report, 23 Nov to 29 Nov", q("All backups were good.", "The report is attached.", "Open the AAM Backup dashboard"))):
    screen(sid, title, "Sat 5 Dec 2026", q("Subject: " + subj) + extra, "One column, one button. One email per problem per destination, both FY folders listed.")
screen("L1", "Log in", "-", q("Log in", "Name", "Password", "The name or password is not correct.", "Too many tries. Wait, then try again.", "Log in again to confirm this change."), "Name field is new (personal accounts).")
screen("L2", "Restarting and messages", "-", q("AAM Backup restarts now", "Wait 1 minute. Then open the dashboard.", "Open the AAM Backup dashboard", "This page does not exist.", "Only an admin can do this."), "")
screen("L3", "Not set up", "-", q("AAM Backup has no admin password yet", "On the main server, type this command: aam set-password admin"), "The command changes if accounts replace the two passwords.")
screen("U1", "Users", "-", q("Users", "Name · Role · Last login", "Admin · Viewer", "Add user", "Remove user", "Reset password", "You cannot remove the last admin."), "Admin only.")
screen("U2", "Who did what", "-", q("Who did what", "Person · Date", "5 Dec, 10:12 · Anu · Pressed Run backup now (the NAS)", "No actions on these dates."), "Admin only.")


def more(sid, label, *codes, **over):
    for i, (a, title, mock, body, notes) in enumerate(S):
        if a == sid:
            S[i] = (a, title, mock, body + q(label) + [x for c in codes for x in fault(c, **over)], notes)


more("D1", "Variant, the NAS stays on:", "NAS06")
more("D3", "Other NAS cards:", "NAS01", "NAS03", "NAS04", "NAS07", "DST12", "DST13")
more("D4", "Other cloud cards:", "CLD02", "CLD03", "CLD04", "CLD05", "CLD06", "CLD07", target="cloud backup", dest="the cloud bucket")
more("D6", "Variant, the clock cannot be checked:", "CLK02")
S[0] = S[0][:3] + (S[0][3] + q("Banner, only when the supplied certificate cannot be used: AAM Backup uses the built-in certificate instead."),) + S[0][4:]
more("D14", "Second variant:", "MAIL02")
more("D24", "Service cards:", "SVC02", "SVC04")
more("D25", "Email only, the dashboard cannot start:", "WEB01")
more("RP2", "Line for a period with no backup:", "RPT01", target="NAS backup")

for d, wd in (("2026-12-05", "Saturday"), ("2027-01-14", "Thursday"), ("2027-04-01", "Thursday"), ("2027-05-03", "Monday"), ("2026-12-03", "Thursday"), ("2026-12-04", "Friday")):
    assert datetime.date.fromisoformat(d).strftime("%A") == wd, d

doc = ["# Screen specifications (2.1.1)", "", "Made by `tools/specs.py`. Lines in quote blocks are the words on the screen. Fault wording is copied from the",
       "program catalog with example values. Mock times: NAS 21:45, cloud 21:46. Layout rules: `STATUS_AND_PLAN.md`.", "These words are proposals until the owner approves each screen.", ""]
for sid, title, mock, body, notes in S:
    doc += [f"## {sid} {title}", "", f"Example date: {mock}." + (f" {notes}" if notes else ""), ""] + [x for line in body for x in (line, ">")][:-1] + [""]
doc += ["## Wording to settle", "",
        "- AAM-AUD-01 says \"run details\" and AAM-SYS-03 says \"latest runs\". The pages are now named Backup history, so the build must change both texts.",
        "- \"did not run\" (a backup) is kept: it is plain English. \"Sync now\" is the name of a Windows button. \"aam set-password\" is a command.", ""]
open("docs/ui/SCREEN_SPECS.md", "w", encoding="utf-8", newline="\n").write("\n".join(doc) + "\n")
print(len(S), "screens")
used = set(re.findall(r"Fault code AAM-([A-Z]+)-(\d+)", "\n".join(doc)))
allc = set(re.findall(r"Code:\s*Code([A-Z]+)(\d+)", CAT))
print("faults without full wording on a screen:", sorted("".join(x) for x in allc - used))

