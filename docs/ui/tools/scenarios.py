"""Write docs/ui/SCENARIOS.md. Fails if a fault code in the catalog has no screen.

Usage (from the repository root): python -I docs/ui/tools/scenarios.py
"""
import re

CAT = open("v2/internal/core/faults/catalog.go", encoding="utf-8").read()

# code: (dashboard state, headline level, wire, button besides the steps)
# level: R = "Your files are not safe" side, A = needs attention, G = stays good. Wire: red, amber, grey, same.
M = {}
def add(codes, state, level, wire, button=""):
    for c in codes.split():
        M[c] = (state, level, wire, button)

add("SRC01 SRC02", "D17 source problem", "R", "red, both", "Run backup now")
add("SRC03", "D17 source problem (empty source)", "R", "red", "P1 decision")
add("SRC04", "D21 FY folder cannot be made", "A", "amber", "")
add("SRC05", "D18 changed drive or destination", "A", "same", "I changed the drive (new)")
add("DST07 DST08 DST15", "D18 changed drive or destination", "R", "red", "Use this destination only where the steps say so")
add("DST09", "D18 changed drive or destination", "A", "red", "Use this destination")
add("DST10", "D18 changed drive or destination", "R", "red", "none (the steps say do not use it)")
add("DST11 NAS05", "D19 NAS full or cannot be measured", "R", "red NAS", "Run backup now")
add("DST12 DST13", "D3 variant: one destination failed", "A", "red", "Run backup now")
add("DST14", "D11 destination off", "A", "grey", "Close these problems")
add("NAS01 NAS02 NAS03 NAS04 NAS07", "D3 NAS failed", "A", "red NAS", "Run backup now")
add("NAS06", "D1 with a note", "G", "same", "")
add("CLD01 CLD02 CLD03 CLD04 CLD05 CLD06 CLD07", "D4 cloud failed", "A", "red cloud", "Run backup now")
add("SNP01 LCK01 NAM01", "D13 files not backed up", "A", "amber", "Stop backing up this folder, where offered")
add("CHK01 CHK02", "D20 check problem", "A", "amber", "Run backup now")
add("AUD01 AUD02", "D20 check problem", "A", "amber", "Verify now")
add("CLK02 CLK03", "D6 clock", "A", "grey, paused", "")
add("FY01", "D8 old year held", "A", "red for the old folder", "Try for 7 more days / Accept and stop backing up this folder")
add("FY04", "D8 old year held (empty folder)", "A", "red for the old folder", "same two buttons")
add("FY03", "D21 FY folder cannot be made", "A", "same", "")
add("FY05 FY06", "D21 FY folder missing or doubled", "R", "red", "Stop backing up this folder")
add("RUN01 RUN02 RUN03", "D22 backup not complete", "A", "amber", "Run backup now")
add("RUN04 RUN05", "D22 backup not complete (stopped)", "A", "red", "Run backup now")
add("RUN06", "D5 server was off", "A", "amber", "Run backup now")
add("RUN07", "D10 first copy complete", "G", "green", "")
add("SYS03", "D23 backup overdue", "R", "red", "Run backup now")
add("SYS05 SYS14 SYS13", "D24 main server or program problem", "R", "red", "")
add("SYS10", "D24 variant: records restored (banner)", "A", "same", "")
add("SYS11 SYS12", "D25 backups stopped (also email only if the dashboard cannot start)", "R", "grey", "")
add("SYS15 SVC02 SVC03 SVC04", "D24 service problem (also E1)", "A", "same", "")
add("SVC01", "D25 backups stopped (also E1)", "R", "grey", "")
add("WEB01", "email only (the dashboard cannot start)", "-", "-", "")
add("TOOL01 TOOL02 TOOL03 TOOL04", "D24 main server or program problem", "R", "red", "Run backup now")
add("MAIL01 MAIL02", "D14 email does not work", "A", "same", "Send test email")
add("DEL01", "D26 many files deleted", "A", "amber", "none (a notice; removed files are kept 90 days)")
add("RPT01", "RP2 report line", "-", "-", "")

rows, missing = [], []
total = len(re.findall(r"Code:\s*Code", CAT))
pat = r'Code:\s*Code(\w+),\s*Title:\s*"([^"]*)",(?:\s*TitleDest:\s*true,)?\s*Kind:\s*Kind(\w+),(\s*Critical:\s*true,)?'
for code, title, kind, crit in re.findall(pat, CAT):
    if code not in M:
        missing.append(code)
        continue
    state, level, wire, button = M[code]
    tag = {"Action": "ACTION", "Warning": "WARNING", "Info": "INFO"}.get(kind, "no email")
    if crit:
        tag = "CRITICAL"
    label = "AAM-" + re.sub(r"(?<=[A-Z])(?=[0-9])", "-", code)
    rows.append(f"| {label} | {title} | {state} | {level} | {wire} | {button or '-'} | {tag} |")
assert not missing, f"no screen for {missing}"
assert len(rows) == total, f"{len(rows)} of {total} entries read"

DOC = """# Every screen and every scenario (2.1.1)

Made by `tools/scenarios.py` from the fault catalog; the other tables are written by hand from the route table,
the statuses and the plan. This is a design plan: the mappings are proposals for the owner, not tested behaviour.

## 1. Screens

Roles: **admin** does everything; **viewer** reads and downloads, and sees no buttons that change something.

### Dashboard (`GET /status`)
| # | State | Headline | Must show |
|---|---|---|---|
| D1 | All good | Your files are safe in 2 places | map, next backup, This week |
| D2 | January to March, two FY folders | same | joined wires, both folders |
| D3 | NAS failed or did not start | needs attention; The NAS backup failed for N nights | what to do, cloud is safe |
| D4 | Cloud failed, then solved | needs attention, then safe | "Solved" line |
| D5 | Main server was off | needs attention | missed night, catch-up |
| D6 | Clock wrong or not checked | Backups are paused | since when, what waits |
| D7 | 1 April | safe | last backup of the old FY folder |
| D8 | Old year held (also empty folder) | needs attention | the 2 buttons |
| D9 | Backup or weekly check runs, or waits | Backup runs now | folder, destination, start, phase |
| D10 | First copy, then complete | The first backup runs now | no failure words |
| D11 | Destination off or manual only | safe in 1 place | since when, Close these problems |
| D12 | Whole-folder mode | safe | one folder |
| D13 | Files skipped, bad names, no snapshot | needs attention | file list per folder |
| D14 | Email does not work | needs attention | banner, waiting emails, watchdog |
| D15 | First run | Nothing is backed up yet | what happens next |
| D16 | Phone | as D3 | one column |
| D17 | Source folder missing, unreadable or empty | AAM Backup does not copy your new files | check the folder |
| D18 | Changed drive or destination, new or unmarked destination | needs attention or not safe | the decision, its risk |
| D19 | NAS full or space unknown | NAS backup stopped | free and needed space |
| D20 | Daily or weekly check found differences or did not finish | needs attention | how many files, next step |
| D21 | FY folder missing, renamed or doubled | AAM Backup does not copy your new files | folder names |
| D22 | Backup partial, stopped, time limit | needs attention | what was copied |
| D23 | Backup overdue | AAM Backup does not copy your new files | age of the last good backup |
| D24 | Program or main server problem (disk, tool, passwords, service) | not safe or attention | call support, fault code |
| D25 | Backups stopped (records or settings broken) | Backups are stopped | call support |
| D26 | Many files deleted | needs attention | how many, top folders, how long they are kept |

D17 to D26 are new in this list. They reuse the D1 layout with a different headline, "Needs your action" card and wire.

### Other pages
| # | Page | Route | States and variants |
|---|---|---|---|
| P1 | Problems | GET, POST `/decisions` | one card per problem; each decision button with a confirm step; viewer (no buttons) |
| P2 | Problems, none open | same | empty; closed problems list |
| H1 | Backup history | GET `/runs` | all results; filter by destination; empty |
| H2 | Backup detail | GET `/runs/{id}` | good, skipped files, partial, blocked, failed, check failed, missed, stopped, running, queued |
| S1 | Settings | GET, POST `/settings`, `/settings/secret`, `/settings/password` | clean; field error; saved, restart needed; test email sent or failed; weekday choice |
| S2 | Folder picker, Check now, restart | `/settings/folder`, `/check`, `/testmail`, `/restart` | picker; check all good; check with faults; restart refused while a backup runs |
| R1 | Restore | GET `/restore` | NAS; cloud; destination off |
| RP1 | Reports | GET `/reports`, `/reports/{kind}/{file}` | list; none yet; Send report now: sent, failed |
| RP2 | Weekly and monthly report | file | all good; with problems; no backups in the period |
| RP3 | Report PDF | file | same |
| E1 | Problem email | - | CRITICAL, ACTION, WARNING |
| E2 | RESOLVED and INFO email | - | solved; first copy complete |
| E3 | Report email | - | weekly; monthly |
| L1 | Log in | GET, POST `/login`, POST `/logout` | normal; wrong password; too many tries; session ended |
| L2 | Restarting and message page | `/settings/restarting` | restarting; error; not found; not allowed |
| L3 | Not set up yet | any page before setup | what to run |
| U1 | Users | new route | list; add; remove; reset password; last admin protected |
| U2 | Who did what | new route | list; filter; empty |

`GET /health` and the stylesheet have no screen.

## 2. Backup results (history, This week)

| Result in the program | Words on screen | Week cell |
|---|---|---|
| SUCCESS, VERIFIED | Safe | Safe |
| SKIPPED_FILES | Safe, some files skipped | Attention |
| PARTIAL | Not complete | Attention |
| AUDIT_INCOMPLETE | Check did not finish | Attention |
| CHECK_FAILED, AUDIT_FAILED | Check found differences | Attention |
| BLOCKED | Stopped to protect your files | Failed |
| FAILED | Failed | Failed |
| ABANDONED | Stopped before the end | Failed |
| MISSED | Did not run | Failed |
| QUEUED, PENDING_BACKUP | Waits | Next |
| RUNNING | Runs now | Next |
| RETIRED | Closed, kept safe | - |
| no backup planned | Not planned | Not planned |

## 3. Situations that combine

Every dashboard state is checked against these. The worst one sets the headline; each open problem gets its own card.

| Factor | Values |
|---|---|
| Destinations | both on; NAS manual or off; cloud manual or off; both manual |
| Results | both good; one failed; both failed |
| FY folders | one; two (January to March); old year held; whole folder |
| Time | normal; 1 January; 1 April; server was off; clock wrong |
| Activity | idle; running; waiting; first copy |
| Email | works; does not work |
| Person | admin; viewer; not logged in |
| Screen | phone 390; tablet 768; laptop 1280; large 1920 |

Rules proposed: headline "AAM Backup does not copy your new files" if no destination can get new files (source,
both destinations, overdue, stopped). It never says the existing backup is lost;
"needs attention" if one has a problem; "safe in 1 place" when only one destination is on and good.
With more than 3 open problems, show the 3 worst and a link to Problems.

## 4. Every fault in the program

Level: G good, A needs attention, R not safe. The level for a one-destination fault becomes R when the other
destination also has no good backup. Email tag is read from the catalog kind.

| Code | Title in the program | Screen | Level | Wire | Button | Email |
|---|---|---|---|---|---|---|
"""
TAIL = """
## 5. Order of work

1. Check D1 to D3 in Stitch.
2. D4 to D16, then D17 to D26 (variants of D1; one prompt each).
3. P1, P2, H1, H2. 4. S1, S2. 5. E1 to E3. 6. RP1 to RP3. 7. R1, L1 to L3, U1, U2.
8. Consistency pass, owner approval, `HANDOFF.md`, then push and pull request when the owner says.

## 6. To confirm with the owner

- D17 to D26 and L3 as extra screens (44 screens in all, instead of 33).
- The headline rules in section 3.
- The words in section 2.
"""
open("docs/ui/SCENARIOS.md", "w", encoding="utf-8", newline="\n").write(DOC + "\n".join(rows) + "\n" + TAIL)
print(len(rows), "of", total, "faults mapped")
