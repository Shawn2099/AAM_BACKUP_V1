# Agent rules

## Advisor
Call the advisor only when it is needed:
- before a non-obvious or hard-to-reverse step;
- when stuck (the same failure twice, or the approach is not converging);
- when something needs re-verification: a result contradicts expectations, or risky work is about to be declared done.

Do not call it for routine steps whose next action is clear from the output just read.

## Git
- Commit as the configured global git identity (Shawn A Chirappuram). Never override the author.
- `aam-rclone-go` is the working branch: Go build and its testing only.
- `ui` is only for UI work on the Go program.
