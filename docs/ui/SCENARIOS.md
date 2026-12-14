# Every screen and every scenario (2.1.1)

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
| AAM-SRC-01 | Source folder not found | D17 source problem | R | red, both | Run backup now | ACTION |
| AAM-SRC-02 | Source folder cannot be read | D17 source problem | R | red, both | Run backup now | ACTION |
| AAM-SRC-03 | The source folder is empty but the backup has files | D17 source problem (empty source) | R | red | P1 decision | ACTION |
| AAM-SRC-04 | Financial-year folder could not be created | D21 FY folder cannot be made | A | amber | - | ACTION |
| AAM-SRC-05 | The source drive is different | D18 changed drive or destination | A | same | I changed the drive (new) | CRITICAL |
| AAM-DST-07 | The destination is the main server | D18 changed drive or destination | R | red | Use this destination only where the steps say so | ACTION |
| AAM-DST-08 | The destination is a different disk or cloud bucket | D18 changed drive or destination | R | red | Use this destination only where the steps say so | ACTION |
| AAM-DST-09 | New empty destination | D18 changed drive or destination | A | red | Use this destination | ACTION |
| AAM-DST-10 | The destination has files but no backup marker | D18 changed drive or destination | R | red | none (the steps say do not use it) | ACTION |
| AAM-DST-11 | NAS is full | D19 NAS full or cannot be measured | R | red NAS | Run backup now | ACTION |
| AAM-DST-12 | The destination cannot be checked | D3 variant: one destination failed | A | red | Run backup now | ACTION |
| AAM-DST-13 | AAM Backup cannot read the backup marker file | D3 variant: one destination failed | A | red | Run backup now | ACTION |
| AAM-DST-14 | The destination is turned off and has open problems | D11 destination off | A | grey | Close these problems | WARNING |
| AAM-DST-15 | The source layout is different | D18 changed drive or destination | R | red | Use this destination only where the steps say so | ACTION |
| AAM-NAS-01 | NAS not reachable | D3 NAS failed | A | red NAS | Run backup now | ACTION |
| AAM-NAS-02 | The NAS did not start | D3 NAS failed | A | red NAS | Run backup now | ACTION |
| AAM-NAS-03 | The NAS did not accept the login | D3 NAS failed | A | red NAS | Run backup now | ACTION |
| AAM-NAS-04 | NAS connection conflict (error 1219) | D3 NAS failed | A | red NAS | Run backup now | ACTION |
| AAM-NAS-05 | AAM Backup cannot measure the free space on the NAS | D19 NAS full or cannot be measured | R | red NAS | Run backup now | ACTION |
| AAM-NAS-06 | The NAS did not confirm that it turned off | D1 with a note | G | same | - | WARNING |
| AAM-NAS-07 | Network error on the NAS | D3 NAS failed | A | red NAS | Run backup now | ACTION |
| AAM-CLD-01 | Cannot reach Google Cloud | D4 cloud failed | A | red cloud | Run backup now | ACTION |
| AAM-CLD-02 | A firewall or antivirus blocks the secure connection to Google | D4 cloud failed | A | red cloud | Run backup now | ACTION |
| AAM-CLD-03 | Google Cloud did not accept the login | D4 cloud failed | A | red cloud | Run backup now | ACTION |
| AAM-CLD-04 | Cloud key missing or invalid | D4 cloud failed | A | red cloud | Run backup now | ACTION |
| AAM-CLD-05 | AAM Backup is not allowed to write in the cloud bucket | D4 cloud failed | A | red cloud | Run backup now | ACTION |
| AAM-CLD-06 | Cloud bucket not found | D4 cloud failed | A | red cloud | Run backup now | ACTION |
| AAM-CLD-07 | Google Cloud account or quota problem | D4 cloud failed | A | red cloud | Run backup now | ACTION |
| AAM-DEL-01 | Many files were deleted from the backup | D26 many files deleted | A | amber | none (a notice; removed files are kept 90 days) | CRITICAL |
| AAM-SNP-01 | Backups run without a snapshot | D13 files not backed up | A | amber | Stop backing up this folder, where offered | CRITICAL |
| AAM-CHK-01 | Daily check found differences after the copy | D20 check problem | A | amber | Run backup now | ACTION |
| AAM-CHK-02 | The daily check did not run | D20 check problem | A | amber | Run backup now | ACTION |
| AAM-CLK-02 | Backups are paused: AAM Backup cannot check the clock of the main server | D6 clock | A | grey, paused | - | INFO |
| AAM-CLK-03 | Backups are paused: the clock of the main server is wrong | D6 clock | A | grey, paused | - | CRITICAL |
| AAM-FY-01 | The final backup of the previous financial year did not succeed | D8 old year held | A | red for the old folder | Try for 7 more days / Accept and stop backing up this folder | CRITICAL |
| AAM-FY-04 | The folder of the previous financial year is empty at its final backup | D8 old year held (empty folder) | A | red for the old folder | same two buttons | CRITICAL |
| AAM-FY-03 | AAM Backup could not make the next financial-year folder | D21 FY folder cannot be made | A | same | - | WARNING |
| AAM-FY-05 | Financial-year folder missing or renamed | D21 FY folder missing or doubled | R | red | Stop backing up this folder | CRITICAL |
| AAM-FY-06 | Two folders for one financial year | D21 FY folder missing or doubled | R | red | Stop backing up this folder | CRITICAL |
| AAM-AUD-01 | The weekly check found differences | D20 check problem | A | amber | Verify now | ACTION |
| AAM-AUD-02 | The weekly check did not finish | D20 check problem | A | amber | Verify now | WARNING |
| AAM-LCK-01 | AAM Backup did not back up some files for 3 or more nights | D13 files not backed up | A | amber | Stop backing up this folder, where offered | CRITICAL |
| AAM-NAM-01 | Some file or folder names cannot be backed up | D13 files not backed up | A | amber | Stop backing up this folder, where offered | ACTION |
| AAM-RUN-01 | Backup reached its time limit | D22 backup not complete | A | amber | Run backup now | WARNING |
| AAM-RUN-02 | Some files could not be copied | D22 backup not complete | A | amber | Run backup now | WARNING |
| AAM-RUN-03 | AAM Backup skipped a financial year because of the time limit | D22 backup not complete | A | amber | Run backup now | WARNING |
| AAM-RUN-04 | The backup stopped before the end | D22 backup not complete (stopped) | A | red | Run backup now | ACTION |
| AAM-RUN-05 | The backup stopped before the end two times. AAM Backup did not start it again | D22 backup not complete (stopped) | A | red | Run backup now | CRITICAL |
| AAM-RUN-06 | Scheduled backup did not run | D5 server was off | A | amber | Run backup now | WARNING |
| AAM-RUN-07 | The first full backup is complete | D10 first copy complete | G | green | - | INFO |
| AAM-SYS-03 | Backup overdue | D23 backup overdue | R | red | Run backup now | CRITICAL |
| AAM-SYS-05 | The disk of the main server is almost full | D24 main server or program problem | R | red | - | ACTION |
| AAM-SYS-10 | AAM Backup restored its records from an earlier copy | D24 variant: records restored (banner) | A | same | - | WARNING |
| AAM-SYS-11 | The AAM Backup records are damaged and AAM Backup could not restore them | D25 backups stopped (also email only if the dashboard cannot start) | R | grey | - | CRITICAL |
| AAM-SYS-12 | The settings file is not valid: backups stopped | D25 backups stopped (also email only if the dashboard cannot start) | R | grey | - | CRITICAL |
| AAM-SYS-13 | AAM Backup had an unexpected error | D24 main server or program problem | R | red | - | ACTION |
| AAM-SYS-14 | AAM Backup cannot read the stored passwords | D24 main server or program problem | R | red | - | ACTION |
| AAM-SYS-15 | Watchdog cannot save its notes: no automatic restarts | D24 service problem (also E1) | A | same | - | ACTION |
| AAM-WEB-01 | The dashboard cannot start: its port is in use | email only (the dashboard cannot start) | - | - | - | ACTION |
| AAM-SVC-01 | AAM Backup stopped and could not be started again | D25 backups stopped (also E1) | R | grey | - | CRITICAL |
| AAM-SVC-02 | AAM Backup did not stop correctly and the watchdog ended it by force | D24 service problem (also E1) | A | same | - | WARNING |
| AAM-SVC-03 | Automatic restart paused (AAM Backup already restarted in the last 24 hours) | D24 service problem (also E1) | A | same | - | CRITICAL |
| AAM-SVC-04 | AAM Backup stopped responding and the watchdog restarted it | D24 service problem (also E1) | A | same | - | WARNING |
| AAM-TOOL-01 | The copy tool has a wrong version | D24 main server or program problem | R | red | Run backup now | ACTION |
| AAM-TOOL-02 | The copy tool made no progress and AAM Backup stopped it | D24 main server or program problem | R | red | Run backup now | ACTION |
| AAM-TOOL-03 | The copy tool is missing or cannot start | D24 main server or program problem | R | red | Run backup now | ACTION |
| AAM-TOOL-04 | AAM Backup cannot trust the result of the copy tool | D24 main server or program problem | R | red | Run backup now | ACTION |
| AAM-MAIL-01 | Gmail did not accept the app password | D14 email does not work | A | same | Send test email | no email |
| AAM-MAIL-02 | AAM Backup could not send an email | D14 email does not work | A | same | Send test email | no email |
| AAM-RPT-01 | No backups recorded in this period | RP2 report line | - | - | - | no email |

## 5. Order of work

1. Check D1 to D3 in Stitch.
2. D4 to D16, then D17 to D26 (variants of D1; one prompt each).
3. P1, P2, H1, H2. 4. S1, S2. 5. E1 to E3. 6. RP1 to RP3. 7. R1, L1 to L3, U1, U2.
8. Consistency pass, owner approval, `HANDOFF.md`, then push and pull request when the owner says.

## 6. To confirm with the owner

- D17 to D26 and L3 as extra screens (44 screens in all, instead of 33).
- The headline rules in section 3.
- The words in section 2.
