package source

import (
	"context"
	"io/fs"
	"os"
	"sort"
	"strings"
)

// OddName is a file or folder in the source whose name ends in a dot or a space (P159).
type OddName struct {
	Path   string // relative to the walk root, '/' separated
	Folder bool
}

// OddNames walks root and lists every file or folder whose own name ends in a dot or a space (P159, P184), so the
// weekly full check can skip what the nightly rerun skips. A folder with such a name is listed once and not
// entered. Links and reparse points are not followed. A folder that cannot be listed is skipped: the check itself
// reports what it cannot read. The result is sorted. Only a cancelled ctx is an error.
func OddNames(ctx context.Context, root string) ([]OddName, error) {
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
		for _, e := range entries {
			name := e.Name()
			p := name
			if rel != "" {
				p = rel + "/" + name
			}
			if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
				out = append(out, OddName{Path: p, Folder: e.IsDir()})
				continue
			}
			if e.IsDir() && e.Type()&fs.ModeSymlink == 0 {
				if err := walk(p); err != nil {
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
