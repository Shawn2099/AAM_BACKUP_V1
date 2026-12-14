# Build plan: 2.1.1 UI in the program

Owner instruction (2026-12-05): use subagents, fix the screens, build them into the program, fill in the missing
ones in the same style. Plan first, then proceed. This replaces "build the full UI in Stitch first".

Visual reference: the Stitch export `stitch_aam_backup_fresh_2.1.1/` (not in git) and `screens/d2_two_fy.html`.
Words: `docs/GLOSSARY.md`, the fault catalog and `SCREEN_SPECS.md`. Never the made-up Stitch text.

## Steps

| # | Step | Who |
|---|---|---|
| 1 | Bring the branch up to date with `ui`, commit the design documents locally | main session |
| 2 | Shared base: `static/app.css`, `templates/layout.html` (6-item menu), shared classes | main session |
| 3 | Pages, in parallel, one worktree each: (a) dashboard and its states, (b) Problems, (c) history and detail, (d) settings, folder, check, (e) reports page, restore, log in, messages, not set up | 5 Sonnet subagents |
| 4 | Emails and weekly/monthly report, HTML and PDF | 2 Sonnet subagents |
| 5 | Merge one at a time, tests after each | main session |
| 6 | One review of the whole change, then fixes | Opus subagent |
| 7 | Look at it in a browser at 390, 768, 1280, 1920 | main session |

## Rules

- No script, no outside file (content security policy). System font stack, icons as inline SVG.
- Routes, form field names, hidden inputs and POST actions do not change.
- No made-up data. No control without a working route.
- Status logic stays in Go; templates only show it. Tests are never deleted.
- The missing dashboard states are fixtures rendered through the real template and saved as golden HTML.
- Nothing is pushed until the owner says.

## Design choices taken (owner decision 9, "the design session decides"; owner may change)

- "Verify now" stays visible on the destination card.
- The "Last backup" box and "This week" stay.
- Normal text 17px, nothing below 15px.

## Not in this pass (needs new program features, each with its own plan)

Weekday choice (C1), personal accounts and Users screen (C2), "Who did what" (C3), "Send report now" (C5),
the confirm step (C20).
