package source

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Mtime holds the modification time (or missing/error state) of one source file.
type Mtime struct {
	T       time.Time
	Missing bool
	Err     error
}

// Mtimes stats each forward-slash relative path under root using os.Lstat (09 s6.10).
func Mtimes(root string, rel []string) map[string]Mtime {
	out := make(map[string]Mtime, len(rel))
	for _, r := range rel {
		p := filepath.Join(root, filepath.FromSlash(r))
		info, err := os.Lstat(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				out[r] = Mtime{Missing: true}
			} else {
				out[r] = Mtime{Err: err}
			}
			continue
		}
		out[r] = Mtime{T: info.ModTime()}
	}
	return out
}
