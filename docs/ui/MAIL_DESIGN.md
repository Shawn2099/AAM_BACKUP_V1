# Alert mail design (2.1.1)

Same look as the weekly report email and the dashboard incident card. Code: `v2/internal/notify/compose.go`
(`composeAlertMail`) and `v2/internal/notify/templates/layout.tmpl` (one shared "alert" template; the kind files only call it).
Pictures: `docs/ui/mail_design/<kind>_desk.png` (760 px) and `<kind>_phone.png` (390 px). The test email uses the same look.

## What changed

Layout: header band per kind (Needs Action amber, Critical red, Warning light amber, Info blue, Fixed green) with firm name, kind word
and fault title; reminder as a small pill under the band; one callout; numbered step boxes (first one bigger and tinted); the button
"Open The Dashboard" (only when a dashboard address exists); fact tiles; "Details"; small footer with fault code,
"AAM Backup <version> on <server>" and the weekly report line. Table layout, inline styles, max 640 px, no images, fonts or scripts.

Content:
- Answer first. The callout opens with one short line by kind, then "Is Your Data At Risk?" with the catalog text.
- At most 2 steps in the box. A third step or later one is moved into Details, so nothing is lost.
- The long "What Happened" text moved to the bottom, under "Details".
- Fact tiles replace the old "Backup: Backup 42, NAS, FY26-27" line: Destination, FY Folder, Last Good Backup (only when the
  fault carries it), Open Since (reminders and Fixed mails), Backup Number. Fixed mails: Open For and Fixed By.
- All times are human, IST: "1 Dec 2026, 21:45". Raw RFC3339 never appears (it did in the Fixed mail "First reported").
- The text part says the same, in the same order.
- Catalog texts (`core/faults`) are unchanged.

## Before and after, by kind

| Kind | Before | After |
| --- | --- | --- |
| Needs Action | Chip, title, What Happened, Is Your Data At Risk?, What To Do (one grey box), italic reminder, "Backup: ..." line, button, fault code | Amber band, reminder pill, "Action needed." + risk line, 2 step boxes, button, facts, Details |
| Critical | Same as Needs Action, red chip | Red band, "Action needed now." |
| Warning | Same, amber chip | Light amber band, "Please look at this." |
| Info | Same, blue chip | Blue band, "Information only." |
| Fixed | "This problem is fixed...", box with What was wrong / First reported (raw time) / Fixed by | Green band, tick + "This problem is fixed. You do not need to do anything.", button, facts (Open Since, Open For, Fixed By), Details |

## Not done, and why

- Subjects: the scannable pattern "[Firm] NAS: ... - action needed" contradicts P277 (subject tags `[AAM Backup ACTION]` etc.; the sim
  parser follows them). Subjects are unchanged.
- "Your files are safe" as a fixed headline: not every fault says the data is safe, so the callout shows the catalog risk text.
- Last Good Backup is shown only when the fault already has it (`last_good`); no new lookups were added.

## Report email: Who Did What (P289)

The weekly and monthly report email body no longer lists "Who Did What". When there are entries it has one line,
"Who did what: see the attached PDF report." The PDF is unchanged. `docs/ui/report_design/weekly_email.png` is regenerated.
