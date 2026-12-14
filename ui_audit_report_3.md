# AAM Backup Web UI — Exhaustive Audit Report (Third Pass)

**Target:** `https://127.0.0.1:8477/`  
**Viewports Tested:** `1440×900`, `1024×768`, `768×1024`, `390×844`  
**Themes Tested:** Light mode and Dark mode  

---

## 1. Status of Previous Findings (`F-01` – `F-08`)

| ID | Summary | Status | Details |
| :--- | :--- | :--- | :--- |
| **F-01** | `Check now` & `Send test email` 500 error | **FIXED** | Both `POST /settings/check` and `POST /settings/testmail` now return `200 OK` with dedicated result tables (`NAS folder: PASS`, `Cloud bucket: WARN`, `Email: PASS`), full navbar, and `"Back to the settings"` button (`ui_audit_3/F-01_check_fixed.png`, `ui_audit_3/F-01_testmail_fixed.png`). |
| **F-02** | Valid `/settings` edits blocked by pre-populated local `NAS folder path` failing UNC validation | **STILL OPEN** | Changing `Firm name` to `Test Firm 2` and clicking **Save settings** still returns `422` because the pre-populated demo `NAS folder path` fails UNC validation (`ui_audit_3/F-02_F-06.png`). |
| **F-03** | `/restore` NAS folder paths horizontally clipped | **STILL OPEN** | Path boxes under **Restore from the NAS** still clip horizontally, hiding `\002\FY25-26`, `\002\FY26-27`, and `\002\_versions\` (`ui_audit_3/F-03.png`). |
| **F-04** | View-only user sees active-looking `Run backup now` / `Verify now` buttons | **STILL OPEN** | Buttons are still rendered without `disabled` and look clickable; clicking them POSTs and hits `403 You need the admin password` (`ui_audit_3/F-04.png`). |
| **F-05** | Mobile (`390×844`) Dashboard connector lines overlap on left rail | **FIXED** | Mobile (`390×844`) now uses a clean vertical trunk line on the left with separate horizontal red/green ticks to **The NAS** and **The cloud** — no overlapping lines (`ui_audit_3/F-05_fixed_light.png`, `ui_audit_3/F-05_fixed_dark.png`). |
| **F-06** | Settings `422` validation failure has no top-level error summary banner | **STILL OPEN** | Closed `+ Advanced settings` auto-open and inline errors appear next to fields, but there is still no top-level error summary banner at the top of `/settings` (`ui_audit_3/F-02_F-06.png`). |
| **F-07** | `Verify now` vs `Run backup now` confirmation ambiguity | **FIXED** | Clicking **Verify now** now redirects to `/status?done=verify_now` and displays `"AAM Backup started the weekly check."` (`ui_audit_3/F-07_fixed.png`). |
| **F-08** | `/favicon.ico` 404, HTML report back link, `/settings/folder` active tab, DOM password warning | **PARTIALLY FIXED** | **Fixed:** `/favicon.ico` 404 is gone; `/settings/folder` now underlines `Settings` in the navbar (`ui_audit_3/F-08_folder_fixed.png`). **Still open:** Standalone HTML reports (`/reports/weekly/2026-11-30.html`) still lack a `"Back to Reports"` link (and mix `NAS backup` / `cloud backup` capitalization); `/login` and `/settings` still log `[DOM] Password forms should have (optionally hidden) username fields for accessibility`. |

---

## 2. All Open & New Findings (Ordered by Severity)

### F-02 — Saving Settings with valid edits is blocked by pre-populated local `NAS folder path` failing UNC validation
- **Severity:** High
- **Page:** `/settings`
- **Viewport and theme:** `1440×900`, Dark mode (applies to all viewports and themes)
- **Steps:**
  1. Log in as admin and open `/settings`.
  2. Edit **Firm name** from `Test Firm` to `Test Firm 2` and click **Save settings**.
- **What you saw:** `POST /settings` returns `422` because the pre-populated demo `NAS folder path` (`C:\Users\malliath\AppData\Local\Temp\TestUIDemoServer4152991533\002`) fails UNC validation.
- **What you expected:** Valid edits to other fields should save cleanly without being blocked by an untouched pre-configured/demo `NAS folder path`.
- **Screenshot:** `ui_audit_3/F-02_F-06.png`

---

### F-03 — Restore NAS folder paths are horizontally clipped, hiding `FY25-26`, `FY26-27`, and `_versions\`
- **Severity:** High
- **Page:** `/restore`
- **Viewport and theme:** `1440×900`, Dark mode (applies to Light mode and narrower viewports)
- **Steps:**
  1. Navigate to `/restore`.
  2. Inspect the three path boxes under **Restore from the NAS**.
- **What you saw:** Each path clips horizontally inside its code box (`C:\Users\malliath\AppData\Local\Temp\TestUIDemoServer415299153...`), hiding the actual folder suffix (`\002\FY25-26`, `\002\FY26-27`, `\002\_versions\`).
- **What you expected:** Full paths should wrap cleanly inside the box (and ideally offer a Copy button).
- **Screenshot:** `ui_audit_3/F-03.png`

---

### F-04 — View-only user sees active-looking `Run backup now` / `Verify now` buttons that lead to a 403 page
- **Severity:** Medium
- **Page:** `/status` → `/trigger/backup`
- **Viewport and theme:** `1440×900`, Dark mode (applies to all viewports and themes)
- **Steps:**
  1. Log in with the view-only password.
  2. Inspect **Run backup now** and **Verify now** buttons on **The NAS** and **The cloud** cards.
- **What you saw:** Buttons are enabled in the DOM (no `disabled` attribute) and styled identically to active buttons, with only a muted caption below the cards (`(Log in with the admin password to press these buttons.)`).
- **What you expected:** Hide action buttons or mark them `disabled` with muted/disabled styling for view-only users.
- **Screenshot:** `ui_audit_3/F-04.png`

---

### F-06 — Settings `422` validation failure has no top-level error summary banner
- **Severity:** Medium
- **Page:** `/settings`
- **Viewport and theme:** `1440×900`, Dark mode (applies to all viewports and themes)
- **Steps:**
  1. Submit `/settings` with an invalid field (`422` response).
  2. Inspect the top of `/settings` after reload.
- **What you saw:** No summary banner appears at the top of the page indicating that settings were not saved or listing the errors below.
- **What you expected:** Display a top-level error summary banner (e.g., `"Settings were not saved. Fix the errors below."`).
- **Screenshot:** `ui_audit_3/F-02_F-06.png`

---

### F-09 — Blank vertical whitespace inside `The cloud` card on desktop Dashboard
- **Severity:** Low
- **Page:** `/status`
- **Viewport and theme:** `1440×900` & `1024×768`, Light & Dark mode
- **Steps:**
  1. Open `/status` at `1440×900` or `1024×768`.
  2. Compare **The NAS** and **The cloud** cards.
- **What you saw:** Because **The cloud** card omits the `FY26-27 (this year): Protected` summary lines when healthy while stretching to match **The NAS** card's height, there is a large empty gap between `4 Dec, 18:00 / 6 Dec, 18:00` and the `More details` / `Verify now` / `Run backup now` footer.
- **What you expected:** Show the `FY26-27 (this year): Protected` summary or align card content spacing so there isn't a large blank gap.
- **Screenshot:** `ui_audit_3/F-09_light.png` (Light) and `ui_audit_3/F-09_dark.png` (Dark)

---

### F-08 (Remaining items) — Standalone HTML report navigation & password-form DOM warning
- **Severity:** Low
- **Page:** `/reports/weekly/2026-11-30.html`, `/login`, `/settings`
- **Viewport and theme:** All viewports & themes
- **What you saw:** Standalone HTML reports lack a `"Back to Reports"` link and mix `NAS backup` / `cloud backup` capitalization in the Timeline header; `/login` and `/settings` still log `[DOM] Password forms should have (optionally hidden) username fields for accessibility`.
- **What you expected:** Add a `"Back to Reports"` link to HTML reports (or open in a new tab) and include hidden username fields on password forms.
- **Screenshot:** N/A (navigation & console observations)

---

## 3. What Was Tested and Found Good
- **Redesigned Dashboard (`/status`) across all 4 viewports (`1440×900`, `1024×768`, `768×1024`, `390×844`) in Light & Dark modes:** Crisp SVG flow diagram with `× Failed` badge and aligned arrowheads on desktop (`1440×900`, `1024×768`), clean left-rail tree on tablet/mobile (`768×1024`, `390×844`), `Reports` card now balanced with 3 action links (`Open the weekly report`, `Download the weekly CSV file`, `See all reports`), and `Verify now` displays `"AAM Backup started the weekly check."`.
- **Settings (`/settings/check`, `/settings/testmail`, `/settings/folder`):** `Check now` and `Send test email` now return `200 OK` with clear PASS/WARN result tables and `"Back to the settings"` link; `/settings/folder` highlights `Settings` in the navbar.
- **Login, Backup history, Problems, Reports, View-only 403 enforcement:** All verified working cleanly with zero 500s and zero console errors on normal navigation (aside from expected 401/403/422 test cases and the verbose DOM password-form hint).

## 4. What Could Not Be Tested
- **Monthly reports:** `/reports` still showed `"No monthly period has ended yet."`.
- **Successful Settings save:** Blocked by `F-02` (pre-populated local `NAS folder path` failing UNC validation on submit) and by avoiding destructive actions (`Restart AAM Backup`, overwriting passwords, uploading keys).
