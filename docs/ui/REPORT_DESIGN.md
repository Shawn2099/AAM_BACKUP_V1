# Report redesign: weekly and monthly PDF, and the report email (design step only)

Date: 2026-12-14. Status: mockups for the owner. No Go code was changed. Nothing here is decided until the owner agrees.

Mockups (PNG, A4 at 2x): `docs/ui/report_design/` (copy of the scratchpad set).
- `weekly_p1.png`, `weekly_p2.png`, `monthly_p1.png`, `monthly_p2.png`, `weekly_email.png`
- Today's reports for comparison: `docs/ui/report_design/current/` (also in the scratchpad `report_design/current/`): `weekly_p1/p2.png`, `monthly_p1/p2.png`, `weekly_email.png`, `monthly_email.png`, and the PDFs.
- `mockup_gen.py` and `mockup_email_gen.py` are the HTML/CSS generators of the mockups (mm units, so the numbers below are the numbers in the mockups).

How the mockups were made: Stitch (project 16664890458603723276, design system "AAM Backup - Zoho Inspired") timed out twice (full prompt, then a simplified one) and created no screen. The fallback in the brief was used: static HTML/CSS at A4 size, screenshot with headless Chrome. Same colours and card style as the app.

## 1. What the reports carry today (inventory)

The PDF is made with maroto v2 (built on gofpdf), built-in Helvetica only (CP1252, so no tick or arrow glyphs: icons must be drawn as vector shapes). The email body is HTML with inline styles only: no images, no `<style>`, no scripts (test `htmlForbiddenRE`). PDF and email are attached together with a CSV of every run.

| # | Information | Source | Weekly PDF | Monthly PDF | Email |
|---|---|---|---|---|---|
| 1 | Report kind, period title, firm name | `reportTitle`, `FirmName` | p1 top | p1 top | top |
| 2 | Made-at time, server host, app version | footer, `GeneratedAt`, `DashboardURL`, `AppVersion` | footer | footer | footer |
| 3 | Verdict sentence (`verdict`) | `Badge`, `BadgeReasons` | p1 | p1 | top |
| 4 | Status badge (Safe / Needs Attention / At Risk / Not Set Up Yet) | `Badge` | p1 | p1 | top |
| 5 | Badge reasons list (rules 1 to 12) | `BadgeReasons` | p1 | p1 | top |
| 6 | "No backups recorded" card: what happened, is data at risk, step 1, fault code AAM-RPT-01 | `NoBackups`, `noBackup` | p1 | p1 | top |
| 7 | Per destination (NAS first): label, "manual only", "first backup not finished" tags | `TargetSummary` | p1 | p1 | summary |
| 8 | Last good backup date and time (or "never") | `LastGoodAt` | p1 | p1 | summary |
| 9 | Good nights "x of y", nights not good | `NightsGood/Total` | p1 | p1 | summary |
| 10 | Last weekly check per FY: label, time (or "No check yet") | `LastChecks` | p1 | p1 | summary |
| 11 | Files and size per FY at the last good backup (or "none yet") | `Data` | p1 | p1 | summary |
| 12 | Overdue weekly check, empty current-year folder (only inside badge reasons) | `CheckOverdue`, `EmptyYear` | reasons | reasons | reasons |
| 13 | Destinations turned off, since when | `OffTargets` | p1 | p1 | yes |
| 14 | Open problems (title, code, destination, FY, open since) | `OpenFaults` | p1 | p1 | yes |
| 15 | Decisions needed in the dashboard | `OpenDecisions` | p1 | p1 | yes |
| 16 | Mail delivery line (sent and failed) | `Mail` | p1 | p1 | bottom |
| 17 | Exceptions table: date, destination, FY, status label, fault code, title | `Exceptions` | p2 | p2 | yes |
| 18 | Who Did What: time, person, action, "and N more" | `People`, `PeopleMore` | p2 | p2 | yes |
| 19 | Timeline: one row per day, one status text per destination | `Timeline` | p2 | p2 (30 rows) | yes |
| 20 | "No destination is turned on", "No days in period" empty states | pdf.go | p2 | p2 | no |
| 21 | Dashboard link, "if you do not get the weekly report on Monday, call us" | html template | no | no | footer |
| 22 | CSV of every run (20 columns), PDF as attachment | `csv.go`, `run.go` | attached | attached | attached |

Gaps in the current look: the verdict is one grey box with a plain line, nothing shows the week at a glance, the timeline repeats "Completed" 14 or 60 times, sizes and dates are machine style, the PDF second page is mostly a text list.

## 2. What good reports do (short research)

Backup reports (Veeam, Acronis, Backblaze) lead with one verdict plus a count of failed, warning and good jobs, then list only the exceptions. Zoho Analytics and Zoho Desk summaries use a row of KPI tiles above the detail tables. Stripe and Linear monthly summaries put a headline, a few big numbers and one trend chart first. Calendar heat maps (GitHub style) show "was every night good" in one glance. So: verdict first, KPI tiles, a night strip per destination, a trend, exceptions, then detail tables. Keep A4 portrait and black and white readable: every state has a different icon shape and a word, not only a colour.

## 3. The new design

### 3.1 What is new

1. Header band (full width, accent blue) with a shield mark, title, period, firm name, made-at line.
2. Verdict band: big status word (Needs Attention, Safe, At Risk, Not Set Up Yet) with an icon, the verdict sentence, the badge reasons as bullets. Colour follows the app: ok, warn, error.
3. KPI tiles (4): Good nights, Data protected, Last good backup, Email.
4. Destination cards (NAS, Cloud side by side) with a status chip and a 7-night strip (weekly) or the full month heat strip and calendar (monthly).
5. Night states drawn as icons: Safe (circle tick), Some Files Skipped (triangle with exclamation), Did Not Run (circle cross), No Night Due (dash). The four shapes differ, so a black and white print still reads.
6. Month heat strip per destination (30 cells, weekday letter, a gap before each Monday) and a month calendar on page 2.
7. Trend line (monthly): files protected through the month per destination.
8. Week By Week table (monthly).
9. Email: the same verdict, tiles and a night strip made from table cells (no images), plus a button to the dashboard.

### 3.2 Where every inventory item goes

| # | Weekly PDF | Monthly PDF | Email |
|---|---|---|---|
| 1, 2 | Header band; footer line; made-at right side of header | same | Header block; footer lines |
| 3, 4, 5 | Verdict band (word + sentence + bullets) | same | same, as table |
| 6 | Replaces the verdict band body: red band "No backups recorded in this period" with What Happened, Is Your Data At Risk, What To Do (Contact Support), Fault Code AAM-RPT-01 | same | same |
| 7 | Destination card header and chip; tags "Manual Only", "First Backup Not Finished" are extra chips next to the title | same | card header |
| 8, 9 | Card rows "Last good backup", "Good nights"; "Nights not good" = KPI tile note and strip | card header line "29 of 30 good nights, 1 night did not run" | card rows |
| 10 | Card row "Weekly check: FY26-27 Passed, time" (one line per FY; "No check yet" when none) and a Weekly Checks table on p2 | Weekly Checks In November table (p1) and Weekly check column in Week By Week (p2) | card row |
| 11 | Card row "Files protected: FY26-27: 18,510 (36.8 GB)" one line per FY, "none yet" when empty; KPI tile Data protected | same plus trend line card | card row |
| 12 | Extra bullets in the verdict band | same | same |
| 13 | Turned Off dashed grey row (p1, only when a destination is off) | same | same |
| 14, 15 | Open Problems red rows (decisions first, with "You must decide on this in the dashboard") | same | same |
| 16 | KPI tile Email (None failed, N sent) plus the Email line at the end of p1 | KPI tile plus Email And Files line (p2) | KPI tile plus footer line "No email failed in this period." |
| 17 | p2 table, status as icon pill, fault code in the Problem column | same | same table (shorter columns) |
| 18 | p2 Who Did What table, "and N more" line | same | same |
| 19 | p2 Night By Night grid (7 x 2 icon cells with a short label) and the full Timeline table with icon pills | Nights In November strip (p1) and Calendar (p2); good nights are a tick, every not-good night is also in the exceptions table with its full text | strip in the card; exceptions table carries the text |
| 20 | Same empty-state sentences, in a grey row | same | same |
| 21 | Not applicable | not applicable | Button Open The Dashboard and the Monday line |
| 22 | "Full run list: attached CSV" note | same | footer sentence |

Dropped: nothing. One change in form: the monthly 30-row text timeline becomes the heat strip and calendar (all 30 nights x 2 destinations still show with their state icon); the per-night text of a good night is "Completed" in every row today, so it adds nothing, and any other text is in the exceptions table and the CSV. If the owner wants the text rows back, add them as a third page ("Timeline"). The email today repeats the Timeline table; the new email uses the strip plus the exceptions table (same facts).

Wording applied from the wording audit (H-01 to H-12): Title Case headings, "Needs Attention / Safe / At Risk", dates like "7 Dec 2026", "Passed" for a check, "Cloud" and "NAS" as headings, KB/MB/GB one function, "No email failed in this period.", "first backup".

### 3.3 Data the new design needs that Model does not carry yet

These need a small `Model` addition in `Build` (data already in the `runs` rows). They are the only code the design needs beyond drawing:
- Per night state per destination for the strip: already there (`Timeline` label), but the renderer needs the state, not only the text. Add a state enum next to the label (Safe, SkippedFiles, DidNotRun, None).
- Weekly check result as an enum (Passed, Differences, Not Finished) next to `CheckLine.Label`, for the pill colour.
- Emails sent count: `MailLine.Sent` exists.
- Monthly trend: files per night per destination (`runs.dest_files`) as a short series in `TargetSummary`. If the owner prefers no code, drop the trend card; the page still works (the space is free).
- Week By Week rows (monthly): group `Timeline` by Monday. Pure rendering.
- "Data protected" tile total: sum of the newest `FYData.Bytes` over destinations, or the larger one (decide: the mockup uses the one backup set size, 36.8 GB, equal on both).
- KPI "Last good backup" = the newest `LastGoodAt` over destinations.

## 4. Layout spec for the gofpdf (maroto) implementation

Page: A4 portrait 210 x 297 mm. Content margins: left and right 12 mm (content width 186 mm), top content starts at 33 mm (after the 27 mm header band), bottom footer text baseline at 289 mm (footer rule at 284 mm). Use gofpdf directly (`doc.GetFPDF()` or a fresh `gofpdf.New("P","mm","A4","")`); maroto rows cannot place a full-bleed band, so draw page chrome with `Rect`, `RoundedRect`, `Line`, `Polygon` and `Text`/`CellFormat`. Font: built-in Helvetica (regular, bold). All text goes through `pdfSafe` (CP1252).

Colours (RGB): accent 27,79,143 (#1b4f8f); muted 74,90,110; body text 28,39,51; table header fill 238,243,249; line 213,221,232; card border 207,216,228; card fill 247,249,252. Status pairs (fill / text / border): ok 228,244,236 / 11,107,63 / 159,211,183; warn 255,241,204 / 122,59,0 / 232,197,102; error 253,236,234 / 179,38,30 / 235,165,159; off 241,243,246 / 138,151,166 / dashed 197,205,216.

Components (all coordinates are mm from the page's top left; mockup files use the same numbers):

| Component | Geometry | Notes |
|---|---|---|
| Header band | Rect 0,0 210x27 fill accent | White text. Title bold 17 pt at x 25, y 7.5. Period 10.5 pt at x 25, y 16 (colour 214,228,245). Firm name bold 10 pt and made-at line 8.5 pt, right aligned at x 198. Shield icon 10 mm at x 12, y 7 (shape: path of 8 points, a tick inside; stroke 0.5 mm white, no fill). |
| Verdict band | RoundedRect x12 y33 w186 h37 r3, status fill and border 0.3 mm; left bar Rect 2.2 mm wide in the status text colour | Icon 9 mm at x17 y37.5. Status word bold 15 pt at x29. Sentence bold 10 pt. Bullets 8.8 pt, bullet dot 1.4 mm. Height grows 5 mm per extra reason (max 8 shown, then "and N more"). |
| KPI tile | RoundedRect w43.5 h23 r3; x = 12, 59.5, 107, 154.5; y = 75 | Label 7.5 pt muted; value bold 15 pt accent (unit 8.5 pt muted); note 7.5 pt muted. |
| Section heading | Text bold 11.5 pt accent at x12; Line below at +6 mm, 186 mm wide, 0.3 mm line colour | Title Case. Next block starts 8 mm below the heading y. |
| Destination card | RoundedRect w91 h64 r3 (left x12, right x107), header strip 9 mm fill 238,243,249 | Title bold 11 pt accent. Status chip: RoundedRect r1.5 h5, right aligned in header, 7.5 pt bold, icon 3.2 mm. Night strip: 7 cells 10.5 x 11 mm, gap 1.2 mm, r1.6, weekday letter 6.5 pt bold + icon 4.6 mm. Rows 8.5 pt, line height 5.2 mm, key muted left, value bold right. |
| Night icons | 24-unit grid scaled to size | Safe: circle r10 + tick polyline (7,12.5 10.5,16 17,8.5). Skipped: triangle (12,3 22,20 2,20) + bar + dot. Did not run: circle + X. No night: horizontal dash. Stroke 2.2 units. Use `Circle`, `Polygon`, `Line` only. |
| Legend | y 178 (weekly p1), 110 (weekly p2), 151 (monthly p1), 150 (monthly p2); icon box 4 mm, text 7.5 pt | |
| Problem row | RoundedRect w186 r2.5 error fill, left bar 2.2 mm, icon 5 mm, bold line then text 8.6 pt | Height = text lines x 4 + 5 mm. |
| Off row | RoundedRect dashed border (`SetDashPattern([]float64{1,1},0)`), off fill, 8.4 pt muted | |
| Table | x12 w186, header row 7 mm fill 238,243,249, text bold 8 pt accent; body rows min 7 mm, text 8.3 pt, bottom hairline 0.2 mm (227,232,239); zebra fill 250,251,253 on even rows | Status cell = pill: RoundedRect r2, h4.4, icon 3.2 mm, 7.5 pt bold. Long text wraps with `MultiCell`; the row height is the tallest cell. A table that reaches y 270 continues on a new page with the header row repeated and the header band again (small version: 14 mm band). |
| Footer | Line at y284.5, text 7.5 pt muted at y 288: "Firm | host | AAM Backup version | Last check date", and "Page n of N" right aligned | N from `AliasNbPages`. |

Page plans:
- Weekly p1: header, verdict (y33), KPI (y75), "Destinations" (y103), cards (y110, h64), legend (y178), Open Problems (y187), problem rows (from y195), Turned Off (y218, only when needed), Email line (y241). Rows below move up when a section is empty.
- Weekly p2: Needs-attention table (y33), Night By Night grid (y70; cells 19.8 x 12 mm, label 26 mm wide, 7 columns, gap 1.5 mm, 6.3 pt label), legend, Timeline table (7 rows), Who Did What, Weekly Checks.
- Monthly p1: header, verdict, KPI, "Nights In November" heat strip per destination (cell 5.95 x 12 mm, gap 0.7 mm, extra 1 mm before each Monday, day number 5.6 pt bold on top, icon 3.6 mm, weekday letter 5 pt), legend, "Data Protected Through The Month" two cards (h36: big number and a polyline, 0.6 mm accent stroke, end dot r1.1), Weekly Checks table, Open Problems.
- Monthly p2: Needs-attention table, Calendar (two month grids, 7 columns, cell h 8.6 mm, 0.8 mm gap, first row offset by the weekday of the 1st), legend, Week By Week table (Week, NAS good nights, Cloud good nights, Weekly check, Notes), Who Did What (first 3 to 8 rows, "and N more. Full list: Audit Trail in the dashboard."), Email And Files line. If a section does not fit it flows to an added page 3 with the same header and footer.

B and W check: verdict band is told by the word and icon; nights by four distinct shapes; the pills carry an icon and text; the left bars are dark 2.2 mm. No information is colour only.

## 5. Email (600 px) spec

Table layout only, inline styles, width 600, outer background #f1f4f8, card radius 12 (clients that ignore radius lose only the corners). Blocks in order: header block (accent, title, firm), verdict block (status word with a text glyph, sentence, reasons), 4 KPI cells (25% each), Destinations (two 50% cells, each a card with a 7-cell night strip: each cell a coloured small table with the weekday letter and a glyph), legend line, Open Problems block, exceptions table, Who Did What table, dashboard button, footer lines (made at, host, version, dashboard link, mail line, Monday line). Glyphs are text characters that exist in Arial and Segoe: check mark, black up-pointing triangle, heavy multiplication X, so the "no images" rule stays. `bgcolor` and inline `background` are both set for Outlook. The 7-day strip is the only night view in the email (the monthly email uses a 30-cell row of 20 px cells in one table row). The subject line is not changed by this design (see H-01 for its wording).

## 6. Open points for the owner

1. Data protected tile: show one number or both destinations (the mockup shows one).
2. Keep the trend card in the monthly report? It needs one new series in the model.
3. Third page with the full text timeline for the month, or keep the calendar only.
4. Whether an empty destination card (first upload, manual only) should show the strip as dashes (mockup assumes dashes, state "No Night Due").
