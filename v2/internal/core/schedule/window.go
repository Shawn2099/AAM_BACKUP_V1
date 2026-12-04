package schedule

import (
	"errors"
	"time"

	"aam/internal/buildinfo"
)

// ErrNoPasses is returned by PassShare when there is no pass left to share
// the remaining time between.
var ErrNoPasses = errors.New("schedule: passes left must be at least 1")

// NightWindow is the daily time window in which backups may run (P57).
// Times are Indian time. When the start is later in the day than the end
// (the default 23:00-06:00) the window crosses midnight. Start is inclusive,
// end is exclusive. A window whose start equals its end is empty.
type NightWindow struct {
	StartHour, StartMin int
	EndHour, EndMin     int
}

// DefaultWindow is the window of P57: 23:00 to 06:00.
func DefaultWindow() NightWindow {
	return NightWindow{StartHour: 23, EndHour: 6}
}

// Night names a night by the calendar date on which it started. The night
// of 4 May runs from 23:00 on 4 May to 06:00 on 5 May.
type Night struct {
	Year  int
	Month time.Month
	Day   int
}

// Ordinal is a day number that grows by one per calendar day, across month
// and year ends.
func (n Night) Ordinal() int {
	return int(time.Date(n.Year, n.Month, n.Day, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// Weekday is the weekday on which the night started ("Saturday night").
func (n Night) Weekday() time.Weekday {
	return time.Date(n.Year, n.Month, n.Day, 0, 0, 0, 0, time.UTC).Weekday()
}

func (w NightWindow) startMin() int { return w.StartHour*60 + w.StartMin }
func (w NightWindow) endMin() int   { return w.EndHour*60 + w.EndMin }
func (w NightWindow) crosses() bool { return w.startMin() > w.endMin() }

func minuteOfDay(t time.Time) int { return t.Hour()*60 + t.Minute() }

// InWindow reports whether now (any zone) lies inside the window in Indian
// time. Start is inclusive, end exclusive.
func InWindow(w NightWindow, now time.Time) bool {
	ist := now.In(buildinfo.IST())
	m := minuteOfDay(ist)
	s, e := w.startMin(), w.endMin()
	switch {
	case s == e:
		return false
	case s < e:
		return m >= s && m < e
	default:
		return m >= s || m < e
	}
}

// WindowEnd returns the end of the window that contains now. ok is false
// when now is outside the window.
func WindowEnd(w NightWindow, now time.Time) (end time.Time, ok bool) {
	if !InWindow(w, now) {
		return time.Time{}, false
	}
	ist := now.In(buildinfo.IST())
	day := 0
	if w.crosses() && minuteOfDay(ist) >= w.startMin() {
		day = 1
	}
	return time.Date(ist.Year(), ist.Month(), ist.Day()+day, w.EndHour, w.EndMin, 0, 0, buildinfo.IST()), true
}

// NextStart returns the first window start after now. It is meant for a now
// outside the window; inside the window it is the start of the next night.
func NextStart(w NightWindow, now time.Time) time.Time {
	ist := now.In(buildinfo.IST())
	day := 0
	if minuteOfDay(ist) >= w.startMin() {
		day = 1
	}
	return time.Date(ist.Year(), ist.Month(), ist.Day()+day, w.StartHour, w.StartMin, 0, 0, buildinfo.IST())
}

// NightOf returns the night now belongs to: the date on which that night
// started, so 02:00 on 5 May is the night of 4 May. Outside the window it
// is the night of the next window start.
func NightOf(w NightWindow, now time.Time) Night {
	ist := now.In(buildinfo.IST())
	var d time.Time
	if InWindow(w, now) {
		d = time.Date(ist.Year(), ist.Month(), ist.Day(), 0, 0, 0, 0, buildinfo.IST())
		if w.crosses() && minuteOfDay(ist) < w.endMin() {
			d = d.AddDate(0, 0, -1)
		}
	} else {
		d = NextStart(w, now)
	}
	return Night{Year: d.Year(), Month: d.Month(), Day: d.Day()}
}

// RunLimit is how long a run starting at now may last: the smaller of the
// budget and the time left to the window end (P73, P120). A run started
// outside the window (a manual run, P86) is limited by the budget alone.
// A result of zero or less means "do not start".
func RunLimit(w NightWindow, now time.Time, budget time.Duration) time.Duration {
	end, ok := WindowEnd(w, now)
	if !ok {
		return budget
	}
	if left := end.Sub(now); left < budget {
		return left
	}
	return budget
}

// RunDeadline is the time a run must end (P215): its budget counted from the run's actual start, never past the
// window's stop (06:00 by default) that follows ref. ref is the scheduled time of a scheduled or catch-up run (so a
// run that starts after that night's stop has no time left) and the start itself for a manual run.
func RunDeadline(w NightWindow, ref, start time.Time, budget time.Duration) time.Time {
	stop := NightStop(w, ref)
	if d := start.Add(budget); d.Before(stop) {
		return d
	}
	return stop
}

// NightStop is the window's stop (06:00 by default) that follows ref, the scheduled time of an occurrence.
func NightStop(w NightWindow, ref time.Time) time.Time {
	r := ref.In(buildinfo.IST())
	stop := time.Date(r.Year(), r.Month(), r.Day(), w.EndHour, w.EndMin, 0, 0, buildinfo.IST())
	if !stop.After(r) {
		stop = stop.AddDate(0, 0, 1)
	}
	return stop
}

// QueuedInTime reports whether an occurrence due at due was queued before its night's stop. A scheduled row
// queued after the stop was queued by a service that started late (the server was off, P223), not by one that
// was running at the due time; its budget miss is an off night (P225), not a night that ran out of time (P201).
func QueuedInTime(w NightWindow, due, enqueued time.Time) bool {
	return enqueued.Before(NightStop(w, due))
}

// PassShare is the time for the next pass: remaining divided by the passes
// still to run. Negative remaining gives zero. passesLeft below 1 is an error.
func PassShare(remaining time.Duration, passesLeft int) (time.Duration, error) {
	if passesLeft < 1 {
		return 0, ErrNoPasses
	}
	if remaining < 0 {
		return 0, nil
	}
	return remaining / time.Duration(passesLeft), nil
}

// PassLimit is the time limit of the pass about to start (FY-11, ARCHITECTURE s3, PLAN s3 step 4.2): the smaller
// of maxCap and the pass's share of the time left in the run's budget (PassShare), cut to whole seconds, so the
// first year cannot use the whole night. The documents give no minimum share; a share below the caller's
// "budget gone" threshold is the caller's to refuse. passesLeft counts this pass. maxCap <= 0 means no cap.
func PassLimit(maxCap, remaining time.Duration, passesLeft int) (time.Duration, error) {
	share, err := PassShare(remaining, passesLeft)
	if err != nil {
		return 0, err
	}
	share = share / time.Second * time.Second
	if maxCap > 0 && maxCap < share {
		return maxCap, nil
	}
	return share, nil
}

// PassOrder returns names rotated by the night's day number, so with two
// open years the order flips every night and neither is always last. It is
// deterministic from the date, one name is unchanged, and the input is not
// modified.
func PassOrder(names []string, night Night) []string {
	out := make([]string, len(names))
	n := len(names)
	if n == 0 {
		return out
	}
	k := ((night.Ordinal() % n) + n) % n
	for i := range names {
		out[i] = names[(i+k)%n]
	}
	return out
}
