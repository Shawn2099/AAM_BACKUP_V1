# Screens

Stitch project `1613888672443770506`.

| # | Title | Stitch screen id | State | Saved copy |
|---|---|---|---|---|
| D1 | v2.1.1 Dashboard - all good | `node_15611473252352008186` | waits for owner approval | `screens/d1_all_good.html` |
| D2 | v2.1.1 Dashboard - two FY folders | `node_13690121931851920365` | waits for owner approval | `screens/d2_two_fy.html` |

The D2 saved copy is redrawn with `tools/clean_map.py` (joined wires, larger text, phone week table); the Stitch screen is not.
Because the wires join, a wire cannot show the state of one folder to one destination. A problem state must name the
FY folder on its destination card and colour the branch to that destination. This replaces "each folder has its own wires"
in the brief. For the D screens the saved HTML is the design reference where it differs from Stitch.

D1 was made by the owner pasting the prompt in Stitch (generation through the MCP tools did not save).

The saved copy differs from the Stitch screen (errors in the prompt, today = Saturday 5 Dec 2026):
- "This week": Friday 4 Dec is Safe, Saturday 5 Dec is Next.
- Last weekly check: NAS 28 Nov, cloud 29 Nov.
