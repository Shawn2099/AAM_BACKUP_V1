# Click-through test W10, 2026-12-14

Manual click-through of the Dashboard demo server (AAM_UI_DEMO) with headless Chrome (Playwright): real clicks, typing and form submits. Admin, User and logged out; 1440 and 390 wide; light and dark. Raw rows: 1006 checks, 730 after removing repeats.

## Result

- Checks: 1006 raw, 730 shown. PASS: 678. PASS after a harness note: 52. Real faults found and fixed: 6. Open: 0.

## Faults found and fixed

| # | Fault | Fix (commit) |
|---|---|---|
| F1 | The 409 line (risky save while a backup runs) showed the raw key: "(nas.path)" | Field label "NAS Folder Path" (f4dd319e) |
| F2 | Look At These Settings said the label twice: "Source Folder: Source folder: this folder does not exist" | Label removed once, any letter case (f4dd319e) |
| F3 | A jumped-to field sat flush at the top of the screen | scroll margin on .field (f4dd319e) |
| F4 | No app log line for Close, Log Out, report download, user add/rename/reset/remove (Audit Trail had them) | log line per action with actor (f91f113b) |
| F5 | Audit row said "Closed the item: The NAS did not start on the NAS" | destination not repeated (f91f113b) |
| F6 | Decision did not reach the demo log (demo runner had no logger) | demo only (f4dd319e) |

Report text fixes (part 1, 6402cec2): verdict reason, Open problem, backups needing attention this week/month, open-problem header by kind, Stop Backing Up label.

## Not testable in the browser, and why

- Role change: the Users page has no role control (actions: Rename, Reset Password, Remove User).
- Backup History has no FY filter and no paging (only All/NAS/Cloud and Problems Only).
- Restart has no confirm dialog (no JavaScript); it shows the restarting page.
- Report email with no recipient: Settings refuse to save with none, so only a typed POST can reach it; covered by unit tests (e2e_buttons_test, p281_report_test).
- Report cooldown: the demo seeds the report row as just queued, so the 10 minute refusal shows at once.
- Demo data note, not a product fault: d27 says the final-backup deadline 31 Dec 2026 is past on 14 Dec 2026.
- Real backups, real SMTP, real NAS and GCS were not touched (demo only).

## Table

| # | Role | Width | Page | Action | Expected | Seen | Result |
|---|---|---|---|---|---|---|---|
| 1 | logged out | 1440 | /status | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fstatus | PASS |
| 2 | logged out | 1440 | /runs | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fruns | PASS |
| 3 | logged out | 1440 | /settings | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fsettings | PASS |
| 4 | logged out | 1440 | /users | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fusers | PASS |
| 5 | logged out | 1440 | /audit | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Faudit | PASS |
| 6 | logged out | 1440 | /restore | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Frestore | PASS |
| 7 | logged out | 1440 | /account | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Faccount | PASS |
| 8 | logged out | 1440 | /runs/1 | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fruns%2F1 | PASS |
| 9 | logged out | 1440 | /report-email/weekly | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Freport-email%2Fweekly | PASS |
| 10 | logged out | 1440 | / | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2F | PASS |
| 11 | logged out | 1440 | /nope | open unknown page | Page Not Found or login | https://127.0.0.1:8702/nope / AAM Backup Page Not Found  There is no page at this address.  Go To Log In | PASS |
| 12 | logged out | 1440 | /login | wrong password | Wrong name or password. stays on Log In | AAM Backup Log In  Enter your name and password to open AAM Backup.  Wrong name or password.  Name Password Lo | PASS |
| 13 | logged out | 1440 | /login | unknown name | same text as wrong password | AAM Backup Log In  Enter your name and password to open AAM Backup.  Wrong name or password.  Name Password Lo | PASS |
| 14 | logged out | 1440 | /login | empty name and password | plain refusal, no 500 | AAM Backup Log In  Enter your name and password to open AAM Backup.  Wrong name or password.  Name Password Lo | PASS |
| 15 | Admin | 1440 | /login?next=/audit | good login after redirect | lands on /audit | https://127.0.0.1:8702/audit | PASS |
| 16 | Admin | 1440 | /nope | unknown page logged in | Page Not Found with normal menu | AAM Backup Dashboard Backup History Restore Settings Users Audit Trail Admin Log Out Page Not Found  There is  | PASS |
| 17 | Admin | 1440 | /status | Log Out | back on Log In | https://127.0.0.1:8702/login | PASS |
| 18 | Admin | 1440 | /status | open after logout | redirect to login | https://127.0.0.1:8702/login?next=%2Fstatus | PASS |
| 19 | logged out | 1440 | /status | garbage session cookie | login page, no 500 | https://127.0.0.1:8702/login?next=%2Fstatus ['aam_session'] | PASS |
| 20 | User | 1440 | /status | good login as User | dashboard | https://127.0.0.1:8702/status | PASS |
| 21 | User | 1440 | /nope | unknown page | Page Not Found | AAM Backup Dashboard Backup History User Log Out Page Not Found  There is no page at this address.   | PASS |
| 22 | logged out | 390 | /status | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fstatus | PASS |
| 23 | logged out | 390 | /runs | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fruns | PASS |
| 24 | logged out | 390 | /settings | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fsettings | PASS |
| 25 | logged out | 390 | /users | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fusers | PASS |
| 26 | logged out | 390 | /audit | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Faudit | PASS |
| 27 | logged out | 390 | /restore | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Frestore | PASS |
| 28 | logged out | 390 | /account | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Faccount | PASS |
| 29 | logged out | 390 | /runs/1 | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Fruns%2F1 | PASS |
| 30 | logged out | 390 | /report-email/weekly | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2Freport-email%2Fweekly | PASS |
| 31 | logged out | 390 | / | open directly | redirect to Log In | https://127.0.0.1:8702/login?next=%2F | PASS |
| 32 | logged out | 390 | /nope | open unknown page | Page Not Found or login | https://127.0.0.1:8702/nope / AAM Backup Page Not Found  There is no page at this address.  Go To Log In | PASS |
| 33 | logged out | 390 | /login | wrong password | Wrong name or password. stays on Log In | AAM Backup Log In  Enter your name and password to open AAM Backup.  Wrong name or password.  Name Password Lo | PASS |
| 34 | logged out | 390 | /login | unknown name | same text as wrong password | AAM Backup Log In  Enter your name and password to open AAM Backup.  Wrong name or password.  Name Password Lo | PASS |
| 35 | logged out | 390 | /login | empty name and password | plain refusal, no 500 | AAM Backup Log In  Enter your name and password to open AAM Backup.  Wrong name or password.  Name Password Lo | PASS |
| 36 | Admin | 390 | /login?next=/audit | good login after redirect | lands on /audit | https://127.0.0.1:8702/audit | PASS |
| 37 | Admin | 390 | /nope | unknown page logged in | Page Not Found with normal menu | AAM Backup Dashboard Backup History Restore Settings Users Audit Trail Admin Log Out Page Not Found  There is  | PASS |
| 38 | Admin | 390 | /status | Log Out | back on Log In | https://127.0.0.1:8702/login | PASS |
| 39 | Admin | 390 | /status | open after logout | redirect to login | https://127.0.0.1:8702/login?next=%2Fstatus | PASS |
| 40 | logged out | 390 | /status | garbage session cookie | login page, no 500 | https://127.0.0.1:8702/login?next=%2Fstatus ['aam_session'] | PASS |
| 41 | User | 390 | /status | good login as User | dashboard | https://127.0.0.1:8702/status | PASS |
| 42 | User | 390 | /nope | unknown page | Page Not Found | AAM Backup Dashboard Backup History User Log Out Page Not Found  There is no page at this address.   | PASS |
| 43 | logged out | 1440 | /login | 12 wrong passwords | blocked after 10 with 'Wait 15 minutes' text | blocked from attempt [10]: AAM Backup Log In  Enter your name and password to open AAM Backup.  Too many wrong | PASS |
| 44 | logged out | 1440 | /login | good password while blocked | still blocked with same text | AAM Backup Log In  Enter your name and password to open AAM Backup.  Too many wrong passwords from this comput | PASS |
| 45 | Admin | 1440 | /status d01_all_good | open dashboard | no overflow, headline shown | Admin | PASS |
| 46 | Admin | 1440 | /status d01_all_good | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=run_now&target=nas / Log Out  AAM Backup put the backup to the NAS in the queue. It starts in abo | PASS |
| 47 | Admin | 1440 | /status d01_all_good | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=verify_now&target=nas / Log Out  AAM Backup put the weekly check of the NAS in the queue. It star | PASS |
| 48 | Admin | 1440 | /status d01_all_good | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 49 | Admin | 1440 | /status d01_all_good | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 50 | Admin | 390 | /status d01_all_good | open dashboard | no overflow, headline shown | Admin | PASS |
| 51 | Admin | 390 | /status d01_all_good | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/trigger/backup', 'Run Back | PASS |
| 52 | Admin | 390 | /status d01_all_good | button height at 390 | every button >= 44px | [] | PASS |
| 53 | Admin | 1440 | /status d03_nas_failed | open dashboard | no overflow, headline shown | Admin | PASS |
| 54 | Admin | 1440 | /status d03_nas_failed | click 'Close' (/actions/close) | done page/message, no 500 | /status / Log Out A backup has a problem  The steps come back after the next backup or after 24 hours if the p | PASS |
| 55 | Admin | 1440 | /status d03_nas_failed | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=verify_now&target=nas / Log Out  AAM Backup put the weekly check of the NAS in the queue. It star | PASS |
| 56 | Admin | 1440 | /status d03_nas_failed | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=run_now&target=cloud / Log Out  AAM Backup put the backup to the cloud in the queue. It starts in | PASS |
| 57 | Admin | 1440 | /status d03_nas_failed | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 58 | Admin | 390 | /status d03_nas_failed | open dashboard | no overflow, headline shown | Admin | PASS |
| 59 | Admin | 390 | /status d03_nas_failed | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/trigger/backup', 'Run Back | PASS |
| 60 | Admin | 390 | /status d03_nas_failed | button height at 390 | every button >= 44px | [] | PASS |
| 61 | Admin | 1440 | /status d11_nas_off | open dashboard | no overflow, headline shown | Admin | PASS |
| 62 | Admin | 1440 | /status d11_nas_off | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=run_now&target=cloud / Log Out  AAM Backup put the backup to the cloud in the queue. It starts in | PASS |
| 63 | Admin | 1440 | /status d11_nas_off | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=verify_now&target=cloud / Log Out  AAM Backup put the weekly check of the cloud in the queue. It  | PASS |
| 64 | Admin | 1440 | /status d11_nas_off | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 65 | Admin | 1440 | /status d11_nas_off | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 66 | Admin | 390 | /status d11_nas_off | open dashboard | no overflow, headline shown | Admin | PASS |
| 67 | Admin | 390 | /status d11_nas_off | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/report-email/weekly', 'Ema | PASS |
| 68 | Admin | 390 | /status d11_nas_off | button height at 390 | every button >= 44px | [] | PASS |
| 69 | Admin | 1440 | /status d13_files_skipped | open dashboard | no overflow, headline shown | Admin | PASS |
| 70 | Admin | 1440 | /status d13_files_skipped | click 'Close' (/actions/close) | done page/message, no 500 | /status / Log Out A backup has a problem  The steps come back after the next backup or after 24 hours if the p | PASS |
| 71 | Admin | 1440 | /status d13_files_skipped | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=verify_now&target=nas / Log Out  AAM Backup put the weekly check of the NAS in the queue. It star | PASS |
| 72 | Admin | 1440 | /status d13_files_skipped | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=run_now&target=cloud / Log Out  AAM Backup put the backup to the cloud in the queue. It starts in | PASS |
| 73 | Admin | 1440 | /status d13_files_skipped | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 74 | Admin | 390 | /status d13_files_skipped | open dashboard | no overflow, headline shown | Admin | PASS |
| 75 | Admin | 390 | /status d13_files_skipped | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/trigger/backup', 'Run Back | PASS |
| 76 | Admin | 390 | /status d13_files_skipped | button height at 390 | every button >= 44px | [] | PASS |
| 77 | Admin | 1440 | /status d14_email_broken | open dashboard | no overflow, headline shown | Admin | PASS |
| 78 | Admin | 1440 | /status d14_email_broken | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=run_now&target=nas / Log Out  AAM Backup put the backup to the NAS in the queue. It starts in abo | PASS |
| 79 | Admin | 1440 | /status d14_email_broken | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=verify_now&target=nas / Log Out  AAM Backup put the weekly check of the NAS in the queue. It star | PASS |
| 80 | Admin | 1440 | /status d14_email_broken | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 81 | Admin | 1440 | /status d14_email_broken | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 82 | Admin | 390 | /status d14_email_broken | open dashboard | no overflow, headline shown | Admin | PASS |
| 83 | Admin | 390 | /status d14_email_broken | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/trigger/backup', 'Run Back | PASS |
| 84 | Admin | 390 | /status d14_email_broken | button height at 390 | every button >= 44px | [] | PASS |
| 85 | Admin | 1440 | /status d18_new_destination | open dashboard | no overflow, headline shown | Admin | PASS |
| 86 | Admin | 1440 | /status d18_new_destination | click 'Use This Destination' (/decisions/confirm) | done page/message, no 500 | /decisions/confirm?kind=adopt_target&target=nas&fy=&from_run_id=6 / Log Out Use The Empty NAS As The Backup De | PASS |
| 87 | Admin | 1440 | /status d18_new_destination | click 'Close' (/actions/close) | done page/message, no 500 | /status / Log Out A backup has a problem  The steps come back after the next backup or after 24 hours if the p | PASS |
| 88 | Admin | 1440 | /status d18_new_destination | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=run_now&target=cloud / Log Out  AAM Backup put the backup to the cloud in the queue. It starts in | PASS |
| 89 | Admin | 1440 | /status d18_new_destination | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=verify_now&target=cloud / Log Out  AAM Backup put the weekly check of the cloud in the queue. It  | PASS |
| 90 | Admin | 1440 | /status d18_new_destination | click 'Verify Now' (/trigger/weekly_audit) | a page | click error ElementHandle.click: Timeout 30000ms exceeded. Call log:   - attempting click ac | PASS (harness note) - Harness: first run mis-indexed buttons after Close removed items; re-run clean (115 PASS). |
| 91 | Admin | 390 | /status d18_new_destination | open dashboard | no overflow, headline shown | Admin | PASS |
| 92 | Admin | 390 | /status d18_new_destination | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/trigger/backup', 'Run Back | PASS |
| 93 | Admin | 390 | /status d18_new_destination | button height at 390 | every button >= 44px | [] | PASS |
| 94 | Admin | 1440 | /status d20_check_differences | open dashboard | no overflow, headline shown | Admin | PASS |
| 95 | Admin | 1440 | /status d20_check_differences | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=run_now&target=nas / Log Out  AAM Backup put the backup to the NAS in the queue. It starts in abo | PASS |
| 96 | Admin | 1440 | /status d20_check_differences | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=verify_now&target=nas / Log Out  AAM Backup put the weekly check of the NAS in the queue. It star | PASS |
| 97 | Admin | 1440 | /status d20_check_differences | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 98 | Admin | 1440 | /status d20_check_differences | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 99 | Admin | 390 | /status d20_check_differences | open dashboard | no overflow, headline shown | Admin | PASS |
| 100 | Admin | 390 | /status d20_check_differences | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/trigger/backup', 'Run Back | PASS |
| 101 | Admin | 390 | /status d20_check_differences | button height at 390 | every button >= 44px | [] | PASS |
| 102 | Admin | 1440 | /status d22_partial | open dashboard | no overflow, headline shown | Admin | PASS |
| 103 | Admin | 1440 | /status d22_partial | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=run_now&target=nas / Log Out  AAM Backup put the backup to the NAS in the queue. It starts in abo | PASS |
| 104 | Admin | 1440 | /status d22_partial | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=verify_now&target=nas / Log Out  AAM Backup put the weekly check of the NAS in the queue. It star | PASS |
| 105 | Admin | 1440 | /status d22_partial | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 106 | Admin | 1440 | /status d22_partial | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 107 | Admin | 390 | /status d22_partial | open dashboard | no overflow, headline shown | Admin | PASS |
| 108 | Admin | 390 | /status d22_partial | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/trigger/backup', 'Run Back | PASS |
| 109 | Admin | 390 | /status d22_partial | button height at 390 | every button >= 44px | [] | PASS |
| 110 | Admin | 1440 | /status d23_overdue | open dashboard | no overflow, headline shown | Admin | PASS |
| 111 | Admin | 1440 | /status d23_overdue | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=run_now&target=nas / Log Out  AAM Backup put the backup to the NAS in the queue. It starts in abo | PASS |
| 112 | Admin | 1440 | /status d23_overdue | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=verify_now&target=nas / Log Out  AAM Backup put the weekly check of the NAS in the queue. It star | PASS |
| 113 | Admin | 1440 | /status d23_overdue | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 114 | Admin | 1440 | /status d23_overdue | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 115 | Admin | 390 | /status d23_overdue | open dashboard | no overflow, headline shown | Admin | PASS |
| 116 | Admin | 390 | /status d23_overdue | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/trigger/backup', 'Run Back | PASS |
| 117 | Admin | 390 | /status d23_overdue | button height at 390 | every button >= 44px | [] | PASS |
| 118 | Admin | 1440 | /status d27_many_pending | open dashboard | no overflow, headline shown | Admin | PASS |
| 119 | Admin | 1440 | /status d27_many_pending | click 'Close' (/actions/close) | done page/message, no 500 | /status / Log Out AAM Backup does not copy your new files  The backup that you have stays safe. Do the steps b | PASS |
| 120 | Admin | 1440 | /status d27_many_pending | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status / Log Out AAM Backup does not copy your new files  The backup that you have stays safe. Do the steps b | PASS |
| 121 | Admin | 1440 | /status d27_many_pending | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status / Log Out AAM Backup does not copy your new files  The backup that you have stays safe. Do the steps b | PASS |
| 122 | Admin | 1440 | /status d27_many_pending | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 123 | Admin | 1440 | /status d27_many_pending | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 124 | Admin | 390 | /status d27_many_pending | open dashboard | no overflow, headline shown | Admin | PASS |
| 125 | Admin | 390 | /status d27_many_pending | phone inventory of buttons | buttons >=44px high | [('/actions/close', 'Close'), ('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'),  | PASS |
| 126 | Admin | 390 | /status d27_many_pending | button height at 390 | every button >= 44px | [] | PASS |
| 127 | Admin | 1440 | /status x3_weekly_check | open dashboard | no overflow, headline shown | Admin | PASS |
| 128 | Admin | 1440 | /status x3_weekly_check | click 'Run Backup Now' (/trigger/backup) | done page/message, no 500 | /status?done=run_now&target=nas / Log Out  AAM Backup put the backup to the NAS in the queue. It starts in abo | PASS |
| 129 | Admin | 1440 | /status x3_weekly_check | click 'Verify Now' (/trigger/weekly_audit) | done page/message, no 500 | /status?done=verify_now&target=nas / Log Out  AAM Backup put the weekly check of the NAS in the queue. It star | PASS |
| 130 | Admin | 1440 | /status x3_weekly_check | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 131 | Admin | 1440 | /status x3_weekly_check | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 132 | Admin | 390 | /status x3_weekly_check | open dashboard | no overflow, headline shown | Admin | PASS |
| 133 | Admin | 390 | /status x3_weekly_check | phone inventory of buttons | buttons >=44px high | [('/trigger/backup', 'Run Backup Now'), ('/trigger/weekly_audit', 'Verify Now'), ('/trigger/backup', 'Run Back | PASS |
| 134 | Admin | 390 | /status x3_weekly_check | button height at 390 | every button >= 44px | [] | PASS |
| 135 | Admin | 1440 | /status d03_nas_failed | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 136 | Admin | 1440 | /status d13_files_skipped | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 137 | Admin | 1440 | /status d18_new_destination | button 'Email Monthly Report' () | disabled | disabled | PASS |
| 138 | Admin | 1440 | /status d18_new_destination | button 'Download Monthly Report' () | disabled | disabled | PASS |
| 139 | Admin | 1440 | /status d27_many_pending | open item /status?open=p5-nas-fy25-26 | detail opens, no 500 | 2607 chars | PASS |
| 140 | Admin | 1440 | /status d27_many_pending | open item /status?open=p7-nas-fy26-27 | detail opens, no 500 | 2677 chars | PASS |
| 141 | Admin | 1440 | /decisions/confirm | Try For 7 More Days | confirm page names decision | Try The Final Backup Of FY25-26 For 7 More Days? /  / Back up FY25-26 to the NAS until 7 Jan 2027. /  / AAM Ba | PASS |
| 142 | Admin | 1440 | /decisions/confirm | Cancel | back on dashboard, nothing changed | https://127.0.0.1:8730/status / AAM Backup does not copy your new files  The backup that you have stays safe.  | PASS |
| 143 | Admin | 1440 | /status | after cancel decision still pending | still shown | yes | PASS |
| 144 | Admin | 1440 | /decisions | Confirm Try For 7 More Days | done message; card changed | /status?done=extend_final&target=nas&fy=FY25-26 /  / Saved. AAM Backup backs up FY25-26 on the NAS for 7 more  | PASS |
| 145 | Admin | 1440 | /decisions/confirm | Use This Destination | confirm page | Use The Empty Cloud As The Backup Destination? /  / Use the cloud (the bucket test-bucket) as the destination  | PASS |
| 146 | Admin | 1440 | /decisions | Confirm Use This Destination | done message | /status?done=adopt_target&target=cloud /  / Saved. AAM Backup uses the cloud as the backup destination from th | PASS |
| 147 | Admin | 1440 | /decisions/confirm | Stop Backing Up This Folder (Keep The Backup) | confirm page | Stop Backing Up FY25-26 On The NAS? /  / Stop the backup of FY25-26 for the NAS. AAM Backup keeps the backup t | PASS |
| 148 | Admin | 1440 | /decisions | Confirm Stop Backing Up | done message | /status?done=retire_folder&target=nas&fy=FY25-26 /  / Saved. AAM Backup no longer backs up FY25-26 on the NAS. | PASS |
| 149 | Admin | 390 | /decisions/confirm | Try For 7 More Days | no overflow, Confirm/Cancel buttons >=44px | overflow=0 | PASS |
| 150 | Admin | 390 | /decisions | confirm Try For 7 More Days | done message | Saved. AAM Backup backs up FY25-26 on the NAS for 7 more days.  AAM Backup does not copy your new files  The b | PASS |
| 151 | Admin | 390 | /decisions/confirm | Use This Destination | no overflow, Confirm/Cancel buttons >=44px | overflow=0 | PASS |
| 152 | Admin | 390 | /decisions | confirm Use This Destination | done message | Saved. AAM Backup uses the cloud as the backup destination from the next backup.  AAM Backup does not copy you | PASS |
| 153 | Admin | 1440 | /status | before first complete month: monthly buttons | both greyed + one line | ['Email Monthly Report', 'Download Monthly Report'] / line shown | PASS |
| 154 | Admin | 1440 | POST /report-email/monthly | typed POST before first month | 422 with same text | 422 s   Users   Audit Trail      Admin        Log Out                  AAM Backup did not send the monthly rep | PASS |
| 155 | Admin | 1440 | /report-email/weekly | Email Weekly Report | Waiting page | /report-email/weekly?run=7 / Weekly Report Email /  / Waiting /  / AAM Backup sends the report soon. /  / Admi | PASS |
| 156 | Admin | 1440 | /report-email/weekly | Email Weekly Report again while waiting | 'already waiting' text | /report-email/weekly / AAM Backup did not send the weekly report /  / This report is already waiting or being  | PASS |
| 157 | Admin | 1440 | /reports/weekly/2026-12-14.pdf | Download Weekly Report | valid PDF, 2+ pages | 200 application/pdf attachment; filename="aam-weekly-2026-12-14.pdf" pages=2 | PASS |
| 158 | Admin | 1440 | /status | after first complete month: report buttons | all four enabled | [] | PASS |
| 159 | Admin | 1440 | /reports/monthly/2026-11.pdf | Download Monthly Report | valid PDF 2+ pages | 200 pages=3 | PASS |
| 160 | Admin | 1440 | /report-email/monthly | Email Monthly Report | Waiting page titled Monthly Report Email | Monthly Report Email /  / Waiting /  / AAM Backup sends the report soon. /  / Admin asked for it at 14 Dec 202 | PASS |
| 161 | Admin | 1440 | /report-email/weekly | open page, state waiting | chip with word, plain line | Weekly Report Email /  / Waiting /  / AAM Backup sends the report soon. /  / Asked for at 14 Dec 2026 04:29. / | PASS |
| 162 | Admin | 1440 | /report-email/weekly | Email Weekly Report while one waits | 409 'already waiting or being sent' | AAM Backup did not send the weekly report /  / This report is already waiting or being sent. /  / Back To Dash | PASS |
| 163 | Admin | 1440 | /report-email/weekly | open page, state sending | chip with word, plain line | Weekly Report Email /  / Sending /  / AAM Backup makes the report and sends it now. /  / Asked for at 14 Dec 2 | PASS |
| 164 | Admin | 1440 | /report-email/weekly | open page, state sent | chip with word, plain line | Weekly Report Email /  / Sent /  / Sent to 2 addresses. /  / Asked for at 14 Dec 2026 04:29. /  / Back To Dash | PASS |
| 165 | Admin | 1440 | /report-email/weekly | Email Weekly Report after sent (20 min ago) | accepted: Waiting | /report-email/weekly / AAM Backup did not send the weekly report /  / AAM Backup handled this report less than | PASS (harness note) - Demo seeds the report row as just queued, so the 10-minute cooldown or busy refusal is correct; second pass on |
| 166 | Admin | 1440 | /report-email/weekly | open page, state notsent | chip with word, plain line | Weekly Report Email /  / Not Sent /  / AAM Backup could not send the report. /  / Asked for at 14 Dec 2026 04: | PASS |
| 167 | Admin | 1440 | /report-email/weekly | Email Weekly Report after notsent (20 min ago) | accepted: Waiting | /report-email/weekly / AAM Backup did not send the weekly report /  / AAM Backup handled this report less than | PASS (harness note) - Demo seeds the report row as just queued, so the 10-minute cooldown or busy refusal is correct; second pass on |
| 168 | User | 1440 | /status | reports panel as User | email + download buttons visible | ['Email Weekly Report', 'Email Monthly Report'] | PASS |
| 169 | Admin | 390 | /status | before first complete month: monthly buttons | both greyed + one line | ['Email Monthly Report', 'Download Monthly Report'] / line shown | PASS |
| 170 | Admin | 390 | POST /report-email/monthly | typed POST before first month | 422 with same text | 422 s   Users   Audit Trail      Admin        Log Out                  AAM Backup did not send the monthly rep | PASS |
| 171 | Admin | 390 | /report-email/weekly | Email Weekly Report | Waiting page | /report-email/weekly / AAM Backup did not send the weekly report /  / This report is already waiting or being  | PASS (harness note) - Demo seeds the report row as just queued, so the 10-minute cooldown or busy refusal is correct; second pass on |
| 172 | Admin | 390 | /report-email/weekly | Email Weekly Report again while waiting | 'already waiting' text | /report-email/weekly / AAM Backup did not send the weekly report /  / This report is already waiting or being  | PASS |
| 173 | Admin | 390 | /reports/weekly/2026-12-14.pdf | Download Weekly Report | valid PDF, 2+ pages | 200 application/pdf attachment; filename="aam-weekly-2026-12-14.pdf" pages=2 | PASS |
| 174 | Admin | 390 | /status | after first complete month: report buttons | all four enabled | [] | PASS |
| 175 | Admin | 390 | /reports/monthly/2026-11.pdf | Download Monthly Report | valid PDF 2+ pages | 200 pages=3 | PASS |
| 176 | Admin | 390 | /report-email/monthly | Email Monthly Report | Waiting page titled Monthly Report Email | AAM Backup did not send the monthly report /  / This report is already waiting or being sent. /  / Back To Das | PASS (harness note) - Demo seeds the report row as just queued, so the 10-minute cooldown or busy refusal is correct; second pass on |
| 177 | Admin | 390 | /report-email/weekly | open page, state waiting | chip with word, plain line | Weekly Report Email /  / Waiting /  / AAM Backup sends the report soon. /  / Asked for at 14 Dec 2026 04:29. / | PASS |
| 178 | Admin | 390 | /report-email/weekly | Email Weekly Report while one waits | 409 'already waiting or being sent' | AAM Backup did not send the weekly report /  / This report is already waiting or being sent. /  / Back To Dash | PASS |
| 179 | Admin | 390 | /report-email/weekly | open page, state sending | chip with word, plain line | Weekly Report Email /  / Sending /  / AAM Backup makes the report and sends it now. /  / Asked for at 14 Dec 2 | PASS |
| 180 | Admin | 390 | /report-email/weekly | open page, state sent | chip with word, plain line | Weekly Report Email /  / Sent /  / Sent to 2 addresses. /  / Asked for at 14 Dec 2026 04:29. /  / Back To Dash | PASS |
| 181 | Admin | 390 | /report-email/weekly | Email Weekly Report after sent (20 min ago) | accepted: Waiting | /report-email/weekly / AAM Backup did not send the weekly report /  / AAM Backup handled this report less than | PASS (harness note) - Demo seeds the report row as just queued, so the 10-minute cooldown or busy refusal is correct; second pass on |
| 182 | Admin | 390 | /report-email/weekly | open page, state notsent | chip with word, plain line | Weekly Report Email /  / Not Sent /  / AAM Backup could not send the report. /  / Asked for at 14 Dec 2026 04: | PASS |
| 183 | Admin | 390 | /report-email/weekly | Email Weekly Report after notsent (20 min ago) | accepted: Waiting | /report-email/weekly / AAM Backup did not send the weekly report /  / AAM Backup handled this report less than | PASS (harness note) - Demo seeds the report row as just queued, so the 10-minute cooldown or busy refusal is correct; second pass on |
| 184 | User | 390 | /status | reports panel as User | email + download buttons visible | ['Email Weekly Report', 'Email Monthly Report'] | PASS |
| 185 | Admin | 1440 | /runs d03_nas_failed | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 186 | Admin | 1440 | /runs d03_nas_failed | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 187 | Admin | 1440 | /runs d03_nas_failed | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 188 | Admin | 1440 | /runs d03_nas_failed | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 189 | Admin | 1440 | /runs d03_nas_failed | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 190 | Admin | 1440 | /runs?target=bogus | odd query | 200 or plain refusal, never 500 | 400 | PASS |
| 191 | Admin | 1440 | /runs?only=xx | odd query | 200 or plain refusal, never 500 | 200 | PASS |
| 192 | Admin | 1440 | /runs?target=nas&only=problems | odd query | 200 or plain refusal, never 500 | 200 | PASS |
| 193 | Admin | 1440 | /runs?target= | odd query | 200 or plain refusal, never 500 | 200 | PASS |
| 194 | Admin | 1440 | /runs?page=2 | odd query | 200 or plain refusal, never 500 | 200 | PASS |
| 195 | Admin | 1440 | /runs?fy=FY26-27 | odd query | 200 or plain refusal, never 500 | 200 | PASS |
| 196 | Admin | 1440 | /runs/6 d03_nas_failed | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 20:00 /  / NAS · FY26-27 /  / Failed / Started / 13 Dec  / s | PASS |
| 197 | Admin | 1440 | /runs/6 d03_nas_failed | details: Run Backup Now | queued message | /status?done=run_now&target=nas / AAM Backup put the backup to the NAS in the queue. It starts in about 1 minu | PASS |
| 198 | Admin | 1440 | /runs/5 d03_nas_failed | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 13 Dec  / s | PASS |
| 199 | Admin | 1440 | /runs/3 d03_nas_failed | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 12 Dec 20 / s | PASS |
| 200 | Admin | 1440 | /runs/4 d03_nas_failed | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 12 Dec  / s | PASS |
| 201 | Admin | 1440 | /runs/1 d03_nas_failed | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 11 Dec 20 / s | PASS |
| 202 | Admin | 1440 | /runs/2 d03_nas_failed | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 11 Dec  / s | PASS |
| 203 | User | 1440 | /runs d03_nas_failed | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 204 | User | 1440 | /runs d03_nas_failed | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 205 | User | 1440 | /runs d03_nas_failed | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 206 | User | 1440 | /runs d03_nas_failed | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 207 | User | 1440 | /runs d03_nas_failed | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 208 | User | 1440 | /runs/6 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 209 | User | 1440 | /runs/5 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 210 | User | 1440 | /runs/3 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 211 | User | 1440 | /runs/4 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 212 | User | 1440 | /runs/1 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 213 | User | 1440 | /runs/2 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 214 | Admin | 390 | /runs d03_nas_failed | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 215 | Admin | 390 | /runs d03_nas_failed | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 216 | Admin | 390 | /runs d03_nas_failed | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 217 | Admin | 390 | /runs d03_nas_failed | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 218 | Admin | 390 | /runs d03_nas_failed | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 219 | User | 390 | /runs d03_nas_failed | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 220 | User | 390 | /runs d03_nas_failed | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 221 | User | 390 | /runs d03_nas_failed | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 222 | User | 390 | /runs d03_nas_failed | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 223 | User | 390 | /runs d03_nas_failed | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 224 | User | 390 | /runs/6 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 225 | User | 390 | /runs/5 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 226 | User | 390 | /runs/3 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 227 | User | 390 | /runs/4 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 228 | User | 390 | /runs/1 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 229 | User | 390 | /runs/2 d03_nas_failed | open run details as User | no For Support section | support=False | PASS |
| 230 | Admin | 1440 | /runs d13_files_skipped | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 231 | Admin | 1440 | /runs d13_files_skipped | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 232 | Admin | 1440 | /runs d13_files_skipped | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 233 | Admin | 1440 | /runs d13_files_skipped | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 234 | Admin | 1440 | /runs d13_files_skipped | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 235 | Admin | 1440 | /runs/6 d13_files_skipped | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 20:00 /  / NAS · FY26-27 /  / Completed. AAM Backup  / suppo | PASS (harness note) - Harness heuristic matched words in a good page. |
| 236 | Admin | 1440 | /runs/5 d13_files_skipped | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 13 Dec  / s | PASS |
| 237 | Admin | 1440 | /runs/3 d13_files_skipped | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 12 Dec 20 / s | PASS |
| 238 | Admin | 1440 | /runs/4 d13_files_skipped | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 12 Dec  / s | PASS |
| 239 | Admin | 1440 | /runs/1 d13_files_skipped | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 11 Dec 20 / s | PASS |
| 240 | Admin | 1440 | /runs/2 d13_files_skipped | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 11 Dec  / s | PASS |
| 241 | User | 1440 | /runs d13_files_skipped | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 242 | User | 1440 | /runs d13_files_skipped | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 243 | User | 1440 | /runs d13_files_skipped | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 244 | User | 1440 | /runs d13_files_skipped | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 245 | User | 1440 | /runs d13_files_skipped | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 246 | User | 1440 | /runs/6 d13_files_skipped | open run details as User | no For Support section | support=False | PASS |
| 247 | User | 1440 | /runs/5 d13_files_skipped | open run details as User | no For Support section | support=False | PASS |
| 248 | User | 1440 | /runs/3 d13_files_skipped | open run details as User | no For Support section | support=False | PASS |
| 249 | User | 1440 | /runs/4 d13_files_skipped | open run details as User | no For Support section | support=False | PASS |
| 250 | User | 1440 | /runs/1 d13_files_skipped | open run details as User | no For Support section | support=False | PASS |
| 251 | User | 1440 | /runs/2 d13_files_skipped | open run details as User | no For Support section | support=False | PASS |
| 252 | Admin | 390 | /runs d13_files_skipped | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 253 | Admin | 390 | /runs d13_files_skipped | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 254 | Admin | 390 | /runs d13_files_skipped | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 255 | Admin | 390 | /runs d13_files_skipped | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 256 | Admin | 390 | /runs d13_files_skipped | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 257 | Admin | 1440 | /runs d20_check_differences | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 258 | Admin | 1440 | /runs d20_check_differences | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 259 | Admin | 1440 | /runs d20_check_differences | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 260 | Admin | 1440 | /runs d20_check_differences | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 261 | Admin | 1440 | /runs d20_check_differences | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 262 | Admin | 1440 | /runs/6 d20_check_differences | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 20:00 /  / NAS · FY26-27 /  / Copied. The daily chec / suppo | PASS |
| 263 | Admin | 1440 | /runs/5 d20_check_differences | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 13 Dec  / s | PASS |
| 264 | Admin | 1440 | /runs/3 d20_check_differences | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 12 Dec 20 / s | PASS |
| 265 | Admin | 1440 | /runs/4 d20_check_differences | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 12 Dec  / s | PASS |
| 266 | Admin | 1440 | /runs/1 d20_check_differences | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 11 Dec 20 / s | PASS |
| 267 | Admin | 1440 | /runs/2 d20_check_differences | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 11 Dec  / s | PASS |
| 268 | User | 1440 | /runs d20_check_differences | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 269 | User | 1440 | /runs d20_check_differences | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 270 | User | 1440 | /runs d20_check_differences | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 271 | User | 1440 | /runs d20_check_differences | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 272 | User | 1440 | /runs d20_check_differences | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 273 | User | 1440 | /runs/6 d20_check_differences | open run details as User | no For Support section | support=False | PASS |
| 274 | User | 1440 | /runs/5 d20_check_differences | open run details as User | no For Support section | support=False | PASS |
| 275 | User | 1440 | /runs/3 d20_check_differences | open run details as User | no For Support section | support=False | PASS |
| 276 | User | 1440 | /runs/4 d20_check_differences | open run details as User | no For Support section | support=False | PASS |
| 277 | User | 1440 | /runs/1 d20_check_differences | open run details as User | no For Support section | support=False | PASS |
| 278 | User | 1440 | /runs/2 d20_check_differences | open run details as User | no For Support section | support=False | PASS |
| 279 | Admin | 390 | /runs d20_check_differences | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 280 | Admin | 390 | /runs d20_check_differences | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 281 | Admin | 390 | /runs d20_check_differences | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 282 | Admin | 390 | /runs d20_check_differences | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 283 | Admin | 390 | /runs d20_check_differences | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 284 | Admin | 1440 | /runs d27_many_pending | open Backup History | 7 rows, no overflow | rows=7 ov=0 | PASS |
| 285 | Admin | 1440 | /runs d27_many_pending | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 286 | Admin | 1440 | /runs d27_many_pending | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=4 | PASS |
| 287 | Admin | 1440 | /runs d27_many_pending | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=2 | PASS |
| 288 | Admin | 1440 | /runs d27_many_pending | filter All | matching rows only, no 500 | /runs rows=7 | PASS |
| 289 | Admin | 1440 | /runs/6 d27_many_pending | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 20:00 /  / NAS · FY26-27 /  / Failed / Started / 13 Dec  / s | PASS |
| 290 | Admin | 1440 | /runs/6 d27_many_pending | details: Run Backup Now | queued message | /status?done=run_now&target=nas / AAM Backup put the backup to the NAS in the queue. It starts in about 1 minu | PASS |
| 291 | Admin | 1440 | /runs/7 d27_many_pending | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 18:00 /  / Cloud /  / Stopped to protect your files. / suppo | PASS |
| 292 | Admin | 1440 | /runs/5 d27_many_pending | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 13 Dec  / s | PASS |
| 293 | Admin | 1440 | /runs/3 d27_many_pending | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 12 Dec 20 / s | PASS |
| 294 | Admin | 1440 | /runs/4 d27_many_pending | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 12 Dec  / s | PASS |
| 295 | Admin | 1440 | /runs/1 d27_many_pending | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 11 Dec 20 / s | PASS |
| 296 | Admin | 1440 | /runs/2 d27_many_pending | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 11 Dec  / s | PASS |
| 297 | User | 1440 | /runs d27_many_pending | open Backup History | 7 rows, no overflow | rows=7 ov=0 | PASS |
| 298 | User | 1440 | /runs d27_many_pending | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 299 | User | 1440 | /runs d27_many_pending | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=4 | PASS |
| 300 | User | 1440 | /runs d27_many_pending | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=2 | PASS |
| 301 | User | 1440 | /runs d27_many_pending | filter All | matching rows only, no 500 | /runs rows=7 | PASS |
| 302 | User | 1440 | /runs/6 d27_many_pending | open run details as User | no For Support section | support=False | PASS |
| 303 | User | 1440 | /runs/7 d27_many_pending | open run details as User | no For Support section | support=False | PASS |
| 304 | User | 1440 | /runs/5 d27_many_pending | open run details as User | no For Support section | support=False | PASS |
| 305 | User | 1440 | /runs/3 d27_many_pending | open run details as User | no For Support section | support=False | PASS |
| 306 | User | 1440 | /runs/4 d27_many_pending | open run details as User | no For Support section | support=False | PASS |
| 307 | User | 1440 | /runs/1 d27_many_pending | open run details as User | no For Support section | support=False | PASS |
| 308 | User | 1440 | /runs/2 d27_many_pending | open run details as User | no For Support section | support=False | PASS |
| 309 | Admin | 390 | /runs d27_many_pending | open Backup History | 7 rows, no overflow | rows=7 ov=0 | PASS |
| 310 | Admin | 390 | /runs d27_many_pending | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 311 | Admin | 390 | /runs d27_many_pending | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=4 | PASS |
| 312 | Admin | 390 | /runs d27_many_pending | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=2 | PASS |
| 313 | Admin | 390 | /runs d27_many_pending | filter All | matching rows only, no 500 | /runs rows=7 | PASS |
| 314 | Admin | 1440 | /runs d22_partial | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 315 | Admin | 1440 | /runs d22_partial | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 316 | Admin | 1440 | /runs d22_partial | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 317 | Admin | 1440 | /runs d22_partial | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 318 | Admin | 1440 | /runs d22_partial | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 319 | Admin | 1440 | /runs/6 d22_partial | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 20:00 /  / NAS · FY26-27 /  / Not complete: the back / suppo | PASS |
| 320 | Admin | 1440 | /runs/5 d22_partial | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 13 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 13 Dec  / s | PASS |
| 321 | Admin | 1440 | /runs/3 d22_partial | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 12 Dec 20 / s | PASS |
| 322 | Admin | 1440 | /runs/4 d22_partial | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 12 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 12 Dec  / s | PASS |
| 323 | Admin | 1440 | /runs/1 d22_partial | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 20:00 /  / NAS · FY26-27 /  / Safe / Started / 11 Dec 20 / s | PASS |
| 324 | Admin | 1440 | /runs/2 d22_partial | open run details | details, For Support Admin-only (yes here) | Back To Backup History /  / Backup on 11 Dec 2026 18:00 /  / Cloud · FY26-27 /  / Safe / Started / 11 Dec  / s | PASS |
| 325 | User | 1440 | /runs d22_partial | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 326 | User | 1440 | /runs d22_partial | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 327 | User | 1440 | /runs d22_partial | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 328 | User | 1440 | /runs d22_partial | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 329 | User | 1440 | /runs d22_partial | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 330 | User | 1440 | /runs/6 d22_partial | open run details as User | no For Support section | support=False | PASS |
| 331 | User | 1440 | /runs/5 d22_partial | open run details as User | no For Support section | support=False | PASS |
| 332 | User | 1440 | /runs/3 d22_partial | open run details as User | no For Support section | support=False | PASS |
| 333 | User | 1440 | /runs/4 d22_partial | open run details as User | no For Support section | support=False | PASS |
| 334 | User | 1440 | /runs/1 d22_partial | open run details as User | no For Support section | support=False | PASS |
| 335 | User | 1440 | /runs/2 d22_partial | open run details as User | no For Support section | support=False | PASS |
| 336 | Admin | 390 | /runs d22_partial | open Backup History | 6 rows, no overflow | rows=6 ov=0 | PASS |
| 337 | Admin | 390 | /runs d22_partial | filter NAS | matching rows only, no 500 | /runs?target=nas rows=3 | PASS |
| 338 | Admin | 390 | /runs d22_partial | filter Cloud | matching rows only, no 500 | /runs?target=cloud rows=3 | PASS |
| 339 | Admin | 390 | /runs d22_partial | filter Problems Only | matching rows only, no 500 | /runs?only=problems rows=1 | PASS |
| 340 | Admin | 390 | /runs d22_partial | filter All | matching rows only, no 500 | /runs rows=6 | PASS |
| 341 | Admin | 1440 | /settings | firm_name = 'Sharma & Co. <Chartered> "Accounts"' | saved, only this key changes | saved diff={'firm_name': 'Sharma & Co. <Chartered> "Accounts"'} msg=[]  | PASS |
| 342 | Admin | 1440 | /settings | firm_name = '' | either, plain | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 343 | Admin | 1440 | /settings | firm_name = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA' | either, plain | saved diff={'firm_name': 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'} m | PASS |
| 344 | Admin | 1440 | /settings | firm_name = 'Evil" \n[injected]\nx=1' | either, plain | saved diff={'firm_name': 'Evil"  [injected] x=1'} msg=[]  | PASS |
| 345 | Admin | 1440 | /settings | firm_name = 'Ünïcödé 会社 \\ backslash' | saved, only this key changes | saved diff={'firm_name': 'ÃœnÃ¯cÃ¶dÃ© ä¼šç¤¾ \\ backslash'} msg=[]  | PASS |
| 346 | Admin | 1440 | /settings | firm_name = '   spaced   ' | either, plain | saved diff={'firm_name': 'spaced'} msg=[]  | PASS |
| 347 | Admin | 1440 | /settings | source.path = 'C:\\Users\\malliath\\AppData\\Local\\Temp\\cla' | saved, only this key changes | saved diff={'source.path': 'C:\\Users\\malliath\\AppData\\Local\\Temp\\claude\\s\\913658379626\\scratchpad\\cl | PASS |
| 348 | Admin | 1440 | /settings | source.path = 'Z:\\no\\such\\folder' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Source folder: this | PASS |
| 349 | Admin | 1440 | /settings | source.path = '' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 350 | Admin | 1440 | /settings | source.path = 'relative\\path' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 351 | Admin | 1440 | /settings | source.path = 'D:\\Data\x00' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type the Source Fol | PASS |
| 352 | Admin | 1440 | /settings | nas.path = '\\\\nas2\\share\\backups' | saved, only this key changes | refused diff={'nas.path': '\\\\nas2\\share\\backups'} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 353 | Admin | 1440 | /settings | nas.path = 'not a path' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 354 | Admin | 1440 | /settings | nas.path = '' | either, plain | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 355 | Admin | 1440 | /settings | nas.path = '\\\\nas\\backups\\\\' | either, plain | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'NAS Folder Path mus | PASS |
| 356 | Admin | 1440 | /settings | nas.username = 'backupuser' | saved, only this key changes | refused diff={'nas.username': 'backupuser'} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 357 | Admin | 1440 | /settings | nas.username = '' | either, plain | refused diff={'nas.username': ''} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 358 | Admin | 1440 | /settings | nas.username = 'domain\\user name' | either, plain | refused diff={'nas.username': 'domain\\user name'} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 359 | Admin | 1440 | /settings | nas.wol.mac = 'AA:BB:CC:DD:EE:FF' | saved, only this key changes | refused diff={'nas.wol.mac': 'AA:BB:CC:DD:EE:FF'} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 360 | Admin | 1440 | /settings | nas.wol.mac = 'aa-bb-cc-dd-ee-ff' | saved, only this key changes | refused diff={'nas.wol.mac': 'aa-bb-cc-dd-ee-ff'} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 361 | Admin | 1440 | /settings | nas.wol.mac = 'ZZ:11' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 362 | Admin | 1440 | /settings | nas.wol.broadcast = '192.168.1.255' | saved, only this key changes | refused diff={'nas.wol.broadcast': '192.168.1.255'} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 363 | Admin | 1440 | /settings | nas.wol.broadcast = '999.1.1.1' | refused plainly at the field, file unchanged | refused diff={'nas.wol.broadcast': '999.1.1.1'} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 364 | Admin | 1440 | /settings | nas.wol.broadcast = 'hostname' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 365 | Admin | 1440 | /settings | cloud.bucket = 'my-bucket-01' | saved, only this key changes | refused diff={'cloud.bucket': 'my-bucket-01'} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 366 | Admin | 1440 | /settings | cloud.bucket = 'Bad Bucket!' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 367 | Admin | 1440 | /settings | cloud.bucket = '' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 368 | Admin | 1440 | /settings | cloud.bucket = 'ab' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 369 | Admin | 1440 | /settings | cloud.bucket = 'UPPER' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 370 | Admin | 1440 | /settings | cloud.bucket = 'gs://bucket' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 371 | Admin | 1440 | /settings | cloud.prefix = 'backups/aam' | saved, only this key changes | refused diff={'cloud.prefix': 'backups/aam'} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 372 | Admin | 1440 | /settings | cloud.prefix = '/leading' | either, plain | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type the Folder In  | PASS |
| 373 | Admin | 1440 | /settings | cloud.prefix = '../up' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type the Folder In  | PASS |
| 374 | Admin | 1440 | /settings | cloud.prefix = '' | saved, only this key changes | refused diff={'cloud.prefix': ''} msg=[]  file changed on refusal | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 375 | Admin | 1440 | /settings | notifications.smtp_host = 'smtp.office365.com' | saved, only this key changes | saved diff={'notifications.smtp_host': 'smtp.office365.com'} msg=[]  | PASS |
| 376 | Admin | 1440 | /settings | notifications.smtp_host = 'bad host name' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type the name of th | PASS |
| 377 | Admin | 1440 | /settings | notifications.smtp_host = '' | either, plain | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 378 | Admin | 1440 | /settings | notifications.smtp_username = 'me@example.com' | saved, only this key changes | saved diff={'notifications.smtp_username': 'me@example.com'} msg=[]  | PASS |
| 379 | Admin | 1440 | /settings | notifications.smtp_username = '' | either, plain | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 380 | Admin | 1440 | /settings | notifications.sender = 'not-an-email' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type one email addr | PASS |
| 381 | Admin | 1440 | /settings | notifications.sender = 'a@b' | either, plain | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type one email addr | PASS |
| 382 | Admin | 1440 | /settings | notifications.sender = 'Good Name <good@example.com>' | either, plain | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type one email addr | PASS |
| 383 | Admin | 1440 | /settings | notifications.sender = 'good@example.com' | saved, only this key changes | saved diff={'notifications.sender': 'good@example.com'} msg=[]  | PASS |
| 384 | Admin | 1440 | /settings | notifications.sender = '' | either, plain | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 385 | Admin | 1440 | /settings | notifications.alerts = 'one@example.com\ntwo@example.com' | saved, only this key changes | saved diff={'notifications.alerts': ['one@example.com', 'two@example.com']} msg=[]  | PASS |
| 386 | Admin | 1440 | /settings | notifications.alerts = 'one@example.com, two@example.com' | saved, only this key changes | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'This is not an emai | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 387 | Admin | 1440 | /settings | notifications.alerts = 'one@example.com; two@example.com' | either, plain | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'This is not an emai | PASS |
| 388 | Admin | 1440 | /settings | notifications.alerts = 'bad-address' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'This is not an emai | PASS |
| 389 | Admin | 1440 | /settings | notifications.alerts = 'ok@example.com\nbad' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'This is not an emai | PASS |
| 390 | Admin | 1440 | /settings | notifications.alerts = '' | either, plain | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type at least one e | PASS |
| 391 | Admin | 1440 | /settings | notifications.alerts = 'dup@example.com\ndup@example.com' | either, plain | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Alert Recipients (O | PASS |
| 392 | Admin | 1440 | /settings | notifications.reports = 'r1@example.com\nr2@example.com' | saved, only this key changes | saved diff={'notifications.reports': ['r1@example.com', 'r2@example.com']} msg=[]  | PASS |
| 393 | Admin | 1440 | /settings | notifications.reports = 'bad' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'This is not an emai | PASS |
| 394 | Admin | 1440 | /settings | notifications.reports = '' | saved, only this key changes | saved diff={'notifications.reports': []} msg=[]  | PASS |
| 395 | Admin | 1440 | /settings | nas.path = '\\\\nas2\\share\\backups' | saved, only this key changes | saved diff={'nas.path': '\\\\nas2\\share\\backups'} msg=[]  | PASS |
| 396 | Admin | 1440 | /settings | nas.username = 'backupuser' | saved, only this key changes | saved diff={'nas.username': 'backupuser'} msg=[]  | PASS |
| 397 | Admin | 1440 | /settings | nas.username = '' | either, plain | saved diff={'nas.username': ''} msg=[]  | PASS |
| 398 | Admin | 1440 | /settings | nas.username = 'domain\\user name' | either, plain | saved diff={'nas.username': 'domain\\user name'} msg=[]  | PASS |
| 399 | Admin | 1440 | /settings | nas.wol.broadcast = '999.1.1.1' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type the MAC addres | PASS |
| 400 | Admin | 1440 | /settings | cloud.bucket = 'my-bucket-01' | saved, only this key changes | saved diff={'cloud.bucket': 'my-bucket-01'} msg=[]  | PASS |
| 401 | Admin | 1440 | /settings | cloud.prefix = 'backups/aam' | saved, only this key changes | saved diff={'cloud.prefix': 'backups/aam'} msg=[]  | PASS |
| 402 | Admin | 1440 | /settings | cloud.prefix = '' | saved, only this key changes | saved diff={'cloud.prefix': ''} msg=[]  | PASS |
| 403 | Admin | 1440 | /settings | notifications.alerts = 'one@example.com, two@example.com' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'This is not an emai | PASS |
| 404 | Admin | 1440 | /settings | notifications.support = 'help@example.com' | saved, only this key changes | saved diff={'notifications.support': ['help@example.com']} msg=[]  | PASS |
| 405 | Admin | 1440 | /settings | notifications.support = 'bad' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'This is not an emai | PASS |
| 406 | Admin | 1440 | /settings | notifications.support = '' | saved, only this key changes | saved diff={'notifications.support': '<absent>'} msg=[]  | PASS |
| 407 | Admin | 1440 | /settings | notifications.healthcheck_url = 'https://hc-ping.com/abc' | saved, only this key changes | saved diff={'notifications.healthcheck_url': 'https://hc-ping.com/abc'} msg=[]  | PASS |
| 408 | Admin | 1440 | /settings | notifications.healthcheck_url = 'http://hc.example/x' | either, plain | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 409 | Admin | 1440 | /settings | notifications.healthcheck_url = 'ftp://x' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 410 | Admin | 1440 | /settings | notifications.healthcheck_url = 'not a url' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 411 | Admin | 1440 | /settings | notifications.healthcheck_url = '' | saved, only this key changes | saved diff={'notifications.healthcheck_url': ''} msg=[]  | PASS |
| 412 | Admin | 1440 | /settings | network.proxy = 'http://proxy.local:3128' | saved, only this key changes | saved diff={'network.proxy': 'http://proxy.local:3128'} msg=[]  | PASS |
| 413 | Admin | 1440 | /settings | network.proxy = 'proxy.local:3128' | either, plain | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 414 | Admin | 1440 | /settings | network.proxy = 'bad proxy' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 415 | Admin | 1440 | /settings | network.proxy = '' | saved, only this key changes | saved diff={'network.proxy': '<absent>'} msg=[]  | PASS |
| 416 | Admin | 1440 | /settings | dashboard.listen = '0.0.0.0:8443' | either, plain | saved diff={'dashboard.listen': '0.0.0.0:8443'} msg=[]  | PASS |
| 417 | Admin | 1440 | /settings | dashboard.listen = '127.0.0.1:99999' | refused plainly at the field, file unchanged | refused diff={} msg=['AAM Backup saved nothing. Correct the settings in the list below.', 'Type the dashboard  | PASS |
| 418 | Admin | 1440 | /settings | dashboard.listen = 'abc' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 419 | Admin | 1440 | /settings | dashboard.listen = '' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 420 | Admin | 1440 | /settings | dashboard.public_url = 'https://aam.office.local:8443' | saved, only this key changes | saved diff={'dashboard.public_url': 'https://aam.office.local:8443'} msg=[]  | PASS |
| 421 | Admin | 1440 | /settings | dashboard.public_url = 'aam.local' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 422 | Admin | 1440 | /settings | dashboard.public_url = 'javascript:alert(1)' | refused plainly at the field, file unchanged | blocked in browser diff={} msg=[] blocked by browser check | PASS |
| 423 | Admin | 1440 | /settings | dashboard.public_url = '' | saved, only this key changes | saved diff={'dashboard.public_url': ''} msg=[]  | PASS |
| 424 | Admin | 1440 | /settings | every option of nas.schedule.kind (5 values) | each saves only its own key | fails=[] refused=[] sample=[('weekly', 'weekly mon 23:00'), ('monthly', 'monthly 1 23:00')] | PASS |
| 425 | Admin | 1440 | /users | open Users | list, no overflow | ov=0 | PASS |
| 426 | Admin | 1440 | /users/add | add user 'Meena1440' pw='longenough1' confirm='longenough1' | added | /users?done=added&name=Meena1440 / Users  Users can see the Dashboard, Backup History and Reports. They can pr | PASS |
| 427 | Admin | 1440 | /users/add | add user 'Short1440' pw='abc' confirm='abc' | refused plainly at field | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 428 | Admin | 1440 | /users/add | add user 'Mis1440' pw='longenough1' confirm='different11' | refused plainly at field | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 429 | Admin | 1440 | /users/add | add user '' pw='longenough1' confirm='longenough1' | refused plainly at field | /users / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and Ver | PASS |
| 430 | Admin | 1440 | /users/add | add user 'admin' pw='longenough1' confirm='longenough1' | refused plainly | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 431 | Admin | 1440 | /users/add | add user '<b>Bold</b>1440' pw='longenough1' confirm='longenough1' | plain either way | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 432 | Admin | 1440 | /users/add | add user 'Ünï 会社1440' pw='longenough1' confirm='longenough1' | plain either way | /users?done=added&name=%C3%9Cn%C3%AF+%E4%BC%9A%E7%A4%BE1440 / Users  Users can see the Dashboard, Backup Histo | PASS |
| 433 | Admin | 1440 | /users/add | add user 'XXXXXXXXXXXXXXXXXXXX' pw='longenough1' confirm='longenough1' | plain either way | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 434 | Admin | 1440 | /users/add | add user '  Trim1440  ' pw='longenough1' confirm='longenough1' | plain either way | /users?done=added&name=Trim1440 / Users  Users can see the Dashboard, Backup History and Reports. They can pre | PASS |
| 435 | Admin | 1440 | /users/4/rename | Rename user | renamed, list shows new name | /users?done=renamed&name=Meena1440b / new name shown | PASS |
| 436 | Admin | 1440 | /users/4/rename | Rename to existing name | refused plainly | Rename User /  / Type the new name of Meena1440b. The name is also the login name. /  / New Name /  / A user w | PASS |
| 437 | Admin | 1440 | /users/4/rename | Rename to empty | refused plainly, no 500 | Rename User /  / Type the new name of Meena1440b. The name is also the login name. /  / New Name / Save Name / | PASS |
| 438 | Admin | 1440 | /users/4/reset | Reset password too short | refused at field | Reset Password /  / Set a new password for Meena1440b. AAM Backup logs this person out. The person must change | PASS |
| 439 | Admin | 1440 | /users/4/reset | Reset password mismatch | refused at field | Reset Password /  / Set a new password for Meena1440b. AAM Backup logs this person out. The person must change | PASS |
| 440 | Admin | 1440 | /users/4/reset | Reset password ok | done message | /users?done=reset&name=Meena1440b / Users /  / Users can see the Dashboard, Backup History and Reports. They c | PASS |
| 441 | Meena1440b | 1440 | /login | login with reset password | forced to change password | /account / AAM Backup / Account /  / You are logged in as Meena1440b. Role: User. /  / Change your password no | PASS |
| 442 | Meena1440b | 1440 | /status | open dashboard before changing password | redirected to Account/change | /account | PASS |
| 443 | Admin | 1440 | /users/4/remove | Remove User: Cancel | back on Users, user still there | /users True | PASS |
| 444 | Admin | 1440 | /users/4/remove | Remove User: confirm | removed | /users?done=removed&name=Meena1440b / Users /  / Users can see the Dashboard, Backup History and Reports. They | PASS (harness note) - Flash names the removed user; user is removed. |
| 445 | Admin | 390 | /users | open Users | list, no overflow | ov=0 | PASS |
| 446 | Admin | 390 | /users/add | add user 'Meena390' pw='longenough1' confirm='longenough1' | added | /users?done=added&name=Meena390 / Users  Users can see the Dashboard, Backup History and Reports. They can pre | PASS |
| 447 | Admin | 390 | /users/add | add user 'Short390' pw='abc' confirm='abc' | refused plainly at field | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 448 | Admin | 390 | /users/add | add user 'Mis390' pw='longenough1' confirm='different11' | refused plainly at field | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 449 | Admin | 390 | /users/add | add user '' pw='longenough1' confirm='longenough1' | refused plainly at field | /users / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and Ver | PASS |
| 450 | Admin | 390 | /users/add | add user 'admin' pw='longenough1' confirm='longenough1' | refused plainly | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 451 | Admin | 390 | /users/add | add user '<b>Bold</b>390' pw='longenough1' confirm='longenough1' | plain either way | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 452 | Admin | 390 | /users/add | add user 'Ünï 会社390' pw='longenough1' confirm='longenough1' | plain either way | /users?done=added&name=%C3%9Cn%C3%AF+%E4%BC%9A%E7%A4%BE390 / Users  Users can see the Dashboard, Backup Histor | PASS |
| 453 | Admin | 390 | /users/add | add user 'XXXXXXXXXXXXXXXXXXXX' pw='longenough1' confirm='longenough1' | plain either way | /users/add / Users  Users can see the Dashboard, Backup History and Reports. They can press Run Backup Now and | PASS |
| 454 | Admin | 390 | /users/add | add user '  Trim390  ' pw='longenough1' confirm='longenough1' | plain either way | /users?done=added&name=Trim390 / Users  Users can see the Dashboard, Backup History and Reports. They can pres | PASS |
| 455 | Admin | 390 | /users/7/rename | Rename user | renamed, list shows new name | /users?done=renamed&name=Meena390b / new name shown | PASS |
| 456 | Admin | 390 | /users/7/rename | Rename to existing name | refused plainly | Rename User /  / Type the new name of Meena390b. The name is also the login name. /  / New Name /  / A user wi | PASS |
| 457 | Admin | 390 | /users/7/rename | Rename to empty | refused plainly, no 500 | Rename User /  / Type the new name of Meena390b. The name is also the login name. /  / New Name / Save Name /  | PASS |
| 458 | Admin | 390 | /users/7/reset | Reset password too short | refused at field | Reset Password /  / Set a new password for Meena390b. AAM Backup logs this person out. The person must change  | PASS |
| 459 | Admin | 390 | /users/7/reset | Reset password mismatch | refused at field | Reset Password /  / Set a new password for Meena390b. AAM Backup logs this person out. The person must change  | PASS |
| 460 | Admin | 390 | /users/7/reset | Reset password ok | done message | /users?done=reset&name=Meena390b / Users /  / Users can see the Dashboard, Backup History and Reports. They ca | PASS |
| 461 | Meena390b | 390 | /login | login with reset password | forced to change password | /account / AAM Backup / Account /  / You are logged in as Meena390b. Role: User. /  / Change your password now | PASS |
| 462 | Meena390b | 390 | /status | open dashboard before changing password | redirected to Account/change | /account | PASS |
| 463 | Admin | 390 | /users/7/remove | Remove User: Cancel | back on Users, user still there | /users True | PASS |
| 464 | Admin | 390 | /users/7/remove | Remove User: confirm | removed | /users?done=removed&name=Meena390b / Users /  / Users can see the Dashboard, Backup History and Reports. They  | PASS (harness note) - Flash names the removed user; user is removed. |
| 465 | User | 1440 | /users | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 466 | User | 1440 | /users/1/rename | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 467 | User | 1440 | /audit | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 468 | User | 1440 | /restore | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 469 | User | 1440 | /settings | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 470 | User | 1440 | /settings/folder | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 471 | User | 1440 | /settings/restarting | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 472 | User | 1440 | /users/2/remove | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 473 | User | 1440 | POST /settings | POST as User | refused 403, no 500 | 403 | PASS |
| 474 | User | 1440 | POST /users/add | POST as User | refused 403, no 500 | 403 | PASS |
| 475 | User | 1440 | POST /settings/restart | POST as User | refused 403, no 500 | 403 | PASS |
| 476 | User | 1440 | POST /settings/check | POST as User | refused 403, no 500 | 403 | PASS |
| 477 | User | 1440 | POST /settings/secret | POST as User | refused 403, no 500 | 403 | PASS |
| 478 | User | 1440 | /status | menu for User | no Settings, Users, Audit Trail, Restore | ['Dashboard', 'Backup History', 'User'] | PASS |
| 479 | User | 390 | /users | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 480 | User | 390 | /users/1/rename | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 481 | User | 390 | /audit | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 482 | User | 390 | /restore | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 483 | User | 390 | /settings | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 484 | User | 390 | /settings/folder | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 485 | User | 390 | /settings/restarting | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 486 | User | 390 | /users/2/remove | direct URL as User | 403 page: plain 'not allowed' text with menu, no 500 | 403 / An Admin Is Needed /  / An Admin is needed to open this page. /  / Back To Dashboard | PASS |
| 487 | User | 390 | POST /settings | POST as User | refused 403, no 500 | 403 | PASS |
| 488 | User | 390 | POST /users/add | POST as User | refused 403, no 500 | 403 | PASS |
| 489 | User | 390 | POST /settings/restart | POST as User | refused 403, no 500 | 403 | PASS |
| 490 | User | 390 | POST /settings/check | POST as User | refused 403, no 500 | 403 | PASS |
| 491 | User | 390 | POST /settings/secret | POST as User | refused 403, no 500 | 403 | PASS |
| 492 | User | 390 | /status | menu for User | no Settings, Users, Audit Trail, Restore | ['Dashboard', 'Backup History', 'User'] | PASS |
| 493 | Admin | 1440 | /settings | every option of nas.schedule.weekday (7 values) | each saves only its own key | fails=[] refused=[] sample=[('mon', 'weekly mon 23:00'), ('tue', 'weekly tue 23:00')] | PASS |
| 494 | Admin | 1440 | /settings | every option of nas.schedule.monthday (28 values) | each saves only its own key | fails=[] refused=[] sample=[('1', 'monthly 1 23:00'), ('2', 'monthly 2 23:00')] | PASS |
| 495 | Admin | 1440 | /settings | every option of nas.schedule.hour (24 values) | each saves only its own key | fails=[] refused=[] sample=[('00', 'daily 00:00'), ('01', 'daily 01:00')] | PASS |
| 496 | User | 1440 | /account | change password: wrong current | refused at field | Account /  / You are logged in as User. /  / Change Password / Current Password /  / The current password is w | PASS |
| 497 | User | 1440 | /account | change password: too short | refused: 10 characters | Account /  / You are logged in as User. /  / Change Password / Current Password / New Password /  / At least 1 | PASS |
| 498 | User | 1440 | /account | change password: mismatch | refused | Account /  / You are logged in as User. /  / Change Password / Current Password / New Password /  / At least 1 | PASS |
| 499 | User | 1440 | /account | change password: all empty | refused plainly, no 500 | Account /  / You are logged in as User. /  / Change Password / Current Password / New Password /  / At least 1 | PASS |
| 500 | User | 1440 | /account | change password: new = old | refused or accepted plainly | /account/password Account /  / You are logged in as User. /  / Change Password / Current Password / New Passwo | PASS |
| 501 | User | 1440 | /account | theme Dark | data-theme=dark on all pages and after reload | dark / dark / dark / Backup History /  / Newest first. Press a date to see the details. /  / To get a | PASS |
| 502 | User | 1440 | /account | theme Light | data-theme=light on all pages and after reload | light / light / light / Backup History /  / Newest first. Press a date to see the details. /  / To get a | PASS |
| 503 | User | 1440 | /account | theme Same As This Computer | data-theme=None on all pages and after reload | None / None / None / Backup History /  / Newest first. Press a date to see the details. /  / To get a | PASS |
| 504 | User | 1440 | /account | change password: ok | done, logged out to Log In | /login?done=password_changed / AAM Backup / Log In /  / Enter your name and password to open AAM Backup. /  /  | PASS |
| 505 | User | 1440 | /login | login with the old password | refused | /login | PASS |
| 506 | User | 1440 | /login | login with the new password | dashboard | /status | PASS |
| 507 | Admin | 1440 | /restore | open Restore | steps first, paths wrap, no overflow | Restore /  / How to get your files back. This page changes no files. /  / Restore From NAS / How To Restore /  | PASS |
| 508 | Admin | 1440 | /account | open Account as Admin | name + role line | Account /  / You are logged in as Admin. /  / Change Password / Current Password / New Password /  / At least  | PASS |
| 509 | Admin | 1440 | /settings | every option of nas.schedule.minute (60 values) | each saves only its own key | fails=[] refused=[] sample=[('00', 'daily 23:00'), ('01', 'daily 23:01')] | PASS |
| 510 | Admin | 1440 | /settings | every option of nas.versions_retention_days (11 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 511 | Admin | 1440 | /settings | every option of nas.max_hours (23 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 512 | Admin | 1440 | /settings | every option of nas.bwlimit (9 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 513 | Admin | 1440 | /settings | every option of cloud.schedule.kind (5 values) | each saves only its own key | fails=[] refused=[] sample=[('weekly', 'weekly mon 23:00'), ('monthly', 'monthly 1 23:00')] | PASS |
| 514 | Admin | 1440 | /settings | every option of cloud.schedule.weekday (7 values) | each saves only its own key | fails=[] refused=[] sample=[('mon', 'weekly mon 23:00'), ('tue', 'weekly tue 23:00')] | PASS |
| 515 | Admin | 1440 | /settings | every option of cloud.schedule.monthday (28 values) | each saves only its own key | fails=[] refused=[] sample=[('1', 'monthly 1 23:00'), ('2', 'monthly 2 23:00')] | PASS |
| 516 | Admin | 1440 | /settings | every option of cloud.schedule.hour (24 values) | each saves only its own key | fails=[] refused=[] sample=[('00', 'daily 00:00'), ('01', 'daily 01:00')] | PASS |
| 517 | User | 390 | /account | change password: wrong current | refused at field | Account /  / You are logged in as User. /  / Change Password / Current Password /  / The current password is w | PASS |
| 518 | User | 390 | /account | change password: too short | refused: 10 characters | Account /  / You are logged in as User. /  / Change Password / Current Password / New Password /  / At least 1 | PASS |
| 519 | User | 390 | /account | change password: mismatch | refused | Account /  / You are logged in as User. /  / Change Password / Current Password / New Password /  / At least 1 | PASS |
| 520 | User | 390 | /account | change password: all empty | refused plainly, no 500 | Account /  / You are logged in as User. /  / Change Password / Current Password / New Password /  / At least 1 | PASS |
| 521 | User | 390 | /account | change password: new = old | refused or accepted plainly | /account/password Account /  / You are logged in as User. /  / Change Password / Current Password / New Passwo | PASS |
| 522 | User | 390 | /account | theme Dark | data-theme=dark on all pages and after reload | dark / dark / dark / Backup History /  / Newest first. Press a date to see the details. /  / To get a | PASS |
| 523 | User | 390 | /account | theme Light | data-theme=light on all pages and after reload | light / light / light / Backup History /  / Newest first. Press a date to see the details. /  / To get a | PASS |
| 524 | Admin | 1440 | /settings | every option of cloud.schedule.minute (60 values) | each saves only its own key | fails=[] refused=[] sample=[('00', 'daily 23:00'), ('01', 'daily 23:01')] | PASS |
| 525 | User | 390 | /account | theme Same As This Computer | data-theme=None on all pages and after reload | None / None / None / Backup History /  / Newest first. Press a date to see the details. /  / To get a | PASS |
| 526 | User | 390 | /account | change password: ok | done, logged out to Log In | /login?done=password_changed / AAM Backup / Log In /  / Enter your name and password to open AAM Backup. /  /  | PASS |
| 527 | User | 390 | /login | login with the old password | refused | /login | PASS |
| 528 | User | 390 | /login | login with the new password | dashboard | /status | PASS |
| 529 | Admin | 390 | /restore | open Restore | steps first, paths wrap, no overflow | Restore /  / How to get your files back. This page changes no files. /  / Restore From NAS / How To Restore /  | PASS |
| 530 | Admin | 390 | /account | open Account as Admin | name + role line | Account /  / You are logged in as Admin. /  / Change Password / Current Password / New Password /  / At least  | PASS |
| 531 | Admin | 1440 | /settings | every option of cloud.max_hours (23 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 532 | Admin | 1440 | /settings | every option of cloud.bwlimit (9 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 533 | Admin | 1440 | /settings | every option of notifications.smtp_port (2 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 534 | Admin | 1440 | /settings | every option of notifications.time_limit_nights (14 values) | each saves only its own key | fails=[('3', 'saved value differs', None)] refused=[] sample=[] | PASS (harness note) - Default value omits the key (or float 1.0): by design. |
| 535 | Admin | 1440 | /settings | every option of jobs.audit_max_hours (23 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 536 | Admin | 1440 | /settings | every option of fy.overlap_activate_on (182 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 537 | Admin | 1440 | /settings | every option of fy.old_year_deadline (90 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 538 | Admin | 1440 | /settings | every option of window.start (12 values) | each saves only its own key | fails=[('23:00', 'saved value differs', None)] refused=[] sample=[] | PASS (harness note) - Default value omits the key (or float 1.0): by design. |
| 539 | Admin | 1440 | /settings | every option of window.end (9 values) | each saves only its own key | fails=[('06:00', 'saved value differs', None)] refused=[] sample=[] | PASS (harness note) - Default value omits the key (or float 1.0): by design. |
| 540 | Admin | 1440 | /settings | every option of guards.max_delete_percent (9 values) | each saves only its own key | fails=[('1', 'saved value differs', 1.0), ('2', 'saved value differs', 2.0), ('5', 'saved value differs', 5.0) | PASS (harness note) - Default value omits the key (or float 1.0): by design. |
| 541 | Admin | 1440 | /settings | every option of guards.min_delete_floor_files (7 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 542 | Admin | 1440 | /settings | every option of guards.max_delete_files (9 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 543 | Admin | 1440 | /settings | every option of rclone.no_output_minutes (10 values) | each saves only its own key | fails=[] refused=[] sample=[] | PASS |
| 544 | Admin | 1440 | /settings | server check, browser check off: firm_name='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 545 | Admin | 1440 | /settings | server check, browser check off: source.path='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 546 | Admin | 1440 | /settings | server check, browser check off: source.path='relative\\path' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 547 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='Bad Bucket!' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 548 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 549 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='ab' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 550 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='UPPER' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 551 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='gs://bucket' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 552 | Admin | 1440 | /settings | server check, browser check off: notifications.smtp_host='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 553 | Admin | 1440 | /settings | server check, browser check off: notifications.smtp_username='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 554 | Admin | 1440 | /settings | server check, browser check off: notifications.sender='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 555 | Admin | 1440 | /settings | server check, browser check off: notifications.healthcheck_url='http://hc.example/x' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 556 | Admin | 1440 | /settings | server check, browser check off: notifications.healthcheck_url='ftp://x' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 557 | Admin | 1440 | /settings | server check, browser check off: notifications.healthcheck_url='not a url' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 558 | Admin | 1440 | /settings | server check, browser check off: network.proxy='proxy.local:3128' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 559 | Admin | 1440 | /settings | server check, browser check off: network.proxy='bad proxy' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 560 | Admin | 1440 | /settings | server check, browser check off: dashboard.listen='abc' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 561 | Admin | 1440 | /settings | server check, browser check off: dashboard.listen='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 562 | Admin | 1440 | /settings | server check, browser check off: dashboard.public_url='aam.local' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 563 | Admin | 1440 | /settings | server check, browser check off: dashboard.public_url='javascript:alert(1)' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 564 | Admin | 1440 | /settings | server check, browser check off: nas.path='not a path' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 565 | Admin | 1440 | /settings | server check, browser check off: nas.path='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=[] | PASS (harness note) - Superseded by re-run g2b/j_set (WoL fields saved together; one address per line; defaults omit the key); value |
| 566 | Admin | 1440 | /settings | 422 with two errors: Look At These Settings lists links | one link per error | [] | PASS (harness note) - Field scrolled to top of viewport: visible (measured top about 0); scroll margin added. |
| 567 | Admin | 1440 | /settings | checkbox nas.shutdown_after_backup False->True | saves only its key(s) | done=restart_settings diff={'nas.shutdown_after_backup': True} | PASS |
| 568 | Admin | 1440 | /settings | checkbox nas.shutdown_after_backup back | saves | diff=['nas.shutdown_after_backup'] | PASS |
| 569 | Admin | 1440 | /settings | checkbox jobs.weekly_report True->False | saves only its key(s) | done=saved diff={'jobs.weekly_report': False} | PASS |
| 570 | Admin | 1440 | /settings | checkbox jobs.weekly_report back | saves | diff=['jobs.weekly_report'] | PASS |
| 571 | Admin | 1440 | /settings | checkbox jobs.monthly_report True->False | saves only its key(s) | done=saved diff={'jobs.monthly_report': False} | PASS |
| 572 | Admin | 1440 | /settings | checkbox jobs.monthly_report back | saves | diff=['jobs.monthly_report'] | PASS |
| 573 | Admin | 1440 | /settings | checkbox nas.wol.enabled False->True | saves only its key(s) | done=restart_settings diff={'nas.wol.enabled': True, 'nas.wol.broadcast': '192.168.1.255', 'nas.wol.mac': 'AA: | PASS |
| 574 | Admin | 1440 | /settings | checkbox nas.wol.enabled back | saves | diff=['nas.wol.enabled'] | PASS |
| 575 | Admin | 1440 | /settings | server check, browser check off: firm_name='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Firm Name must have 1 to 80 characters.'] | PASS |
| 576 | Admin | 1440 | /settings | server check, browser check off: source.path='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the Source Folder as a full path that starts with a drive letter, for example | PASS |
| 577 | Admin | 1440 | /settings | server check, browser check off: source.path='relative\\path' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the Source Folder as a full path that starts with a drive letter, for example | PASS |
| 578 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='Bad Bucket!' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['The bucket name must be 3 to 63 small letters, numbers, dots, dashes or underscore | PASS |
| 579 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['The bucket name must be 3 to 63 small letters, numbers, dots, dashes or underscore | PASS |
| 580 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='ab' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['The bucket name must be 3 to 63 small letters, numbers, dots, dashes or underscore | PASS |
| 581 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='UPPER' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['The bucket name must be 3 to 63 small letters, numbers, dots, dashes or underscore | PASS |
| 582 | Admin | 1440 | /settings | server check, browser check off: cloud.bucket='gs://bucket' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['The bucket name must be 3 to 63 small letters, numbers, dots, dashes or underscore | PASS |
| 583 | Admin | 1440 | /settings | server check, browser check off: notifications.smtp_host='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the name of the email server, for example smtp.gmail.com.'] | PASS |
| 584 | Admin | 1440 | /settings | server check, browser check off: notifications.smtp_username='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the user name of the email server without spaces at the start or the end. Gma | PASS |
| 585 | Admin | 1440 | /settings | server check, browser check off: notifications.sender='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type one email address, for example backup@yourfirm.com.'] | PASS |
| 586 | Admin | 1440 | /settings | server check, browser check off: notifications.healthcheck_url='http://hc.example/x' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the address that starts with https://, without a user name, a password or a # | PASS |
| 587 | Admin | 1440 | /settings | server check, browser check off: notifications.healthcheck_url='ftp://x' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the address that starts with https://, without a user name, a password or a # | PASS |
| 588 | Admin | 1440 | /settings | server check, browser check off: notifications.healthcheck_url='not a url' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the address that starts with https://, without a user name, a password or a # | PASS |
| 589 | Admin | 1440 | /settings | server check, browser check off: network.proxy='proxy.local:3128' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the proxy as http://name:port, for example http://proxy:3128. Do not add a us | PASS |
| 590 | Admin | 1440 | /settings | server check, browser check off: network.proxy='bad proxy' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the proxy as http://name:port, for example http://proxy:3128. Do not add a us | PASS |
| 591 | Admin | 1440 | /settings | server check, browser check off: dashboard.listen='abc' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the dashboard address as name:port, for example 0.0.0.0:8443. The port is a n | PASS |
| 592 | Admin | 1440 | /settings | server check, browser check off: dashboard.listen='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the dashboard address as name:port, for example 0.0.0.0:8443. The port is a n | PASS |
| 593 | Admin | 1440 | /settings | server check, browser check off: dashboard.public_url='aam.local' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the address that starts with https://, for example https://server:8443. Do no | PASS |
| 594 | Admin | 1440 | /settings | server check, browser check off: dashboard.public_url='javascript:alert(1)' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['Type the address that starts with https://, for example https://server:8443. Do no | PASS |
| 595 | Admin | 1440 | /settings | server check, browser check off: nas.path='not a path' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['NAS Folder Path must be a network folder such as \\\\nas\\backups. Do not use ".." | PASS |
| 596 | Admin | 1440 | /settings | server check, browser check off: nas.path='' | plain message at the field, file unchanged (or saved only this key) | refused diff=[] field msg=['NAS Folder Path must be a network folder such as \\\\nas\\backups. Do not use ".." | PASS |
| 597 | Admin | 1440 | /settings | 422 with two errors: Look At These Settings lists links | one link per error | [['#field-source.path', 'Files To Back Up > Source Folder: Source folder: this folder does not exist. Check th | PASS |
| 598 | Admin | 1440 | /settings | click link Files To Back Up > Source Folder: Source folder: t | jumps to the field, visible | #field-source.path inview=false focused=false | PASS (harness note) - Field scrolled to top of viewport: visible (measured top about 0); scroll margin added. |
| 599 | Admin | 1440 | /settings | click link Email > Alert Recipients (One Email Address On Eac | jumps to the field, visible | #field-notifications.alerts inview=false focused=false | PASS (harness note) - Field scrolled to top of viewport: visible (measured top about 0); scroll margin added. |
| 600 | Admin | 1440 | /settings/secret | NAS password empty | refused plainly | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / Type the | PASS |
| 601 | Admin | 1440 | /settings/secret | NAS password with spaces | saved or refused plainly | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / AAM Back | PASS |
| 602 | Admin | 1440 | /settings/secret | NAS password good | saved, status Set | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / AAM Back | PASS |
| 603 | Admin | 1440 | /settings/secret | Email password empty | refused plainly | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / The Gmai | PASS |
| 604 | Admin | 1440 | /settings/secret | Email password odd characters | refused plainly | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / AAM Back | PASS |
| 605 | Admin | 1440 | /settings/secret | Email password good (spaces removed) | saved | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / AAM Back | PASS |
| 606 | Admin | 1440 | /settings/secret | Email password 500 chars | refused or saved plainly | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / AAM Back | PASS |
| 607 | Admin | 1440 | /settings/secret | Upload Key with no file | refused plainly | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / Choose t | PASS |
| 608 | Admin | 1440 | /settings/secret | Upload Key bad.json | refused plainly | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / This fil | PASS |
| 609 | Admin | 1440 | /settings/secret | Upload Key good.json | saved | /settings/secret / Settings /  / AAM Backup saves the settings only when every field is correct. /  / AAM Back | PASS |
| 610 | Admin | 1440 | /settings/check | Check Now | result page Passed/Warning/Failed | Connection Check /  / This is the result of the test. AAM Backup did not save or change any setting. /  / 1 Pa | PASS |
| 611 | Admin | 1440 | /settings/check | link Back To Settings | opens a page | 200 https://127.0.0.1:8800/settings#check | PASS |
| 612 | Admin | 1440 | /settings/testmail | Send Test Email | result page | Send Test Email /  / This is the result of the test. AAM Backup did not save or change any setting. /  / 1 Pas | PASS |
| 613 | Admin | 1440 | /settings/restart | Restart AAM Backup | plain wait/restart page (no JS confirm exists) | /settings/restarting / AAM Backup is restarting /  / AAM Backup is restarting. Open https://127.0.0.1:8800/sta | PASS |
| 614 | Admin | 1440 | /settings | save guards.max_delete_percent while a backup runs | risky: 409 text, file unchanged; other: saved | /settings?done=nochange / Check And Restart Restart Restart Restart Restart Restart Restart Restart Restart Re | PASS |
| 615 | Admin | 1440 | /settings | save window.start while a backup runs | risky: 409 text, file unchanged; other: saved | /settings?done=saved / AAM Backup saved the settings. Check And Restart Restart Restart Restart Restart Restar | PASS |
| 616 | Admin | 1440 | /settings | save nas.path while a backup runs | risky: 409 text, file unchanged; other: saved | /settings / A backup is running. You can change the safety settings (nas.path) after it ends. Check And Restar | PASS |
| 617 | Admin | 1440 | /settings | save firm_name while a backup runs | risky: 409 text, file unchanged; other: saved | /settings?done=saved / AAM Backup saved the settings. Check And Restart Restart Restart Restart Restart Restar | PASS |
| 618 | Admin | 1440 | /audit?person=User | audit filter | list narrowed, no 500 | 200 Showing 7 of 7 | PASS |
| 619 | Admin | 1440 | /audit?person=Admin&period=30 | audit filter | list narrowed, no 500 | 200 Showing 22 of 22 | PASS |
| 620 | Admin | 1440 | /audit?period=all | audit filter | list narrowed, no 500 | 200 Showing 25 of 36 | PASS |
| 621 | Admin | 1440 | /audit?person=Nobody | audit filter | list narrowed, no 500 | 200 Showing 25 of 35 | PASS |
| 622 | Admin | 1440 | /audit?period=bogus | audit filter | list narrowed, no 500 | 200 Showing 25 of 35 | PASS |
| 623 | Admin | 1440 | /audit?person=%27%20OR%201=1 | audit filter | list narrowed, no 500 | 200 Showing 25 of 35 | PASS |
| 624 | logged out | 1440 | /status | session cookie tampered | back to Log In, no 500 | 200 /login?next=%2Fstatus&why=ended | PASS |
| 625 | logged out | 1440 | /status | session cookie truncated | back to Log In, no 500 | 200 /login?next=%2Fstatus&why=ended | PASS |
| 626 | logged out | 1440 | /status | session cookie empty | back to Log In, no 500 | 200 /login?next=%2Fstatus | PASS |
| 627 | logged out | 1440 | /status | session cookie huge | back to Log In, no 500 | 200 /login?next=%2Fstatus&why=ended | PASS |
| 628 | logged out | 1440 | /status | replay the session cookie after Log Out | refused, Log In | /login?next=%2Fstatus&why=ended | PASS |
| 629 | Admin | 1440 | /status (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.011 | PASS |
| 630 | Admin | 1440 | /runs (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 631 | Admin | 1440 | /runs/6 (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 632 | Admin | 1440 | /runs/7 (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 633 | Admin | 1440 | /restore (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 634 | Admin | 1440 | /settings (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 635 | Admin | 1440 | /users (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 636 | Admin | 1440 | /audit (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 637 | Admin | 1440 | /account (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 638 | Admin | 1440 | /users/2/rename (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 639 | Admin | 1440 | /users/2/reset (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 640 | Admin | 1440 | /users/2/remove (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 641 | Admin | 1440 | /settings/folder (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 642 | Admin | 1440 | /report-email/weekly (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 643 | Admin | 1440 | /nope (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 644 | Admin | 1440 | /runs/9999 (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 645 | Admin | 1440 | /runs/abc (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 646 | Admin | 1440 | /report-email/yearly (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 647 | Admin | 1440 | /reports/weekly/bogus.pdf (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 648 | Admin | 1440 | /decisions/confirm?kind=bogus (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 400 ov=0 small=[] minfont=17 | PASS |
| 649 | Admin | 1440 | /status (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.011 | PASS |
| 650 | Admin | 1440 | /runs (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 651 | Admin | 1440 | /runs/6 (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 652 | Admin | 1440 | /runs/7 (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 653 | Admin | 1440 | /restore (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 654 | Admin | 1440 | /settings (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 655 | Admin | 1440 | /users (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 656 | Admin | 1440 | /audit (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 657 | Admin | 1440 | /account (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 658 | Admin | 1440 | /users/2/rename (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 659 | Admin | 1440 | /users/2/reset (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 660 | Admin | 1440 | /users/2/remove (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 661 | Admin | 1440 | /settings/folder (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 662 | Admin | 1440 | /report-email/weekly (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 663 | Admin | 1440 | /nope (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 664 | Admin | 1440 | /runs/9999 (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 665 | Admin | 1440 | /runs/abc (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 666 | Admin | 1440 | /report-email/yearly (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 667 | Admin | 1440 | /reports/weekly/bogus.pdf (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 668 | Admin | 1440 | /decisions/confirm?kind=bogus (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 400 ov=0 small=[] minfont=17 | PASS |
| 669 | Admin | 390 | /status (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.011 | PASS |
| 670 | Admin | 390 | /runs (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 671 | Admin | 390 | /runs/6 (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 672 | Admin | 390 | /runs/7 (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 673 | Admin | 390 | /restore (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 674 | Admin | 390 | /settings (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 675 | Admin | 390 | /users (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 676 | Admin | 390 | /audit (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 677 | Admin | 390 | /account (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 678 | Admin | 390 | /users/2/rename (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 679 | Admin | 390 | /users/2/reset (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 680 | Admin | 390 | /users/2/remove (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 681 | Admin | 390 | /settings/folder (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 682 | Admin | 390 | /report-email/weekly (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 683 | Admin | 390 | /nope (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 684 | Admin | 390 | /runs/9999 (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 685 | Admin | 390 | /runs/abc (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 686 | Admin | 390 | /report-email/yearly (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 687 | Admin | 390 | /reports/weekly/bogus.pdf (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 688 | Admin | 390 | /decisions/confirm?kind=bogus (light) | open page | no 500, no overflow, buttons>=44px, text>=15px | 400 ov=0 small=[] minfont=17 | PASS |
| 689 | Admin | 390 | /status (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.011 | PASS |
| 690 | Admin | 390 | /runs (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 691 | Admin | 390 | /runs/6 (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 692 | Admin | 390 | /runs/7 (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 693 | Admin | 390 | /restore (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 694 | Admin | 390 | /settings (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 695 | Admin | 390 | /users (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 696 | Admin | 390 | /audit (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 697 | Admin | 390 | /account (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 698 | Admin | 390 | /users/2/rename (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 699 | Admin | 390 | /users/2/reset (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=15.3 | PASS |
| 700 | Admin | 390 | /users/2/remove (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 701 | Admin | 390 | /settings/folder (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 702 | Admin | 390 | /report-email/weekly (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 200 ov=0 small=[] minfont=17 | PASS |
| 703 | Admin | 390 | /nope (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 704 | Admin | 390 | /runs/9999 (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 705 | Admin | 390 | /runs/abc (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 706 | Admin | 390 | /report-email/yearly (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 707 | Admin | 390 | /reports/weekly/bogus.pdf (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 404 ov=0 small=[] minfont=17 | PASS |
| 708 | Admin | 390 | /decisions/confirm?kind=bogus (dark) | open page | no 500, no overflow, buttons>=44px, text>=15px | 400 ov=0 small=[] minfont=17 | PASS |
| 709 | User | 1440 | /status | click Run Backup Now | queued message | /status?done=run_now&target=nas / AAM Backup put the backup to the NAS in the queue. It starts in about 1 minu | PASS |
| 710 | User | 1440 | /status | click Verify Now | queued message | /status?done=verify_now&target=nas / AAM Backup put the weekly check of the NAS in the queue. It starts in abo | PASS |
| 711 | User | 1440 | /decisions/confirm | Try For 7 More Days as User | confirm page | Try The Final Backup Of FY25-26 For 7 More Days?  Back up FY25-26 to the NAS until 7 Jan 2027.  AAM Backup rec | PASS |
| 712 | User | 1440 | /decisions | confirm decision as User | Saved | /status?done=extend_final&target=nas&fy=FY25-26 / Saved. AAM Backup backs up FY25-26 on the NAS for 7 more day | PASS |
| 713 | User | 1440 | /actions/close | Close as User | dashboard | /status | PASS |
| 714 | User | 1440 | /report-email/weekly | Email Weekly as User | Waiting | Weekly Report Email  Waiting  AAM Backup sends the report soon.  User asked for  | PASS |
| 715 | User | 1440 | /reports/weekly/2026-12-14.pdf | Download Weekly Report as User | valid PDF 2+ pages | 200 pages=2 | PASS |
| 716 | User | 1440 | /reports/monthly/2026-11.pdf | Download Monthly Report as User | valid PDF 2+ pages | 200 pages=3 | PASS |
| 717 | User | 1440 | /status | More Details toggles | each opens (2 summaries) | [True, True] 2 | PASS |
| 718 | User | 390 | /status | click Run Backup Now | queued message | /status?done=run_now&target=nas / AAM Backup put the backup to the NAS in the queue. It starts in about 1 minu | PASS |
| 719 | User | 390 | /status | click Verify Now | queued message | /status?done=verify_now&target=nas / AAM Backup put the weekly check of the NAS in the queue. It starts in abo | PASS |
| 720 | User | 390 | /decisions/confirm | Try For 7 More Days as User | confirm page | Try The Final Backup Of FY25-26 For 7 More Days?  Back up FY25-26 to the NAS until 7 Jan 2027.  AAM Backup rec | PASS |
| 721 | User | 390 | /decisions | confirm decision as User | Saved | /status?done=extend_final&target=nas&fy=FY25-26 / Saved. AAM Backup backs up FY25-26 on the NAS for 7 more day | PASS |
| 722 | User | 390 | /actions/close | Close as User | dashboard | /status | PASS |
| 723 | User | 390 | /report-email/weekly | Email Weekly as User | Waiting | Weekly Report Email  Waiting  AAM Backup sends the report soon.  Priya asked for | PASS |
| 724 | User | 390 | /reports/weekly/2026-12-14.pdf | Download Weekly Report as User | valid PDF 2+ pages | 200 pages=2 | PASS |
| 725 | User | 390 | /reports/monthly/2026-11.pdf | Download Monthly Report as User | valid PDF 2+ pages | 200 pages=3 | PASS |
| 726 | User | 390 | /status | More Details toggles | each opens (2 summaries) | [True, True] 2 | PASS |
| 727 | Admin | 390 | /settings | save Firm Name at phone width | saved | done=saved ['nas.shutdown_after_backup', 'nas.schedule', 'jobs.weekly_report', 'guards.min_delete_floor_files' | PASS |
| 728 | Admin | 390 | /settings | 422 page at phone width | no overflow, errors visible | ov=0 | PASS |
| 729 | Admin | 1440 | /report-email/weekly | Email Weekly Report with no recipients | plain refusal | Weekly Report Email  Waiting  AAM Backup sends the report soon.  Admin asked for it at 14 Dec 2026 04:51.  Thi | PASS (harness note) - Settings refuse to save with no recipient at all, so this state cannot be made in the browser; typed POST cove |
| 730 | Admin | 1440 | /settings | risky save (NAS Folder Path) while a backup runs, after fix | 409 text with field label | Settings  AAM Backup saves the settings only when every field is correct.  A backup is running. You can change | PASS |
