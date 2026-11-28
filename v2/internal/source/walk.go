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

func isIgnored(name string, ignore []string) bool {
	for _, ig := range ignore {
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
			if isIgnored(name, ignore) {
				continue
			}
			typ := entry.Type()
			if typ&fs.ModeSymlink != 0 || typ&fs.ModeIrregular != 0 {
				continue
			}
			if typ.IsRegular() {
				rel, err := filepath.Rel(root, filepath.Join(cur.dir, name))
				if err != nil {
					rel = filepath.Join(cur.dir, name)
				}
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
