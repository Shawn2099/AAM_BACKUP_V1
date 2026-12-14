// Package source performs L1 source-side filesystem walks, FY folder creation, and mtime reads.
package source

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"aam/internal/core/target"
)

var (
	// ErrSourceMissing is returned when the walk root does not exist.
	ErrSourceMissing = errors.New("source: root does not exist")
	// ErrSourceUnreadable is returned when the walk root is not a directory or cannot be listed.
	ErrSourceUnreadable = errors.New("source: root is unreadable")
	// ErrParentMissing is returned when the parent directory for an FY folder does not exist.
	ErrParentMissing = errors.New("source: parent directory missing")
	// ErrNotDir is returned when a target FY folder path already exists as a non-directory.
	ErrNotDir = errors.New("source: path exists and is not a directory")
	// ErrCreateFailed is returned when creating an FY folder fails.
	ErrCreateFailed = errors.New("source: create directory failed")
)

// WalkResult summarizes FirstRegularFile.
type WalkResult struct {
	FirstFile    string
	SkippedDirs  int
	FirstSkipErr string
}

// isIgnored reports whether the entry name (at rel, '/'-separated under the walk root) is ignored. A plain name
// matches the entry's name in any letter case, at any depth, file or folder. An entry with '/', '*', '?' or '['
// is an rclone tree-filter rule and is matched as the sync reads it (target.MatchTreeRule), so the walk skips
// what the sync does not copy (review R1-1).
func isIgnored(name, rel string, isDir bool, ignore []string) bool {
	for _, ig := range ignore {
		if strings.ContainsAny(ig, "/*?[") {
			if target.MatchTreeRule(ig, rel, isDir) {
				return true
			}
			continue
		}
		if strings.EqualFold(name, ig) {
			return true
		}
	}
	return false
}

// FirstRegularFile walks root depth-first in deterministic name order without following
// symlinks or reparse points/junctions, returning the first regular file found (09 s6.8).
func FirstRegularFile(ctx context.Context, root string, ignore []string) (WalkResult, error) {
	info, err := os.Lstat(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return WalkResult{}, fmt.Errorf("%w: %v", ErrSourceMissing, err)
		}
		return WalkResult{}, fmt.Errorf("%w: %v", ErrSourceUnreadable, err)
	}
	if !info.IsDir() {
		return WalkResult{}, fmt.Errorf("%w: %q is not a directory", ErrSourceUnreadable, root)
	}

	rootEntries, err := os.ReadDir(root)
	if err != nil {
		return WalkResult{}, fmt.Errorf("%w: %v", ErrSourceUnreadable, err)
	}

	var res WalkResult
	type frame struct {
		dir     string
		entries []fs.DirEntry
	}
	stack := []frame{{dir: root, entries: rootEntries}}
	seen := 0

	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		var subdirs []string
		for _, entry := range cur.entries {
			seen++
			if seen%1000 == 0 {
				if err := ctx.Err(); err != nil {
					return WalkResult{}, err
				}
			}
			name := entry.Name()
			typ := entry.Type()
			rel, err := filepath.Rel(root, filepath.Join(cur.dir, name))
			if err != nil {
				rel = filepath.Join(cur.dir, name)
			}
			if isIgnored(name, filepath.ToSlash(rel), typ.IsDir(), ignore) {
				continue
			}
			if typ&fs.ModeSymlink != 0 || typ&fs.ModeIrregular != 0 {
				continue
			}
			if typ.IsRegular() {
				res.FirstFile = rel
				return res, nil
			}
			if typ.IsDir() {
				subdirs = append(subdirs, filepath.Join(cur.dir, name))
			}
		}

		// Push sub-folders in reverse name order so the alphabetically first is visited next.
		for i := len(subdirs) - 1; i >= 0; i-- {
			sub := subdirs[i]
			entries, err := os.ReadDir(sub)
			if err != nil {
				res.SkippedDirs++
				if res.FirstSkipErr == "" {
					res.FirstSkipErr = err.Error()
				}
				continue
			}
			stack = append(stack, frame{dir: sub, entries: entries})
		}
	}

	return res, nil
}
