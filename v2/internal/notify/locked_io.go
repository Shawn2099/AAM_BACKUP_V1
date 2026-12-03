package notify

import (
	"context"
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/runlog"
	"aam/internal/store"
)

// lockedDetail is the part of runs.detail_json that carries the locked list (07 s6.8.3). LockedCount is a
// pointer so that a row without the key is told apart from a row with zero locked files.
type lockedDetail struct {
	LockedCount *int     `json:"locked_count"`
	LockedPaths []string `json:"locked_paths"`
}

// lockedRowPaths returns the full locked set of one backup row keyed by lower-case path (14 s6.8 input).
// It uses detail.locked_paths and, when locked_count is larger than that list, every line of the run's
// locked.txt. ok is false when the row does not record locked_count or when its full list cannot be read:
// such a row is unknown and is never used to escalate or to close an incident.
func lockedRowPaths(run store.Run) (paths map[string]string, ok bool) {
	var d lockedDetail
	if run.DetailJSON == "" || json.Unmarshal([]byte(run.DetailJSON), &d) != nil || d.LockedCount == nil {
		return nil, false
	}
	paths = make(map[string]string, len(d.LockedPaths))
	add := func(p string) {
		if p == "" {
			return
		}
		if _, dup := paths[strings.ToLower(p)]; !dup {
			paths[strings.ToLower(p)] = p
		}
	}
	for _, p := range d.LockedPaths {
		add(p)
	}
	if *d.LockedCount > len(d.LockedPaths) {
		if run.RunDir == nil {
			return nil, false
		}
		dir, err := runlog.Open(*run.RunDir)
		if err != nil {
			return nil, false
		}
		file, err := dir.File("locked.txt")
		if err != nil {
			return nil, false
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, false
		}
		for _, line := range strings.Split(string(b), "\n") {
			add(strings.TrimRight(line, "\r"))
		}
	}
	return paths, true
}

// lockedRows builds the LockedRow list of 14 s6.8 for (run.Target, run.FY), newest first: the run that is
// ending plus the older backup rows of the same (target, fy) from BackupRowsNewestFirst. The list stops at
// the first row whose locked set is unknown, so a missing record can only shorten the evidence.
func (n *Notifier) lockedRows(ctx context.Context, run store.Run) ([]LockedRow, error) {
	older, err := n.d.DB.BackupRowsNewestFirst(ctx, run.Target, run.FY, 0)
	if err != nil {
		return nil, err
	}
	all := []store.Run{run}
	for _, r := range older {
		if r.ID != run.ID {
			all = append(all, r)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].ID > all[j].ID })

	rows := make([]LockedRow, 0, len(all))
	seenNight := make(map[string]bool, len(all))
	for _, r := range all {
		if !r.ScheduledFor.IsZero() {
			night := r.ScheduledFor.In(buildinfo.IST()).Format("2006-01-02")
			if seenNight[night] {
				continue
			}
			seenNight[night] = true
		}
		paths, ok := lockedRowPaths(r)
		if !ok {
			if r.ID == run.ID && n.d.Log != nil {
				n.d.Log.Warn("locked files list unknown on run", "run_id", run.ID, "target", run.Target)
			}
			break
		}
		started := r.EnqueuedAt
		if r.StartedAt != nil {
			started = *r.StartedAt
		}
		rows = append(rows, LockedRow{
			RunID:     r.ID,
			StartedAt: started,
			Good:      status.IsGood(r.Job, status.Status(r.Status)),
			Paths:     paths,
		})
	}
	return rows, nil
}

// lockedFilesRunEnd is the SKIPPED_FILES call site of OnRunEnd (14 s6.8, 04 N8). For a terminal backup row
// of (target, fy) it raises AAM-LCK-01 for every escalated path, and when the row is good it closes the
// open locked incidents of (target, fy) whose path the row no longer lists (file_copied, RESOLVED if mailed).
func (n *Notifier) lockedFilesRunEnd(ctx context.Context, run store.Run) error {
	if run.Job != "backup" || run.Target == "" {
		return nil
	}
	switch status.Status(run.Status) {
	case status.Queued, status.Running, status.Missed, status.Retired:
		return nil
	}

	rows, err := n.lockedRows(ctx, run)
	if err != nil || len(rows) == 0 {
		return err
	}
	baseline, err := n.d.DB.GetTime(ctx, store.KeyBaselineSince(run.Target))
	if err != nil {
		return err
	}

	runID := run.ID
	for _, p := range LockedEscalations(rows, baseline) {
		ev := Event{
			Code:   faults.CodeLCK01,
			Target: run.Target,
			FY:     run.FY,
			Extra:  lockedHash12(p.Path),
			RunID:  &runID,
			Vars: map[string]string{
				"path":   p.Path,
				"days":   strconv.Itoa(p.Days),
				"target": faults.TargetPhrase(run.Target),
				"fy":     run.FY,
			},
		}
		if err := n.Raise(ctx, ev); err != nil {
			return err
		}
	}

	if !status.IsGood("backup", status.Status(run.Status)) {
		return nil
	}
	var current map[string]string
	for _, r := range rows {
		if r.RunID == runID {
			current = r.Paths
			break
		}
	}
	if current == nil {
		return nil
	}

	target := run.Target
	open, err := n.d.DB.OpenIncidents(ctx, &target)
	if err != nil {
		return err
	}
	for _, inc := range open {
		if inc.Class != "locked" || inc.FY != run.FY {
			continue
		}
		var v struct {
			Path string `json:"path"`
		}
		if json.Unmarshal([]byte(inc.DetailJSON), &v) != nil || v.Path == "" {
			continue
		}
		if !lockedFileCopied(v.Path, current) {
			continue
		}
		if err := n.closeIncident(ctx, inc, "file_copied", &runID); err != nil {
			return err
		}
	}
	return nil
}
