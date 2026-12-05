# AAM Backup Web UI — Comprehensive Screen-by-Screen Audit Report

**Target URL:** `https://127.0.0.1:8477/`  
**Viewports Tested:** Desktop (`1440×900`), Tablet (`768×1024`), Mobile (`390×844`)  
**Session Recording:** [recording.mp4](file:///C:/Users/malliath/.gemini/antigravity/brain/277413b2-b5bc-437f-82f5-7f0aa67525a3/recording.mp4)

---

> [!CAUTION]
> **Critical / Blocking Issues Found**
> - `POST /settings/check` (**Check now**) and `POST /settings/testmail` (**Send test email**) both return **500 Internal Server Error** and land on an `AAM-SYS-13` error page with **no navigation bar or back link**, stranding the user.
> - **Backup history (`/runs`)** is clipped horizontally on Mobile (`390×844`) — cutting off the `Result` badge and hiding the `Problem` column — and sorts by run ID rather than timestamp despite claiming **"Newest first"**.

---

## Issue Summary by Severity

| Severity | Count | Key Areas |
| :--- | :---: | :--- |
| **Critical / Functional** | 4 | 500 errors on `/settings/check` & `/settings/testmail`, dead-end error page, `/runs` sort order bug, `Verify now` ambiguity |
| **High / Layout & Responsive** | 4 | Mobile `/runs` table clipping, Mobile `/settings` cramped schedule row, Tablet navbar `Log out` wrap, Desktop `/settings` 3-col orphan card |
| **Medium / UX & Polish** | 10 | Unstyled `/status?done=run_now` flash, duplicate badges on cards, mid-word path breaks, missing punctuation, missing copy buttons on `/restore`, missing back link on HTML reports, `/settings/folder` active nav state, `/runs` missing footer, Section 7 label/checkbox wrap, subtle inline warnings |
| **Low / A11y & Console** | 5 | `404 /favicon.ico`, `[DOM]` password-form username warning, CSS counter `. Firm` headings in a11y tree, extra space in `/runs` link accessible names, 30s auto-refresh resetting focus |

---

## Screen-by-Screen Findings

### 1. Dashboard (`/status`, `/status?done=run_now`)
- **Page Title:** `Dashboard - AAM Backup`
- **Elements & States Tested:**
  - Hero status banner (`Your files are safe, but something needs your attention`)
  - **Needs your action** card (`The NAS did not start`, `Fault code AAM-NAS-02`)
  - **Destinations** diagram & cards (**The main server**, **The NAS**, **The cloud**)
  - **Run backup now** & **Verify now** buttons (clicked **Verify now** → redirected to `/status?done=run_now`)
  - **This week** matrix links, **Last backups** links, **Reports** link, footer (`AAM Backup 0.0.0-dev · Last updated ...`)

#### Layout & Responsiveness
- **Desktop (`1440×900`):** 2-column destination diagram with SVG connector lines (`20:00`, `18:00`), 7-day horizontal **This week** table, 2-column bottom grid (**Last backups** | **Reports**).
  - *Issue:* **Reports** card only contains a single link, leaving noticeable empty vertical space next to **Last backups**.
- **Tablet (`768×1024`):** Cleanly switches to stacked single-column layout (SVG connector hidden, **This week** switches to vertical per-destination list).
  - *Issue:* Top navbar wraps **Log out** onto a second row even though all 6 nav links fit on the first row.
- **Mobile (`390×844`):** Clean single-column vertical layout with zero horizontal overflow.

#### Functional, UX & Accessibility Issues
- **`Verify now` vs. `Run backup now` ambiguity:** Clicking **Verify now** on **The cloud** redirects to `/status?done=run_now` and displays `"AAM Backup started the run."` — identical to **Run backup now**, without distinguishing whether a verification or backup started.
- **Unstyled flash message:** On `/status?done=run_now`, `"AAM Backup started the run."` (`role="status"` `aria-live="polite"`) renders as plain text floating above the hero card with no alert background, border, or icon.
- **Duplicate status badges:** **The NAS** and **The cloud** cards each display the status pill (`× Failed` / `✓ Safe`) twice inside the same card (top-right corner AND inline after the description), plus a third time on the desktop connector line.
- **Mid-word path wrapping:** Long Windows source path (`C:\Users\malliath\AppData\Local\Temp\TestUIDemoServer1126922128\001`) breaks mid-word/mid-number (`Tem` / `p\...` on desktop, `TestUIDemoServer1` / `126922128\001` on mobile).
- **Missing punctuation:** No period/separator between status and timestamp text (e.g., `Not backed up for 2 days Last backup 2 days ago`, `Protected Last backup 28 h ago`).
- **Auto-refresh disruption:** Page reloads every ~30 seconds, resetting scroll/focus state during interaction.

#### What Works Well
- Clear visual hierarchy, intuitive SVG flow diagram on desktop, responsive transformation of **This week** into a clean vertical list on tablet/mobile, and descriptive screen-reader labels (`No result` on `—` cells).

---

### 2. Backup History (`/runs`, `/runs?target=nas`, `/runs?target=cloud`)
- **Page Title:** `Backup history - AAM Backup`
- **Elements & States Tested:** Filter pills (**All**, **The NAS**, **The cloud**), 6-column history table (`Date and time`, `Destination`, `FY folder`, `Kind`, `Result`, `Problem`), row detail links.

#### Layout & Responsiveness
- **Desktop (`1440×900`) & Tablet (`768×1024`):** All 6 columns fit cleanly with no clipping.
- **Mobile (`390×844`):**
  - *Issue (High):* **Horizontal table clipping!** The `Result` column header (`Re...`) and status badges (`Failed` / `Safe`) are clipped at the right edge of the card, and the `Problem` column is completely cut off/invisible.
  - *Issue:* `FY26-27` wraps awkwardly across two lines (`FY26-` / `27`).

#### Functional, UX & Accessibility Issues
- **Incorrect sort order:** Subheading states `"Newest first"`, but `3 Dec 2026 18:00` (ID 4) appears **above** `3 Dec 2026 20:00` (ID 3), and `2 Dec 2026 18:00` (ID 2) appears **above** `2 Dec 2026 20:00` (ID 1) — indicating sorting by ID descending rather than actual timestamp.
- **Accessible link name spacing:** Row links have a stray space before the comma (e.g., `"4 Dec 2026 20:00 , Backup 6"`).
- **Missing footer:** Global version/timestamp footer present on `/status` is absent here.

#### What Works Well
- Filter pills work reliably with clear active states and clean URL query params (`?target=nas`, `?target=cloud`).

---

### 3. Backup Detail (`/runs/6`, `/runs/5`, `/runs/3`)
- **Page Titles:** `Backup 6 - AAM Backup`, `Backup 5 - AAM Backup`, `Backup 3 - AAM Backup`
- **Elements & States Tested:** Tested Failed NAS (`/runs/6`), Safe Cloud (`/runs/5`), and Safe NAS (`/runs/3`), including **Back to Backup history** link, fault explanation card, and expanded **All details** disclosure (`Backup record` key-value table).

#### Layout & Responsiveness
- **Desktop (`1440×900`), Tablet (`768×1024`), Mobile (`390×844`):** Clean across all three viewports; `Started` / `Ended` cards stack cleanly on mobile, and the expanded `Backup record` table fits `390px` with zero overflow.

#### Functional, UX & Accessibility Issues
- **Functional/Network/Console:** None (`200 OK`, 0 console errors).
- **Redundant copy (`/runs/6`):** `"sent the wake-up signal (Wake-on-LAN) to the NAS (the NAS)."`

#### What Works Well
- `Backup history` nav tab remains underlined as active; **All details** `<details>` disclosure keeps technical fields tucked away cleanly for non-technical users.

---

### 4. Problems (`/decisions`)
- **Page Title:** `Problems - AAM Backup`
- **Elements & States Tested:** **Open problems** card (`The NAS did not start`, `Needs your action` badge, `What happened`, `Is data at risk?`, `What to do`, `Fault code AAM-NAS-02`) and **Your decisions in the last 30 days** (`No decisions in the last 30 days.`).

#### Layout & Responsiveness
- **Desktop (`1440×900`), Tablet (`768×1024`), Mobile (`390×844`):** Clean card layout and wrapping on all three viewports.

#### Functional, UX & Accessibility Issues
- **Functional/Network/Console:** None (`200 OK`, 0 console errors).
- **Redundant copy:** Same `"to the NAS (the NAS)."` phrasing as `/runs/6`.

#### What Works Well
- Clear plain-language structure (`What happened` / `Is data at risk?` / `What to do`) with red left accent border for urgency.

---

### 5. Restore (`/restore`)
- **Page Title:** `Restore - AAM Backup`
- **Elements & States Tested:** **Restore from the NAS** (`FY25-26`, `FY26-27`, `_versions\` paths, instructions, red warning box) and **Restore from the cloud** (Start menu instructions, `C:\Restored\`, runbook `gcs-noncurrent-restore.md`).

#### Layout & Responsiveness
- **Desktop (`1440×900`):** Side-by-side 2-column cards.
- **Tablet (`768×1024`) & Mobile (`390×844`):** Cleanly stacks into 1 column; long paths wrap inside styled code blocks without overflowing.

#### Functional, UX & Accessibility Issues
- **Functional/Network/Console:** None (`200 OK`, 0 console errors).
- **No one-click Copy buttons:** Users must manually select and copy long Windows paths.

#### What Works Well
- Clear read-only disclaimer at top and prominent red warning banner (`Do not copy over the live files before you check them.`).

---

### 6. Reports (`/reports` & `/reports/weekly/*.html`)
- **Page Titles:** `Reports - AAM Backup`; `Weekly backup report: 2026-11-23..2026-11-29 - Test Firm` (plus `2026-11-16..2026-11-22` and `2026-11-09..2026-11-15`)
- **Elements & States Tested:** **Weekly** & **Monthly** (`No monthly period has ended yet.`) lists on `/reports`; opened all 3 weekly HTML reports (`/reports/weekly/2026-11-30.html`, `2026-11-23.html`, `2026-11-16.html`).

#### Layout & Responsiveness
- **Desktop (`1440×900`), Tablet (`768×1024`), Mobile (`390×844`):** Both `/reports` and the standalone weekly HTML reports render cleanly with zero overflow at all 3 viewports.

#### Functional, UX & Accessibility Issues
- **Functional/Network/Console:** None (all 3 HTML reports return `200 OK`, 0 console errors).
- **Standalone report navigation:** Opening a weekly HTML report leaves the app shell with no **"Back to Reports"** link (requires browser Back).
- **Inconsistent capitalization:** Timeline table header uses `NAS backup` vs lowercase `cloud backup`.

#### What Works Well
- Descriptive accessible link names (`Open the report: 2026-11-23..2026-11-29`, `CSV file: ...`) and clean email-ready report formatting.

---

### 7. Settings (`/settings`, `/settings/folder`, `/settings/check`, `/settings/testmail`)
- **Page Titles:** `Settings - AAM Backup`, `Choose a folder - AAM Backup`, `AAM Backup had an unexpected error (AAM-SYS-13) - AAM Backup`
- **Elements & States Tested:**
  - All 10 form sections + all 6 **+ Advanced settings** disclosures (`Financial year`, `Backup to the cloud`, `Backup to the NAS`, `Email`, `Network`, `Dashboard`)
  - Bottom action cards: **Gmail app password**, **NAS password**, **Google Cloud key (service-account key)**, **Passwords**, **Check the connections** (**Check now**, **Send test email**), **Restart**
  - **Browse for a folder** (`/settings/folder` & `/settings/folder?p=C%3A%5C`), including drive listing, directory listing, `Up one level`, `All drives`, `Back to the settings`

#### Layout & Responsiveness
- **Desktop (`1440×900`):**
  - *Issue:* Bottom action cards use a 3-column grid, leaving **Passwords** alone on row 2 at 1/3 width with two empty columns.
  - *Issue:* Section 7 (`Weekly check and reports`): `Weekly check nights (read only)` wraps awkwardly to `only)`, and the two report checkboxes split across two rows (right column, then left column).
- **Tablet (`768×1024`):** Form sections and bottom cards stack cleanly into 1 column; `Weekly check nights (read only)` still wraps `only)`. `/settings/folder?p=C%3A%5C` fits cleanly.
- **Mobile (`390×844`):**
  - *Issue:* In Sections 4 & 5 (`Backup schedule`), `Day (for weekly or monthly)` and `Time` sit side-by-side in a narrow flex row without wrapping, cramping the `Time` input (`06:00 PM` / `08:00 PM`).
  - `/settings/folder?p=C%3A%5C` fits cleanly on mobile.

#### Functional, UX & Accessibility Issues
- **`Check now` (`POST /settings/check`) → 500 Internal Server Error:** Navigates to `AAM-SYS-13` error page.
- **`Send test email` (`POST /settings/testmail`) → 500 Internal Server Error:** Navigates to `AAM-SYS-13` error page.
- **Dead-end error page:** `AAM-SYS-13` error page has **no nav bar and no Back/Dashboard link**, stranding the user.
- **Console DOM warning:** `[DOM] Password forms should have (optionally hidden) username fields for accessibility`.
- **CSS counter headings in a11y tree:** Section headings expose a leading dot (e.g., `heading ". Firm" level="2"`) instead of `"1. Firm"`.
- **Missing active nav state:** `/settings/folder` does not underline `Settings` in the top navbar.
- **Copy mismatch in Section 7:** `Weekly check: time limit (hours)` help text says `"AAM Backup stops the backup when this time ends."` instead of `"weekly check"`.
- **Subtle inline warnings:** Schedule overlap / night-window warnings use only a thin left bar without a tinted background or warning icon.

#### What Works Well
- Progressive disclosure via **+ Advanced settings** keeps the main form approachable; `/settings/folder` directory browser is fast, clear, and non-destructive.

---

### 8. Login (`/login`)
- **Page Title:** `Log in - AAM Backup`
- **Elements & States Tested:** Password input, **Log in** button, wrong password submission (`wrong-pass` → `401` + `"Wrong password."` alert), valid login (`int web admin passphrase`), and **Log out** flow.

#### Layout & Responsiveness
- **Desktop (`1440×900`), Tablet (`768×1024`), Mobile (`390×844`):** Centered card scales cleanly across all 3 viewports with zero overflow.

#### Functional, UX & Accessibility Issues
- **`GET /favicon.ico` → 404 Not Found** on initial load (logs console error).
- **`[DOM] Password forms should have (optionally hidden) username fields for accessibility`** verbose console notice.

#### What Works Well
- Wrong password displays a clear red `"Wrong password."` message with `role="alert"` (`aria-live="assertive"`), clears the field, and restores focus.
