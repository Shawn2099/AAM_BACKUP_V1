//go:build sim

package trace

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Check names (SIMULATION.md section 3.2; only the parts that need no product knowledge).
const (
	CheckSeq     = "seq_order"  // seq rises within one process start
	CheckReasons = "reasons"    // every non-ok end carries a reason; outcomes are known
	CheckPairs   = "pairs"      // every end has its start
	CheckOrder   = "order"      // steps appear in the order of section 3.1; none missing before a step reached
	CheckRerun   = "rerun_once" // one rerun at most per pass
	CheckFormat  = "format"     // fields present and known
)

// Finding is one breach.
type Finding struct {
	Check string `json:"check"`
	Where string `json:"where"` // file:line or boot/run
	Text  string `json:"text"`
}

func (f Finding) String() string { return fmt.Sprintf("[%s] %s: %s", f.Check, f.Where, f.Text) }

func where(r Rec) string {
	if r.File == "" {
		return fmt.Sprintf("boot %s seq %d", r.Boot, r.Seq)
	}
	return fmt.Sprintf("%s:%d", filepath.Base(r.File), r.Line)
}

// Check runs every product-independent check over the records (as read, in file and line order).
func Check(recs []Rec) []Finding {
	var out []Finding
	out = append(out, CheckFormatRecs(recs)...)
	out = append(out, CheckSeqOrder(recs)...)
	out = append(out, CheckReasonsRecs(recs)...)
	out = append(out, CheckPairsRecs(recs)...)
	out = append(out, CheckOrderRecs(recs)...)
	out = append(out, CheckRerunRecs(recs)...)
	return out
}

// CheckFormatRecs: step and edge known, boot set, ts set.
func CheckFormatRecs(recs []Rec) []Finding {
	var out []Finding
	for _, r := range recs {
		var bad []string
		if Index(r.Step) < 0 {
			bad = append(bad, fmt.Sprintf("unknown step %q", r.Step))
		}
		if r.Edge != Start && r.Edge != End {
			bad = append(bad, fmt.Sprintf("edge %q", r.Edge))
		}
		if r.Boot == "" {
			bad = append(bad, "no boot")
		}
		if r.TS.IsZero() {
			bad = append(bad, "no ts")
		}
		if r.Edge == Start && r.Outcome != "" {
			bad = append(bad, "outcome on a start record")
		}
		if len(bad) > 0 {
			out = append(out, Finding{CheckFormat, where(r), strings.Join(bad, "; ")})
		}
	}
	return out
}

// CheckSeqOrder: within one file, the records of one boot have strictly rising seq in line order; and
// one boot never uses a seq twice, across files (a clock jump back can put later records of a boot in an
// earlier day's file, so file-name order is not used across files).
func CheckSeqOrder(recs []Rec) []Finding {
	var out []Finding
	type fb struct{ file, boot string }
	last := map[fb]Rec{}
	seen := map[string]map[int64]Rec{}
	for _, r := range recs {
		k := fb{r.File, r.Boot}
		if p, ok := last[k]; ok && r.Seq <= p.Seq {
			out = append(out, Finding{CheckSeq, where(r), fmt.Sprintf("seq %d after seq %d of the same boot (%s)", r.Seq, p.Seq, where(p))})
		}
		last[k] = r
		if seen[r.Boot] == nil {
			seen[r.Boot] = map[int64]Rec{}
		}
		if p, ok := seen[r.Boot][r.Seq]; ok && (p.File != r.File || p.Line != r.Line) {
			out = append(out, Finding{CheckSeq, where(r), fmt.Sprintf("seq %d used twice in boot %s (also %s)", r.Seq, r.Boot, where(p))})
		}
		seen[r.Boot][r.Seq] = r
	}
	return out
}

// CheckReasonsRecs: every end record has a known outcome, and every outcome other than ok has a reason.
func CheckReasonsRecs(recs []Rec) []Finding {
	var out []Finding
	for _, r := range recs {
		if r.Edge != End {
			continue
		}
		if !Outcomes[r.Outcome] {
			out = append(out, Finding{CheckReasons, where(r), fmt.Sprintf("%s end with outcome %q", r.Step, r.Outcome)})
			continue
		}
		if r.Outcome != "ok" && strings.TrimSpace(r.Reason) == "" {
			out = append(out, Finding{CheckReasons, where(r), fmt.Sprintf("%s ended %s without a reason", r.Step, r.Outcome)})
		}
	}
	return out
}

// groupKey groups the records of one night's run: the occurrence when given, else the run row.
func groupKey(r Rec) string {
	switch {
	case strings.HasPrefix(r.Step, "W"):
		return "watchdog"
	case r.Step == "S0":
		return "tick"
	case r.Occ != "":
		return "occ " + r.Occ
	case r.Run != 0:
		return fmt.Sprintf("run %d", r.Run)
	}
	return "none"
}

func bySeq(recs []Rec) map[string][]Rec {
	g := map[string][]Rec{}
	for _, r := range recs {
		k := r.Boot + "|" + groupKey(r)
		g[k] = append(g[k], r)
	}
	for _, v := range g {
		sort.SliceStable(v, func(i, j int) bool { return v[i].Seq < v[j].Seq })
	}
	return g
}

func sortedKeys(m map[string][]Rec) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}

// CheckPairsRecs: every end follows a start of the same step in the same group and boot, and no start is
// left open by a later start of the same step (a cut-off process may leave its last start open; that is
// not a breach, the next boot shows it).
func CheckPairsRecs(recs []Rec) []Finding {
	var out []Finding
	g := bySeq(recs)
	for _, k := range sortedKeys(g) {
		open := map[string]int{}
		for _, r := range g[k] {
			sk := r.Step + "|" + r.FY + "|" + r.Target
			switch r.Edge {
			case Start:
				open[sk]++
			case End:
				if open[sk] == 0 {
					out = append(out, Finding{CheckPairs, where(r), fmt.Sprintf("%s end without its start", r.Step)})
					continue
				}
				open[sk]--
			}
		}
	}
	return out
}

// StartupOcc is the occ of the product's start-up snapshot cleanup (S3 start and end, no run before it).
const StartupOcc = "startup"

// main chain steps whose presence is checked before a later step is reached.
var chain = []string{"S1", "S2", "S3", "S4", "S5", "S6"}

// CheckOrderRecs checks, per boot and per run group, that step starts follow section 3.1:
//
//   - the index of each start is not lower than the one before, except that a new pass may begin again at
//     S6 or S7 after S7 to S7f (one pass per year folder), and S7e repeats (full check, repair, second check);
//   - when a later step is reached, every step of S1..S6 before it has appeared, unless an earlier end
//     stopped the flow (outcome skip, block, fail or stop);
//   - watchdog steps W1..W4 keep their order within a boot;
//   - S1 starts again for the same occurrence only for a new run of it: after an S2 that paused the run on the
//     clock (outcome block, a PauseReasons reason; the new S1's row among data.rows_waiting), or for a transport
//     retry row named by an earlier S10 (data.rows[].retry_row). The order is then checked again from S1.
func CheckOrderRecs(recs []Rec) []Finding {
	var out []Finding
	g := bySeq(recs)
	for _, k := range sortedKeys(g) {
		var prev *Rec
		seen := map[string]bool{}
		stopped := false
		var pause *resume           // the last S2 of this group paused the run
		retries := map[int64]bool{} // transport retry rows named by an S10 of this group
		for i := range g[k] {
			r := g[k][i]
			if r.Edge == End {
				if r.Outcome != "" && r.Outcome != "ok" {
					stopped = true
				}
				if p := pausedBy(r); p != nil {
					pause = p
				}
				for _, id := range retryRows(r) {
					retries[id] = true
				}
				continue
			}
			if r.Step == "S0" {
				continue
			}
			// A second S1 of one occurrence is a new run of it: a run paused by the clock and picked again, or a
			// transport retry row run on its own. The step order then starts again; any other repeat is a breach.
			if r.Step == "S1" && seen["S1"] {
				switch {
				case pause != nil && pause.covers(r.Run):
				case r.Run != 0 && retries[r.Run]:
					delete(retries, r.Run)
				default:
					out = append(out, Finding{CheckOrder, where(r), "S1 started again for the same occurrence without a clock pause or a transport retry before it"})
				}
				prev, seen, stopped, pause = nil, map[string]bool{}, false, nil
			}
			// The start-up cleanup of leftover snapshots: S3 alone, with occ "startup" and no S1 before it.
			if r.Occ == StartupOcc {
				if r.Step != "S3" {
					out = append(out, Finding{CheckOrder, where(r), fmt.Sprintf("%s under occ %q: only S3 belongs to the start-up cleanup", r.Step, StartupOcc)})
				}
				continue
			}
			ix := Index(r.Step)
			if prev != nil {
				pi := Index(prev.Step)
				newPass := (r.Step == "S7" || r.Step == "S6") && pi >= Index("S7") && pi <= Index("S7f")
				again := r.Step == "S7e" && prev.Step == "S7e"
				if ix < pi && !newPass {
					out = append(out, Finding{CheckOrder, where(r), fmt.Sprintf("%s started after %s (%s)", r.Step, prev.Step, where(*prev))})
				} else if ix == pi && !again && !newPass {
					out = append(out, Finding{CheckOrder, where(r), fmt.Sprintf("%s started twice in a row", r.Step)})
				}
			}
			if !stopped && ix > Index("S1") && ix <= Index("S10") {
				for _, c := range chain {
					if Index(c) < ix && !seen[c] {
						out = append(out, Finding{CheckOrder, where(r), fmt.Sprintf("%s reached but %s never started", r.Step, c)})
						seen[c] = true // report once
					}
				}
			}
			seen[r.Step] = true
			prev = &g[k][i]
		}
	}
	return out
}

// PauseReasons are the reasons of an S2 end that paused a run on the clock (guard.DecideClockGate): its rows stay
// queued and the same occurrence starts again at S1 later.
var PauseReasons = map[string]bool{"clock_wrong": true, "clock_cannot_check": true}

// resume is a clock pause: the rows that wait (data.rows_waiting); nil rows when the record does not list them.
type resume struct{ rows map[int64]bool }

// covers reports whether a new S1 for run belongs to the paused run: one of its waiting rows, or any run when the
// pause did not list them.
func (p *resume) covers(run int64) bool {
	return p.rows == nil || run == 0 || p.rows[run]
}

// pausedBy returns the pause an S2 end record reports: outcome block with a clock reason.
func pausedBy(r Rec) *resume {
	if r.Step != "S2" || r.Edge != End || r.Outcome != "block" || !PauseReasons[r.Reason] {
		return nil
	}
	var d struct {
		Rows []int64 `json:"rows_waiting"`
	}
	p := &resume{}
	if len(r.Data) > 0 && json.Unmarshal(r.Data, &d) == nil && len(d.Rows) > 0 {
		p.rows = map[int64]bool{}
		for _, id := range d.Rows {
			p.rows[id] = true
		}
	}
	return p
}

// retryRows returns the transport retry rows an S10 end record names (data.rows[].retry_row).
func retryRows(r Rec) []int64 {
	if r.Step != "S10" || r.Edge != End || len(r.Data) == 0 {
		return nil
	}
	var d struct {
		Rows []struct {
			Retry int64 `json:"retry_row"`
		} `json:"rows"`
	}
	if json.Unmarshal(r.Data, &d) != nil {
		return nil
	}
	var ids []int64
	for _, x := range d.Rows {
		if x.Retry != 0 {
			ids = append(ids, x.Retry)
		}
	}
	return ids
}

// CheckRerunRecs: at most one S7c (rerun) start per pass. A pass begins at each S7 start.
func CheckRerunRecs(recs []Rec) []Finding {
	var out []Finding
	g := bySeq(recs)
	for _, k := range sortedKeys(g) {
		n := 0
		for _, r := range g[k] {
			if r.Edge != Start {
				continue
			}
			switch r.Step {
			case "S7":
				n = 0
			case "S7c":
				n++
				if n == 2 {
					out = append(out, Finding{CheckRerun, where(r), "a second rerun in one pass"})
				}
			}
		}
	}
	return out
}
