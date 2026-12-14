package runner

import (
	"os"
	"strings"

	"aam/internal/runlog"
)

// LockedPathsCap is the number of locked paths the run detail lists inline (spec 07 s6.8.3, 17 s6.9).
// The value is the one D-103 chose and the web run page uses. Beyond it the full list goes to locked.txt.
const LockedPathsCap = 20

// lockedFileName is the run-folder file that holds every locked path of a transfer (runlog fixed file).
const lockedFileName = "locked.txt"

// recordLockedEvidence writes the locked-file evidence of one transfer into detail (spec 07 s6.8.3):
// detail.locked_count is the number of distinct locked paths and detail.locked_paths the first
// LockedPathsCap of them. When the count exceeds the cap, every path is written to locked.txt in the
// run folder, one per line. An error means the evidence is incomplete; the caller then leaves both keys
// out, so the row reads as unknown and not as zero (notify 14 s6.8).
func recordLockedEvidence(detail map[string]any, rdir runlog.Dir, paths []string) error {
	if len(paths) > LockedPathsCap {
		if err := writeLockedFile(rdir, paths); err != nil {
			return err
		}
	}
	inline := make([]string, 0, min(len(paths), LockedPathsCap))
	inline = append(inline, paths[:min(len(paths), LockedPathsCap)]...)
	detail["locked_count"] = len(paths)
	detail["locked_paths"] = inline
	return nil
}

// writeLockedFile writes locked.txt in the run folder: UTF-8, one path per line, all paths.
func writeLockedFile(rdir runlog.Dir, paths []string) error {
	file, err := rdir.File(lockedFileName)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p)
		b.WriteString("\n")
	}
	return os.WriteFile(file, []byte(b.String()), 0o600)
}
