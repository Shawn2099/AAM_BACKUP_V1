//go:build sim

package judge

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"aam/internal/buildinfo"
)

// Outcome of one night's run at one destination, from the statuses of its run rows ("FY26-27 SUCCESS - -",
// "FY26-27 FAILED AAM-NAS-01 port_closed"; the trace form "FY26-27 ok" is still read; timeline.CompareStatus
// reads the same strings). SKIPPED_FILES is not RunGood: such a night is judged as nothing lost and the day's
// expectation must name it.
type Outcome int

const (
	NoRun   Outcome = iota // no status at all
	RunGood                // every status is ok, or "skip nothing_to_do"
	RunBad                 // anything else: FAILED, MISSED, ABANDONED, PARTIAL, a failed step
)

// ClassifyRun reads the statuses of a night's run.
func ClassifyRun(statuses []string) Outcome {
	if len(statuses) == 0 {
		return NoRun
	}
	for _, s := range statuses {
		f := strings.Fields(s)
		// Run rows (F4) say SUCCESS; the trace form of earlier versions says ok or skip nothing_to_do.
		if len(f) < 2 || (f[1] != "ok" && f[1] != "SUCCESS" && !(f[1] == "skip" && len(f) >= 3 && f[2] == "nothing_to_do")) {
			return RunBad
		}
	}
	return RunGood
}

// ExpectationNamesOutcome checks the day's expected status of a target against a run that did not end well.
// Such a run is judged only when the day's expectation names the outcome: "fail", "none" or a word of the
// status (a fault code, "block"). Nothing, "ok", "any" and "?" do not name it, so a failure the scenario
// did not foresee cannot be waved through as "not judged". It returns "" when the expectation is right.
func ExpectationNamesOutcome(expected string, statuses []string) string {
	switch strings.TrimSpace(expected) {
	case "", "ok", "any", "?":
		return fmt.Sprintf("unexpected run outcome: the day's expectation (%q) does not name it: %s", expected, strings.Join(statuses, "; "))
	}
	return ""
}

// JudgeFailedRun judges a night whose run did not end well as "nothing lost since the last good run". It
// does not compare the destination with the source: the run may have copied nothing, so the source's
// changes since then are not expected there (Main copy and Deletions are not evaluated). It checks that
// every version the ledger saw in main at the last good judgment (the entries with the newest LastSeen) is
// still held, and, where there is a `_versions` folder, that older versions are still kept. Never backed up
// still applies.
//
// maySyncStarted says the run got as far as starting the copy, so it may have overwritten or deleted files
// the legitimate way. When false (it failed before the copy: port closed, no clock, no source) main must be
// exactly as it was: every such version is in main under its path, in `_versions`, or kept by a rename.
// When true a version also counts as held where main now holds a newer version the source had, or where the
// source deleted the file and there is no `_versions` to expect it in.
//
// The returned ledger is the input one, unchanged: a night that did not end well does not refresh what the
// judge treats as "held after the last good run" (a lost version must keep failing every night until healed).
func JudgeFailedRun(o Options, maySyncStarted bool) (*Result, *Ledger, error) {
	if o.Journal == nil {
		return nil, nil, fmt.Errorf("judge: no journal")
	}
	if o.End.Before(o.Start) {
		return nil, nil, fmt.Errorf("judge: run end is before run start")
	}
	if o.Mode == "" {
		o.Mode = "whole"
	}
	if o.Mode != "whole" && o.Mode != "year" {
		return nil, nil, fmt.Errorf("judge: mode %q (whole or year)", o.Mode)
	}
	if o.MaxList <= 0 {
		o.MaxList = 20
	}
	j := o.Journal
	dest, err := walk(o.Dest, o.Versions)
	if err != nil {
		return nil, nil, fmt.Errorf("judge: reading destination: %w", err)
	}
	var vers map[string][]versionFile
	nv := 0
	if o.Versions != "" {
		if vers, nv, err = walkVersions(o.Versions); err != nil {
			return nil, nil, fmt.Errorf("judge: reading versions: %w", err)
		}
	}
	ignored := o.ignoredFunc()
	res := &Result{Start: o.Start, End: o.End, Dest: o.Dest, Versions: o.Versions, Mode: o.Mode, DestFiles: len(dest.exact), VersionFiles: nv}
	res.Notes = append(res.Notes, "run did not end well: judged as nothing lost since the last good run, not against the source")
	main := Check{Name: MainCopy, Status: NotEvaluated, Note: "run did not end well"}
	del := Check{Name: Deletions, Status: NotEvaluated, Note: "run did not end well"}
	lost := Check{Name: NothingLost}
	never := Check{Name: NeverBackedUp}
	add := func(c *Check, off Offender) {
		c.Failed++
		if len(c.Offenders) < o.MaxList {
			c.Offenders = append(c.Offenders, off)
		}
	}
	inVersions := func(p, sha string) bool {
		for _, v := range vers[strings.ToLower(p)] {
			if v.sha == sha {
				return true
			}
		}
		return false
	}
	keptByRename := func(p, sha string, seen time.Time) bool {
		for _, to := range j.RenamedTo(p, seen, o.End) {
			if f, ok := dest.lookup(to); ok && f.sha == sha {
				return true
			}
			if inVersions(to, sha) {
				return true
			}
		}
		return false
	}

	// The snapshot: what the last judged good run left in main.
	var newest time.Time
	if o.Ledger != nil {
		for _, e := range o.Ledger.Entries {
			if e.LastSeen.After(newest) {
				newest = e.LastSeen
			}
		}
	}
	if o.Ledger == nil || len(o.Ledger.Entries) == 0 {
		lost.Status, lost.Note = NotEvaluated, "no earlier good run in the ledger: nothing to lose yet"
	} else {
		for _, e := range o.Ledger.Entries {
			if ignored(e.Path) {
				continue
			}
			if o.RetentionDays > 0 && e.LastSeen.Before(o.End.Add(-time.Duration(o.RetentionDays)*24*time.Hour)) {
				continue
			}
			current := e.LastSeen.Equal(newest)
			if !current && o.Versions == "" {
				continue // superseded earlier and no `_versions` to hold it: nothing to expect
			}
			lost.Checked++
			f, inMain := dest.lookup(e.Path)
			switch {
			case inMain && f.err == nil && f.sha == e.SHA256:
				continue
			case inVersions(e.Path, e.SHA256), keptByRename(e.Path, e.SHA256, e.renameFrom()):
				continue
			case current && maySyncStarted && o.Versions == "":
				// A copy that started may legitimately have replaced the file with a newer source version or
				// removed a file the source had deleted.
				if inMain && f.err == nil && f.sha != e.SHA256 && j.Known(e.Path, f.sha) {
					continue
				}
				if !inMain && j.Between(e.Path, o.Start, o.End).Gone() {
					continue
				}
			}
			problem := "a version held after the last good run (last seen " + buildinfo.TS(e.LastSeen) + ") has vanished: in neither main nor _versions"
			if inMain && f.err == nil {
				problem = "a version held after the last good run (last seen " + buildinfo.TS(e.LastSeen) + ") was replaced in main and is not in _versions"
			}
			add(&lost, Offender{Path: e.Path, Problem: problem, Expected: []string{e.SHA256}})
		}
	}

	// Unchanged (F5): a run that never started the copy, or a night with no run, must not change main. Every
	// file there must be the version the last good judgment saw under its path, or a version staff really
	// wrote at that path (a run since then that failed after starting its copy may have copied it; such a run
	// does not refresh the ledger). Content no staff member ever wrote is a change without a copy.
	if !maySyncStarted && o.Ledger != nil && len(o.Ledger.Entries) > 0 {
		snap := map[string]bool{}
		for _, e := range o.Ledger.Entries {
			if e.LastSeen.Equal(newest) {
				snap[strings.ToLower(e.Path)+"\x00"+e.SHA256] = true
			}
		}
		for _, f := range dest.exact {
			if f.err != nil || ignored(f.rel) {
				continue
			}
			lost.Checked++
			if !snap[strings.ToLower(f.rel)+"\x00"+f.sha] && !j.Known(f.rel, f.sha) {
				add(&lost, Offender{Path: f.rel, Problem: "main changed without a copy: not the version the last good run left (last good judgment " + buildinfo.TS(newest) + ")", Found: f.sha})
			}
		}
	}

	// Never backed up: same rule as a full judgment.
	never.Checked = len(dest.exact) + nv
	for _, f := range dest.exact {
		if f.rel != MarkerName && !IsProductControlFile(f.rel) && IsNeverBackedUp(baseName(f.rel)) {
			add(&never, Offender{Path: f.rel, Problem: "lock, temporary or system file in main", Found: f.sha})
		}
	}
	for _, vs := range vers {
		for _, v := range vs {
			if IsNeverBackedUp(baseName(v.rel)) {
				add(&never, Offender{Path: v.rel, Problem: "lock, temporary or system file in _versions\\" + v.stamp, Found: v.sha})
			}
		}
	}

	for _, c := range []*Check{&main, &del, &lost, &never} {
		if c.Status == "" {
			c.Status = Pass
			if c.Failed > 0 {
				c.Status = Fail
			}
		}
		sort.SliceStable(c.Offenders, func(a, b int) bool { return c.Offenders[a].Path < c.Offenders[b].Path })
		res.Checks = append(res.Checks, *c)
	}
	res.Pass = lost.Status != Fail && never.Status != Fail
	return res, o.Ledger, nil
}

func baseName(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[i+1:]
	}
	return rel
}
