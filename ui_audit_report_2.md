# AAM Backup Web UI — Exhaustive Audit Report (Second Pass)

**Target:** `https://127.0.0.1:8477/`  
**Viewports Tested:** `1440×900`, `1024×768`, `768×1024`, `390×844`  
**Themes Tested:** Light mode and Dark mode  

---

## Findings (Ordered by Severity)

### F-01 — `Check now` and `Send test email` return 500 Internal Server Error with dead-end error page
- **Severity:** Critical
- **Page:** `/settings` → `/settings/check` and `/settings/testmail`
- **Viewport and theme:** `1440×900`, Light mode (applies to all viewports and themes)
- **Steps:**
  1. Log in as admin and navigate to `/settings`.
  2. Scroll to **Check the connections**.
  3. Click **Check now** (`POST /settings/check`) or **Send test email** (`POST /settings/testmail`).
- **What you saw:** Both requests returned HTTP `500` and navigated to `AAM Backup had an unexpected error (AAM-SYS-13)`. The error page has **no navigation bar and no "Back to Settings" / "Dashboard" link**, stranding the user unless they press the browser Back button.
- **What you expected:** Connection and email checks should either display an inline status/error result on `/settings` or, if an unexpected error occurs, render a recoverable error page with navigation back to Settings or the Dashboard.
- **Screenshot:** `ui_audit_2/F-01.png`

---

### F-02 — Saving Settings with valid edits is blocked by pre-populated local `NAS folder path` failing UNC validation
- **Severity:** High
- **Page:** `/settings`
- **Viewport and theme:** `1440×900`, Dark mode (applies to all viewports and themes)
- **Steps:**
  1. Log in as admin and open `/settings` (note `NAS folder path` is pre-filled with a local Windows temp path).
  2. Edit another field (or trigger form validation) and click **Save settings**.
  3. Observe validation errors.
- **What you saw:** **NAS folder path** failed validation with: `"NAS folder path must be a UNC path \\host\share[\folder] without '..' or trailing '\'"`. Because the pre-populated demo path is not a UNC path, any form submission that triggers validation cannot pass unless the user also rewrites `NAS folder path` to a UNC path. (Submitting without changes redirects to `/settings?done=nochange`.)
- **What you expected:** Pre-configured/loaded settings on `/settings` should be valid against the form's own validation rules, or unchanged demo/local paths should not block saving other settings.
- **Screenshot:** `ui_audit_2/F-02.png`

---

### F-03 — Restore NAS folder paths are horizontally clipped, hiding the actual folder names (`FY25-26`, `FY26-27`, `_versions\`)
- **Severity:** High
- **Page:** `/restore`
- **Viewport and theme:** `1440×900`, Dark mode (also affects Light mode)
- **Steps:**
  1. Log in and navigate to `/restore`.
  2. Inspect the three path boxes under **Restore from the NAS**.
- **What you saw:** Each path box truncates/clips horizontally at `C:\Users\malliath\AppData\Local\Temp\TestUIDemoSe...`, completely hiding the distinguishing suffix (`\002\FY25-26`, `\002\FY26-27`, `\002\_versions\`).
- **What you expected:** Full paths should wrap cleanly inside the path boxes (or provide horizontal scroll plus a one-click Copy button) so users can read which folder is which.
- **Screenshot:** `ui_audit_2/F-03.png`

---

### F-04 — View-only user sees active-looking `Run backup now` / `Verify now` buttons that lead to a 403 dead-end
- **Severity:** Medium
- **Page:** `/status` → `/trigger/backup`
- **Viewport and theme:** `1440×900`, Light mode (applies to all viewports and themes)
- **Steps:**
  1. Log in with the view-only password.
  2. On `/status`, inspect **Run backup now** and **Verify now** buttons on **The NAS** and **The cloud** cards, then click **Run backup now**.
- **What you saw:** The buttons are not `disabled` and look visually identical to enabled primary/secondary buttons (only a muted caption below the cards says `(Log in with the admin password to press these buttons.)`). Clicking **Run backup now** submits `POST /trigger/backup`, returns HTTP `403`, and navigates to `"You need the admin password"` with only a `"Log in with the admin password"` button (no `"Back to Dashboard"` link).
- **What you expected:** For view-only users, action buttons should either be hidden or rendered with the `disabled` attribute and disabled styling so users aren't misled into clicking them.
- **Screenshot:** `ui_audit_2/F-04.png` (and 403 page at `ui_audit_2/F-04_403.png`)

---

### F-05 — Mobile (`390×844`) Dashboard connector lines overlap on left rail and omit arrowheads
- **Severity:** Medium
- **Page:** `/status`
- **Viewport and theme:** `390×844`, Light mode & Dark mode
- **Steps:**
  1. Open `/status` at `390×844` in Light mode and Dark mode.
  2. Inspect the connector lines from `FY26-27` to **The NAS** (`Next 20:00`) and **The cloud** (`Next 18:00`).
- **What you saw:** The green connector line to `Next 18:00` draws directly on top of the horizontal segment of the red line from the center gray dot to the left rail, obscuring the red line's path. Additionally, the `Next 20:00` and `Next 18:00` pills touch the card top borders with no arrowheads (unlike `1440×900`, `1024×768`, and `768×1024`).
- **What you expected:** Red and green branches should remain visually distinct without overlapping each other, and arrowheads should align consistently with the pills.
- **Screenshot:** `ui_audit_2/F-05_light.png` (Light) and `ui_audit_2/F-05_dark.png` (Dark)

---

### F-06 — Settings 422 validation failure has no top-level error summary banner
- **Severity:** Medium
- **Page:** `/settings`
- **Viewport and theme:** `1440×900`, Dark mode (applies to all viewports and themes)
- **Steps:**
  1. Submit `/settings` with invalid fields (e.g., `Sender address = not-an-email` and `Proxy = bad-proxy` inside a closed `+ Advanced settings` disclosure).
  2. Observe the top of the page after `POST /settings` returns `422`.
- **What you saw:** Closed `+ Advanced settings` disclosures **do** auto-open and inline errors appear next to each invalid field (`role="alert"`), however the top of `/settings` shows **no summary banner** indicating that settings were not saved or listing/linking to the errors below.
- **What you expected:** A top-level error summary banner (e.g., `"Settings were not saved. Fix the N errors below."`) should appear at the top of `/settings` so users immediately know the save failed.
- **Screenshot:** `ui_audit_2/F-06.png`

---

### F-07 — `Verify now` and `Run backup now` produce identical generic confirmation (`/status?done=run_now`)
- **Severity:** Low
- **Page:** `/status` → `/status?done=run_now`
- **Viewport and theme:** `1024×768`, Light mode (applies to all viewports and themes)
- **Steps:**
  1. Click **Verify now** or **Run backup now** on either destination card.
- **What you saw:** Both actions redirect to `/status?done=run_now` and display `"AAM Backup started the run."` without specifying which destination (NAS vs. Cloud) or which action (Backup vs. Verify) was started.
- **What you expected:** Confirmation should specify the destination and action (e.g., `"Started verification for The cloud."`).
- **Screenshot:** `ui_audit_2/F-07.png`

---

### F-08 — Minor UX/polish issues: missing `/favicon.ico` (404), no back link on HTML reports, inactive `Settings` tab on `/settings/folder`, and password-form DOM console warning
- **Severity:** Low
- **Page:** Global (`/favicon.ico`), `/reports/weekly/*.html`, `/settings/folder`, `/login` & `/settings`
- **Viewport and theme:** All viewports & themes
- **Steps & What you saw:**
  1. Initial page load requests `GET /favicon.ico` → `404` console error.
  2. Standalone HTML weekly reports (`/reports/weekly/2026-11-30.html`) have no `"Back to Reports"` link (and Timeline header mixes `NAS backup` / `cloud backup` capitalization).
  3. `/settings/folder` does not underline `Settings` in the top navigation bar.
  4. `/login` and `/settings` log `[DOM] Password forms should have (optionally hidden) username fields for accessibility` in the console.
- **What you expected:** Serve a favicon (or `<link rel="icon">`), include a back link on HTML reports, highlight `Settings` on `/settings/folder`, and include hidden username fields on password forms.
- **Screenshot:** N/A (console/DOM & navigation observations)

---

## What Was Tested and Found Good
- **Login (`/login`):** Clean centered layout at all 4 viewports in Light & Dark modes; wrong password returns `401` with accessible `"Wrong password."` (`role="alert"`, `aria-live="assertive"`), clears input, and refocuses.
- **Dashboard (`/status`) diagram & responsiveness:** At `1440×900`, `1024×768`, and `768×1024`, the vertical flow (`FY26-27` → dot → `Next 20:00` / `Next 18:00` pills with arrowheads → NAS & Cloud cards) aligns cleanly with zero clipping or overflow; `This week` adapts cleanly to a vertical list on `390×844`; Dark mode contrast is sharp and readable.
- **Backup history (`/runs`, `/runs?target=nas`, `/runs?target=cloud`):** Newest-first timestamp sorting is accurate; all 3 filter pills work; Mobile (`390×844`) table layout fits cleanly without clipping; `/runs/999999` returns a proper `404` (`Backup not found`) page with full navbar and `"Back to Backup history"` button; `/runs/6`, `/runs/5`, `/runs/3` and **All details** disclosures render cleanly across all viewports and themes.
- **Problems (`/decisions`):** Clear plain-language breakdown (`What happened`, `Is data at risk?`, `What to do`, `Fault code AAM-NAS-02`), clean in Light & Dark modes.
- **Reports (`/reports` & CSV):** All 3 weekly HTML reports load `200 OK` and are mobile-friendly; CSV link (`/reports/weekly/2026-11-30.csv`) returns `200 OK` with `text/csv; charset=utf-8` and `Content-Disposition: attachment; filename="aam-weekly-2026-11-30.csv"`.
- **Settings (`/settings`, `/settings/folder`):** All 10 sections and all 6 `+ Advanced settings` disclosures work; closed disclosures **auto-open** when they contain validation errors; bottom action cards form a balanced 2×2 grid; `/settings/folder` drive & directory navigation works cleanly; Dark mode styling is consistent.
- **View-only access control:** `Settings` nav link is hidden, `/settings` returns `403`, `/trigger/backup` returns `403`, and all read-only pages (`/status`, `/runs`, `/runs/6`, `/decisions`, `/restore`, `/reports`) remain accessible.

## What Could Not Be Tested
- **Monthly reports:** `/reports` showed `"No monthly period has ended yet."`, so no monthly HTML/CSV report existed to open.
- **Saving modified Settings successfully:** Blocked by F-02 (pre-populated local `NAS folder path` fails UNC validation on submit) and by avoiding destructive changes (`Restart AAM Backup`, overwriting passwords, uploading keys).
