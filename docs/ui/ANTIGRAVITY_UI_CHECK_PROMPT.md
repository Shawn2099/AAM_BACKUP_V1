# Prompt for the browser click test (Antigravity)

Before use: restart the demo from the newest commit (`.\tools\ui_demo.ps1 -State d03_nas_failed`). A demo that was
started earlier still runs the old pages. Paste everything below the line.

---

You are testing the web dashboard of "AAM Backup", a backup program for a Windows office server. The people who use
it are office staff, not technical people. They must see at once whether their files are safe and what to do if not.

**Target:** https://127.0.0.1:8477/ (a local demo with made-up data. The certificate is self-signed, accept it).
**Do not edit any file in the repository.** Only write your report and screenshots.

## Logins
| Name | Role | Password |
|---|---|---|
| Admin | Admin | the value of the constant `intWebAdminPW` in `v2/internal/web/int_web_test.go` |
| User | User | the value of the constant `intWebViewerPW` in the same file |
| Priya | User | the same as User |

Never write a password value into your report or a screenshot. 10 wrong logins in 15 minutes block your address for
15 minutes, so try wrong passwords only a few times, and try the block last.

## What the demo cannot do (not bugs)
The backup runner in the demo is a fake. Check the answer of the page, not an effect:
- **Run Backup Now** and **Verify Now** show the success message. No run starts and no row appears in Backup History.
  A second press is not refused with "already waiting or running".
- **Email Weekly Report** and **Email Monthly Report** go to the status page. No email is sent, the page keeps saying
  "AAM Backup did not send this report yet.", and the 10 minute limit does not start.
- **Approve** on a decision page cannot apply the decision. It shows "AAM Backup had an unexpected error (AAM-SYS-13)". Test the confirm page and
  its texts, not the result.
- **Check Now** and **Send Test Email** show made-up results. Their waiting times (30 s and 60 s) do work.
- **Restart** does nothing. The program keeps running.
- Settings, passwords, users and the Audit Trail do work, on temporary data. They are lost when the demo stops.
  If you change or reset a password, write down which one, so that the next tester can restart the demo.
- The folder browser lists the real folders of this PC. Only look. Saving a folder changes only the demo.

## Pages and buttons
Do every item as Admin, then as User, then the Dashboard and Account once as Priya.
- Log In (empty, wrong name, wrong password, right password), Log Out.
- Dashboard: Run Backup Now and Verify Now for each target, every link, every card button, the four report buttons.
  There is no daily report.
- Backup History: each filter, several details, and `/runs/999999`.
- Problems: every decision button to its confirm page, then Approve, and the way back. The default state has no
  decision. Ask the person who runs the demo to restart it with `-State d18_new_destination` for this part.
- Reports: the list, each download, both report email status pages.
- My Account: change the password with a wrong current password, a short one and two different new ones.
- Admin only: Settings (every field, "Advanced settings", save good and bad values), Change Folder, the two secret
  forms, Check Now, Send Test Email, Restart, Users (add, rename, reset password, remove, press twice, use Back and
  send the same form again), Audit Trail (each filter and page), Restore.
- As User, type the Admin addresses by hand (`/settings`, `/users`, `/audit`, `/restore`): each must refuse with a
  plain message and a way back.
- Log in as User in one window, remove or reset that user as Admin in another, then click in the first window: it
  must go to Log In and say why. (Add a new user for this test.)
- A new user and a reset user must be made to change the password at the next login.

## What to check
- Every failure shows What Happened, Is Data At Risk and Steps. Every button or page named in a step exists for this
  role. A User is told to ask the Admin, never to open Settings or Restore.
- No raw codes without words, no `<no value>`, `{placeholders}`, internal ids or dates like 2026-12-06.
- Nothing says "safe" or "Protected" next to an open failure of the same target.
- Forms: the error is next to the field and in a summary, typed values stay (not passwords), an error inside
  "Advanced settings" is visible, success is said after saving.
- Layout at 1440x900, 1024x768, 768x1024 and 390x844, light and dark: no clipping, overlap or sideways scroll, and
  the lines from the folder cards to the NAS and cloud cards meet their cards.
- Keyboard: visible focus, sensible order, labels, contrast.
- Console and network: errors, 404, 500.

## Rules of the product (not bugs)
- No JavaScript and no outside fonts or files (content security policy).
- The Dashboard reloads itself about every 30 seconds.
- Names, labels and buttons are in Title Case. Sentences are normal.

## Report
Write `ui_audit_report_4.md` in the repository root, with screenshots in `ui_audit_4/`. For each finding give: id,
severity (Critical, High, Medium, Low), role, page, viewport and theme, steps, what you saw, what you expected,
screenshot. Order by severity. Then list what you tested and found good, and what you could not test.
