package fy

import (
	"fmt"
	"time"

	"aam/internal/buildinfo"
)

// ExtendFinalDays is the number of days an extend_final decision adds to the final deadline (05 s8).
const ExtendFinalDays = 7

// State is the state of the previous FY for one target.
type State string

// Previous-FY states (05 s5).
const (
	StateActive  State = "active"
	StateHeld    State = "held"
	StateRetired State = "retired"
)

// Effective.Source values (05 s3).
const (
	sourceStored       = "stored"
	sourceInstallFloor = "install_floor"
	sourceDefault      = "default"
	sourceRepaired     = "repaired"
)

// Change.CloseFinal values (05 s3, 03 s3.4).
const (
	closeGoodRun  = "good_run"
	closeDecision = "decision"
)

// Stored is the raw settings values for (target, previous FY). "" means the key is absent (05 s3).
type Stored struct {
	State, ActiveSince, FinalDeadline, RetiredAt string
}

// Setting is one settings write with its full key, e.g. "fy_state:nas:FY25-26" (03 s3.7).
type Setting struct {
	Key, Value string
}

// Effective is the previous-FY state for one target (05 s3). Init lists the settings the caller must
// write in its writer transaction (first use or repair); Problems are notes about stored values that
// could not be used as written (the caller logs them at WARN).
type Effective struct {
	FY            FY
	State         State
	ActiveSince   time.Time
	FinalDeadline Date
	RetiredAt     time.Time
	Source        string
	Init          []Setting
	Problems      []string
}

// Change tells the caller what to persist and which incident classes to close or raise (05 s3).
type Change struct {
	Writes              []Setting
	Retired             bool
	Held                bool
	CloseFinal          string
	CloseRetiredChanged bool
}

// ErrNotPreviousFY is declared in passes.go with the other sentinel errors.

// settings keys of 03 s3.7 for target t and FY f.
func stateKey(t string, f FY) string    { return "fy_state:" + t + ":" + f.Name() }
func activeKey(t string, f FY) string   { return "fy_active_since:" + t + ":" + f.Name() }
func deadlineKey(t string, f FY) string { return "final_deadline:" + t + ":" + f.Name() }
func retiredKey(t string, f FY) string  { return "fy_retired_at:" + t + ":" + f.Name() }

// stamp truncates t to whole seconds in IST (05 s6.5 step 4). Returned values and written values
// denote the same instant.
func stamp(t time.Time) time.Time {
	return t.Truncate(time.Second).In(buildinfo.IST())
}

// formatStamp is the settings value of a timestamp: RFC 3339 IST, second precision.
func formatStamp(t time.Time) string {
	return stamp(t).Format(time.RFC3339)
}

// parseStamp parses a stored RFC 3339 timestamp. An empty or malformed value reports false.
func parseStamp(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, false
	}
	return stamp(t), true
}

// parseDeadline parses a stored YYYY-MM-DD final deadline. An empty or malformed value reports false.
func parseDeadline(s string) (Date, bool) {
	if s == "" {
		return Date{}, false
	}
	d, err := ParseDate(s)
	if err != nil {
		return Date{}, false
	}
	return d, true
}

// DefaultDeadline returns the default final deadline of FY cur, <cur.StartYear>-<MM-DD> (05 s3). The
// config bounds of old_year_deadline (04-02..06-30) keep it in calendar year cur.StartYear; a 02-29
// in a non-leap year normalises to March 1.
func DefaultDeadline(cur FY, md MonthDay) Date {
	t := time.Date(cur.StartYear, md.Month, md.Day, 0, 0, 0, 0, time.UTC)
	return Date{Y: t.Year(), M: t.Month(), D: t.Day()}
}

// EffectivePrev returns the state of the previous FY for target at now (05 s6.5). st holds the raw
// stored settings (zero value when no key exists), installedAt is the install time (zero if unknown).
// It is pure: the values the caller must persist are in Effective.Init.
func EffectivePrev(target string, now time.Time, st Stored, installedAt time.Time, cfg Config) Effective {
	cur := Of(now)
	p := cur.Prev()
	dflt := DefaultDeadline(cur, cfg.OldYearDeadline)

	if st.State == "" {
		return firstUse(target, now, installedAt, dflt)
	}

	state, corrupt := parseState(st.State)
	e := Effective{FY: p, State: state, Source: sourceStored}
	retired := state == StateRetired
	if corrupt {
		// Never silently retire an unknown state: treat it as active and write that back (05 s6.5 step 3).
		e.Source = sourceRepaired
		e.Problems = append(e.Problems, fmt.Sprintf("fy_state %q not understood: treated as active", st.State))
		e.Init = append(e.Init, Setting{Key: stateKey(target, p), Value: string(StateActive)})
	}

	// fy_active_since. For a retired FY an absent value is left alone (D-071); malformed values are repaired.
	switch t, ok := parseStamp(st.ActiveSince); {
	case ok:
		e.ActiveSince = t
	case retired && st.ActiveSince == "":
		// Not repaired, no note: a retired FY no longer counts runs (05 s6.6).
	default:
		e.ActiveSince = cur.Start()
		e.Problems = append(e.Problems, valueProblem("fy_active_since", st.ActiveSince, p, "using FY start"))
		e.Init = append(e.Init, Setting{Key: activeKey(target, p), Value: formatStamp(e.ActiveSince)})
	}

	// final_deadline, same rule as fy_active_since.
	switch d, ok := parseDeadline(st.FinalDeadline); {
	case ok:
		e.FinalDeadline = d
	case retired && st.FinalDeadline == "":
		e.FinalDeadline = dflt
	default:
		e.FinalDeadline = dflt
		e.Problems = append(e.Problems, valueProblem("final_deadline", st.FinalDeadline, p, "using the default deadline"))
		e.Init = append(e.Init, Setting{Key: deadlineKey(target, p), Value: dflt.String()})
	}

	// fy_retired_at is never written here (05 s6.5 step 2: the retired-FY watch skips a missing value).
	if t, ok := parseStamp(st.RetiredAt); ok {
		e.RetiredAt = t
	} else if retired {
		e.Problems = append(e.Problems, valueProblem("fy_retired_at", st.RetiredAt, p, "retired time unknown"))
	}

	return e
}

// firstUse is EffectivePrev for an absent fy_state key (05 s6.5 step 1).
func firstUse(target string, now, installedAt time.Time, dflt Date) Effective {
	cur := Of(now)
	p := cur.Prev()
	if !installedAt.IsZero() && !installedAt.Before(cur.Start()) {
		// Installed on or after the current FY start: the previous FY is retired by the install floor (R3 D).
		at := stamp(installedAt)
		return Effective{
			FY:            p,
			State:         StateRetired,
			FinalDeadline: dflt,
			RetiredAt:     at,
			Source:        sourceInstallFloor,
			Init: []Setting{
				{Key: stateKey(target, p), Value: string(StateRetired)},
				{Key: retiredKey(target, p), Value: formatStamp(at)},
			},
		}
	}

	act := cur.Start()
	e := Effective{
		FY:            p,
		State:         StateActive,
		ActiveSince:   act,
		FinalDeadline: dflt,
		Source:        sourceDefault,
		Init: []Setting{
			{Key: stateKey(target, p), Value: string(StateActive)},
			{Key: activeKey(target, p), Value: formatStamp(act)},
			{Key: deadlineKey(target, p), Value: dflt.String()},
		},
	}
	if installedAt.IsZero() {
		e.Problems = []string{"installed_at unknown: previous FY treated as active"}
	}
	return e
}

// parseState maps a stored fy_state value. Unknown values report corrupt and are read as active.
func parseState(s string) (State, bool) {
	switch State(s) {
	case StateActive, StateHeld, StateRetired:
		return State(s), false
	}
	return StateActive, true
}

// valueProblem is the note for a stored value that is absent or unparsable.
func valueProblem(key, raw string, p FY, use string) string {
	if raw == "" {
		return fmt.Sprintf("%s missing for %s: %s", key, p.Name(), use)
	}
	return fmt.Sprintf("%s %q unparsable for %s: %s", key, raw, p.Name(), use)
}

// retireTo moves e to retired at now and returns the writes that record it (05 s6.6 step 3, s6.9).
func retireTo(e Effective, target string, now time.Time, closeClass string) (Effective, Change) {
	at := stamp(now)
	e.State = StateRetired
	e.RetiredAt = at
	return e, Change{
		Writes: []Setting{
			{Key: stateKey(target, e.FY), Value: string(StateRetired)},
			{Key: retiredKey(target, e.FY), Value: formatStamp(at)},
		},
		Retired:    true,
		CloseFinal: closeClass,
	}
}

// OnGoodRun applies a good backup of the previous FY that started at runStartedAt (05 s6.6). A run
// that started before ActiveSince does not count (E-07); a retired FY is unchanged. The old year's
// final backup includes a full comparison (P14, P84): fullCompareClean is true only when that pass's
// full comparison of the year ran to the end with no difference left (verified, repaired then clean,
// or nothing to compare); without it the year is not retired and the next night tries again.
func OnGoodRun(e Effective, target string, runStartedAt, now time.Time, fullCompareClean bool) (Effective, Change) {
	if e.State == StateRetired || runStartedAt.Before(e.ActiveSince) || !fullCompareClean {
		return e, Change{}
	}
	return retireTo(e, target, now, closeGoodRun)
}

// FinalDeadlineHour is the IST hour at which the old year's last chance ends, on the day after the
// deadline date (P84: the night of the deadline date ends 06:00 the next morning).
const FinalDeadlineHour = 6

// FinalDeadlineAt returns the exact moment the old year's last chance ends: 06:00 IST on the day
// after the deadline date. The year is held only when now is not before this moment.
func FinalDeadlineAt(deadline Date) time.Time {
	return deadline.AddDays(1).Start().Add(FinalDeadlineHour * time.Hour)
}

// OnDeadline applies the daily deadline check (05 s6.7). Past the deadline a qualifying good run
// retires the FY (repair path); otherwise the FY is held and the caller raises AAM-FY-01 once.
func OnDeadline(e Effective, target string, now time.Time, clockAllows, hasQualifyingGood bool) (Effective, Change) {
	if !clockAllows || e.State != StateActive {
		return e, Change{}
	}
	if now.Before(FinalDeadlineAt(e.FinalDeadline)) {
		return e, Change{}
	}
	if hasQualifyingGood {
		return retireTo(e, target, now, closeGoodRun)
	}
	e.State = StateHeld
	return e, Change{
		Writes: []Setting{{Key: stateKey(target, e.FY), Value: string(StateHeld)}},
		Held:   true,
	}
}

// OnExtend applies an extend_final decision to the previous FY (05 s6.8). The new deadline is
// max(FinalDeadline, today) + ExtendFinalDays. Allowed from active, held and retired.
func OnExtend(e Effective, target string, now time.Time) (Effective, Change, error) {
	cur := Of(now)
	if e.FY != cur.Prev() {
		return e, Change{}, fmt.Errorf("%w: got %s, want %s", ErrNotPreviousFY, e.FY.Name(), cur.Prev().Name())
	}
	today := DateOf(now)
	base := today
	if e.FinalDeadline.After(today) {
		base = e.FinalDeadline
	}
	nd := base.AddDays(ExtendFinalDays)
	at := stamp(now)

	e.State = StateActive
	e.ActiveSince = at
	e.FinalDeadline = nd
	return e, Change{
		Writes: []Setting{
			{Key: stateKey(target, e.FY), Value: string(StateActive)},
			{Key: activeKey(target, e.FY), Value: formatStamp(at)},
			{Key: deadlineKey(target, e.FY), Value: nd.String()},
		},
		CloseFinal:          closeDecision,
		CloseRetiredChanged: true,
	}, nil
}

// OnRetire applies a retire_folder decision to the previous FY (05 s6.9). Allowed from any state.
func OnRetire(e Effective, target string, now time.Time) (Effective, Change, error) {
	if e.FY != Of(now).Prev() {
		return e, Change{}, fmt.Errorf("%w: got %s, want %s", ErrNotPreviousFY, e.FY.Name(), Of(now).Prev().Name())
	}
	e, ch := retireTo(e, target, now, closeDecision)
	return e, ch, nil
}
