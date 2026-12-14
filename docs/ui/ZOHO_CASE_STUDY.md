# Zoho design case study, and what AAM Backup should adopt

Date: 2026-12-13. Author: research agent. Status: input for the owner. Nothing here is decided.

## 0. How to read this document

- Every claim about Zoho has a URL. A line marked **(inference)** is my reading of a screenshot or a pattern. It is not a Zoho statement.
- Search was done with the standard web search and page fetches. I did not log in to Zoho products. I saw no screenshots myself.
- **Gaps.** I found no official page that lists Zoho's "design principles" by name. I could not confirm in a primary source: the Zoho Books Settings left rail, a Settings search box, a density setting in Zoho Books, or an accessibility statement. I say so where it matters. Do not treat these as facts.
- Zoho help pages show a different left menu for the help site and for the product. Only the product matters for design. I separate them.

---

## 1. Design philosophy and principles

What Zoho says, with sources:

1. **In-house, long-term, privacy first.** The brand page lists five values: prioritise R&D (build in-house), treat people and knowledge as capital, security and privacy as a responsibility, "personalized professionalism", and a long-term approach. Messages: "Choose Privacy. Choose Zoho." and "Made in India. Made for the World." Voice: "professional yet friendly, subtle yet confident", adaptable to diverse audiences. Source: https://www.zoho.com/branding/branding-identity.html
2. **Make many apps look like one.** For Zoho One, Zoho says it wants the suite to "look like one application" although it has about 50 apps. Its chief evangelist calls this "an ongoing work in progress". The 2025 redesign adds "Spaces" (Personal, Organization, Department), a top toolbar, a central search and an action panel. Zoho says most customers use about 22 apps. Source: https://www.computerworld.com/article/4093763/zoho-revamps-zoho-ones-ui-to-focus-on-work-not-apps.html (20 Nov 2025). Earlier step: the Unified UI of Zoho One shipped on 19 Oct 2021, with a collapsible left navigation panel. Source: https://help.zoho.com/portal/en/community/topic/the-all-new-unified-operating-system-for-business-zoho-one
3. **One shared skeleton across finance products.** A Zoho Finance team deck says Invoice, Books and Expense share one design skeleton. The authors say this gives UX and visual consistency. This is a secondary source (a slide deck), so treat it as weak. Source: found through https://de.slideshare.net/JelumalaiJayaraman/look-at-uiux-design-process
4. **Structure, not only surface.** Zoho's note on moving 100+ apps to Apple's new design says the work was about simpler navigation, clearer layered information and "lighter and more intuitive" interactions. They did it in phases: first compatibility, then redesign. Source: https://developer.apple.com/news/?id=to37r18t
5. **Contrast fixes.** The Zoho Books refresh says grey widgets and fonts were made higher contrast. Source: https://help.zoho.com/portal/en/community/topic/introducing-a-refreshed-design-to-enhance-your-user-experience-in-zoho-books

Not found: an official Zoho text on "no clutter" or on accessibility. Do not quote Zoho for those.

Press critique worth noting: one reviewer asked if users of a few apps would feel overwhelmed by the Zoho One tabs (same Computerworld article). Lesson: breadth hurts. AAM Backup has 9 pages, so we have no such problem. Keep it that way.

## 2. Visual language

### 2.1 Typography

- **Zoho Puvi** is Zoho's first in-house typeface. The name is Tamil for "Earth". Traits: larger x-height, an angular cut at 23.5 degrees (Earth's tilt), high stroke contrast. The 2020 post says Zoho would release it to the public after its own switch is done. Source: https://www.zoho.com/blog/general/introducing-puvi-from-zoho.html
- The Puvi page lists 13 styles (Thin to Extra Black, with some italics) and has a download button that links to a Zoho WorkDrive file. Source: https://www.zoho.com/typefaces/puvi
- **Licence: not stated.** Neither the blog post nor the type page gives licence terms. Neither lists supported scripts. The visual guidelines page calls it "Zoho's homegrown font" and also gives no licence. Source: https://www.zoho.com/branding/visual-guidelines.html
- **Our answer: do not use Puvi.** A download link is not a licence. We would also need to bundle a font file, and we cannot confirm Latin-only coverage is enough. We use a system font stack (section 6).
- Zoho Mail apps let the user choose "System Font" or "Zoho Puvi". Source: https://help.zoho.com/portal/en/kb/trident/windows/help-documentation-trident-windows/mail-module-in-trident-windows/articles/customizing-mail-preferences-in-trident-windows (This is the Trident desktop app, not the web app.) So even Zoho offers a system font as a choice.

### 2.2 Colour

- Zoho brand palette: red #E42527, green #089949, blue #226DB4, yellow #F9B21D, black, white. These are the four logo colours. Source: https://www.zoho.com/branding/visual-guidelines.html
- The brand page forbids using the logo on backgrounds in these primary colours, and requires approval for logo use. Same source. **We copy none of these hex values and none of the logo.**
- Product themes: Zoho Books gives "classic, vibrant" themes in red, blue, green, yellow, plus a Custom Color (colour picker or HTML code). Source: https://help.zoho.com/portal/en/community/topic/introducing-a-refreshed-design-to-enhance-your-user-experience-in-zoho-books
- **Status colours (inference).** From Zoho Books screens I know of, green means paid, red means overdue, orange means due soon, grey means draft, with a text label beside it. I did not verify this in a primary source. It matches our colour + icon + word rule.

### 2.3 Iconography, spacing, cards and tables

- Zoho redrew product logos with simple linear shapes as product metaphors (secondary summary, weak source). Source: search result for https://www.zoho.com/blog/tag/design . The Books refresh says icons and tooltips were redesigned (same Books post). The brand page gives no icon rules.
- **(inference)** Zoho Books and Desk use flat white content areas on a pale grey page, thin 1px borders, little shadow, and dense data tables with a pale header row. Lists are tables with a left filter or view dropdown. Cards are used on the home dashboard only.
- Density: Zoho Mail offers "Comfort" and "Compact" list density in the Trident app, and a "spacious" web layout. Sources: https://help.zoho.com/portal/en/kb/trident/mac/help-documentation/mail-module-in-trident/articles/customizing-mail-module-preferences, https://www.zoho.eu/mail/help/flexible-layouts.html . I did not confirm a density control in Zoho Books.

### 2.4 Navigation

- Zoho One 2021: a collapsible left panel. Zoho One 2025: Spaces from a top toolbar, with search in the toolbar. (Sources in 1.2.)
- Zoho Books refresh: "top band and side navigation bar" were reorganised. Settings is a gear at the top right, then Preferences > Branding for the theme. Source: Books post above.
- App switcher: a grid icon at top left of Zoho apps **(inference)**.
- For AAM: a top bar with six to seven items is right for our size. A left rail is for suites with 50 apps.

### 2.5 Settings pages

- Zoho Books help groups Settings as: Organization (Profile, Locations), Users & Roles, Preferences, Currencies, Taxes, Reminders, Automation, Customization, Integrations, Privacy and Security, Developer and Data. The overview page shows blocks, each with a short text and links. Source: https://www.zoho.com/books/help/settings/index.html (this is the **help site** menu, not proof of the product menu).
- Preferences splits into General, Contacts, Items, Sales, Purchases. Source: same page.
- **Save model:** in the help for Preferences, each setting block ends with "Click Save". So Zoho saves per block, not one save for the whole page. Source: https://www.zoho.com/books/help/settings/preferences.html
- Theme settings are separate from business settings: "Preferences > Branding > Appearance and Accent Color" (Books post).
- Not verified: a Settings search box in the product.

### 2.6 Buttons, forms, empty states, banners, tables, widgets

I found no primary source for these. Treat the following as **(inference)** from general knowledge of Zoho products: one filled primary button (blue or accent) and outline secondary buttons; labels above fields; red asterisk for required; inline field errors; a coloured top banner for account-level notices (trial, payment); empty states with a small picture, one sentence and one button; table rows with hover shade and a status label. I will not base any item below on these lines alone.

## 3. Themes

- Zoho Books: accent colour choice (4 presets + custom) and "Light Pane" or "Dark Pane" mode. Applies to customer and vendor portals too. Existing themes were mapped to the nearest new one. Source: Books post above.
- Zoho Mail web: six colours (Blue, Green, Yellow, Red, Grey, Vintage), each in Dark, Light and White. Appearance: Use system settings, Light mode, Night mode. Default: Blue - Dark. Path: Settings > System > Theme. Source: https://www.zoho.com/mail/help/themes.html
- Zoho Mail desktop: text size Small, Medium, Large; density Comfort or Compact (Trident help above).
- Lesson: Zoho gives **three** separate controls: colour, light/dark, density. Light/dark follows the system by default. Users pick them in a personal Settings area, not on every page.

## 4. Writing style and microcopy

- Official voice: "professional yet friendly, subtle yet confident" (brand page above).
- I found no Zoho writing guide. **(inference)** Zoho help text is short, uses "Click Save", and names the screen path ("Settings > Preferences > Branding"). That path style is the same as ours ("Open Settings > Email").
- Lesson for AAM: our ASD-STE100 rule is stricter than Zoho and suits non-native readers. Keep it.

## 5. Why Zoho feels trustworthy to Indian SMB and CA users

- India base and local rules: "Made in India" message (brand page). Zoho Books has built-in GST, GSTR-3B/GSTR-9 filing, TDS/TCS and HSN rate updates. Source: https://www.zoho.com/in/books/help/gst and https://www.zoho.com/in/books/help/settings/taxes.html
- Accountant access: a role for the accountant and an approval step before a GST return is filed. Source: https://www.zoho.com/in/books/kb/gst (search result text).
- Audit trail and roles: Books has Users & Roles in Settings (Settings help above). **(inference)** CA users value a visible "who did what" trail.
- Privacy as a stated value (brand page).
- **(inference)** Visual trust signals: calm colour, white space, no animation, clear numbers with right alignment, dates in DD/MM/YYYY and amounts in lakh style. Our dashboard already uses plain text and no motion.
- A CA firm uses a backup tool rarely. They want one answer: "Is my data safe today?" This matches our hero line on the Dashboard.

---

## 6. What AAM Backup should adopt

### 6.1 Current AAM facts I checked

From `v2/internal/web/static/app.css` (585 lines) and the templates:
- Top bar nav (`.top nav`) that scrolls sideways on phones. Page review item 1 (Must) already says to wrap it.
- Cards: radius 16px, shadow, 24px padding (`.card`). Controls: radius 8px. Tables: radius 12px.
- Colour tokens exist for light and dark, with a `data-theme` override. Navy is `#172b44`.
- Status chips exist, with ok, warn, bad and run classes.
- Settings: `.set-nav` (in-page anchor links), sections as cards, a sticky `.save-bar`, `details` for Advanced. W1 is rebuilding Settings now (page review, items 9 and section 3.11).
- Font: `system-ui, "Segoe UI", Roboto, Arial`. Base 17px.

### 6.2 Adopt now

Each item: Zoho pattern, why it fits, change.

**A1. Settings: left category rail on desktop, top list on phone.**
- Zoho: Settings grouped by category (Organization, Users & Roles, Preferences, Automation...). Source: Books Settings help. This is the help menu, so the product match is **inference**.
- Why: our Settings has 13 links in a row (`.set-nav`). The review plans 7 sections. A rail shows where you are at all times, and needs no JavaScript.
- Change: in `settings.html`, keep `<nav class="set-nav">` and the `#g-id` anchors. In CSS, at `min-width: 1024px`, make `.settings-page` a two-column grid: `grid-template-columns: 14rem minmax(0,1fr)`. Make `.set-nav` `position: sticky; top: 12px; display: flex; flex-direction: column`, links 44px high, with a left 3px accent border on the current one. Below 1024px it stays a wrapped list at the top. Note: with no JavaScript, "current" cannot follow scroll. Use plain anchors without a current mark, or use one page per section (see A2).
- Conflicts with: nothing. It changes the single long page into a two-column page.

**A2. Settings: one save model, kept as the review says.**
- Zoho saves per block. We should not copy that. Per-block save gives the three Save buttons that the page review (3.11) already calls a defect.
- Decision: keep **one sticky Save bar** for the whole page. Zoho evidence agrees only that the Save button sits at the end of a block. This is a "Do not adopt" part of Zoho (see 6.4).
- Optional later: split Settings into one URL per section (`/settings/nas`), each with its own sticky Save. This gives a real "current" mark in the rail without JavaScript. It is a server change, so it is "Adopt later".

**A3. Status = a small set of fixed states with fixed colours and icons.**
- Zoho (inference): the same label colour for the same state in every module.
- Change: add one table in the CSS comment and keep four classes only: ok, warn, bad, run, plus a grey "neutral" for "Waiting" and "Not Run". Add the missing "Waiting For You" (amber) as the review item 10(b) says. Each chip keeps icon + word.

**A4. Banners: one banner per page, at the top, coloured by severity, with icon and one next step.**
- Zoho (inference): a top coloured banner for account notices.
- Change: `.banner` and `.note` get a 4px left border in the status colour and an `.icon` at the start. Max one `.banner` in `layout.html`; others go under "Needs Your Action". No change to wording rules.

**A5. Higher contrast for grey text.**
- Zoho: the Books refresh made grey widgets and fonts higher contrast (Books post).
- Change: set `--muted` to `#4a5a6e` in light mode (7.05:1 on white). Check the present `--warn-fg #a34a08` on `--warn-bg #fef3c7`. Use `#7a3b00` on `#fff1cc` (7.63:1) in the new table.

**A6. Phone menu wraps, never hides.**
- Zoho Mail and Books use a collapsible menu. We cannot (no JS), so wrap. Already Must in the page review. Change: `.top nav` `flex-wrap: wrap; overflow: visible` below 1024px; items `min-height: 44px`.

**A7. Light, dark and system: keep, and add a visible choice on Account.**
- Zoho Mail: "Use system settings / Light mode / Night mode" (Mail themes page).
- We already follow `prefers-color-scheme` and support `data-theme`. Change: on the Account page, a small form with three radio buttons (Same As This Computer, Light, Dark) that POSTs and stores a cookie or user setting. The server writes `data-theme` on `<html>`. This is server-side, no JavaScript, and a CSP-safe attribute.

**A8. Tokens consolidation (section 6.5).** Put spacing, radius and shadow into named custom properties. No look change except tidy values.

### 6.3 Adopt later

- **L1. Comfortable / Compact density on the Account page.** Zoho Mail has it (Trident help). We have a 44px rule, so "Compact" must keep 44px targets. It would only reduce table cell padding (0.65rem to 0.4rem). Value is low for 5 to 10 daily rows. Do it after 2.1.1.
- **L2. Text size choice (Normal, Large).** Zoho Mail desktop has Small/Medium/Large. Our base is 17px already. A "Large" at 19px is useful for older partners. Change: `html[data-size="large"] { font-size: 19px }`. Everything uses rem, so it scales.
- **L3. Accent colour choice.** Zoho Books has 4 presets + custom. A CA firm may like their own colour. Offer three of our own presets only, all pre-checked for AA contrast. Low priority. Needs 2.1.1 user accounts to store per user.
- **L4. Settings overview page with blocks** (Zoho Settings overview: blocks with a text and links). Not needed while Settings has 7 sections.
- **L5. One Settings URL per section** (A2).
- **L6. Settings search.** Needs JavaScript or a server search page. Unverified in Zoho. Skip until Settings is much larger.

### 6.4 Do not adopt

- **Zoho Puvi font.** No licence is stated. Use system fonts.
- **Zoho brand colours, logo, "Petti" grid, or the name.** The brand page restricts logo use and asks for approval. We use none of it.
- **App switcher and Spaces.** We have one product.
- **Left sidebar as the main menu.** Right for 50 apps. We have 6 to 7 items. Top bar stays.
- **Per-block Save buttons.** Defect for us (see A2).
- **Many accent themes, red/yellow/green/blue brand themes.** Four loud colours would compete with our status colours. A red theme would look like an error. Keep one calm accent.
- **A "dark by default" theme** (Zoho Mail default is Blue - Dark). Our users are in an office; follow the system.
- **Compact density as the default.** It breaks 17px and 44px rules.
- **AI assistant panel, bottom toolbar** (Zia). Out of scope.

### 6.5 Proposed design tokens (AAM own, not Zoho)

All contrast values were calculated with the WCAG 2.x formula in a script in the scratchpad. AA needs 4.5:1 for text and 3:1 for input borders and icons.

**Font stack.** `system-ui, "Segoe UI", "Noto Sans", Roboto, "Helvetica Neue", Arial, sans-serif`. Windows Server 2016 and Windows 10/11 have Segoe UI. No font file to ship, so the CSP and licence stay simple. Mono: `ui-monospace, "Cascadia Mono", Consolas, monospace`. Add `font-variant-numeric: tabular-nums` on tables for right-aligned numbers.

**Type scale.** Base 17px (1rem). Small 15px floor: `max(15px, 0.9rem)` (as now). h1 1.6rem, h2 1.2rem, h3 1.05rem. Line height 1.5 body, 1.3 headings. (No change from now.)

**Spacing scale.** 4, 8, 12, 16, 24, 32, 48 px as `--s1` to `--s7`. (Today: .25 .5 .75 1 1.5 2 rem. These are about the same. Use px or rem, but one only.)

**Radius.** `--r-control: 8px`, `--r-card: 12px` (today cards are 16px; 12px matches tables and looks calmer, **change**), `--r-pill: 999px`.

**Shadow.** One level: `0 1px 2px rgba(16,32,52,.06)`. Today's shadow adds an 8px/20px blur. Zoho-style flat look **(inference)** uses borders more than shadows. Use border `--line` for structure and keep a soft shadow only on the sticky Save bar. Dark mode: no shadow, use a lighter surface.

**Light palette**

| Token | Hex | Use | Contrast |
|---|---|---|---|
| --bg | #f4f6f9 | page | text on it 15.2:1 |
| --surface | #ffffff | cards | |
| --fg | #14202e | text | 16.5:1 on white |
| --muted | #4a5a6e | secondary text | 7.05:1 on white, 6.51:1 on bg |
| --line | #d9e0e8 | dividers (decor only) | |
| --line-strong | #8493a6 | input borders | 3.13:1 on white |
| --accent | #1b4f8f | primary button, current item | white text 8.20:1 |
| --link | #1a56b0 | links | 7.00:1 on white |
| --ok / --ok-bg | #0b6b3f / #e4f4ec | success | 5.79:1 |
| --warn / --warn-bg | #7a3b00 / #fff1cc | needs attention | 7.63:1 |
| --error / --error-bg | #b3261e / #fdecea | failed | 5.72:1 |
| --info / --info-bg | #1a56b0 / #e8f0fc | running | 6.10:1 |

**Dark palette**

| Token | Hex | Contrast |
|---|---|---|
| --bg | #11161c | text 15.3:1 |
| --surface | #1a2129 | text #e7ecf1 13.7:1 |
| --fg | #e7ecf1 | |
| --muted | #a9b6c4 | 7.87:1 on surface |
| --line-strong (input border) | #6d7c8e | 3.81:1 on surface |
| --accent | #7fb2ec, button text #0d1216 | 8.50:1 |
| --link | #8fbdf0 | 8.28:1 |
| --ok / bg | #7fd3a0 / #10301f | 8.01:1 |
| --warn / bg | #f5cf72 / #37290a | 9.47:1 |
| --error / bg | #ff9a95 / #3a1816 | 7.80:1 |
| --info / bg | #8fbdf0 / #13263d | 7.80:1 |

Notes:
- The accent #1b4f8f is a deep blue close to our navy. It is not Zoho's #226DB4. Keep our navy `#172b44` for the brand tile and the top bar text only.
- `--line` (decor borders) does not need 3:1. Input borders and chip borders that carry meaning use `--line-strong`.
- Status never uses colour alone: icon + word stays (our rule).
- Each hex pair above was calculated. Check them again if a value is changed.

### 6.6 Which current AAM decisions this would change

1. **Card radius 16px to 12px** (one number, `.card`). Small. The header comment in `app.css` says "12px cards", but `.card` uses 16px. This also fixes that mismatch.
2. **Shadow:** lighter, border-led. Changes the "floating cards" look.
3. **`--muted` darker** in light mode, and a new `--info` pair separate from `--run`.
4. **Settings becomes two columns on desktop** with a rail. The planned "7 sections" stays. The Save bar rule (one sticky bar) stays and is **not** changed to Zoho's per-block save.
5. **Account page gets a Theme choice** (System, Light, Dark). This is a new control. The Feature freeze (P217) and the "discuss UI before changing" rule apply. Owner must agree first. Also touches 2.1.1 user accounts (store per user, or a cookie).
6. **Top bar stays.** No left sidebar. This confirms the page review ("Keep all six").
7. **No change** to: STE English, Title Case, 17px base, 15px floor, 44px targets, chips with colour + icon + word, no JavaScript.

### 6.7 Suggested order

1. A6 (phone menu), A5 + A3 + A4 (tokens, banners, chips): CSS only, one afternoon.
2. A1 (Settings rail) together with W1 (Settings rebuild). Do it once.
3. A7 theme choice after the owner agrees.
4. Later items after 2.1.1.

## 7. Sources list

- https://www.zoho.com/blog/general/introducing-puvi-from-zoho.html
- https://www.zoho.com/typefaces/puvi
- https://www.zoho.com/branding/branding-identity.html
- https://www.zoho.com/branding/visual-guidelines.html
- https://www.computerworld.com/article/4093763/zoho-revamps-zoho-ones-ui-to-focus-on-work-not-apps.html
- https://help.zoho.com/portal/en/community/topic/the-all-new-unified-operating-system-for-business-zoho-one
- https://help.zoho.com/portal/en/community/topic/introducing-a-refreshed-design-to-enhance-your-user-experience-in-zoho-books
- https://www.zoho.com/mail/help/themes.html
- https://www.zoho.eu/mail/help/flexible-layouts.html
- https://help.zoho.com/portal/en/kb/trident/windows/help-documentation-trident-windows/mail-module-in-trident-windows/articles/customizing-mail-preferences-in-trident-windows
- https://www.zoho.com/books/help/settings/index.html
- https://www.zoho.com/books/help/settings/preferences.html
- https://www.zoho.com/in/books/help/gst
- https://www.zoho.com/in/books/help/settings/taxes.html
- https://www.zoho.com/in/books/kb/gst
- https://developer.apple.com/news/?id=to37r18t
- https://de.slideshare.net/JelumalaiJayaraman/look-at-uiux-design-process (weak, secondary)
