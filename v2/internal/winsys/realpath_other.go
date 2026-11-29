//go:build !windows

package winsys

import "path/filepath"

// ResolveFinalPath returns the real path of an existing file or folder, following symlinks.
func ResolveFinalPath(p string) (string, error) {
	return filepath.EvalSymlinks(p)
}
