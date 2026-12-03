package rclone

import (
	"sort"
	"strings"
)

// FolderCount is the number of deleted files under one top-level folder ("." for files at the root).
type FolderCount struct {
	Folder string
	Files  int
}

// DeletionCount is the deletion count of one sync attempt, read from its log.
type DeletionCount struct {
	Files   int           // distinct deleted objects
	Folders []FolderCount // by top-level folder, most files first, then by name
	// IncludesRenames is true for the cloud: a renamed file is a delete of the old name plus an upload there
	// (no rename tracking), so the count is deletions plus renames. The mail says so.
	IncludesRenames bool
	// StatsDeletes is rclone's own `deletes` figure; StatsKnown is false when the log has no stats object
	// (killed run). Consistent is true only when the stats object is known and equals Files.
	StatsDeletes int64
	StatsKnown   bool
	Consistent   bool
	// RemovedDirs is the number of `Removing directory` lines (stats.deletedDirs).
	RemovedDirs int
}

// Top returns the n biggest folders.
func (d DeletionCount) Top(n int) []FolderCount {
	if n < 0 || n >= len(d.Folders) {
		return d.Folders
	}
	return d.Folders[:n]
}

// CountDeletions counts the deletions of a run by the rules of the local experiment (finding 7 to 11):
// NAS (KindSMB): distinct objects with msg exactly `Moved into backup dir`; cloud (KindGCS): distinct objects
// with msg exactly `Deleted`. Moves of changed files (plain `Moved (server-side)`) and queued files are never
// counted, and the stats figures `renames` and `serverSideMoves` are not used. A killed run has no final
// stats object, so Consistent is false; the lines are then a lower bound. Any other kind counts nothing.
func CountDeletions(ev Evidence, kind Kind) DeletionCount {
	var objs []string
	d := DeletionCount{RemovedDirs: len(ev.RemovedDirs)}
	switch kind {
	case KindSMB:
		objs = ev.NASDeleted
	case KindGCS:
		objs = ev.CloudDeleted
		d.IncludesRenames = true
	}
	d.Files = len(objs)
	byFolder := map[string]int{}
	for _, o := range objs {
		byFolder[topFolder(o)]++
	}
	for f, n := range byFolder {
		d.Folders = append(d.Folders, FolderCount{f, n})
	}
	sort.Slice(d.Folders, func(i, j int) bool {
		if d.Folders[i].Files != d.Folders[j].Files {
			return d.Folders[i].Files > d.Folders[j].Files
		}
		return d.Folders[i].Folder < d.Folders[j].Folder
	})
	if ev.Stats != nil {
		d.StatsKnown = true
		d.StatsDeletes = ev.Stats.Deletes
		d.Consistent = ev.Stats.Deletes == int64(d.Files)
	}
	return d
}

func topFolder(object string) string {
	if i := strings.IndexByte(object, '/'); i > 0 {
		return object[:i]
	}
	return "."
}
