//go:build sim

package judge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// MaxGap is the most runs in a row, with the destination up, that may end without a full match with the
// source (owner P230: a gap of up to 2 runs is acceptable when the weekly check heals it).
const MaxGap = 2

// Gap counts, for one target, the judged runs since the destination last matched the source in full. It
// lives in a file next to the judge ledger, so a resumed lane keeps it.
type Gap struct {
	// Nights is the number of judged runs since the last full match, not counting nights the scenario says
	// the destination was down (those are in DownNights).
	Nights     int `json:"nights"`
	DownNights int `json:"down_nights"`
	LastMatch  int `json:"last_match_day"`
	// LastDay and LastProblem make Observe idempotent: a night judged again (a resumed lane) is not counted twice.
	LastDay     int    `json:"last_day"`
	LastProblem string `json:"last_problem,omitempty"`
}

// NightInput is one judged night of one target.
type NightInput struct {
	Day int
	// FullMatch: the run ended well and the full judgment passed (main copy, deletions, nothing lost).
	FullMatch bool
	// DestDown: the scenario had this destination down during the night. The run is then expected not to
	// copy, and the night does not count towards MaxGap.
	DestDown bool
	// CheckNight: the weekly check runs on this night (it heals a destination that is up).
	CheckNight bool
}

// Observe records a night and returns the problem it shows, or "". Only nights with a judged run are given
// (a night with no run, such as the server being off, changes nothing).
//
//   - A full match sets the count to 0.
//   - Any other night adds 1 (or 1 to DownNights when the destination was down).
//   - The count above MaxGap is a failure, and so is a check night, with the destination up, that did not
//     end in a full match: the count must be 0 by the first check night after the destination returns.
func (g *Gap) Observe(in NightInput) string {
	if in.Day != 0 && in.Day == g.LastDay {
		return g.LastProblem
	}
	p := g.observe(in)
	g.LastDay, g.LastProblem = in.Day, p
	return p
}

func (g *Gap) observe(in NightInput) string {
	if in.FullMatch {
		g.Nights, g.DownNights, g.LastMatch = 0, 0, in.Day
		return ""
	}
	if in.DestDown {
		g.DownNights++
		return ""
	}
	g.Nights++
	switch {
	case g.Nights > MaxGap:
		return fmt.Sprintf("gap: %d judged runs in a row without a full match (the most allowed is %d; last full match: %s)", g.Nights, MaxGap, g.lastMatch())
	case in.CheckNight:
		return fmt.Sprintf("gap: the weekly check night did not end in a full match with the destination up (%d runs since the last full match: %s)", g.Nights, g.lastMatch())
	}
	return ""
}

func (g *Gap) lastMatch() string {
	if g.LastMatch == 0 {
		return "never"
	}
	return fmt.Sprintf("night %d", g.LastMatch)
}

// LoadGap reads a counter file; a missing file is a fresh counter.
func LoadGap(p string) (*Gap, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return &Gap{}, nil
	}
	if err != nil {
		return nil, err
	}
	var g Gap
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, fmt.Errorf("gap counter %s: %w", p, err)
	}
	return &g, nil
}

// Save writes the counter atomically.
func (g *Gap) Save(p string) error {
	b, err := json.MarshalIndent(g, "", " ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
