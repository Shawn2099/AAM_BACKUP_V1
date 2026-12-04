//go:build sim

package labdb

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/core/sched"
)

// The clock-seam check (audit fix F3, docs/reviews/2026-12-04_harness_honesty_audit.md). The program doubts
// its clock when wall time and running time disagree, and opens a clock episode when the clock is wrong. In
// a lane both follow the lab clock (H2); a doubt or an episode on a day the scenario leaves the clock and
// internet time alone means the harness's clock seam moved the program's time, and the day is no evidence.
// In stage 1 the program logged "clock doubted drift_s 46519" on such days and nothing read it.

// ClockLine is one clock record of the program's log: a doubt, or a check that paused backups or left an
// episode open. At is lab time; OK is false when the program time could not be put on the lab timeline.
type ClockLine struct {
	At   time.Time
	OK   bool
	Text string
}

// ClockLead is how much earlier than its nominal start an excused interval begins: the harness applies a
// scenario event's state change 10 s early (H7, aamsim eventLead), and the program may log at its next tick.
const ClockLead = 10*time.Second + sched.TickInterval

// ClockSeam returns one line per clock record in [from, to) outside every excused interval (the scenario's
// clock and internet-time spans and their recheck margin), each widened by ClockLead before its start.
func ClockSeam(lines []ClockLine, excused []Down, from, to time.Time) []string {
	var out []string
	for _, l := range lines {
		if !l.OK || l.At.Before(from) || !l.At.Before(to) {
			continue
		}
		ex := false
		for _, d := range excused {
			if !l.At.Before(d.From.Add(-ClockLead)) && l.At.Before(d.To) {
				ex = true
			}
		}
		if !ex {
			out = append(out, fmt.Sprintf("clock seam: the program logged %q at lab %s with no clock or internet-time event: the harness moved its clock", l.Text, buildinfo.TS(l.At)))
		}
	}
	return out
}

// ReadClockLines reads the clock records of the program's daily logs (logs\aam-*.jsonl) modified at or after
// since (real time), and puts their times on the lab timeline with toLab.
func ReadClockLines(logsDir string, since time.Time, toLab func(time.Time) (time.Time, bool)) ([]ClockLine, error) {
	files, err := filepath.Glob(filepath.Join(logsDir, "aam-*.jsonl"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []ClockLine
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil || fi.ModTime().Before(since) {
			continue
		}
		fh, err := os.Open(f)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		for sc.Scan() {
			if l, ok := clockLine(sc.Bytes(), toLab); ok {
				out = append(out, l)
			}
		}
		err = sc.Err()
		fh.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
	}
	return out, nil
}

// clockLine parses one log line and keeps it when it is a clock doubt, or a clock check that paused backups,
// left an episode open or raised the clock fault.
func clockLine(b []byte, toLab func(time.Time) (time.Time, bool)) (ClockLine, bool) {
	if !strings.Contains(string(b), `"`+applog.EvClock+`"`) {
		return ClockLine{}, false
	}
	var r struct {
		Time    string `json:"time"`
		Msg     string `json:"msg"`
		Event   string `json:"event"`
		Pause   bool   `json:"pause"`
		Open    bool   `json:"episode_open"`
		Code    string `json:"code"`
		DriftS  *int64 `json:"drift_s"`
		Verdict string `json:"verdict"`
	}
	if json.Unmarshal(b, &r) != nil || r.Event != applog.EvClock {
		return ClockLine{}, false
	}
	var text string
	switch {
	case r.Msg == "clock doubted":
		text = "clock doubted"
		if r.DriftS != nil {
			text += fmt.Sprintf(" drift_s %d", *r.DriftS)
		}
	case r.Msg == "clock" && (r.Pause || r.Open || r.Code != ""):
		text = fmt.Sprintf("clock pause %v episode_open %v %s %s", r.Pause, r.Open, r.Code, r.Verdict)
	default:
		return ClockLine{}, false
	}
	t, err := time.Parse("2006-01-02T15:04:05.000Z07:00", r.Time)
	if err != nil {
		return ClockLine{}, false
	}
	at, ok := toLab(t)
	return ClockLine{At: at, OK: ok, Text: strings.TrimSpace(text)}, true
}
