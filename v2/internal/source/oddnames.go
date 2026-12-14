package source

import (
	"context"
	"io/fs"
	"os"
	"sort"

	"aam/internal/core/guard"
)

// OddName is a file or folder in the source that the nightly pass skips as a bad name (P159, #61, #62).
type OddName struct {
	Path   string // relative to the walk root, '/' separated, in the form rclone logs it (guard.LoggedName)
	Folder bool
}

// OddNames walks root and lists every file or folder whose own name is a bad name on this destination
// (guard.SkippedSourceName: a final dot or space, a lone surrogate, and on a NAS (nas true) a file with a bare
// device name such as NUL, a candidate the weekly check drops unless the nightly pass reported it skipped, P273), so
// the weekly full check can skip what the nightly rerun skips (P159, P184, #97). A
// folder with such a name is listed once and not entered. Links and reparse points are not followed. A folder that
// cannot be listed is skipped: the check itself reports what it cannot read. The result is sorted. Only a
// cancelled ctx is an error.
func OddNames(ctx context.Context, root string, nas bool) ([]OddName, error) {
	var out []OddName
	var walk func(rel string) error
	walk = func(rel string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := os.ReadDir(JoinRel(root, rel))
		if err != nil {
			return nil
		}
		prefix := ""
		if rel != "" {
			prefix = rel + "/"
		}
		for _, e := range entries {
			name := e.Name()
			if guard.SkippedSourceName(name, e.IsDir(), nas) {
				// A name that is not valid UTF-8 is always a bad name and never entered, so rel itself is valid.
				out = append(out, OddName{Path: prefix + guard.LoggedName(name), Folder: e.IsDir()})
				continue
			}
			if e.IsDir() && e.Type()&fs.ModeSymlink == 0 {
				if err := walk(prefix + name); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
