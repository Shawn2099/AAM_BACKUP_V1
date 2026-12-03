# 06 internal/core/schedule - plain-English schedule grammar and due-time math in IST

## s1 Purpose and scope

Parses the three schedule shapes of 03 s8.2 (D3, no cron) and answers, for a given wall-clock `now` in IST:
the latest occurrence at or before now (`Latest`), the occurrences strictly between two times (`Between`), the next
occurrence after now (`Next`), and whether two heavy-job windows overlap (config warning, 03 s8.1 "Validation
warnings"). Used by the tick (F01, F04, F35 logic lives in spec 08; this package only does the math) and by config
validation.

Pure (L0). No relative timers: everything is computed from wall time, so clock jumps are handled by the caller
comparing `scheduled_for` values (architecture s6.3).

## s2 Files

- `internal/core/schedule/spec.go` - Spec type, Parse, String, Matches, error values (L0)
- `internal/core/schedule/due.go` - Latest, Next, Between (L0)
- `internal/core/schedule/overlap.go` - Window, Windows, FirstOverlap (L0) (R3 F: no `Overlaps` function)
- `internal/core/schedule/spec_test.go`, `due_test.go`, `due_property_test.go` - SCD-*

## s3 Public API

```go
type Kind string                    // "daily" | "weekly" | "monthly"
type Spec struct {
    Kind    Kind
    Weekday time.Weekday            // weekly only
    Day     int                     // monthly only, 1..28
    Hour, Minute int
}
var ErrInvalid = errors.New("invalid schedule")      // every Parse error wraps it (errors.Is)
func Parse(s string) (Spec, error)
func (s Spec) String() string                        // canonical text; Parse(s.String()) == s
func (s Spec) Matches(t time.Time) bool              // t (in IST) is exactly an occurrence (seconds and nanos == 0)
func Latest(s Spec, now time.Time) time.Time         // newest occurrence <= now, in IST
func Next(s Spec, now time.Time) time.Time           // oldest occurrence > now, in IST
func Between(s Spec, a, b time.Time) (first time.Time, n int)   // occurrences o with a < o < b

type Window struct{ Start, End time.Time }            // half-open [Start, End)
func Windows(s Spec, hours int, from, to time.Time) []Window   // windows whose Start is in [from, to)
type Overlap struct{ A, B Window }
func FirstOverlap(a Spec, aHours int, b Spec, bHours int) (Overlap, bool)
```

Callers: config validate (Parse, FirstOverlap); core/sched tick (Latest, Between); web Settings and cli `status`
(Next, for "next backup at ..."); watchdog overdue (Latest, Next to derive the period); report (none).

### s3.1 Required from other modules

| Function | Module | Use |
|---|---|---|
| `buildinfo.IST()` | buildinfo (28) | IST location (R3 F: the one name; `IST()` does not exist) |

## s4 Data owned

None.

## s5 States and transitions

None.

## s6 Algorithms (pure)

### s6.1 Parse(s) - grammar 03 s8.2

Checks in this order; the first failing check returns its error. `<in>` below is `%q` of the input truncated to
40 runes (with `...` if cut). Every error is `fmt.Errorf("%w: <message>", ErrInvalid)` and `err.Error()` is
exactly `invalid schedule: <message>`.

| # | Check | Message (exact) |
|---|---|---|
| P1 | `s == ""` | `schedule is empty: use "daily HH:MM", "weekly <day> HH:MM" or "monthly <1-28> HH:MM"` |
| P2 | `s` has leading/trailing space, a tab, any character other than `a-z 0-9 : ` and space, or two spaces in a row; uppercase letters are reported by P3 first | `schedule <in>: use single spaces between the parts and no spaces at the start or end` |
| P3 | `s` contains an uppercase ASCII letter (checked before P2) | `schedule <in>: use lowercase letters, for example "daily 01:00"` |
| P4 | split on single spaces: first word not in {daily, weekly, monthly}, or word count is not 2 (daily) / 3 (weekly, monthly) | `schedule <in>: must be "daily HH:MM", "weekly <mon|tue|wed|thu|fri|sat|sun> HH:MM" or "monthly <1-28> HH:MM"` |
| P5 | weekly: day word not in {mon,tue,wed,thu,fri,sat,sun} | `schedule <in>: unknown day "<word>": use mon, tue, wed, thu, fri, sat or sun` |
| P6 | monthly: day word not matching `^[1-9][0-9]?$` or value not in 1..28 | `schedule <in>: day of month must be 1 to 28 (no leading zero), got "<word>"` |
| P7 | time word not matching `^[0-9]{2}:[0-9]{2}$` | `schedule <in>: time must be HH:MM with two digits each (24-hour clock), got "<word>"` |
| P8 | hour > 23 | `schedule <in>: hour must be 00 to 23, got "<HH>"` |
| P9 | minute > 59 | `schedule <in>: minute must be 00 to 59, got "<MM>"` |

Order of checks: P1, P3, P2, P4, P5/P6, P7, P8, P9. Words beyond the expected count fail P4.

`String()`: `daily HH:MM`, `weekly <day> HH:MM`, `monthly <d> HH:MM` with HH and MM zero-padded, day without padding.

### s6.2 Matches(t)

`l := t.In(ist)`; true iff `l.Second()==0 && l.Nanosecond()==0 && l.Hour()==Hour && l.Minute()==Minute` and
daily: always; weekly: `l.Weekday()==Weekday`; monthly: `l.Day()==Day`.

### s6.3 Latest(s, now)

1. `l := now.In(ist)`. `c := time.Date(l.Year(), l.Month(), l.Day(), Hour, Minute, 0, 0, ist)` (today's slot).
2. daily: if `c.After(l)` then `c = c.AddDate(0,0,-1)`. Return c.
3. weekly: `back := (int(l.Weekday()) - int(Weekday) + 7) % 7`; `c = c.AddDate(0,0,-back)`; if `c.After(l)`,
   `c = c.AddDate(0,0,-7)`. Return c.
4. monthly: `c = time.Date(l.Year(), l.Month(), Day, Hour, Minute, 0, 0, ist)`; if `c.After(l)`,
   `c = time.Date(l.Year(), l.Month()-1, Day, Hour, Minute, 0, 0, ist)` (Go normalises January-1 to December of the
   previous year; Day <= 28 so no month overflow). Return c.
`AddDate` is safe because IST has no DST (every day is 24 h).
Result satisfies `Matches(result)` and `!result.After(now)`; `Latest(now) == now` when now is exactly an occurrence.

### s6.4 Next(s, now)

1. `p := Latest(s, now)`; candidate = p + one period (daily `AddDate(0,0,1)`, weekly `AddDate(0,0,7)`, monthly
   `time.Date(p.Year(), p.Month()+1, Day, ...)`).
2. Return the candidate (it is > now because p <= now and there is no occurrence in (p, candidate)).

### s6.5 Between(s, a, b)

1. If `!a.Before(b)`: return (zero, 0).
2. `o := Next(s, a)` (strictly after a). Count while `o.Before(b)`: `n++`, remember the first `o`, `o = Next(s, o)`.
3. Return (first, n); first is zero when n == 0.
Iteration cost is one step per occurrence (daily for 100 years = 36,525 steps); the tick never asks for more than
the span of a clock jump. No cap is applied (a cap would lose occurrences; spec 08 relies on exact counts).

### s6.6 Windows / FirstOverlap (config warning)

1. `Windows(s, hours, from, to)`: for every occurrence o with `from <= o < to` (start at `Latest(s, from)` if it
   equals `from`, else `Next(s, from)`), emit `[o, o + hours*time.Hour)`.
2. `FirstOverlap(a, ah, b, bh)`: reference span `ref = 2027-01-04 00:00 IST` (a Monday; IST has no DST so the choice
   does not matter) to `ref + 400 days` (covers every weekday for every day-of-month 1..28, so weekly x monthly
   alignments are all seen). Also start windows `max(ah, bh)` hours before ref so a window that began before ref is
   included. Compute both window lists; return the first pair (by A.Start then B.Start) with
   `A.Start.Before(B.End) && B.Start.Before(A.End)`. Touching windows (A.End == B.Start) do not overlap.
3. config calls it for each pair of heavy jobs: (cloud.schedule, cloud.max_hours), (nas.schedule, nas.max_hours),
   (jobs.weekly_audit, jobs.audit_max_hours); the message text is config's.

## s7 External commands and system calls

None.

## s8 Config keys and constants used

Parses the values of `cloud.schedule`, `nas.schedule`, `jobs.weekly_audit` and the constants
`WeeklyReportSchedule`, `MonthlyReportSchedule`, `MaintenanceSchedule` (03 s9; a constant that fails Parse is a
programming error: test SCD-030). `Zone` via buildinfo.

## s9 Logging and events

None.

## s10 Failure behaviour

| Failure | Behaviour |
|---|---|
| clock jump forward/backward | not this package's concern: functions are pure in `now`; the tick compares `scheduled_for` (spec 08) |
| machine time zone is not IST | irrelevant: every computation uses the IST location |
| invalid config value | Parse error; config refuses to load (03 s8) |
| crash, disk, DB, SMB, rclone, secrets | not applicable |

## s11 Security notes

Error messages quote at most 40 runes of user input (no log injection of long strings); `%q` escapes control characters.

## s12 Must NOT be in this module

| Not here | Owner |
|---|---|
| floors (`installed_at`, `schedule_changed_at`), MISSED rows, superseding | core/sched (spec 08) |
| max_hours budgets | runner / sched |
| warning text for overlaps | config |

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| SCD-001 | unit | valid daily | `daily 00:00`, `daily 23:59`, `daily 01:00` | Spec values; String round trip | M1 |
| SCD-002 | unit | valid weekly, all days | `weekly mon 06:00` .. `weekly sun 06:00` | Weekday Monday..Sunday | M1 |
| SCD-003 | unit | valid monthly bounds | `monthly 1 08:30`, `monthly 28 23:59` | Day 1, 28 | M1 |
| SCD-004 | unit | P1 empty | `` | exact P1 message, errors.Is ErrInvalid | M1 |
| SCD-005 | unit | P3 uppercase | `Daily 01:00`, `weekly SUN 06:00` | exact P3 message | M1 |
| SCD-006 | unit | P2 spaces | ` daily 01:00`, `daily 01:00 `, `daily  01:00`, `daily\t01:00`, `daily 01.00` | P2 message (the `.` case is P2) | M1 |
| SCD-007 | unit | P4 shape | `hourly 01:00`, `daily`, `daily 01:00 x`, `weekly 06:00`, `monthly 1` | P4 message | M1 |
| SCD-008 | unit | P5 day | `weekly sunday 06:00`, `weekly su 06:00` | P5 with the word | M1 |
| SCD-009 | unit | P6 month day | `monthly 0 08:00`, `monthly 29 08:00`, `monthly 01 08:00`, `monthly 100 08:00` | P6 | M1 |
| SCD-010 | unit | P7 time | `daily 1:00`, `daily 01:0`, `daily 0100`, `daily 01:000` | P7 | M1 |
| SCD-011 | unit | P8/P9 | `daily 24:00`, `daily 23:60` | P8, P9 with the digits | M1 |
| SCD-012 | unit | long input truncation | 100-char garbage | quoted part is 40 runes + `...` | M1 |
| SCD-020 | unit | Latest exactly at occurrence | daily 18:00, now 18:00:00.000 | now | M1 |
| SCD-021 | unit | Latest 1 ns before | now 17:59:59.999999999 | yesterday 18:00 | M1 |
| SCD-022 | unit | Latest weekly same day before/after | weekly sun 06:00, now Sun 05:59 / Sun 06:01 | previous Sun / today | M1 |
| SCD-023 | unit | Latest monthly across year | monthly 1 08:30, now 2027-01-01 08:29 | 2026-12-01 08:30 IST | M1 |
| SCD-024 | unit | Latest with now in UTC near IST midnight | daily 01:00, now 2027-03-31T19:00Z (00:30 IST Apr 1) | 2027-03-31 01:00 IST | M1 |
| SCD-025 | unit | Next | each kind at, just before, just after an occurrence | strictly greater, period correct | M1 |
| SCD-026 | unit | Between empty / inverted | a == b, a > b, a and b inside one gap | (zero, 0) | M1 |
| SCD-027 | unit | Between strictness | daily 18:00, a = d0 18:00, b = d3 18:00 | first d1 18:00, n 2 | M1 |
| SCD-028 | unit | Between leap February | monthly 28 00:00 over 2028-01-01..2028-04-01 | 3 (Jan, Feb, Mar 28) | M1 |
| SCD-029 | unit | Between long span | daily over 10 years | 3652 or 3653 exactly by brute count | M1 |
| SCD-030 | unit | constants parse | WeeklyReportSchedule, MonthlyReportSchedule, MaintenanceSchedule, config defaults | no error | M1 |
| SCD-040 | unit | Windows half-open | daily 18:00, 6 h | [18:00, 24:00) | M1 |
| SCD-041 | unit | overlap defaults | cloud daily 18:00/6, nas daily 01:00/4, audit weekly sun 06:00/8 | false for all three pairs (windows 18:00-24:00, 01:00-05:00, Sun 06:00-14:00) | M1 |
| SCD-042 | unit | touching windows | daily 18:00/7 vs daily 01:00/4 | false (18:00 + 7 h = 01:00 touches, half-open) | M1 |
| SCD-043 | unit | overlap 1 minute | daily 18:00/7 vs daily 00:59/4 | true, pair A.Start 18:00, B.Start 00:59 next day | M1 |
| SCD-044 | unit | weekly vs monthly alignment | weekly mon 06:00/8 vs monthly 5 10:00/2 | true (some month has Monday 5th) | M1 |
| SCD-045 | unit | window starting before ref | daily 23:00/23 vs weekly mon 01:00/1 | true | M1 |
| SCD-050 | property | Latest invariants | 10,000 random specs x random now in 2000..2099 (seeded, seed printed) | Matches(L); !L.After(now); Next(L).After(now); Latest(L) == L | M1 |
| SCD-051 | property | Next invariants | same | Matches(N); N.After(now); Latest(N) == N; Latest(N - 1ns) <= now | M1 |
| SCD-052 | property | Between vs brute force | random spec, random a, b within 60 days | n equals a minute-by-minute scan count of Matches in (a, b) | M1 |
| SCD-053 | property | monotonic | now1 <= now2 | Latest(now1) <= Latest(now2) | M1 |
| SCD-054 | property | Parse/String round trip | every valid spec (enumerate all 7x24x60 weekly, 28x24x60 monthly, 24x60 daily) | Parse(String()) == spec | M1 |
| SCD-055 | fuzz | Parse never panics | `FuzzParse` with seed corpus of SCD-001..011 | error or valid spec; valid implies round trip | M1 |

## s14 Mutation-check targets

- Latest: `c.After(l)` vs `!c.Before(l)` (SCD-020); weekday modulo direction (SCD-022); monthly previous-month
  branch (SCD-023).
- Between: `Before(b)` vs `!After(b)` (SCD-027 counts b itself); starting at `Latest(a)` instead of `Next(a)`.
- Overlap: `Before` vs `!After` (SCD-042 touching).
- Parse: hour bound 23 vs 24 (SCD-011); day bound 28 vs 29 / 31 (SCD-009).

## s15 UNVERIFIED items and open questions

- (R3 F) `buildinfo.IST()` is owned by spec 28; no PROPOSED-ADD remains.
- None UNVERIFIED.
