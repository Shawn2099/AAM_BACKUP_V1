# UI audit checklist

Source: `ui_audit_report.md` (repository root). Layout items were checked with headless Edge screenshots of the real pages at 390, 768 or 1440 px.

| # | Audit item | Result |
|---|---|---|
| | **Dashboard** | |
| 1 | Reports card leaves empty space | Fixed: card removed, Reports stays in the menu |
| 2 | Log out wraps on tablet | Fixed: Log out is on the first row |
| 3 | Verify now looks the same as Run backup now | Fixed: own message "AAM Backup started the weekly check." |
| 4 | Flash message has no style | Fixed |
| 5 | Status badge shown twice in a card | Fixed: per-folder badge only when a card has several folders; badges on the lines removed |
| 6 | Source path breaks in the middle of a word | Fixed: it wraps after a backslash (a single name longer than the line still wraps) |
| 7 | No separator between status and age | Fixed: the age is on its own line |
| 8 | Auto-refresh resets scroll and focus | Owner decision: the 30 s refresh is designed behaviour |
| | **Backup history** | |
| 9 | Table clipped on a phone | Fixed: each backup is a block |
| 10 | FY folder wraps | Fixed |
| 11 | Sorted by ID, not by time | Fixed: sorted by the time shown |
| 12 | Space before the comma in link names | Not a bug: the markup has no space; the browser adds it for the hidden text |
| 13 | No footer | Fixed |
| | **Backup detail and Problems** | |
| 14 | "the NAS (the NAS)" | Fixed: bracket left out when the address is unknown |
| | **Restore** | |
| 15 | No copy buttons | Owner decision: copy buttons need script; a click selects the whole path. Long paths now scroll instead of breaking |
| | **Reports** | |
| 16 | No way back from an HTML report | Fixed: the report opens in a new tab |
| 17 | "NAS backup" and "cloud backup" capitals differ | Not a bug: NAS is an abbreviation, "cloud" is a common word |
| | **Settings** | |
| 18 | Check now and Send test email give error 500 | Not a product bug: the service passes both functions (`v2/internal/app/web_wiring.go` lines 56 and 57); only the demo server had none, and it now has made-up ones |
| 19 | Error page has no menu or back link | Fixed: back link on all message pages, menu for a logged-in user. Limit: the page for an unknown address has no menu |
| 20 | Bottom cards: one card alone | Fixed: two by two; with three cards the last takes the row |
| 21 | "(read only)" wraps; report checkboxes split | Fixed; values stack under labels on a phone |
| 22 | Schedule row cramped on a phone | Fixed: one column below 640 px, three from 640 px |
| 23 | Password-form username notice | Not a bug: the program has no user names; it is a verbose browser notice, on Settings and on Log in |
| 24 | Headings read as ". Firm" | Fixed: no CSS counters |
| 25 | Folder page does not mark Settings in the menu | Fixed |
| 26 | Weekly check hint says "backup" | Fixed |
| 27 | Inline warnings are subtle | Fixed: tinted box |
| | **Log in** | |
| 28 | /favicon.ico gives 404 | Fixed: the pages name their own icon |

Also fixed after later checks: the second destination's line on a phone (rail on the left), space above "Back to the settings" on the folder page, and password and select inputs that fill their card.
