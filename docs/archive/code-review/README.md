# Code review log

One file per review, named `YYYY-MM-DD_<scope>.md`. Each finding has an ID (`F<n>`), severity,
location, failure scenario, status (OPEN / FIXED / DEFERRED) and the regression test that pins it.
Regression tests for review fixes live next to the code, named `TestReview_F<n>_*`.

| Review | Scope | Findings | Open |
|---|---|---|---|
| [2026-11-29_m0-m2.md](2026-11-29_m0-m2.md) | M0-M2 (guard, runner reviewed in depth) | 6 | F1, F6 |
| [2026-11-29_followup.md](2026-11-29_followup.md) | Verification of Haiku module reviews (`modules/`) | C3, N1 fixed | T2, T5 + leads |
