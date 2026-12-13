# UI 2.1.1: where we are and the plan (paused 2026-12-05)

> **2026-12-13: this page is history.** The Stitch phase ended. The UI was built in the program (PR #139, P285 dashboard, P286 settings). Current state: dashboard done (P285); Settings shows every setting with pick lists (P286). Next, after owner review: Backup History and backup details, check page and menu, fault wording, weekday schedule (needs the owner's answer on monthly backups).

Start here when work resumes. Related files: `DESIGN_PLAN.md` (screens and rules), `OWNER_DECISIONS.md`,
`CODE_NEEDS.md`, `SCREENS.md`, **`SCENARIOS.md` (every screen, result and fault)**, brief `docs/UI_DESIGN_PROMPT.md`, wording `docs/GLOSSARY.md`.

## How we work now (owner's newest instructions)
1. Build the full UI in Stitch first (project `1613888672443770506`).
2. The owner pastes the prompts in Stitch. Claude reads the result from here, checks it and gives fix or next prompts.
3. No pushing and no local copies of screens for now.
4. Keep the joined-wire connection style. Everything else must be correct and easy to read.

## Done
- `SCENARIOS.md` (44 screens, all faults) and `SCREEN_SPECS.md` (the words for each screen). Made 2026-12-05.
- Design plan written and approved (33 screens). 11 more are proposed (44), not yet approved.
- Owner decisions recorded; code needs and bugs seen while reading listed.
- Wording check tool `tools/lint_screen.py`. `tools/clean_map.py` redraws the map of a saved copy.
- Branch `ui-2.1.1-design`, pushed up to commit `cad6c6be`. No pull request. No program code changed.

## Screens in Stitch
| Plan | Title | Screen id | State |
|---|---|---|---|
| D1 | v2.1.1 Dashboard - all good | `node_15611473252352008186` | look is OK. Fix prompt (B) given, not checked |
| D2 | v2.1.1 Dashboard - two FY folders | `node_13690121931851920365` | wire fix prompt (A) given, not checked |
| D3 | v2.1.1 Dashboard - NAS did not start | `node_1803771863389467851` | appeared, **not checked** |

The seven older screens are still listed; none was to be changed.
Saved copies `screens/d1_all_good.html` and `screens/d2_two_fy.html` are references, not the Stitch screens.
The D2 copy shows the wire style the owner accepted.

**Next step on resume:** read D1, D2, D3 from Stitch and check words, numbers, dates, wires, text size.

## Rules for every prompt
- A NEW screen, based on "v2.1.1 Dashboard - all good". Do not change or delete other screens. No scripts.
- Wires: each starts at the height of its FY folder name, joins at one junction, splits to the NAS and the cloud.
  No crossing. A problem colours the branch to that destination, with icon and word; the card names the FY folder.
- Navy card and destination cards share top and bottom edges.
- Normal text 17px, nothing under 15px, buttons at least 44px, strong contrast.
- Below 1024px one column, wires hidden. At 390px: no side scroll, compact menu, week table fits.
- Status = colour + icon + word. 24-hour times. Never "tonight". Glossary words. Check dates against the weekday.
- Mock times: NAS 21:45, cloud 21:46. Weekly check: NAS Saturday, cloud Sunday.

## Plan, end to end
| Step | Work | Screens | State |
|---|---|---|---|
| 1 | Base dashboard | D1 to D3 | in progress |
| 2 | Dashboard states | D4 cloud failed then solved, D5 server was off, D6 clock wrong | to do |
| 3 | | D7 1 April, D8 old year held, D9 backup running | to do |
| 4 | | D10 first copy, D11 NAS off and cloud manual, D12 whole folder | to do |
| 5 | | D13 skipped files, D14 email does not work (with waiting emails), D15 first run, D16 phone | to do |
| 5b | More dashboard states | D17 to D26 | proposed |
| 6 | Problems and history | P1, P2, H1, H2 | to do |
| 7 | Settings | S1 (with weekday tick boxes), S2 | to do |
| 8 | Emails | E1, E2, E3 | to do |
| 9 | Reports | RP1, RP2, RP3 | to do |
| 10 | Other pages | R1, L1, L2, L3, U1, U2 | to do |
| 11 | Consistency pass over all screens | all | to do |
| 12 | Owner approves each screen; `SCREENS.md` complete | all | to do |
| 13 | `HANDOFF.md` (layout, data source, buttons and routes, empty and error states, wording) | | to do |
| 14 | Commit, push, pull request into `ui` | | to do, when the owner says |
| 15 | Build in the program from `HANDOFF.md` and `CODE_NEEDS.md` | | separate work, not this design session |

## Waiting for the owner
- The 11 added screens, the three headlines, the result words, the "Press this button?" step
  ("Yes, do this", "No, go back").
- Monthly backup schedule: today it exists. Weekday tick boxes cannot express it. Keep it or drop it.
- D1 words in `SCREEN_SPECS.md` use "Recent backups" and "Reports" boxes; the smaller layout in item 1 is not applied.
- Stitch D3 was made from a prompt with a different headline than the specification now has.
- Check after changes: `python -I docs/ui/tools/check_docs.py`.
1. Which parts of the dashboard stay. Proposed, not confirmed: "Verify now" inside "More details"; ticks in
   "This week"; "Recent backups" as one line; "Reports" as one row of links.
2. JavaScript and direct use of Stitch code (recommendation: no JavaScript; build our own stylesheet).
3. Dark theme: keep or drop (later).

## Known limits
- Screen generation and editing through the Stitch connection failed ("not found"); reading screens works.
- Claude in Chrome was blocked by a permission rule in this session.
