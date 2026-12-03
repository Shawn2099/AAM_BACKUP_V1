package guard

import "strings"

// Names Windows cannot hand to rclone (P159, experiment E4 in docs/experiments/2026-12-03_rclone_flags_trialbox.md).
//
// A file or folder whose name ends in a dot or a space can exist on NTFS (created through a \\?\ path) but rclone
// v1.76.0 cannot open it: the copy fails with `Failed to copy: failed to open source object: ...` and a folder
// with `error reading source directory: ...`, the run exits 1 and rclone applies no deletions that night. The
// program skips such names with the exclude rerun, lists them in one mail and does not count them as locked files.

// Source-read message prefixes of rclone v1.76.0 that name such a path in the log's object field. Only the prefix
// is matched: the Windows error text after it depends on the system language.
const (
	oddMsgOpenSource = "Failed to copy: failed to open source object:"
	oddMsgReadSrcDir = "error reading source directory"
)

// UnsupportedName reports whether a '/'-separated path relative to the sync root has a segment (file or folder
// name) ending in a dot or a space. "." and ".." segments are not names and never match.
func UnsupportedName(path string) bool {
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		if last := seg[len(seg)-1]; last == '.' || last == ' ' {
			return true
		}
	}
	return false
}

// UnsupportedNameError reports whether one error-level rclone log line (its msg and object fields) is the
// source-read failure of a path with an unsupported name: a source-read message and an object with such a name.
// A line without an object, at another level, or with any other message is not one (it stays a real error).
func UnsupportedNameError(level, msg, object string) bool {
	if level != "error" || object == "" {
		return false
	}
	if !strings.HasPrefix(msg, oddMsgOpenSource) && !strings.HasPrefix(msg, oddMsgReadSrcDir) {
		return false
	}
	return UnsupportedName(object)
}
