# Owner decisions in the 2.1.1 design work

## 2026-12-05

1. **Design plan:** go ahead. The departures from the brief listed with the plan were shown and not objected to.
2. **Logins:** personal accounts replace the two shared logins. Each person has a name, a password and a role.
3. **Visual Map:** keep the original screen unchanged. New designs are new screens.
4. **Backup days:** Settings must allow any combination of weekdays for the backup.
5. **Email (Gmail) is down:** the dashboard shows that it is down and shows the alerts that wait.
6. **Missing items:** write down everything that is missing or that the code needs (`CODE_NEEDS.md`).
7. **Look:** simple and elegant, easy to see and to understand.
8. **Weekly check day not ticked:** the weekly check runs with the backup of the next ticked day (NAS from Saturday, cloud from Sunday).
9. **D1 look:** the overall look is OK. The owner asked the design session to decide what stays.
10. **Legibility:** every screen must be easy to read without strain and look good on any screen size.
    Working sizes: normal text 17px, nothing below 15px, buttons at least 44px high, strong contrast;
    check at 390, 768, 1280 and 1920 wide.
11. **Map wires:** no criss-cross. Each wire starts at the height of its FY folder name; keep the alignment clean.
    Design answer (waits for owner approval): the folder wires join into one, then split to the NAS and the cloud.

12. **Real dashboard:** the owner rejected the redesigns made in code: "i like the stitch one better so use that
    and refine on it". The product dashboard follows the Stitch screens. Features that the app does not have
    (for example email of a report) are left out.
13. **Dashboard accepted** (2026-12-05) as the overall design. Owner: "lets fix this as the overal now polish it
    and mkae it better, if possible a bit more attractive and better, pleasing". Polish only: same layout and
    elements, no redesign, nothing cartoonish, a professional CA firm.
14. **Roles, names and casing** (2026-12-05). Owner: "yes polish htem aswell, also i need run backup and ohters
    also for viewers, and name them as users, also i found issues with names and make everything uniform either
    caps or 1st letters caps, no need for the in main server, etc". Applied: the roles show as "Admin" and "User";
    a User can press "Run Backup Now" and "Verify Now"; names, headings, menu, buttons, labels, table headers and
    status chips use Title Case; no ALL CAPS; names are "Main Server", "NAS", "Cloud"; filler words are removed.
    Still Admin only (the owner can change this): Settings, passwords and keys, restart, test email, Check Now,
    and every decision on a problem card.

## 2026-12-06

15. **Accounts and rights.** Owner: "1 admin who has all previlages, he can reate users, reset paswds, etc, see
    audit logs, users can be 1 or more as admin creates, they dont have settings and audit logs(action who approved
    what)"; "users dont have settings, audit, restore, rest all is there". So a User can approve decisions (replaces
    the Admin only rule of item 14).
16. **Reports.** Owner: "no daily report only weekly and monthly as reports". The dashboard emails and downloads
    both (replaces the part of item 12 that left out email of a report).

## Open
- JavaScript and direct use of Stitch code (asked by the owner; answer given, decision open).
