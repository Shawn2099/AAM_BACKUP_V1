package source

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"

	"aam/internal/winsys"
)

// JoinRel joins a source root and an rclone object path ('/' separated) without cleaning the root: a snapshot
// root such as \\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy3\ or a volume root E:\ is kept as it is.
func JoinRel(root, rel string) string {
	rel = strings.TrimLeft(strings.ReplaceAll(rel, "/", `\`), `\`)
	if rel == "" {
		return root
	}
	if strings.HasSuffix(root, `\`) || strings.HasSuffix(root, "/") {
		return root + rel
	}
	return root + `\` + rel
}

// ProbeReadable is the program's own test of a path that rclone could not read (ARCHITECTURE s6 [d6]): a file
// is opened with the default sharing, one byte is read, and Windows is asked whether another handle holds an
// exclusive lock on any byte range of it (winsys.RangeLocked, #53: a database lock need not cover byte 0); a
// folder is listed. readable is true when that works and also when the path does not exist at the source (a
// destination-only path cannot be a source-read error). It is false only for a real read error (denied, sharing
// violation, lock, I/O); detail then holds the error. A lock test that fails for another reason proves nothing
// and leaves the file readable, so the rerun stays refused (fail safe).
func ProbeReadable(root, rel string, folder bool) (readable bool, detail string) {
	p := JoinRel(root, rel)
	if folder {
		f, err := os.Open(p)
		if err != nil {
			return missingOr(err)
		}
		defer f.Close()
		if _, err := f.ReadDir(1); err != nil && !errors.Is(err, io.EOF) {
			return false, err.Error()
		}
		return true, ""
	}
	f, err := os.Open(p)
	if err != nil {
		return missingOr(err)
	}
	defer f.Close()
	var b [1]byte
	if _, err := f.Read(b[:]); err != nil && !errors.Is(err, io.EOF) {
		return false, err.Error()
	}
	if locked, err := winsys.RangeLocked(f); locked {
		return false, "byte range locked by another program"
	} else if err != nil {
		return true, "lock check: " + err.Error()
	}
	return true, ""
}

func missingOr(err error) (bool, string) {
	if errors.Is(err, fs.ErrNotExist) {
		return true, "not_found"
	}
	return false, err.Error()
}
