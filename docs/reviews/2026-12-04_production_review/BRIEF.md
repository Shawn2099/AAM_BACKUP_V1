# Production code review: shared brief (read fully)

AAM Backup v2 (Go, module `aam` in `v2/`) goes to a real client pilot on Mon 2026-12-07 and to production after a 14-night trial. This is a line-by-line production review. The owner wants NO blind spots: wrong logic, wrong business rules, missed lines, missing or wrong logging, wrong or missing DB rows, error paths that swallow failures, races, resource leaks, Windows-specific traps, security holes.

## Code snapshot (read-only)
`C:\Users\malliath\Desktop\aam_review_snapshot` (detached at 80e56ae = origin/fix-batch-203, the 2.0.3 candidate). Read code there. Do not edit, commit, or create branches there. Do not run `go test -update`. You may run `go build ./...`, `go vet ./...` and `go test ./<pkg>/...` from `v2/` to confirm a suspicion (write a throwaway test in your scratch dir only if needed, never in the snapshot).

## Business rules: the source of truth
Read before judging logic: `CLAUDE.md`, `docs/PRD.md`, `docs/DECISIONS.md` (newest decisions win, P-numbers up to P254), `docs/ARCHITECTURE.md`, `docs/RUNBOOK.md`, `docs/CLIENT_YEAR_FOLDERS_GUIDE.md`. Key rules:
- Indian FY 1 Apr to 31 Mar, IST. `fy.overlap_activate_on` default 01-01 (allowed 10-01..03-31): next FY folder backed up by date. `fy.old_year_deadline` default 04-30 (04-02..06-30): matters only if the final backup fails. Clean final backup on the night of 1 April retires the old year.
- Two modes: FY mode (year folders `FYyy-yy` at source root) and whole-folder mode. Both must work.
- One heavy worker: jobs run one after another; on a tie NAS goes first (P193). Queued job deadline = scheduled time + budget.
- Guards: a missing guard measurement means FAILED, never "assume fine". Target guard T1-T10: empty root without marker adopted; populated root without marker blocked (AAM-DST-10). Large-deletion guard (AAM-DEL-01).
- Locked files are skipped and named, run ends SKIPPED_FILES (P70).
- `notify` is the single path to mail; finished rows become incidents. Duplicate mails are acceptable; missed mails are not.
- Service restart: SCM recovery 60/300/900 s; Restart button exits 9; panic exits 8.
- Ransomware protection is out of scope. Do not report feature requests; report defects and risks.

## What to check on every line in your area
1. Logic vs the business rules above (and vs the code comments' own claims).
2. Every error: returned? logged? reflected in run status / DB row / incident / mail? Any `_ =` or ignored error that hides a failure.
3. DB: every state transition written; rows never left RUNNING/QUEUED forever after crash/restart; transactions; SQL correctness; migrations.
4. Logging: important decisions and failures logged with enough context; no secrets (GCS key, SMTP password, dashboard password) in logs, run logs, support bundle or web pages.
5. Time: IST vs UTC vs local, DST-free assumptions, midnight / 31 Mar / 1 Apr boundaries, off-by-one on dates and deadlines, clock skew.
6. Windows: paths (long paths, Unicode, trailing spaces/dots, reserved names, UNC, `\\?\`), handles closed, processes killed on timeout, VSS snapshot cleaned up on every path.
7. Concurrency: goroutine leaks, data races, double runs, the one-worker rule.
8. Security (web): auth on every route, CSRF, session handling, input validation, path traversal.

## Output
Write your report to `C:\Users\malliath\AppData\Local\Temp\claude\s\812965006230\scratchpad\prodreview\<your-area>.md`. For each finding:
- ID (area prefix + number), severity: BLOCKER (pilot must not ship) / HIGH / MEDIUM / LOW
- `file:line` (path relative to `v2/`), the exact code quoted
- what is wrong, the concrete failure scenario (inputs/state -> wrong result), and the business rule it breaks
- confidence: VERIFIED (you traced it fully or proved it with a test) / LIKELY / SUSPECT
- the fix, in one or two lines
Only VERIFIED or LIKELY findings count; list SUSPECT ones separately. Do not pad: no style nits, no feature wishes. Also list the files you read fully, so coverage gaps are visible. End with a final line `COVERAGE: <n> files read fully, <m> skimmed`.

Never print or copy secrets. Do not touch the trial box. Do not use git push.
