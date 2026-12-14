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
	// IncludesRenames is always false now: the cloud uses --track-renames (P174), and a rename there logs
	// `Deleted` for the old name, which CountDeletions drops (it has a `Renamed from` line). Kept for the
	// stored detail shape. A rename that rclone could not track is a real copy plus delete and is counted.
	IncludesRenames bool
	// RenamesExcluded is the number of cloud `Deleted` objects that were the old side of a tracked rename
	// and so are not in Files.
	RenamesExcluded int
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
// with msg exactly `Deleted` that are not the old name of a `Renamed from` line (--track-renames on GCS logs
// server-side copy, `Deleted` of the old name, then `<new>: Renamed from "<old>"`; P174). On the NAS a rename
// logs only `Renamed from` and no `Moved into backup dir`, so nothing is subtracted there. Moves of changed files (plain `Moved (server-side)`) and queued files are never
// counted, and the stats figures `renames` and `serverSideMoves` are not used. A killed run has no final
// stats object, so Consistent is false; the lines are then a lower bound. Any other kind counts nothing.
func CountDeletions(ev Evidence, kind Kind) DeletionCount {
	var objs []string
	d := DeletionCount{RemovedDirs: len(ev.RemovedDirs)}
	switch kind {
	case KindSMB:
		objs = ev.NASDeleted
	case KindGCS:
		renamed := make(map[string]bool, len(ev.Renames))
		for _, r := range ev.Renames {
			renamed[r.From] = true
		}
		for _, o := range ev.CloudDeleted {
			if renamed[o] {
				d.RenamesExcluded++
				continue
			}
			objs = append(objs, o)
		}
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
		// rclone may or may not add the delete half of a GCS rename to its own `deletes`; either is consistent.
		d.Consistent = ev.Stats.Deletes == int64(d.Files) || ev.Stats.Deletes == int64(d.Files+d.RenamesExcluded)
	}
	return d
}

func topFolder(object string) string {
	if i := strings.IndexByte(object, '/'); i > 0 {
		return object[:i]
	}
	return "."
}
