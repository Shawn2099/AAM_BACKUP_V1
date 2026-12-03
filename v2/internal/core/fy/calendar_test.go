package fy_test

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/core/fy"
)

// This file holds the calendar simulator shared with od1_branches_test.go (05 s13.4, s13.5).
// It walks every IST day of a window, evaluates the checks at 00:00:00, 00:00:01, 05:29:59, 05:30:00,
// 12:00:00 and 23:59:59, runs the nightly backup (cloud 18:00, nas 01:00) and the maintenance (06:00)
// through the real state machine, and asserts the oracle on every instant. Settings are kept in a map
// that applies EffectivePrev Init and every Change.Writes. The oracle is a plain calendar table
// (03 s18.7), written here and not taken from the package helpers.

// calIST is the oracle's own IST zone (+05:30, no DST). It is not buildinfo.IST, so the oracle shares no code with the package.
var calIST = time.FixedZone("IST", 5*60*60+30*60)

const (
	calCloud = "cloud"
	calNAS   = "nas"
	calMaint = "06:00"
)

// calTargets is the processing order of the two targets at the same instant.
var calTargets = []string{calCloud, calNAS}

// calNightly is the nightly backup time of each target (05 s13.4).
var calNightly = map[string]string{calCloud: "18:00", calNAS: "01:00"}

// calCheckTimes are the instants evaluated every day (05 s13.4).
var calCheckTimes = []string{"00:00:00", "00:00:01", "05:29:59", "05:30:00", "12:00:00", "23:59:59"}

// calYears are the three calendar years of the simulation (05 s13.4): 2027, 2028 (leap) and 2029.
var calYears = []int{2027, 2028, 2029}

// calWin is an interval [from, to], both ends inclusive, in which the previous-FY pass is expected for
// target. The end is inclusive because the nightly that retires or holds the FY still carries the pass row
// (the row is built before the outcome).
type calWin struct {
	target   string
	from, to time.Time
}

// calGoodFunc decides the outcome of a previous-FY pass run at at (true = good backup).
type calGoodFunc func(target, fyName string, at time.Time) bool

// calScenario is one calendar run: config, install time, simulated window [start, end), scripted
// outcomes, maintenance decisions, the oracle windows of the previous-FY pass, and the expected log.
type calScenario struct {
	name      string
	overlap   string
	deadline  string
	installed string
	start     string
	end       string
	good      calGoodFunc
	decide    map[string]string // key "<target> <YYYY-MM-DD HH:MM>" at the 06:00 maintenance: "extend" or "retire"
	clockOK   func(at time.Time) bool
	active    []calWin
	want      []string          // expected log lines (state changes and ledger mails), order-insensitive
	wantSet   map[string]string // settings that must hold at the end of the run
}

// calAt parses "2006-01-02 15:04:05" or "2006-01-02 15:04" in IST. It panics on a bad literal.
func calAt(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, calIST); err == nil {
			return t
		}
	}
	panic("calAt: bad literal " + s)
}

// calDay is the IST date of at as "YYYY-MM-DD".
func calDay(at time.Time) string { return at.In(calIST).Format("2006-01-02") }

// calStamp is the IST minute of at as "YYYY-MM-DD HH:MM" (the log format).
func calStamp(at time.Time) string { return at.In(calIST).Format("2006-01-02 15:04") }

// calKey is the IST second of at as "YYYY-MM-DD HH:MM:SS"; string order equals time order for these values.
func calKey(at time.Time) string { return at.In(calIST).Format("2006-01-02 15:04:05") }

// calFY names the FY that starts on April 1 of startYear, as FYyy-yy.
func calFY(startYear int) string {
	return fmt.Sprintf("FY%02d-%02d", startYear%100, (startYear+1)%100)
}

// calStartYear is the start year of the FY containing at (oracle: calendar month, April is the first month).
func calStartYear(at time.Time) int {
	l := at.In(calIST)
	if l.Month() >= time.April {
		return l.Year()
	}
	return l.Year() - 1
}

// calMD splits "MM-DD" into its numbers.
func calMD(s string) (int, int) {
	mo, _ := strconv.Atoi(s[:2])
	d, _ := strconv.Atoi(s[3:])
	return mo, d
}

// calActivationKey is the oracle's overlap activation instant for the FY that starts in startYear
// (03 s18.7: overlap_activate_on in the current FY). Oct-Dec fall in startYear, Jan-Mar in startYear+1.
// time.Date normalises 02-29 in a non-leap year to March 1, which is the defined behaviour.
func calActivationKey(startYear int, overlap string) string {
	mo, d := calMD(overlap)
	y := startYear + 1
	if mo >= 10 {
		y = startYear
	}
	n := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	return n.Format("2006-01-02") + " 00:00:00"
}

// calYearWins builds one window per year for target, from "MM-DD HH:MM" to "MM-DD HH:MM".
func calYearWins(target string, years []int, from, to string) []calWin {
	var out []calWin
	for _, y := range years {
		out = append(out, calWin{target: target, from: calAt(fmt.Sprintf("%d-%s", y, from)), to: calAt(fmt.Sprintf("%d-%s", y, to))})
	}
	return out
}

// calActive reports whether the oracle expects the previous-FY pass for target at at.
func calActive(wins []calWin, target string, at time.Time) bool {
	for _, w := range wins {
		if w.target == target && !at.Before(w.from) && !at.After(w.to) {
			return true
		}
	}
	return false
}

// calCfg builds the package Config from the two config values, through the package parser.
func calCfg(t *testing.T, overlap, deadline string) fy.Config {
	t.Helper()
	ov, err := fy.ParseMonthDay(overlap)
	if err != nil {
		t.Fatalf("overlap %q: %v", overlap, err)
	}
	dl, err := fy.ParseMonthDay(deadline)
	if err != nil {
		t.Fatalf("deadline %q: %v", deadline, err)
	}
	return fy.Config{Mode: fy.ModeFY, OverlapActivateOn: ov, OldYearDeadline: dl}
}

// calLedger is the simulated notify ledger (05 s13.5). A critical raise opens an incident and mails
// once (a raise while open is deduplicated). CloseFinal good_run mails RESOLVED only for an open incident
// (every raise mails, so an open incident is always mailed); decision closes it silently. The real
// notify decision is not modelled here.
type calLedger struct {
	open  map[string]bool
	mails []string
}

func newCalLedger() *calLedger { return &calLedger{open: map[string]bool{}} }

// calIncident is the incident key of class final (03 s3.4, 05 s6.7).
func calIncident(target, fyName string) string {
	return "final:" + target + ":" + fyName + ":AAM-FY-01"
}

func (l *calLedger) raise(at time.Time, target, fyName string) {
	k := calIncident(target, fyName)
	if l.open[k] {
		return
	}
	l.open[k] = true
	l.mails = append(l.mails, calStamp(at)+" "+target+" mail RAISE "+fyName)
}

func (l *calLedger) closeFinal(at time.Time, target, fyName, class string) {
	k := calIncident(target, fyName)
	if class == "" || !l.open[k] {
		return
	}
	if class == "good_run" {
		l.mails = append(l.mails, calStamp(at)+" "+target+" mail RESOLVED "+fyName)
	}
	l.open[k] = false
}

// calSim is one running simulation.
type calSim struct {
	t         *testing.T
	sc        calScenario
	cfg       fy.Config
	installed time.Time
	set       map[string]string
	goods     map[string][]time.Time
	heldOpen  map[string]bool
	led       *calLedger
	log       []string
	errs      int
}

func (s *calSim) errorf(format string, args ...any) {
	s.t.Helper()
	s.errs++
	s.t.Errorf(s.sc.name+": "+format, args...)
	if s.errs > 25 {
		s.t.Fatalf("%s: too many errors, stopping", s.sc.name)
	}
}

func (s *calSim) event(at time.Time, target, what string) {
	s.log = append(s.log, calStamp(at)+" "+target+" "+what)
}

// apply writes settings. A retired FY may come back to active only through OnExtend (reactivate=true).
func (s *calSim) apply(ws []fy.Setting, reactivate bool) {
	for _, w := range ws {
		if strings.HasPrefix(w.Key, "fy_state:") {
			old := s.set[w.Key]
			if old == "retired" && w.Value != "retired" && !(reactivate && w.Value == "active") {
				s.errorf("%s went %s -> %s without an extend", w.Key, old, w.Value)
			}
			if old == "held" && w.Value == "active" && !reactivate {
				s.errorf("%s went held -> active without an extend", w.Key)
			}
		}
		s.set[w.Key] = w.Value
	}
}

// effective reads the previous-FY state for target at at from the settings map, applies its Init, and
// returns it. Every read is a first-use or repair write in the simulator, as the caller would do.
func (s *calSim) effective(target string, at time.Time) fy.Effective {
	p := fy.Of(at).Prev().Name()
	st := fy.Stored{
		State:         s.set["fy_state:"+target+":"+p],
		ActiveSince:   s.set["fy_active_since:"+target+":"+p],
		FinalDeadline: s.set["final_deadline:"+target+":"+p],
		RetiredAt:     s.set["fy_retired_at:"+target+":"+p],
	}
	e := fy.EffectivePrev(target, at, st, s.installed, s.cfg)
	s.apply(e.Init, false)
	return e
}

// qualifying reports a good previous-FY run of the FY started at or after ActiveSince (05 s6.7 step 3).
func (s *calSim) qualifying(target string, e fy.Effective) bool {
	for _, g := range s.goods[target+"|"+e.FY.Name()] {
		if !g.Before(e.ActiveSince) {
			return true
		}
	}
	return false
}

// assertAt checks the oracle at one instant for one target: the current FY, the next pass (activation),
// the previous pass (active windows), the order 0,1,2 and that no other FY appears.
func (s *calSim) assertAt(target string, at time.Time) (fy.Effective, []fy.Pass) {
	s.t.Helper()
	e := s.effective(target, at)
	passes, err := fy.ExpectedPasses(s.cfg, at, e)
	if err != nil {
		s.t.Fatalf("%s %s %s: ExpectedPasses: %v", s.sc.name, target, calStamp(at), err)
	}
	startYear := calStartYear(at)
	cur, prev, next := calFY(startYear), calFY(startYear-1), calFY(startYear+1)

	if got := fy.Of(at).Name(); got != cur {
		s.errorf("%s %s: current FY = %s, oracle %s", target, calStamp(at), got, cur)
	}
	if len(passes) == 0 || passes[0].FY != cur || passes[0].Order != fy.PassOrderCurrent {
		s.errorf("%s %s: first pass is not current order 0: %+v", target, calStamp(at), passes)
	}
	gotPrev, gotNext := false, false
	last := -1
	for _, p := range passes {
		if p.Order <= last {
			s.errorf("%s %s: pass order not increasing: %+v", target, calStamp(at), passes)
		}
		last = p.Order
		switch p.FY {
		case cur:
			if p.Order != fy.PassOrderCurrent {
				s.errorf("%s %s: current pass has order %d", target, calStamp(at), p.Order)
			}
		case prev:
			if p.Order != fy.PassOrderPrevious {
				s.errorf("%s %s: previous pass has order %d", target, calStamp(at), p.Order)
			}
			gotPrev = true
		case next:
			if p.Order != fy.PassOrderNext {
				s.errorf("%s %s: next pass has order %d", target, calStamp(at), p.Order)
			}
			gotNext = true
		default:
			s.errorf("%s %s: unexpected FY %q in pass set (cur %s, prev %s, next %s)", target, calStamp(at), p.FY, cur, prev, next)
		}
	}
	wantNext := calKey(at) >= calActivationKey(startYear, s.sc.overlap)
	if gotNext != wantNext {
		s.errorf("%s %s: next pass present = %v, oracle activation %s -> %v", target, calStamp(at), gotNext, calActivationKey(startYear, s.sc.overlap), wantNext)
	}
	wantPrev := calActive(s.sc.active, target, at)
	if gotPrev != wantPrev {
		s.errorf("%s %s: previous pass present = %v (state %q), oracle active = %v", target, calStamp(at), gotPrev, s.set["fy_state:"+target+":"+prev], wantPrev)
	}
	return e, passes
}

// night runs the nightly backup of target: the pass set is asserted, then the scripted outcome of the
// previous-FY pass is applied through OnGoodRun. A failed outcome changes nothing.
func (s *calSim) night(target string, at time.Time) {
	s.t.Helper()
	e, passes := s.assertAt(target, at)
	for _, p := range passes {
		if p.Order != fy.PassOrderPrevious || s.sc.good == nil || !s.sc.good(target, p.FY, at) {
			continue
		}
		k := target + "|" + p.FY
		s.goods[k] = append(s.goods[k], at)
		_, ch := fy.OnGoodRun(e, target, at, at, true)
		s.apply(ch.Writes, false)
		if ch.Retired {
			s.event(at, target, "retired "+p.FY)
			s.led.closeFinal(at, target, p.FY, ch.CloseFinal)
		}
	}
}

// maint runs the 06:00 maintenance of target: a scripted decision (extend or retire) replaces the
// daily deadline check at that instant; otherwise OnDeadline runs with the scenario clock.
func (s *calSim) maint(target string, at time.Time) {
	s.t.Helper()
	e := s.effective(target, at)
	fyName := e.FY.Name()
	k := target + "|" + fyName
	if d, ok := s.sc.decide[target+" "+calStamp(at)]; ok {
		switch d {
		case "extend":
			_, ch, err := fy.OnExtend(e, target, at)
			if err != nil {
				s.t.Fatalf("%s: OnExtend: %v", s.sc.name, err)
			}
			s.apply(ch.Writes, true)
			s.heldOpen[k] = false
			s.event(at, target, "extended "+fyName+" to "+finalDeadlineOf(ch.Writes))
			s.led.closeFinal(at, target, fyName, ch.CloseFinal)
		case "retire":
			_, ch, err := fy.OnRetire(e, target, at)
			if err != nil {
				s.t.Fatalf("%s: OnRetire: %v", s.sc.name, err)
			}
			s.apply(ch.Writes, false)
			if !ch.Retired {
				s.errorf("%s %s: OnRetire did not set Retired", target, calStamp(at))
			}
			s.event(at, target, "retired "+fyName+" (decision)")
			s.led.closeFinal(at, target, fyName, ch.CloseFinal)
		default:
			s.t.Fatalf("%s: unknown decision %q", s.sc.name, d)
		}
		return
	}
	clockOK := s.sc.clockOK == nil || s.sc.clockOK(at)
	_, ch := fy.OnDeadline(e, target, at, clockOK, s.qualifying(target, e))
	s.apply(ch.Writes, false)
	if ch.Held {
		if s.heldOpen[k] {
			s.errorf("%s %s: second Held for %s without an extend", target, calStamp(at), fyName)
		}
		s.heldOpen[k] = true
		s.event(at, target, "held "+fyName)
		s.led.raise(at, target, fyName)
	}
	if ch.Retired {
		s.event(at, target, "retired "+fyName)
		s.led.closeFinal(at, target, fyName, ch.CloseFinal)
	}
}

// finalDeadlineOf returns the final_deadline value written by a Change.
func finalDeadlineOf(ws []fy.Setting) string {
	for _, w := range ws {
		if strings.HasPrefix(w.Key, "final_deadline:") {
			return w.Value
		}
	}
	return "(none)"
}

const (
	calKindCheck = iota
	calKindNight
	calKindMaint
)

type calPoint struct {
	at     time.Time
	kind   int
	target string
}

// calSchedule returns the points of one IST day in time order.
func calSchedule(day time.Time) []calPoint {
	d := calDay(day)
	var pts []calPoint
	for _, hms := range calCheckTimes {
		pts = append(pts, calPoint{at: calAt(d + " " + hms), kind: calKindCheck})
	}
	for _, tg := range calTargets {
		pts = append(pts, calPoint{at: calAt(d + " " + calNightly[tg]), kind: calKindNight, target: tg})
		pts = append(pts, calPoint{at: calAt(d + " " + calMaint), kind: calKindMaint, target: tg})
	}
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].at.Before(pts[j].at) })
	return pts
}

// calRun runs the scenario over [start, end) and asserts the oracle everywhere, the expected log and the
// expected end settings.
func calRun(t *testing.T, sc calScenario) *calSim {
	t.Helper()
	s := &calSim{
		t:         t,
		sc:        sc,
		cfg:       calCfg(t, sc.overlap, sc.deadline),
		installed: calAt(sc.installed),
		set:       map[string]string{},
		goods:     map[string][]time.Time{},
		heldOpen:  map[string]bool{},
		led:       newCalLedger(),
	}
	start, end := calAt(sc.start), calAt(sc.end)
	first := time.Date(start.In(calIST).Year(), start.In(calIST).Month(), start.In(calIST).Day(), 0, 0, 0, 0, calIST)
	for day := first; day.Before(end); day = day.AddDate(0, 0, 1) {
		for _, p := range calSchedule(day) {
			if p.at.Before(start) || !p.at.Before(end) {
				continue
			}
			switch p.kind {
			case calKindCheck:
				for _, tg := range calTargets {
					s.assertAt(tg, p.at)
				}
			case calKindNight:
				s.night(p.target, p.at)
			case calKindMaint:
				s.maint(p.target, p.at)
			}
		}
	}

	got := append(append([]string(nil), s.log...), s.led.mails...)
	sort.Strings(got)
	exp := append([]string(nil), sc.want...)
	sort.Strings(exp)
	if strings.Join(got, "\n") != strings.Join(exp, "\n") {
		t.Errorf("%s: log mismatch\n got:\n  %s\n want:\n  %s", sc.name, strings.Join(got, "\n  "), strings.Join(exp, "\n  "))
	}
	for k, v := range sc.wantSet {
		if s.set[k] != v {
			t.Errorf("%s: setting %s = %q, want %q", sc.name, k, s.set[k], v)
		}
	}
	return s
}

// calGoodAlways is every previous-FY pass good (FY-301).
func calGoodAlways(string, string, time.Time) bool { return true }

// calGoodNever is every previous-FY pass failed (G1 FAILED or BLOCKED, or a transport failure, all count as not good).
func calGoodNever(string, string, time.Time) bool { return false }

// calGoodOnDay is good only for the previous FY fyName on the IST date day.
func calGoodOnDay(fyName, day string) calGoodFunc {
	return func(_, name string, at time.Time) bool { return name == fyName && calDay(at) == day }
}

// calGoodOnDeadline is good only on the 04-30 deadline day of the previous FY (FY-303).
func calGoodOnDeadline(_, fyName string, at time.Time) bool {
	y, _ := strconv.Atoi(fyName[2:4])
	return calDay(at) == fmt.Sprintf("%d-04-30", 2000+y+1)
}

// calHeldAt is the held transition and the RAISE mail of both targets for fyName at the instant at (YYYY-MM-DD HH:MM).
func calHeldAt(at, fyName string) []string {
	var out []string
	for _, tg := range calTargets {
		out = append(out, at+" "+tg+" held "+fyName, at+" "+tg+" mail RAISE "+fyName)
	}
	return out
}

// calDecideBoth sets the same maintenance decision for both targets at the instant at (YYYY-MM-DD HH:MM).
func calDecideBoth(at, decision string) map[string]string {
	return map[string]string{calCloud + " " + at: decision, calNAS + " " + at: decision}
}

// calAllGoodWant is the FY-301 expectation: the previous FY retires on the first nightly after April 1 00:00.
func calAllGoodWant(years []int) []string {
	var out []string
	for _, y := range years {
		out = append(out,
			fmt.Sprintf("%d-04-01 01:00 nas retired %s", y, calFY(y-1)),
			fmt.Sprintf("%d-04-01 18:00 cloud retired %s", y, calFY(y-1)))
	}
	return out
}

// calAllGoodScenario is the FY-301 and FY-310 family: every previous-FY pass is good.
func calAllGoodScenario(name, overlap, deadline string) calScenario {
	return calScenario{
		name:      name,
		overlap:   overlap,
		deadline:  deadline,
		installed: "2026-04-01 00:00",
		start:     "2027-01-01 00:00",
		end:       "2030-01-01 00:00",
		good:      calGoodAlways,
		active: append(calYearWins(calCloud, calYears, "04-01 00:00", "04-01 18:00"),
			calYearWins(calNAS, calYears, "04-01 00:00", "04-01 01:00")...),
		want: calAllGoodWant(calYears),
	}
}

// TestFY301_CalendarAllGood walks three years with every previous-FY pass good, for each overlap x deadline.
// The previous FY retires on the first nightly after April 1 00:00 (cloud 18:00, nas 01:00) and never Held.
func TestFY301_CalendarAllGood(t *testing.T) {
	for _, ov := range []string{"12-31", "10-01", "01-01", "03-31"} {
		for _, dl := range []string{"04-02", "04-30", "06-30"} {
			sc := calAllGoodScenario("FY-301 overlap "+ov+" deadline "+dl, ov, dl)
			t.Run(ov+"_"+dl, func(t *testing.T) { calRun(t, sc) })
		}
	}
}

// TestFY302_CalendarPrevAlwaysFails: every previous-FY pass fails. Held on 05-01 06:00 (not 04-30), no
// previous pass from then on, one Held per target per year.
func TestFY302_CalendarPrevAlwaysFails(t *testing.T) {
	sc := calScenario{
		name: "FY-302", overlap: "12-31", deadline: "04-30", installed: "2026-04-01 00:00",
		start: "2027-01-01 00:00", end: "2030-01-01 00:00", good: calGoodNever,
		active: append(calYearWins(calCloud, calYears, "04-01 00:00", "05-01 06:00"),
			calYearWins(calNAS, calYears, "04-01 00:00", "05-01 06:00")...),
	}
	for _, y := range calYears {
		sc.want = append(sc.want, calHeldAt(fmt.Sprintf("%d-05-01 06:00", y), calFY(y-1))...)
	}
	calRun(t, sc)
}

// TestFY303_CalendarGoodOnDeadlineDay: failures until 04-29, good on 04-30. Retired on 04-30, never Held.
func TestFY303_CalendarGoodOnDeadlineDay(t *testing.T) {
	sc := calScenario{
		name: "FY-303", overlap: "12-31", deadline: "04-30", installed: "2026-04-01 00:00",
		start: "2027-01-01 00:00", end: "2030-01-01 00:00", good: calGoodOnDeadline,
		active: append(calYearWins(calCloud, calYears, "04-01 00:00", "04-30 18:00"),
			calYearWins(calNAS, calYears, "04-01 00:00", "04-30 01:00")...),
	}
	for _, y := range calYears {
		sc.want = append(sc.want,
			fmt.Sprintf("%d-04-30 01:00 nas retired %s", y, calFY(y-1)),
			fmt.Sprintf("%d-04-30 18:00 cloud retired %s", y, calFY(y-1)))
	}
	calRun(t, sc)
}

// calExtendScenario is the FY-304/305 base: 2027 is held on 05-01 06:00 and extended on 05-03 06:00 (new
// deadline max(04-30, 05-03)+7 = 05-10). The caller adds the windows after the extend. 2028 and 2029 are
// failed and held as in FY-302.
func calExtendScenario(name string, goodFn calGoodFunc) calScenario {
	sc := calScenario{
		name: name, overlap: "12-31", deadline: "04-30", installed: "2026-04-01 00:00",
		start: "2027-01-01 00:00", end: "2030-01-01 00:00", good: goodFn,
		decide: calDecideBoth("2027-05-03 06:00", "extend"),
	}
	sc.active = append(sc.active,
		calWin{target: calCloud, from: calAt("2027-04-01 00:00"), to: calAt("2027-05-01 06:00")},
		calWin{target: calNAS, from: calAt("2027-04-01 00:00"), to: calAt("2027-05-01 06:00")})
	sc.active = append(sc.active, calYearWins(calCloud, []int{2028, 2029}, "04-01 00:00", "05-01 06:00")...)
	sc.active = append(sc.active, calYearWins(calNAS, []int{2028, 2029}, "04-01 00:00", "05-01 06:00")...)
	return sc
}

// TestFY304_CalendarExtendThenGood: held, extended on 05-03 (day +2 after the first held day 05-01), good 3
// days after the extend (05-06). Retired on the good run; one Held per target in 2027.
func TestFY304_CalendarExtendThenGood(t *testing.T) {
	sc := calExtendScenario("FY-304", calGoodOnDay("FY26-27", "2027-05-06"))
	sc.active = append(sc.active,
		calWin{target: calCloud, from: calAt("2027-05-03 06:00"), to: calAt("2027-05-06 18:00")},
		calWin{target: calNAS, from: calAt("2027-05-03 06:00"), to: calAt("2027-05-06 01:00")})
	sc.want = append(sc.want, calHeldAt("2027-05-01 06:00", "FY26-27")...)
	sc.want = append(sc.want,
		"2027-05-03 06:00 cloud extended FY26-27 to 2027-05-10",
		"2027-05-03 06:00 nas extended FY26-27 to 2027-05-10",
		"2027-05-06 01:00 nas retired FY26-27",
		"2027-05-06 18:00 cloud retired FY26-27")
	for _, y := range []int{2028, 2029} {
		sc.want = append(sc.want, calHeldAt(fmt.Sprintf("%d-05-01 06:00", y), calFY(y-1))...)
	}
	calRun(t, sc)
}

// TestFY305_CalendarExtendThenFailAgain: extended on 05-03 to 05-10, failed until 05-11 06:00, so a second
// Held on 05-11 after the extend closed the first incident.
func TestFY305_CalendarExtendThenFailAgain(t *testing.T) {
	sc := calExtendScenario("FY-305", calGoodNever)
	sc.active = append(sc.active,
		calWin{target: calCloud, from: calAt("2027-05-03 06:00"), to: calAt("2027-05-11 06:00")},
		calWin{target: calNAS, from: calAt("2027-05-03 06:00"), to: calAt("2027-05-11 06:00")})
	sc.want = append(sc.want, calHeldAt("2027-05-01 06:00", "FY26-27")...)
	sc.want = append(sc.want,
		"2027-05-03 06:00 cloud extended FY26-27 to 2027-05-10",
		"2027-05-03 06:00 nas extended FY26-27 to 2027-05-10")
	sc.want = append(sc.want, calHeldAt("2027-05-11 06:00", "FY26-27")...)
	for _, y := range []int{2028, 2029} {
		sc.want = append(sc.want, calHeldAt(fmt.Sprintf("%d-05-01 06:00", y), calFY(y-1))...)
	}
	calRun(t, sc)
}

// TestFY306_CalendarInstallMidYear: installed 2027-09-15. The previous FY (FY26-27) is never a pass; on
// 2028-04-01 FY27-28 becomes previous and is active (install floor not applied, default state written).
func TestFY306_CalendarInstallMidYear(t *testing.T) {
	sc := calScenario{
		name: "FY-306", overlap: "12-31", deadline: "04-30", installed: "2027-09-15 00:00",
		start: "2027-09-15 00:00", end: "2028-04-02 00:00", good: calGoodNever,
		active: append(calYearWins(calCloud, []int{2028}, "04-01 00:00", "04-02 00:00"),
			calYearWins(calNAS, []int{2028}, "04-01 00:00", "04-02 00:00")...),
		wantSet: map[string]string{
			"fy_state:cloud:FY26-27":        "retired",
			"fy_state:nas:FY26-27":          "retired",
			"fy_retired_at:cloud:FY26-27":   "2027-09-15T00:00:00+05:30",
			"fy_state:cloud:FY27-28":        "active",
			"fy_active_since:cloud:FY27-28": "2028-04-01T00:00:00+05:30",
			"final_deadline:cloud:FY27-28":  "2028-04-30",
			"fy_state:nas:FY27-28":          "active",
			"final_deadline:nas:FY27-28":    "2028-04-30",
		},
	}
	calRun(t, sc)
}

// TestFY307_CalendarInstallFloorBoundary: install on 2028-04-01 00:00:00 gives the install floor for
// FY27-28 (retired, Init written); install on 2028-03-31 23:59:59 gives an active FY27-28 on April 1.
func TestFY307_CalendarInstallFloorBoundary(t *testing.T) {
	first := calScenario{
		name: "FY-307 install 2028-04-01 00:00:00", overlap: "12-31", deadline: "04-30",
		installed: "2028-04-01 00:00:00", start: "2028-04-01 00:00", end: "2028-04-02 00:00", good: calGoodNever,
		wantSet: map[string]string{
			"fy_state:cloud:FY27-28":      "retired",
			"fy_retired_at:cloud:FY27-28": "2028-04-01T00:00:00+05:30",
			"fy_state:nas:FY27-28":        "retired",
			"fy_retired_at:nas:FY27-28":   "2028-04-01T00:00:00+05:30",
		},
	}
	calRun(t, first)

	second := calScenario{
		name: "FY-307 install 2028-03-31 23:59:59", overlap: "12-31", deadline: "04-30",
		installed: "2028-03-31 23:59:59", start: "2028-04-01 00:00", end: "2028-04-03 00:00", good: calGoodNever,
		active: append(calYearWins(calCloud, []int{2028}, "04-01 00:00", "04-03 00:00"),
			calYearWins(calNAS, []int{2028}, "04-01 00:00", "04-03 00:00")...),
		wantSet: map[string]string{
			"fy_state:cloud:FY27-28":        "active",
			"fy_active_since:cloud:FY27-28": "2028-04-01T00:00:00+05:30",
			"final_deadline:cloud:FY27-28":  "2028-04-30",
			"fy_state:nas:FY27-28":          "active",
		},
	}
	calRun(t, second)
}

// TestFY308_CalendarHeldDropsOutAtApril1: FY27-28 held on 2028-05-01; it never returns as a pass, and
// FY28-29 becomes the previous FY on 2029-04-01 and is active. Every year is failed and held.
func TestFY308_CalendarHeldDropsOutAtApril1(t *testing.T) {
	sc := calScenario{
		name: "FY-308", overlap: "12-31", deadline: "04-30", installed: "2026-04-01 00:00",
		start: "2027-01-01 00:00", end: "2030-01-01 00:00", good: calGoodNever,
		active: append(calYearWins(calCloud, calYears, "04-01 00:00", "05-01 06:00"),
			calYearWins(calNAS, calYears, "04-01 00:00", "05-01 06:00")...),
	}
	for _, y := range calYears {
		sc.want = append(sc.want, calHeldAt(fmt.Sprintf("%d-05-01 06:00", y), calFY(y-1))...)
	}
	calRun(t, sc)
}

// TestFY309_CalendarClockNotAllowed: maintenance with clockAllows false from 05-01 to 05-10 takes no deadline
// action; the first Held is on 05-11 06:00.
func TestFY309_CalendarClockNotAllowed(t *testing.T) {
	sc := calScenario{
		name: "FY-309", overlap: "12-31", deadline: "04-30", installed: "2026-04-01 00:00",
		start: "2027-01-01 00:00", end: "2030-01-01 00:00", good: calGoodNever,
		clockOK: func(at time.Time) bool {
			md := at.In(calIST).Format("01-02")
			return md < "05-01" || md > "05-10"
		},
		active: append(calYearWins(calCloud, calYears, "04-01 00:00", "05-11 06:00"),
			calYearWins(calNAS, calYears, "04-01 00:00", "05-11 06:00")...),
	}
	for _, y := range calYears {
		sc.want = append(sc.want, calHeldAt(fmt.Sprintf("%d-05-11 06:00", y), calFY(y-1))...)
	}
	calRun(t, sc)
}

// TestFY310_CalendarLeapYearOverlap: overlap 02-29 (out of config bounds, accepted by the package). The
// calendar run covers 2028, a leap year. The pure activation values are checked directly.
func TestFY310_CalendarLeapYearOverlap(t *testing.T) {
	sc := calAllGoodScenario("FY-310 overlap 02-29", "02-29", "04-30")
	calRun(t, sc)

	cfg := calCfg(t, "02-29", "04-30")
	ov := cfg.OverlapActivateOn
	if got := fy.ActivationTime(fy.FY{StartYear: 2027}, ov); !got.Equal(calAt("2028-02-29 00:00")) {
		t.Errorf("ActivationTime(FY27-28, 02-29) = %s, want 2028-02-29 00:00 IST", got.In(calIST))
	}
	if got := fy.ActivationTime(fy.FY{StartYear: 2026}, ov); !got.Equal(calAt("2027-03-01 00:00")) {
		t.Errorf("ActivationTime(FY26-27, 02-29) = %s, want 2027-03-01 00:00 IST (non-leap normalisation)", got.In(calIST))
	}
	// Next pass of FY26-27 appears at 2027-03-01 00:00 and not one second earlier.
	prevAt := calAt("2027-02-28 23:59:59")
	e := fy.EffectivePrev("cloud", prevAt, fy.Stored{}, calAt("2026-01-01 00:00"), cfg)
	before, err := fy.ExpectedPasses(cfg, prevAt, e)
	if err != nil {
		t.Fatalf("ExpectedPasses before activation: %v", err)
	}
	after, err := fy.ExpectedPasses(cfg, calAt("2027-03-01 00:00"), e)
	if err != nil {
		t.Fatalf("ExpectedPasses at activation: %v", err)
	}
	if len(before) != 2 || len(after) != 3 || after[2].FY != "FY27-28" {
		t.Errorf("next pass around 2027-03-01: before %+v, after %+v", before, after)
	}
}
