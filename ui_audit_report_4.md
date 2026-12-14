# AAM Backup Web UI — Exhaustive Audit Report (Fourth Pass)

**Target:** `https://127.0.0.1:8477/`  
**Viewports Tested:** `1440×900`, `1024×768`, `768×1024`, `390×844`  
**Themes Tested:** Light mode and Dark mode  

---

## 1. Status of Previous Findings (`F-02`, `F-03`, `F-04`, `F-06`, `F-08`, `F-09`)

| ID | Summary | Status | Details |
| :--- | :--- | :--- | :--- |
| **F-02** | Valid `/settings` edits blocked by pre-populated local `NAS folder path` failing UNC validation | **FIXED** | Changing **Firm Name** (`Test Firm` → `Test Firm 2`) and clicking **Save Settings** now succeeds and redirects to `/settings?done=saved` (`"AAM Backup saved the settings."`). Restored back to `Test Firm` cleanly (`ui_audit_4/F-02_fixed.png`). |
| **F-03** | `/restore` NAS folder paths horizontally clipped | **FIXED** | Path boxes under **Restore From NAS** now show full UNC paths (`\\nas\backups\FY25-26`, `\\nas\backups\FY26-27`, `\\nas\backups\_versions\`) with zero clipping across Desktop (`1440×900`) Light and Mobile (`390×844`) Dark (`ui_audit_4/F-03_fixed_desktop.png`, `ui_audit_4/F-03_fixed_mobile.png`). |
| **F-04** | View-only user sees active-looking `Run Backup Now` / `Verify Now` buttons | **INTENTIONAL / REDESIGNED** | In the new multi-user RBAC model (`/users`, `/audit`), the `User` role is explicitly permitted to trigger backups, verifications, and report emails (confirmed in Audit Trail: `Priya (User) — Pressed Verify Now for the cloud` / `Pressed Run Backup Now for the NAS`), while `Restore`, `Users`, `Audit Trail`, and `Settings` are hidden from `User` in the navbar. |
| **F-06** | Settings `422` validation failure has no top-level error summary banner | **FIXED** | Submitting invalid fields (`Sender Address = not-an-email`, `Proxy = bad-proxy` inside closed `+ Advanced Settings`) now shows a prominent red top-level summary banner: `"AAM Backup saved nothing. Correct these fields. Email: Sender Address. Network: Proxy."` (`role="alert"`, `live="assertive"`), auto-opens the closed disclosure, and displays inline field errors (`ui_audit_4/F-06_fixed.png`). |
| **F-08** | Standalone HTML report back link & password-form DOM console warning | **FIXED (mostly)** | **Fixed:** `/login` now includes a `"Name"` field, eliminating the `[DOM] Password forms should have (optionally hidden) username fields` console warning; clicking **Open** on `/reports` now opens the standalone HTML report in a **new tab** (`target="_blank"`), so users are never stranded (`ui_audit_4/F-08_report_newtab.png`). **Minor remaining:** Timeline table header in `/reports/weekly/2026-11-30.html` still mixes `NAS backup` / `cloud backup` capitalization (tracked in `F-11`). |
| **F-09** | Blank vertical whitespace inside `Cloud` card on desktop Dashboard | **FIXED** | On `/status` (`1440×900`, `1024×768`), the **Cloud** card now hugs its content cleanly without a large empty gap above `More Details` / `Verify Now` / `Run Backup Now` (`ui_audit_4/F-09_fixed_light.png`, `ui_audit_4/F-09_fixed_dark.png`). |

---

## 2. All Open & New Findings (Ordered by Severity)

*(Zero Critical, High, or Medium issues remain.)*

### F-10 — Top navigation bar wraps to 2 rows at `768×1024` and 3 rows at `390×844` with 8 nav items
- **Severity:** Low
- **Page:** Global Header (all authenticated pages, observed on `/status` and `/restore`)
- **Viewport and theme:** `768×1024` and `390×844`, Dark mode & Light mode
- **Steps:**
  1. Log in as Admin and view `/status` or `/restore` at `768×1024` and `390×844`.
- **What you saw:** With the addition of **Users** and **Audit Trail** (8 nav links total), `Settings` wraps alone onto a centered second row at `768×1024`, and the nav wraps across 3 rows at `390×844`.
- **What you expected:** Consider a compact mobile menu/drawer or tighter nav grouping on narrow viewports so the header stays compact.
- **Screenshot:** `ui_audit_4/F-10_tablet.png` (`768×1024`), `ui_audit_4/F-10_mobile.png` (`390×844`)

---

### F-11 — Minor copy quirks (`to the NAS (nas)` & report Timeline capitalization)
- **Severity:** Low
- **Page:** `/status` (`Needs Your Action`), `/reports/weekly/2026-11-30.html`
- **Viewport and theme:** All viewports & themes
- **Steps:**
  1. Inspect **Needs Your Action** → **What Happened** on `/status`.
  2. Open `/reports/weekly/2026-11-30.html` and inspect the **Timeline** table header.
- **What you saw:**
  1. `/status` → **What Happened:** `"sent the wake-up signal (Wake-on-LAN) to the NAS (nas)."` (redundant lowercase `(nas)`).
  2. `/reports/weekly/2026-11-30.html` → **Timeline** header: `NAS backup` vs lowercase `cloud backup`.
- **What you expected:** Clean copy (`"to the NAS."` and consistent capitalization `"Cloud backup"`).
- **Screenshot:** `ui_audit_4/F-09_fixed_light.png`

---

## 3. What Was Tested and Found Good
- **New Multi-User & Audit Pages (`/login`, `/users`, `/audit`, `/account`):**
  - `/login` (`ui_audit_4/new_login.png`): Clean `"Name"` + `"Password"` form, zero console warnings, `401` with `"Wrong name or password."` alert on invalid credentials.
  - `/users` (`ui_audit_4/new_users.png`): Clear user table (`Admin`, `Priya`, `User`), `Rename` / `Reset Password` / `Remove User` actions, and **Add User** form.
  - `/audit` (`ui_audit_4/new_audit.png`): Filterable by person (`All People`, `Admin`, `Priya`, `User`) and period (`Last 7 Days`, `Last 30 Days`, `All Time`), clean chronological table.
  - `/account` (`ui_audit_4/new_account.png`): Clean self-service **Change Password** form.
- **Dashboard (`/status`):** Clean across `1440×900`, `1024×768`, `768×1024`, and `390×844` in Light & Dark modes (`ui_audit_4/F-09_fixed_light.png`, `ui_audit_4/F-09_fixed_dark.png`). `Download Monthly Report` is properly `disabled` when no monthly period has ended yet.
- **Restore (`/restore`):** UNC paths display cleanly without clipping (`ui_audit_4/F-03_fixed_desktop.png`, `ui_audit_4/F-03_fixed_mobile.png`).
- **Reports (`/reports` & `/reports/weekly/2026-11-30.html`):** HTML report opens cleanly in a new tab (`target="_blank"`), preserving the main app session (`ui_audit_4/F-08_report_newtab.png`).
- **Settings (`/settings`):** Valid saves work (`/settings?done=saved`, `ui_audit_4/F-02_fixed.png`), and `422` validation shows both the top-level red summary banner and inline field errors with auto-opened `+ Advanced Settings` (`ui_audit_4/F-06_fixed.png`).

## 4. What Could Not Be Tested
- **Monthly reports:** `/reports` still showed `"No monthly period has ended yet."`.
- **Full-page screenshot of View-only `/status`:** The final `take_screenshot` call on View-only `/status` timed out after 1m0s (though the full accessibility snapshot of View-only `/status` was captured and verified).
