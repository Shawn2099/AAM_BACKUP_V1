package notify

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/store"
)

// runFactsRunEnd turns the facts a finished backup row records in detail_json into incidents (P43/P45 large
// deletion, P147 changed source volume, P54 without a snapshot, ARCHITECTURE s6 skipped files and A6 one mail
// per run). The rules are in RunFactsDecide; this gathers the inputs and applies the result. Every part runs even
// when another fails; the errors are joined. replay (#57, SweepUnnotified) raises only: no incident is closed.
func (n *Notifier) runFactsRunEnd(ctx context.Context, run store.Run, replay bool) error {
	if run.Job != "backup" || run.Target == "" {
		return nil
	}
	switch status.Status(run.Status) {
	case status.Queued, status.Running, status.Missed, status.Retired:
		return nil
	}
	facts := parseRunFacts(run.DetailJSON)
	in := RunFactsIn{
		WithoutSnapshot:  facts.WithoutSnapshot,
		Good:             status.IsGood(run.Job, status.Status(run.Status)),
		UnsupportedNames: len(facts.UnsupportedNames),
		// B5: the configured number of nights (nil-safe: 3 without settings).
		TimeLimitMailNights: n.cfg().TimeLimitMailNights(),
	}
	if facts.Deletions != nil && facts.Deletions.OverLimit != nil {
		in.OverLimit = *facts.Deletions.OverLimit
	}
	if facts.SourceVolume != nil {
		in.SerialVerdict = facts.SourceVolume.Verdict
	}

	var errs []error
	if facts.WithoutSnapshot != nil && *facts.WithoutSnapshot {
		nights, err := n.snapshotNights(ctx, run)
		errs = append(errs, err)
		in.SnapshotNights = nights
	}
	if run.Status == string(status.Partial) && stringOrEmpty(run.StatusReason) == "time_limit" {
		nights, err := n.timeLimitNights(ctx, run)
		errs = append(errs, err)
		in.TimeLimitNights = nights
	}
	// #37: a whole-drive row has no year (FY ""); its skipped paths and names are recorded under FY "" and
	// are reported as well. A year-less row in year-folder mode (a gap row) is not.
	wholeDrive := WholeDriveRow(run, n.cfg())
	yearText := FactsYearText(run.FY, wholeDrive)
	var critical []store.SkippedPath
	if run.FY != "" || wholeDrive {
		rows, err := n.d.DB.SkippedPaths(ctx, run.Target, run.FY)
		if err != nil {
			// Unknown: neither raise nor close on this row.
			errs = append(errs, err)
			in.Good = false
		} else {
			critical = SkippedCriticalPaths(rows, run.ID)
			in.SkippedCritical = len(critical)
		}
	}

	if in.Good && in.UnsupportedNames == 0 && !replay && (run.FY != "" || wholeDrive) {
		other, err := n.otherDestNames(ctx, run)
		errs = append(errs, err)
		in.OtherDestNames = other
	}

	out := RunFactsDecide(in)
	if replay {
		out.SerialClose, out.SnapshotClose, out.SkippedClose, out.NamesClose = false, false, false, false
	}
	runID := run.ID
	target := faults.TargetPhrase(run.Target)

	if out.Deletion {
		d := facts.Deletions
		vars := map[string]string{"target": target, "fy": yearText, "count": faults.FormatCount(int64(d.Files)), "top_folders": folderLine(facts)}
		if d.Limit != nil {
			vars["allowance"] = faults.FormatCount(*d.Limit)
		}
		// One incident per destination, year and night, so a retry on the same night does not mail again.
		errs = append(errs, n.Raise(ctx, Event{Code: faults.CodeDEL01, Target: run.Target, FY: run.FY, Extra: nightOf(run.ScheduledFor), RunID: &runID, Vars: vars}))
	}
	if !replay {
		errs = append(errs, n.closeDeletionNotices(ctx, run, deletionKey(run)))
	}

	if out.Serial {
		// One source for every destination: the key has no target or year, and the new serial, so a later night
		// with the same new disk is the same incident (once per change).
		vars := map[string]string{}
		if cfg := n.cfg(); cfg != nil {
			vars["source"] = cfg.Source.Path
		}
		errs = append(errs, n.Raise(ctx, Event{Code: faults.CodeSRC05, Extra: facts.SourceVolume.Current, RunID: &runID, Vars: vars}))
	}
	if out.SerialClose {
		errs = append(errs, n.closeClass(ctx, nil, "", "serial", "serial_same", runID))
	}

	if out.Snapshot {
		vars := map[string]string{"target": target, "days": strconv.Itoa(in.SnapshotNights)}
		errs = append(errs, n.Raise(ctx, Event{Code: faults.CodeSNP01, Target: run.Target, RunID: &runID, Vars: vars}))
	}
	if out.SnapshotClose {
		t := run.Target
		errs = append(errs, n.closeClass(ctx, &t, "", "snapshot", "snapshot_made", runID))
	}

	if out.TimeLimit {
		// days: the configured number of nights (notifications.time_limit_nights), not a fixed 3 (2.1 B5).
		vars := map[string]string{"target": target, "fy": yearText, "days": strconv.Itoa(in.TimeLimitMailNights)}
		errs = append(errs, n.Raise(ctx, Event{Code: faults.CodeRUN01, Target: run.Target, FY: run.FY, RunID: &runID, Vars: vars}))
	}

	if out.Skipped {
		paths := make([]string, len(critical))
		longest := 0
		for i, p := range critical {
			paths[i] = p.Path
			if p.Streak > longest {
				longest = p.Streak
			}
		}
		vars := map[string]string{"target": target, "fy": yearText, "count": strconv.Itoa(len(critical)),
			"days": strconv.Itoa(longest), "paths": ListLine(paths, listRuneBudget)}
		errs = append(errs, n.Raise(ctx, Event{Code: faults.CodeLCK01, Target: run.Target, FY: run.FY, RunID: &runID, Vars: vars}))
	}
	if out.SkippedClose {
		t := run.Target
		errs = append(errs, n.closeClass(ctx, &t, run.FY, "locked", "file_copied", runID))
	}

	// P159: one incident per year folder, not per destination: the NAS and the cloud read the same source names,
	// so the client gets one mail listing them, and one when a good row of the year has none left.
	if out.Names && (run.FY != "" || wholeDrive) {
		vars := map[string]string{"fy": yearText, "count": strconv.Itoa(len(facts.UnsupportedNames)),
			"paths": ListLine(facts.UnsupportedNames, listRuneBudget)}
		errs = append(errs, n.Raise(ctx, Event{Code: faults.CodeNAM01, FY: run.FY, RunID: &runID, Vars: vars}))
	}
	if out.NamesClose && (run.FY != "" || wholeDrive) {
		errs = append(errs, n.closeClass(ctx, nil, run.FY, "names", "renamed", runID))
	}
	return errors.Join(errs...)
}

// otherDestNames reports whether the newest good row of run's year on another destination that runs (P165) skipped
// bad names (#62: AAM-NAM-01 is one incident per year for both destinations, so it closes only when every
// destination's newest good row is clean). A read error counts as true: an unknown state closes nothing.
func (n *Notifier) otherDestNames(ctx context.Context, run store.Run) (bool, error) {
	cfg := n.cfg()
	for _, t := range []string{"cloud", "nas"} {
		if t == run.Target || !cfg.DestRuns(t) {
			continue
		}
		last, err := n.d.DB.LastGoodForFY(ctx, t, run.FY)
		if err != nil {
			return true, err
		}
		if last != nil && len(parseRunFacts(last.DetailJSON).UnsupportedNames) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// WholeDriveRow reports whether run is a backup row of whole-drive mode (#37): no year, and the source mode is
// whole_drive. In year-folder mode a year-less backup row is a gap row, never a pass.
func WholeDriveRow(run store.Run, cfg *config.Config) bool {
	return run.Job == "backup" && run.FY == "" && cfg != nil && cfg.Source.Mode == fy.ModeWholeDrive
}

// wholeDriveRunOrAudit is WholeDriveRow for a backup row or a weekly_audit row: both have no year in whole-drive
// mode, so their mails name the source folder (#88).
func wholeDriveRunOrAudit(run store.Run, cfg *config.Config) bool {
	if run.Job == "weekly_audit" {
		run.Job = "backup"
	}
	return WholeDriveRow(run, cfg)
}

// FactsYearText is the {fy} text of a run-facts mail: the year, or "the source folder" for a whole-drive row
// (#37), which has none. The incident key keeps the row's FY ("").
func FactsYearText(fyName string, wholeDrive bool) string {
	if fyName == "" && wholeDrive {
		return "the source folder"
	}
	return fyName
}

// folderLine is the "top_folders" text of a large deletion: "Folder (N files)" items, most files first.
func folderLine(f runFacts) string {
	if f.Deletions == nil {
		return ""
	}
	items := make([]string, 0, len(f.Deletions.Folders))
	for _, fc := range f.Deletions.Folders {
		name := fc.Folder
		if name == "" {
			name = "(top folder)"
		}
		items = append(items, fmt.Sprintf("%s (%s files)", name, faults.FormatCount(int64(fc.Files))))
	}
	return ListLine(items, listRuneBudget)
}

// snapshotNights counts the newest consecutive nights of (target, fy) backed up without a snapshot: the newest
// row of each night, stopping at a night with a snapshot or with no record of it.
func (n *Notifier) snapshotNights(ctx context.Context, run store.Run) (int, error) {
	older, err := n.d.DB.BackupRowsNewestFirst(ctx, run.Target, run.FY, 0)
	if err != nil {
		return 0, err
	}
	all := []store.Run{run}
	for _, r := range older {
		if r.ID < run.ID {
			all = append(all, r)
		}
	}
	seen := map[string]bool{}
	var flags []*bool
	for _, r := range all {
		night := nightOf(r.ScheduledFor)
		if seen[night] {
			continue
		}
		seen[night] = true
		flags = append(flags, parseRunFacts(r.DetailJSON).WithoutSnapshot)
	}
	return SnapshotNightsInRow(flags), nil
}

// timeLimitNights counts the newest consecutive nights of (target, fy) without a full night (P190, P201): the
// newest row of each night ended PARTIAL time_limit or MISSED budget. One shared count serves AAM-RUN-01 and
// AAM-RUN-03 ("no full night 3 times running"). It stops at the first night that did not (a good night, a
// failure or any other end).
func (n *Notifier) timeLimitNights(ctx context.Context, run store.Run) (int, error) {
	older, err := n.d.DB.BackupRowsNewestFirstWithMissed(ctx, run.Target, run.FY, 0)
	if err != nil {
		return 0, err
	}
	all := []store.Run{run}
	for _, r := range older {
		if r.ID < run.ID {
			all = append(all, r)
		}
	}
	w := n.cfg().Window() // B7: the configured night window (nil-safe: 23:00-06:00 without settings)
	seen := map[string]bool{}
	var limited []bool
	for _, r := range all {
		night := nightOf(r.ScheduledFor)
		if seen[night] {
			continue
		}
		seen[night] = true
		reason := stringOrEmpty(r.StatusReason)
		// A MISSED budget row queued after its night's stop is a night the server was off (P225), not a night
		// that ran out of time: it is not a "limited" night, so AAM-RUN-03 does not follow AAM-SYS-03.
		limited = append(limited, (r.Status == string(status.Partial) && reason == "time_limit") ||
			(r.Status == string(status.Missed) && reason == "budget" && schedule.QueuedInTime(w, r.ScheduledFor, r.EnqueuedAt)))
	}
	return TimeLimitNightsInRow(limited), nil
}

// closeClass closes the open incidents of class for target (nil = every target) and fy ("" = any year).
func (n *Notifier) closeClass(ctx context.Context, target *string, fy, class, note string, runID int64) error {
	open, err := n.d.DB.OpenIncidents(ctx, target)
	if err != nil {
		return err
	}
	var errs []error
	for _, inc := range open {
		if inc.Class != class || (fy != "" && inc.FY != fy) {
			continue
		}
		errs = append(errs, n.closeIncident(ctx, inc, note, &runID))
	}
	return errors.Join(errs...)
}

// deletionKey is the incident key of the large-deletion notice of the run's night.
func deletionKey(run store.Run) string {
	return IncidentKey("deletion", run.Target, run.FY, faults.CodeDEL01, nightOf(run.ScheduledFor))
}

// DeletionClosedNote is the close note of a large-deletion notice closed by a later night (P255(3)); with it the
// notice gets its one RESOLVED mail.
const DeletionClosedNote = "next_night"

// closeDeletionNotices closes the mailed large-deletion notices of (target, fy) from earlier nights (P164: one
// mail, no repeats). Tonight's notice stays open until a later night, so a repeated OnRunEnd or a retry on the
// same night finds it already mailed and sends nothing. Nothing is held. The close sends one RESOLVED mail
// (P255(3), like every other fault, P164).
func (n *Notifier) closeDeletionNotices(ctx context.Context, run store.Run, tonight string) error {
	t := run.Target
	open, err := n.d.DB.OpenIncidents(ctx, &t)
	if err != nil {
		return err
	}
	var errs []error
	for _, inc := range open {
		if inc.Class != "deletion" || inc.FY != run.FY || inc.Key == tonight || inc.Sends < 1 {
			continue
		}
		errs = append(errs, n.closeIncident(ctx, inc, DeletionClosedNote, nil))
	}
	return errors.Join(errs...)
}
