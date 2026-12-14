package source

// Source-side times for the audit and the retired-FY watch (spec 09 s3.2, 09 s6.10, 13 s6.1).
//
// Links are never read through: rclone runs with --skip-links, so a symlink or junction (and any path
// that passes through one) has no known time (Known=false). Every failure to read a time is Known=false
// (fail closed), except where a spec row says the walk itself errors.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TimeInfo is the source or destination time of one path (spec 09 s3.2). Known=false = unknown (fail closed).
type TimeInfo struct {
	T     time.Time
	Known bool
}

// linkLike reports whether a file mode is a symlink or a non-symlink reparse point (junction, mount point).
// Go >= 1.23 reports those on Windows as ModeIrregular; both are skipped (09 s6.8).
func linkLike(mode fs.FileMode) bool {
	return mode&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

// splitRel turns a forward-slash relative path (as rclone writes it) into path components. It refuses
// anything that is not a clean path below the root: empty, ".", "..", absolute, or with a volume name.
func splitRel(r string) ([]string, bool) {
	clean := filepath.Clean(filepath.FromSlash(r))
	if clean == "." || clean == ".." || filepath.IsAbs(clean) || filepath.VolumeName(clean) != "" ||
		strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil, false
	}
	return strings.Split(clean, string(filepath.Separator)), true
}

// timeOf returns the time of one entry: its mtime, or max(mtime, creation time) when withCreation is set.
func timeOf(fi fs.FileInfo, withCreation bool) time.Time {
	mt := fi.ModTime()
	if withCreation {
		if c, ok := creationTime(fi); ok && c.After(mt) {
			return c
		}
	}
	return mt
}

// statMemo caches Lstat results of path prefixes under one root, so a list of paths that share folders
// stats each folder once.
type statMemo struct {
	root string
	m    map[string]statEntry
}

type statEntry struct {
	info fs.FileInfo
	err  error
}

func newStatMemo(root string) *statMemo {
	return &statMemo{root: root, m: make(map[string]statEntry)}
}

// lstat returns os.Lstat of root joined with the given components (a prefix of a relative path).
func (s *statMemo) lstat(parts []string) statEntry {
	key := strings.Join(parts, "/")
	if e, ok := s.m[key]; ok {
		return e
	}
	info, err := os.Lstat(filepath.Join(s.root, filepath.Join(parts...)))
	e := statEntry{info: info, err: err}
	s.m[key] = e
	return e
}

// SourceTimes returns max(mtime, creation time) of each file or folder (P-1). A missing path, a path that
// passes through a link or junction, a link itself, or any stat error is Known=false. The root itself may be
// a junction (opened normally, as in FirstRegularFile); only the entries below it are checked.
func SourceTimes(root string, rel []string) map[string]TimeInfo {
	out := make(map[string]TimeInfo, len(rel))
	memo := newStatMemo(root)
	for _, r := range rel {
		out[r] = sourceTimeOf(memo, r)
	}
	return out
}

func sourceTimeOf(memo *statMemo, r string) TimeInfo {
	parts, ok := splitRel(r)
	if !ok {
		return TimeInfo{}
	}
	var last statEntry
	for i := range parts {
		e := memo.lstat(parts[:i+1])
		if e.err != nil || linkLike(e.info.Mode()) {
			return TimeInfo{}
		}
		if i < len(parts)-1 && !e.info.IsDir() {
			return TimeInfo{}
		}
		last = e
	}
	if !last.info.IsDir() && !last.info.Mode().IsRegular() {
		return TimeInfo{}
	}
	return TimeInfo{T: timeOf(last.info, true), Known: true}
}

// AncestorTimes returns the mtime of the nearest existing ancestor folder of each path (P-2). The path
// itself is not consulted, only its parent folders, walking down from the root. A root that is not a
// folder, a link or junction on the way, or a stat error is Known=false. A missing folder on the way stops
// the walk at the folder above it.
func AncestorTimes(root string, rel []string) map[string]TimeInfo {
	out := make(map[string]TimeInfo, len(rel))
	rootInfo, err := os.Stat(root)
	if err != nil || !rootInfo.IsDir() {
		for _, r := range rel {
			out[r] = TimeInfo{}
		}
		return out
	}
	memo := newStatMemo(root)
	for _, r := range rel {
		out[r] = ancestorTimeOf(memo, rootInfo, r)
	}
	return out
}

func ancestorTimeOf(memo *statMemo, rootInfo fs.FileInfo, r string) TimeInfo {
	parts, ok := splitRel(r)
	if !ok {
		return TimeInfo{}
	}
	parents := parts[:len(parts)-1]
	last := rootInfo
	for i := range parents {
		e := memo.lstat(parents[:i+1])
		if e.err != nil {
			if errors.Is(e.err, fs.ErrNotExist) {
				break
			}
			return TimeInfo{}
		}
		if linkLike(e.info.Mode()) || !e.info.IsDir() {
			return TimeInfo{}
		}
		last = e.info
	}
	return TimeInfo{T: last.ModTime(), Known: true}
}

// DestTimes returns the plain mtime of destination files, local or UNC (P-4). No creation time is used: a
// NAS copy keeps the source mtime, and the destination check compares against that. A missing path or a
// stat error is Known=false.
func DestTimes(root string, rel []string) map[string]TimeInfo {
	out := make(map[string]TimeInfo, len(rel))
	for _, r := range rel {
		parts, ok := splitRel(r)
		if !ok {
			out[r] = TimeInfo{}
			continue
		}
		fi, err := os.Stat(filepath.Join(root, filepath.Join(parts...)))
		if err != nil {
			out[r] = TimeInfo{}
			continue
		}
		out[r] = TimeInfo{T: fi.ModTime(), Known: true}
	}
	return out
}

// NewestTime returns the newest time of any file or folder under folder, folder included, as
// max(mtime, creation time) (P-5). Links and junctions and ignored names are skipped. A missing folder is
// Known=false with a nil error. An unlistable root (not a folder, or ReadDir fails) is an error.
func NewestTime(ctx context.Context, folder string, ignore []string) (TimeInfo, error) {
	t, found, err := newestWalk(ctx, folder, ignore, true)
	if err != nil {
		return TimeInfo{}, err
	}
	if !found {
		return TimeInfo{}, nil
	}
	return TimeInfo{T: t, Known: true}, nil
}

// NewestMtime returns the newest mtime of any regular file or directory under folder, folder included
// (09 s6.10). Deleting a file changes its folder's mtime, so a deletion is seen. found=false with a nil
// error when the folder does not exist; an unlistable root is an error. Links and ignored names are skipped.
func NewestMtime(ctx context.Context, folder string, ignore []string) (t time.Time, found bool, err error) {
	return newestWalk(ctx, folder, ignore, false)
}

// newestWalk is the shared walk of NewestTime and NewestMtime. It follows the skip rules of FirstRegularFile
// (09 s6.8): ignored names, links and junctions are skipped at any depth. A sub-folder that cannot be listed is
// skipped, as in FirstRegularFile; its own entry time was already counted in its parent listing.
func newestWalk(ctx context.Context, folder string, ignore []string, withCreation bool) (time.Time, bool, error) {
	if err := ctx.Err(); err != nil {
		return time.Time{}, false, err
	}
	info, err := os.Stat(folder)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, fmt.Errorf("%w: %v", ErrSourceUnreadable, err)
	}
	if !info.IsDir() {
		return time.Time{}, false, fmt.Errorf("%w: %q is not a directory", ErrSourceUnreadable, folder)
	}
	rootEntries, err := os.ReadDir(folder)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("%w: %v", ErrSourceUnreadable, err)
	}

	newest := timeOf(info, withCreation)
	type frame struct {
		dir     string
		entries []fs.DirEntry
	}
	stack := []frame{{dir: folder, entries: rootEntries}}
	seen := 0
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		var subdirs []string
		for _, entry := range cur.entries {
			seen++
			if seen%1000 == 0 {
				if err := ctx.Err(); err != nil {
					return time.Time{}, false, err
				}
			}
			typ := entry.Type()
			rel, rerr := filepath.Rel(folder, filepath.Join(cur.dir, entry.Name()))
			if rerr != nil {
				rel = entry.Name()
			}
			if isIgnored(entry.Name(), filepath.ToSlash(rel), typ.IsDir(), ignore) {
				continue
			}
			if linkLike(typ) || (!typ.IsRegular() && !typ.IsDir()) {
				continue
			}
			// Lstat, not entry.Info(): the time is read from the object itself, not from the listing's cached data.
			path := filepath.Join(cur.dir, entry.Name())
			fi, err := os.Lstat(path)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					continue // removed since the listing; its folder's mtime already moved
				}
				return time.Time{}, false, fmt.Errorf("%w: %v", ErrSourceUnreadable, err)
			}
			if t := timeOf(fi, withCreation); t.After(newest) {
				newest = t
			}
			if typ.IsDir() {
				subdirs = append(subdirs, path)
			}
		}

		for _, sub := range subdirs {
			entries, err := os.ReadDir(sub)
			if err != nil {
				continue // unlistable sub-folder: skipped (09 s6.8 step 4)
			}
			stack = append(stack, frame{dir: sub, entries: entries})
		}
	}
	return newest, true, nil
}
