package fy_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/core/fy"
)

// Shared fixtures for the previous-FY state machine tests (05 s13.3, FY-201..224).
//
// Scenario: target "nas", now in FY27-28, so the previous FY is FY26-27 and the settings keys end in
// ":FY26-27". OldYearDeadline is 04-30, so the default deadline is 2027-04-30 (FY-201 row).

const (
	tNAS      = "nas"
	kState    = "fy_state:nas:FY26-27"
	kActive   = "fy_active_since:nas:FY26-27"
	kDeadline = "final_deadline:nas:FY26-27"
	kRetAt    = "fy_retired_at:nas:FY26-27"

	istActiveSince = "2027-04-01T00:00:00+05:30" // FY27-28 start, the ActiveSince of storedActive
)

// mustMD parses a config "MM-DD" value for the test fixtures.
func mustMD(t *testing.T, s string) fy.MonthDay {
	t.Helper()
	md, err := fy.ParseMonthDay(s)
	if err != nil {
		t.Fatalf("ParseMonthDay(%q): %v", s, err)
	}
	return md
}

// finalCfg is the fy config of the FY-2xx rows: overlap 12-31 (unused here), old-year deadline 04-30.
func finalCfg(t *testing.T) fy.Config {
	t.Helper()
	return fy.Config{Mode: fy.ModeFY, OverlapActivateOn: mustMD(t, "12-31"), OldYearDeadline: mustMD(t, "04-30")}
}

// storedActive is the stored state of an active FY26-27 whose deadline is 2027-04-30.
func storedActive() fy.Stored {
	return fy.Stored{State: "active", ActiveSince: istActiveSince, FinalDeadline: "2027-04-30"}
}

// fieldOf reads a field of Effective by name. Effective (passes.go) still has only FY and State, so
// the 05 s3 fields are read by name and a missing field yields the zero value. Each assertion then
// fails instead of the package failing to compile. Once Effective is complete these can become
// direct field reads.
func fieldOf(e fy.Effective, name string) any {
	f := reflect.ValueOf(e).FieldByName(name)
	if !f.IsValid() {
		return nil
	}
	return f.Interface()
}

func effActiveSince(e fy.Effective) time.Time {
	v, _ := fieldOf(e, "ActiveSince").(time.Time)
	return v
}
func effRetiredAt(e fy.Effective) time.Time { v, _ := fieldOf(e, "RetiredAt").(time.Time); return v }
func effDeadline(e fy.Effective) string {
	v, _ := fieldOf(e, "FinalDeadline").(fy.Date)
	return v.String()
}
func effSource(e fy.Effective) string     { v, _ := fieldOf(e, "Source").(string); return v }
func effInit(e fy.Effective) []fy.Setting { v, _ := fieldOf(e, "Init").([]fy.Setting); return v }
func effProblems(e fy.Effective) []string { v, _ := fieldOf(e, "Problems").([]string); return v }

// settingsMap turns writes into a map and reports duplicate keys.
func settingsMap(t *testing.T, got []fy.Setting) map[string]string {
	t.Helper()
	m := make(map[string]string, len(got))
	for _, s := range got {
		if _, dup := m[s.Key]; dup {
			t.Errorf("duplicate write key %q", s.Key)
		}
		m[s.Key] = s.Value
	}
	return m
}

// checkWrites asserts the exact set of writes (order not specified by 05 s13.3).
func checkWrites(t *testing.T, label string, got []fy.Setting, want map[string]string) {
	t.Helper()
	m := settingsMap(t, got)
	if len(got) != len(want) || !reflect.DeepEqual(m, want) {
		t.Errorf("%s = %v, want %v", label, got, want)
	}
}

// initValue returns the value written for key, or "" if it is not written.
func initValue(writes []fy.Setting, key string) string {
	for _, s := range writes {
		if s.Key == key {
			return s.Value
		}
	}
	return ""
}

// checkNoChange asserts a Change that means "nothing to persist, nothing to close or raise".
func checkNoChange(t *testing.T, label string, c fy.Change) {
	t.Helper()
	if len(c.Writes) != 0 || c.Retired || c.Held || c.CloseFinal != "" || c.CloseRetiredChanged {
		t.Errorf("%s: Change = %+v, want no change", label, c)
	}
}

// checkDefaultActive asserts the first-use active result of FY-201 (FY26-27, installed before FY start).
func checkDefaultActive(t *testing.T, e fy.Effective) {
	t.Helper()
	if e.FY.Name() != "FY26-27" {
		t.Errorf("FY = %s, want FY26-27", e.FY.Name())
	}
	if e.State != fy.StateActive {
		t.Errorf("State = %q, want active", e.State)
	}
	if src := effSource(e); src != "default" {
		t.Errorf("Source = %q, want default", src)
	}
	if got := effActiveSince(e); !got.Equal(istTime(2027, time.April, 1, 0, 0, 0)) {
		t.Errorf("ActiveSince = %s, want 2027-04-01T00:00 IST", istRFC3339(got))
	}
	if got := effDeadline(e); got != "2027-04-30" {
		t.Errorf("FinalDeadline = %s, want 2027-04-30", got)
	}
	checkWrites(t, "Init", effInit(e), map[string]string{
		kState:    "active",
		kActive:   istActiveSince,
		kDeadline: "2027-04-30",
	})
}

// TestFY201_EffectivePrev_FirstUseInstalledBeforeFYStart covers first use with no stored keys and an
// install before the current FY start. The UTC sub-case is the same instant (IST 2027-04-01 02:00).
func TestFY201_EffectivePrev_FirstUseInstalledBeforeFYStart(t *testing.T) {
	cfg := finalCfg(t)
	installed := istTime(2026, time.November, 27, 10, 0, 0)
	cases := []struct {
		name string
		now  time.Time
	}{
		{"IST", istTime(2027, time.April, 1, 2, 0, 0)},
		{"same instant in UTC", time.Date(2027, time.March, 31, 20, 30, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := fy.EffectivePrev(tNAS, c.now, fy.Stored{}, installed, cfg)
			checkDefaultActive(t, e)
			if n := len(effProblems(e)); n != 0 {
				t.Errorf("Problems = %v, want none", effProblems(e))
			}
		})
	}
}

// TestFY202_InstallFloorAtFYStart covers an install exactly at April 1 00:00 IST: the previous FY is
// retired by the install floor and the state is written on first use (R3 D). fy_retired_at is the
// install time (05 s6.5, 03 s3.7). A second call with the values written by Init sees no change.
func TestFY202_InstallFloorAtFYStart(t *testing.T) {
	cfg := finalCfg(t)
	installed := istTime(2027, time.April, 1, 0, 0, 0)
	now := istTime(2027, time.April, 1, 2, 0, 0)

	e := fy.EffectivePrev(tNAS, now, fy.Stored{}, installed, cfg)
	if e.State != fy.StateRetired {
		t.Errorf("State = %q, want retired", e.State)
	}
	if src := effSource(e); src != "install_floor" {
		t.Errorf("Source = %q, want install_floor", src)
	}
	if got := effRetiredAt(e); !got.Equal(installed) {
		t.Errorf("RetiredAt = %s, want installed_at %s", istRFC3339(got), istRFC3339(installed))
	}
	checkWrites(t, "Init", effInit(e), map[string]string{
		kState: "retired",
		kRetAt: "2027-04-01T00:00:00+05:30",
	})

	st := fy.Stored{State: initValue(effInit(e), kState), RetiredAt: initValue(effInit(e), kRetAt)}
	e2 := fy.EffectivePrev(tNAS, now, st, installed, cfg)
	if e2.State != fy.StateRetired {
		t.Errorf("second call State = %q, want retired", e2.State)
	}
	if src := effSource(e2); src != "stored" {
		t.Errorf("second call Source = %q, want stored", src)
	}
	checkWrites(t, "second call Init", effInit(e2), map[string]string{})
	if n := len(effProblems(e2)); n != 0 {
		t.Errorf("second call Problems = %v, want none", effProblems(e2))
	}
}

// TestFY203_InstallOneSecondBeforeFYStart covers an install 1 s before April 1 00:00 IST: normal
// first use, active with the default deadline.
func TestFY203_InstallOneSecondBeforeFYStart(t *testing.T) {
	cfg := finalCfg(t)
	installed := istTime(2027, time.March, 31, 23, 59, 59)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.April, 1, 2, 0, 0), fy.Stored{}, installed, cfg)
	checkDefaultActive(t, e)
	if e.State == fy.StateRetired {
		t.Errorf("State = retired, want active (install before FY start)")
	}
}

// TestFY204_InstallAfterFYStart covers an install in the middle of the current FY: install floor, retired.
func TestFY204_InstallAfterFYStart(t *testing.T) {
	cfg := finalCfg(t)
	installed := istTime(2027, time.June, 10, 9, 0, 0)
	now := istTime(2027, time.July, 1, 12, 0, 0)

	e := fy.EffectivePrev(tNAS, now, fy.Stored{}, installed, cfg)
	if e.FY.Name() != "FY26-27" {
		t.Errorf("FY = %s, want FY26-27", e.FY.Name())
	}
	if e.State != fy.StateRetired {
		t.Errorf("State = %q, want retired", e.State)
	}
	if src := effSource(e); src != "install_floor" {
		t.Errorf("Source = %q, want install_floor", src)
	}
	checkWrites(t, "Init", effInit(e), map[string]string{
		kState: "retired",
		kRetAt: "2027-06-10T09:00:00+05:30",
	})
}

// TestFY205_InstalledAtZero covers an unknown install time: active, default values, one Problem.
func TestFY205_InstalledAtZero(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.April, 1, 2, 0, 0), fy.Stored{}, time.Time{}, cfg)
	checkDefaultActive(t, e)
	ps := effProblems(e)
	if len(ps) != 1 || !strings.Contains(ps[0], "installed_at unknown") {
		t.Errorf("Problems = %v, want one 'installed_at unknown' note", ps)
	}
}

// TestFY206_StoredActiveValuesOK covers a stored active state with valid values: stored, no writes.
func TestFY206_StoredActiveValuesOK(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	if e.State != fy.StateActive {
		t.Errorf("State = %q, want active", e.State)
	}
	if src := effSource(e); src != "stored" {
		t.Errorf("Source = %q, want stored", src)
	}
	if got := effActiveSince(e); !got.Equal(istTime(2027, time.April, 1, 0, 0, 0)) {
		t.Errorf("ActiveSince = %s, want 2027-04-01T00:00 IST", istRFC3339(got))
	}
	if got := effDeadline(e); got != "2027-04-30" {
		t.Errorf("FinalDeadline = %s, want 2027-04-30", got)
	}
	checkWrites(t, "Init", effInit(e), map[string]string{})
	if n := len(effProblems(e)); n != 0 {
		t.Errorf("Problems = %v, want none", effProblems(e))
	}
}

// TestFY207_StoredCorruptState covers an unknown stored state: treated as active (never retired),
// Source repaired, Problem noted, fy_state written back as active.
func TestFY207_StoredCorruptState(t *testing.T) {
	cfg := finalCfg(t)
	st := fy.Stored{State: "actve", ActiveSince: istActiveSince, FinalDeadline: "2027-04-30"}
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), st, istTime(2026, time.November, 27, 10, 0, 0), cfg)
	if e.State != fy.StateActive {
		t.Errorf("State = %q, want active (never silently retired)", e.State)
	}
	if src := effSource(e); src != "repaired" {
		t.Errorf("Source = %q, want repaired", src)
	}
	ps := effProblems(e)
	if len(ps) == 0 || !strings.Contains(strings.Join(ps, "|"), `"actve"`) || !strings.Contains(strings.Join(ps, "|"), "not understood") {
		t.Errorf("Problems = %v, want a 'fy_state \"actve\" not understood' note", ps)
	}
	if got := initValue(effInit(e), kState); got != "active" {
		t.Errorf("Init %s = %q, want active", kState, got)
	}
}

// TestFY208_StoredBadDeadline covers an unparsable stored deadline: default deadline, Init repair, Problem.
func TestFY208_StoredBadDeadline(t *testing.T) {
	cfg := finalCfg(t)
	st := fy.Stored{State: "active", ActiveSince: istActiveSince, FinalDeadline: "2027-13-01"}
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), st, istTime(2026, time.November, 27, 10, 0, 0), cfg)
	if e.State != fy.StateActive {
		t.Errorf("State = %q, want active", e.State)
	}
	if got := effDeadline(e); got != "2027-04-30" {
		t.Errorf("FinalDeadline = %s, want default 2027-04-30", got)
	}
	if got := initValue(effInit(e), kDeadline); got != "2027-04-30" {
		t.Errorf("Init %s = %q, want repaired 2027-04-30", kDeadline, got)
	}
	if len(effProblems(e)) == 0 {
		t.Errorf("Problems empty, want a note about the bad deadline")
	}
}

// TestFY209_OnGoodRunCountsAtBoundary covers a good pass started exactly at ActiveSince: retired, with
// the writes and CloseFinal good_run. The UTC sub-case is the same instant (IST 2027-04-01 00:00).
func TestFY209_OnGoodRunCountsAtBoundary(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	now := istTime(2027, time.June, 2, 9, 0, 0)
	cases := []struct {
		name    string
		started time.Time
	}{
		{"IST", istTime(2027, time.April, 1, 0, 0, 0)},
		{"same instant in UTC", time.Date(2027, time.March, 31, 18, 30, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e2, ch := fy.OnGoodRun(e, tNAS, c.started, now, true)
			if e2.State != fy.StateRetired {
				t.Errorf("State = %q, want retired", e2.State)
			}
			if got := effRetiredAt(e2); !got.Equal(now) {
				t.Errorf("RetiredAt = %s, want %s", istRFC3339(got), istRFC3339(now))
			}
			checkWrites(t, "Writes", ch.Writes, map[string]string{
				kState: "retired",
				kRetAt: "2027-06-02T09:00:00+05:30",
			})
			if !ch.Retired || ch.Held {
				t.Errorf("Retired = %v, Held = %v, want true, false", ch.Retired, ch.Held)
			}
			if ch.CloseFinal != "good_run" {
				t.Errorf("CloseFinal = %q, want good_run", ch.CloseFinal)
			}
		})
	}
}

// TestFY210_OnGoodRunOneSecondBeforeActiveSince covers a run started 1 s before ActiveSince: no change.
func TestFY210_OnGoodRunOneSecondBeforeActiveSince(t *testing.T) {
	cfg := finalCfg(t)
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), storedActive(), istTime(2026, time.November, 27, 10, 0, 0), cfg)
	e2, ch := fy.OnGoodRun(e, tNAS, istTime(2027, time.March, 31, 23, 59, 59), istTime(2027, time.June, 2, 9, 0, 0), true)
	if e2.State != fy.StateActive {
		t.Errorf("State = %q, want active (run predates activation)", e2.State)
	}
	checkNoChange(t, "OnGoodRun", ch)
}

// TestFY211_OnGoodRunFromHeld covers a good pass that counts while the FY is held: retired.
func TestFY211_OnGoodRunFromHeld(t *testing.T) {
	cfg := finalCfg(t)
	st := fy.Stored{State: "held", ActiveSince: istActiveSince, FinalDeadline: "2027-04-30"}
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), st, istTime(2026, time.November, 27, 10, 0, 0), cfg)
	if e.State != fy.StateHeld {
		t.Fatalf("precondition: State = %q, want held", e.State)
	}
	e2, ch := fy.OnGoodRun(e, tNAS, istTime(2027, time.April, 1, 0, 0, 0), istTime(2027, time.June, 2, 9, 0, 0), true)
	if e2.State != fy.StateRetired {
		t.Errorf("State = %q, want retired", e2.State)
	}
	if !ch.Retired || ch.Held || ch.CloseFinal != "good_run" {
		t.Errorf("Change = %+v, want Retired, not Held, CloseFinal good_run", ch)
	}
	checkWrites(t, "Writes", ch.Writes, map[string]string{
		kState: "retired",
		kRetAt: "2027-06-02T09:00:00+05:30",
	})
}

// TestFY212_OnGoodRunWhenRetired covers a retired FY: no change, no writes, RetiredAt kept.
func TestFY212_OnGoodRunWhenRetired(t *testing.T) {
	cfg := finalCfg(t)
	st := storedActive()
	st.State = "retired"
	st.RetiredAt = "2027-05-01T10:00:00+05:30"
	e := fy.EffectivePrev(tNAS, istTime(2027, time.June, 1, 8, 0, 0), st, istTime(2026, time.November, 27, 10, 0, 0), cfg)
	e2, ch := fy.OnGoodRun(e, tNAS, istTime(2027, time.May, 5, 9, 0, 0), istTime(2027, time.June, 2, 9, 0, 0), true)
	if e2.State != fy.StateRetired {
		t.Errorf("State = %q, want retired", e2.State)
	}
	if got := effRetiredAt(e2); !got.Equal(istTime(2027, time.May, 1, 10, 0, 0)) {
		t.Errorf("RetiredAt = %s, want 2027-05-01T10:00 IST (unchanged)", istRFC3339(got))
	}
	checkNoChange(t, "OnGoodRun", ch)
}
