//go:build sim

package office

import (
	"container/heap"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/clock"
	"aam/internal/sim/journal"
	"aam/internal/sim/scenario"
)

// Stats counts what the staff did.
type Stats struct {
	Added, Changed, Renamed, Moved, Deleted, Folders  int
	OpenedDocs, LeftOpen, TallyNights, Locked, Denied int
	Mistakes, Special, Errors                         int
}

// Actor is the office actor.
type Actor struct {
	root *Root
	jw   *journal.Writer
	clk  clock.Clock
	sc   *scenario.Scenario
	data scenario.ResolvedData
	seed int64
	rng  *rand.Rand
	log  io.Writer
	who  string

	files   []string
	fidx    map[string]int
	sizes   map[string]int64
	clients []string
	years   []string
	busy    map[string]string

	sessions map[string]*session
	held     map[string]*heldItem // handle id -> holder
	denied   map[string]*deniedItem
	hid      int
	tally    *tallyState
	special  map[string]bool // paths the staff model does not pick for ordinary work
	badNames []string        // names ending in a dot or a space made by bad_name, until bad_name_fix

	// calendar
	hoursStart, hoursEnd, lunchStart, lunchEnd, lateUntil int
	workdays                                              map[time.Weekday]bool
	holidays, lateDates                                   map[string]bool
	extraLate                                             map[string]lateNight
	forcedTally                                           map[string]string

	q       evQueue
	qseq    int64
	started bool
	batch   bool
	fatal   error
	stop    func() bool

	Stats Stats
}

type lateNight struct{ until, staff int }

type session struct {
	doc, lock string
	h         *heldItem
	overnight bool
}

type heldItem struct {
	id, rel, kind string
	h             *holder
}

type deniedItem struct {
	id, rel string
	dir     bool
}

type tallyState struct {
	items     []*heldItem
	overnight bool
}

// New makes an actor for a root and lane. The model starts empty: call Seed for a new root, or Resume
// to continue from the journal of an earlier run.
func New(root *Root, jw *journal.Writer, clk clock.Clock, sc *scenario.Scenario, log io.Writer) (*Actor, error) {
	data, err := sc.Profile()
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = io.Discard
	}
	a := &Actor{
		root: root, jw: jw, clk: clk, sc: sc, data: data, seed: sc.Lane.Seed, log: log, who: "office",
		fidx: map[string]int{}, sizes: map[string]int64{}, busy: map[string]string{},
		sessions: map[string]*session{}, held: map[string]*heldItem{}, denied: map[string]*deniedItem{},
		special: map[string]bool{}, holidays: map[string]bool{}, lateDates: map[string]bool{},
		extraLate: map[string]lateNight{}, forcedTally: map[string]string{}, workdays: map[time.Weekday]bool{},
	}
	a.rng = rand.New(rand.NewPCG(uint64(a.seed), 1)) // reseeded by the first Run from its start time
	st := sc.Staff
	a.hoursStart, a.hoursEnd = hhmm(st.Hours.Start, 9*60+30), hhmm(st.Hours.End, 18*60+30)
	a.lunchStart, a.lunchEnd = hhmm(st.Lunch.Start, 13*60), hhmm(st.Lunch.End, 14*60)
	a.lateUntil = hhmm(st.LateUntil, 60)
	if len(st.WorkDays) == 0 {
		for d := time.Monday; d <= time.Saturday; d++ {
			a.workdays[d] = true
		}
	}
	for _, d := range st.WorkDays {
		wd, _ := scenario.Weekday(d)
		a.workdays[wd] = true
	}
	for _, h := range st.Holidays {
		a.holidays[h] = true
	}
	for _, d := range st.LateNights {
		a.lateDates[d] = true
	}
	return a, nil
}

func hhmm(s string, def int) int {
	if s == "" {
		return def
	}
	v, err := scenario.ParseHHMM(s)
	if err != nil {
		return def
	}
	return v
}

func (a *Actor) logf(format string, args ...any) {
	fmt.Fprintf(a.log, "%s %s\n", buildinfo.TS(a.clk.Now()), fmt.Sprintf(format, args...))
}

// SetStop sets a function polled between actions; when it returns true, Run returns early.
func (a *Actor) SetStop(f func() bool) { a.stop = f }

// ---------- calendar ----------

func ist(t time.Time) time.Time { return t.In(buildinfo.IST()) }

func dateKey(t time.Time) string { return ist(t).Format("2006-01-02") }

func midnight(t time.Time) time.Time {
	l := ist(t)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, buildinfo.IST())
}

func atMinutes(day time.Time, mins int) time.Time {
	return midnight(day).Add(time.Duration(mins) * time.Minute)
}

func (a *Actor) isWorkday(day time.Time) bool {
	return a.workdays[ist(day).Weekday()] && !a.holidays[dateKey(day)]
}

// deadlines of the Indian year (HARNESS.md section 3): the week before each is a late week.
var deadlines = [][2]int{{4, 15}, {7, 31}, {9, 30}, {10, 31}}

func (a *Actor) isLate(day time.Time, staff int) (bool, int) {
	k := dateKey(day)
	if ln, ok := a.extraLate[k]; ok && staff < ln.staff {
		return true, ln.until
	}
	late := a.lateDates[k]
	if !late && a.lateDates["deadlines"] {
		d := ist(day)
		for _, dl := range deadlines {
			end := time.Date(d.Year(), time.Month(dl[0]), dl[1], 0, 0, 0, 0, buildinfo.IST())
			if !d.After(end) && d.After(end.AddDate(0, 0, -7)) {
				late = true
			}
		}
	}
	n := a.sc.Staff.LateStaff
	if n == 0 {
		n = (a.sc.Staff.Count + 1) / 2
	}
	return late && staff < n, a.lateUntil
}

// rate returns the share (0..1) of the full action rate staff member i works at time t.
func (a *Actor) rate(i int, t time.Time) float64 {
	l := ist(t)
	mins := l.Hour()*60 + l.Minute()
	day := midnight(t)
	if mins < a.hoursStart {
		if late, until := a.isLate(day.AddDate(0, 0, -1), i); late && until < a.hoursStart && mins < until {
			return 1
		}
	}
	in := mins >= a.hoursStart && mins < a.hoursEnd
	if !a.isWorkday(day) {
		if in {
			return 0.02
		}
		return 0
	}
	if in {
		if mins >= a.lunchStart && mins < a.lunchEnd {
			return 0.3
		}
		return 1
	}
	if mins >= a.hoursEnd {
		if late, _ := a.isLate(day, i); late {
			return 1
		}
	}
	return 0
}

// nextWorkMorning returns the start of the next working day after t (the same day if t is before it).
func (a *Actor) nextWorkMorning(t time.Time) time.Time {
	d := midnight(t)
	if !(a.isWorkday(d) && t.Before(atMinutes(d, a.hoursStart))) {
		d = d.AddDate(0, 0, 1)
	}
	for i := 0; i < 14 && !a.isWorkday(d); i++ {
		d = d.AddDate(0, 0, 1)
	}
	return atMinutes(d, a.hoursStart)
}

func (a *Actor) laneDay(t time.Time) int {
	start, err := a.sc.StartDate()
	if err != nil {
		return 0
	}
	return int(math.Floor(midnight(t).Sub(start).Hours()/24+0.5)) + 1
}

// curYear returns the year folder staff use for new work at t.
func (a *Actor) curYear(t time.Time) string {
	if y := a.yearFolder(scenario.FYStart(t)); y != "" {
		return y
	}
	if len(a.years) == 0 {
		return scenario.FYName(scenario.FYStart(t))
	}
	return a.years[len(a.years)-1]
}

func (a *Actor) prevYear(t time.Time) string {
	return a.yearFolder(scenario.FYStart(t) - 1)
}

// nextYear is the next year's folder from 1 January (P181: the program makes it then), "" before.
func (a *Actor) nextYear(t time.Time) string {
	if t.In(buildinfo.IST()).Month() > time.March {
		return ""
	}
	return a.yearFolder(scenario.FYStart(t) + 1)
}

// yearFolder returns the known year folder of the FY starting in April of start: the exactly named one
// ("FY27-28") first, else one in another style ("FY 27-28", P182), else "".
func (a *Actor) yearFolder(start int) string {
	want := scenario.FYName(start)
	other := ""
	for _, y := range a.years {
		if y == want {
			return y
		}
		if other == "" && scenario.YearStartOf(y) == start && a.onlyOfItsYear(start) {
			other = y
		}
	}
	return other
}

// onlyOfItsYear: a second folder of the same year that staff made by mistake (P192) is not worked in.
func (a *Actor) onlyOfItsYear(start int) bool {
	n := 0
	for _, x := range a.years {
		if scenario.YearStartOf(x) == start {
			n++
		}
	}
	return n == 1
}

// inWorkYears is pickFile's filter for ordinary staff work at t: the current year's folder, and from
// January to March the next one too (CONTEXT.md). Closed and finished years are not worked in: staff do
// not use the old year's folder after 1 April (P111), and years closed before the lane are not touched.
func (a *Actor) inWorkYears(t time.Time) func(string) bool {
	cur, next := a.curYear(t), a.nextYear(t)
	return func(f string) bool {
		top := topDir(f)
		return top == cur || (next != "" && top == next)
	}
}

// discoverYears adds the year folders that appeared at the source root since the last look (the program
// makes the next year's folder on 1 January, P181, P182), so staff work in them as in an office.
func (a *Actor) discoverYears() {
	ents, err := os.ReadDir(a.root.Dir())
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() && scenario.LooksLikeYear(e.Name()) && !a.isYear(e.Name()) {
			a.years = append(a.years, e.Name())
			sort.Strings(a.years)
			a.note("year folder found at the source root: " + e.Name())
		}
	}
}

func (a *Actor) isYear(name string) bool {
	for _, y := range a.years {
		if y == name {
			return true
		}
	}
	return false
}

// ---------- event queue ----------

type ev struct {
	t    time.Time
	seq  int64
	name string
	fn   func(t time.Time) error
}

type evQueue []*ev

func (q evQueue) Len() int { return len(q) }
func (q evQueue) Less(i, j int) bool {
	if !q[i].t.Equal(q[j].t) {
		return q[i].t.Before(q[j].t)
	}
	return q[i].seq < q[j].seq
}
func (q evQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *evQueue) Push(x any)   { *q = append(*q, x.(*ev)) }
func (q *evQueue) Pop() any {
	old := *q
	n := len(old)
	x := old[n-1]
	*q = old[:n-1]
	return x
}

func (a *Actor) at(t time.Time, name string, fn func(t time.Time) error) {
	a.qseq++
	heap.Push(&a.q, &ev{t: t, seq: a.qseq, name: name, fn: fn})
}

// ---------- running ----------

// Run carries out the office's life from `from` (first call only) until `to` (lab times), waiting on the
// clock between actions. Holders, open documents and denies that are still due to continue after `to`
// stay in place; a later Run continues them. Call Close to release everything.
func (a *Actor) Run(from, to time.Time) error {
	if a.fatal != nil {
		return a.fatal
	}
	if !a.started {
		a.started = true
		a.rng = rand.New(rand.NewPCG(uint64(a.seed), uint64(from.Unix())))
		a.note(fmt.Sprintf("office actor starts at %s, seed %d, %d files", buildinfo.TS(from), a.seed, len(a.files)))
		for i := 0; i < a.sc.Staff.Count; i++ {
			a.scheduleArrival(i, from)
		}
		a.scheduleDay(midnight(from), from)
	}
	for a.q.Len() > 0 {
		if a.stop != nil && a.stop() {
			return nil
		}
		next := a.q[0]
		if !next.t.Before(to) {
			break
		}
		heap.Pop(&a.q)
		a.clk.SleepUntil(next.t)
		if err := next.fn(next.t); err != nil {
			a.fatal = err
			return fmt.Errorf("%s: %w", next.name, err)
		}
		if a.fatal != nil {
			return a.fatal
		}
	}
	a.clk.SleepUntil(to)
	return a.jw.Sync()
}

func (a *Actor) scheduleArrival(i int, after time.Time) {
	perHour := a.sc.Staff.ActionsPerHour
	if perHour <= 0 {
		return
	}
	t := after
	// Thinning: candidates at the full rate, kept with the share of the rate at that time.
	for n := 0; n < 100000; n++ {
		gap := a.rng.ExpFloat64() / perHour
		t = t.Add(time.Duration(gap * float64(time.Hour)))
		if a.rng.Float64() < a.rate(i, t) {
			a.at(t, fmt.Sprintf("staff%d", i+1), func(t time.Time) error {
				a.who = fmt.Sprintf("staff%d", i+1)
				defer func() { a.who = "office" }()
				err := a.doAction(i, t)
				a.scheduleArrival(i, t)
				return err
			})
			return
		}
	}
}

// scheduleDay plans the fixed parts of a day (from `from` on) and the next day's start.
func (a *Actor) scheduleDay(day, from time.Time) {
	next := day.AddDate(0, 0, 1)
	a.at(next, "day", func(t time.Time) error {
		a.scheduleDay(next, t)
		return nil
	})
	key := dateKey(day)
	a.note(fmt.Sprintf("day %s (lane day %d)", key, a.laneDay(day)))
	a.discoverYears()

	// Dated scenario events for the office.
	n := a.laneDay(day)
	for _, e := range a.sc.Events {
		if e.Actor != "office" {
			continue
		}
		first, last, err := a.sc.EventDays(e.Day, e.Days)
		if err != nil || n < first || n > last {
			continue
		}
		mins := hhmm(e.At, 11*60)
		t := atMinutes(day, mins)
		if t.Before(from) {
			continue
		}
		e := e
		a.at(t, "event "+e.Event, func(t time.Time) error { return a.officeEvent(e, first, last, n, t) })
	}

	if !a.isWorkday(day) {
		return
	}
	if a.sc.Data.Tally {
		t := atMinutes(day, 10*60).Add(time.Duration(a.rng.IntN(30)) * time.Minute)
		if !t.Before(from) {
			a.at(t, "tally open", a.tallyOpen)
		}
	}
	for i, l := range a.sc.Data.LargeDaily {
		mins := hhmm(l.ChangeAtHHMM, -1)
		if mins < 0 {
			mins = a.hoursStart + 30 + a.rng.IntN(max(1, a.hoursEnd-a.hoursStart-60))
		}
		t := atMinutes(day, mins)
		if t.Before(from) {
			continue
		}
		i := i
		a.at(t, "large daily", func(t time.Time) error { return a.largeDaily(i, t) })
	}
	_ = key
}

// Close ends every open document, releases every handle and removes every deny ACL, journaling each.
// It is safe to call more than once.
func (a *Actor) Close() error {
	var errs []error
	docs := make([]string, 0, len(a.sessions))
	for d := range a.sessions {
		docs = append(docs, d)
	}
	sort.Strings(docs)
	for _, d := range docs {
		if err := a.closeDoc(d); err != nil {
			errs = append(errs, err)
		}
	}
	if a.tally != nil {
		a.tallyClose(a.clk.Now())
	}
	ids := make([]string, 0, len(a.held))
	for id := range a.held {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		a.release(a.held[id])
	}
	ids = ids[:0]
	for id := range a.denied {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if err := a.allow(a.denied[id]); err != nil {
			errs = append(errs, err)
		}
	}
	errs = append(errs, a.jw.Sync())
	return errors.Join(errs...)
}

// Files returns the files the staff model knows, sorted (for tests and reports).
func (a *Actor) Files() []string {
	out := append([]string(nil), a.files...)
	sort.Strings(out)
	return out
}

// ---------- holders and denies ----------

func (a *Actor) hold(rel, kind string) (*heldItem, error) {
	p, err := a.abs(rel)
	if err != nil {
		return nil, err
	}
	a.hid++
	id := fmt.Sprintf("h%d", a.hid)
	// The lock is journaled before it is taken, and the release after it is gone, so the journal's
	// interval always covers the real one.
	if _, err := a.jw.AppendSync(journal.Rec{Op: journal.OpLock, T: a.clk.Now(), Path: rel, Kind: kind, Handle: id, Actor: a.who}); err != nil {
		return nil, err
	}
	h, herr := openHolder(p, kind)
	if herr != nil {
		_, _ = a.jw.AppendSync(journal.Rec{Op: journal.OpUnlock, T: a.clk.Now(), Path: rel, Handle: id, Err: herr.Error(), Actor: a.who})
		a.Stats.Errors++
		a.logf("hold failed: %v", herr)
		return nil, nil
	}
	it := &heldItem{id: id, rel: rel, kind: kind, h: h}
	a.held[id] = it
	a.busy[rel] = "held"
	a.Stats.Locked++
	return it, nil
}

func (a *Actor) release(it *heldItem) {
	if it == nil {
		return
	}
	if _, ok := a.held[it.id]; !ok {
		return
	}
	err := it.h.close()
	r := journal.Rec{Op: journal.OpUnlock, T: a.clk.Now(), Path: it.rel, Handle: it.id, Actor: a.who}
	if err != nil {
		r.Err = err.Error()
	}
	_, _ = a.jw.AppendSync(r)
	delete(a.held, it.id)
	delete(a.busy, it.rel)
}

func (a *Actor) deny(rel string, dir bool) (*deniedItem, error) {
	p, err := a.abs(rel)
	if err != nil {
		return nil, err
	}
	a.hid++
	id := fmt.Sprintf("d%d", a.hid)
	if _, err := a.jw.AppendSync(journal.Rec{Op: journal.OpDeny, T: a.clk.Now(), Path: rel, Dir: dir, Handle: id, Actor: a.who}); err != nil {
		return nil, err
	}
	it := &deniedItem{id: id, rel: rel, dir: dir}
	a.denied[id] = it
	a.busy[rel] = "denied"
	if derr := denyRead(p, dir); derr != nil {
		a.Stats.Errors++
		a.logf("deny failed: %v", derr)
		_ = a.allow(it) // try to undo whatever part was applied
		return nil, nil
	}
	a.Stats.Denied++
	return it, nil
}

func (a *Actor) allow(it *deniedItem) error {
	if it == nil {
		return nil
	}
	if _, ok := a.denied[it.id]; !ok {
		return nil
	}
	p, err := a.root.Abs(it.rel)
	if err != nil {
		return err
	}
	if aerr := allowRead(p); aerr != nil {
		return fmt.Errorf("restoring access to %s: %w", it.rel, aerr)
	}
	_, _ = a.jw.AppendSync(journal.Rec{Op: journal.OpAllow, T: a.clk.Now(), Path: it.rel, Dir: it.dir, Handle: it.id, Actor: a.who})
	delete(a.denied, it.id)
	delete(a.busy, it.rel)
	return nil
}

// ---------- picking ----------

// pickFile picks an ordinary document no one is using, inside a year folder.
func (a *Actor) pickFile(ok func(string) bool) string {
	if len(a.files) == 0 {
		return ""
	}
	for try := 0; try < 60; try++ {
		f := a.files[a.rng.IntN(len(a.files))]
		if a.special[f] || a.busyAt(f) || isExcludedName(path.Base(f)) || !a.isYear(topDir(f)) {
			continue
		}
		if ok != nil && !ok(f) {
			continue
		}
		return f
	}
	return ""
}

// pickOpenFile is pickFile limited to the lane's open years (Scenario.OpenYear, the judge's ClosedBefore
// rule): a dated event aimed at a random file must hit a year the program backs up, or it shows nothing
// (L00d: deny_file landed in the closed FY25-26).
func (a *Actor) pickOpenFile(ok func(string) bool) string {
	return a.pickFile(func(f string) bool {
		return a.sc.OpenYear(topDir(f)) && (ok == nil || ok(f))
	})
}

// pickEventFile picks the random file of a dated event: from the event's "year" (a year folder name, or
// its FY by YearStartOf) when given, else from the years staff work in at t (L20: an event after 1 April
// must not land in the finished old year unless the scenario says so).
func (a *Actor) pickEventFile(e scenario.Event, t time.Time, ok func(string) bool) string {
	in := a.inWorkYears(t)
	if y := a.yearParam(e); y != "" {
		in = func(f string) bool { return topDir(f) == y }
	}
	return a.pickOpenFile(func(f string) bool { return in(f) && (ok == nil || ok(f)) })
}

// yearParam resolves an event's "year" parameter to a known year folder ("" when not given or unknown).
func (a *Actor) yearParam(e scenario.Event) string {
	y := e.ParamString("year", "")
	if y == "" || a.isYear(y) {
		return y
	}
	if s := scenario.YearStartOf(y); s != 0 {
		return a.yearFolder(s)
	}
	return ""
}

func topDir(rel string) string {
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return ""
}

// pickClient picks a client folder in year y that no one is using.
func (a *Actor) pickClient(y string) string {
	var cand []string
	for _, c := range a.clients {
		if strings.HasPrefix(c, y+"/") && !a.busyAt(c) {
			cand = append(cand, c)
		}
	}
	if len(cand) == 0 {
		return ""
	}
	return cand[a.rng.IntN(len(cand))]
}

func (a *Actor) fileSize() int64 {
	lo, hi := a.data.MinFileSize, a.data.MaxFileSize
	if hi <= lo {
		return lo
	}
	return lo + a.rng.Int64N(hi-lo+1)
}

func (a *Actor) fileKind() string {
	mix := a.sc.Data.Mix
	if len(mix) == 0 {
		return pickWeighted(a.rng, []string{"pdf", "xlsx", "docx", "jpg", "xml", "txt"}, []float64{35, 20, 20, 15, 5, 5})
	}
	kinds := make([]string, len(mix))
	ws := make([]float64, len(mix))
	for i, m := range mix {
		kinds[i], ws[i] = m.Kind, m.Weight
	}
	return pickWeighted(a.rng, kinds, ws)
}

// freeName returns dir/name, or a numbered variant if that path is taken in the model.
func (a *Actor) freeName(dir, name string) string {
	p := dir + "/" + name
	if _, ok := a.fidx[p]; !ok {
		return p
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		p = fmt.Sprintf("%s/%s (%d)%s", dir, stem, i, ext)
		if _, ok := a.fidx[p]; !ok {
			return p
		}
	}
}

func (a *Actor) newContent(rel string, size int64) []byte {
	return genBytes(a.seed, fmt.Sprintf("%s#%d", rel, a.rng.Uint64()), size)
}
