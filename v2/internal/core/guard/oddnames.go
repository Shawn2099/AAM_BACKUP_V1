package guard

import (
	"strings"
	"unicode/utf8"
)

// Names Windows cannot hand to rclone (P159, experiment E4 in docs/experiments/2026-12-03_rclone_flags_trialbox.md).
//
// A file or folder whose name ends in a dot or a space can exist on NTFS (created through a \\?\ path) but rclone
// v1.76.0 cannot open it: the copy fails with `Failed to copy: failed to open source object: ...` and a folder
// with `error reading source directory: ...`, the run exits 1 and rclone applies no deletions that night. The
// program skips such names with the exclude rerun, lists them in one mail and does not count them as locked files.
//
// Two more classes are bad names in the same way (2.1, #61 and #62):
//   - A name holding a lone UTF-16 surrogate. NTFS allows it; rclone turns the name into UTF-8 with the three bytes
//     of the surrogate each replaced by U+FFFD, so the name it then opens does not exist. The log names the object
//     in that form, for a file (`Failed to copy: failed to open source object: ...`) and for a folder
//     (`error reading source directory: directory not found`).
//   - A bare reserved device name (NUL, CON, PRN, AUX, COM1-COM9, LPT1-LPT9, any case, no extension). NTFS stores
//     it through a \\?\ path and the cloud takes it, but a Windows file share refuses the final rename of the
//     partial file: `partial file rename failed: CreateFile \\?\UNC\...\NUL: Access is denied.`, a destination
//     line that rclone/skiperrors.go turns into a candidate. With an extension (`CON.txt`) it copies everywhere.

// Source-read message prefixes of rclone v1.76.0 that name such a path in the log's object field. Only the prefix
// is matched: the Windows error text after it depends on the system language.
const (
	oddMsgOpenSource = "Failed to copy: failed to open source object:"
	oddMsgReadSrcDir = "error reading source directory"
)

// loneSurrogate is a lone UTF-16 surrogate in the form rclone logs it: its three UTF-8 bytes, each replaced by
// U+FFFD. One U+FFFD alone is a legal character in a name and does not match.
const loneSurrogate = "\uFFFD\uFFFD\uFFFD"

// UnsupportedName reports whether a '/'-separated path relative to the sync root has a segment (file or folder
// name) that rclone cannot read at the source: it ends in a dot or a space, or holds a lone surrogate as rclone
// logs it. "." and ".." segments are not names and never match.
//
// A reserved device name is not matched here: rclone reads NUL at the source, and a locked file under a folder
// named Aux must still be probed and counted as locked. Only the NAS's rename refusal makes a device name a bad
// name (ReservedDeviceName, used by rclone/skiperrors.go).
func UnsupportedName(path string) bool {
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		if finalDotOrSpace(seg) {
			return true
		}
		if strings.Contains(seg, loneSurrogate) {
			return true
		}
	}
	return false
}

// finalDotOrSpace reports whether one name ends in a dot or a space.
func finalDotOrSpace(name string) bool {
	last := name[len(name)-1]
	return last == '.' || last == ' '
}

// ReservedDeviceName reports whether one name (not a path) is a bare Windows device name: NUL, CON, PRN, AUX,
// COM1-COM9 or LPT1-LPT9, in any case, with nothing before or after it. "CON.txt" and "NUL2" are not.
func ReservedDeviceName(name string) bool {
	switch strings.ToUpper(name) {
	case "NUL", "CON", "PRN", "AUX":
		return true
	}
	if len(name) == 4 && name[3] >= '1' && name[3] <= '9' {
		switch strings.ToUpper(name[:3]) {
		case "COM", "LPT":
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

// LoggedName is one source name (as os.ReadDir gives it) in the form rclone v1.76.0 logs it and matches it in an
// exclude rule: each byte that is not valid UTF-8 becomes U+FFFD. A lone surrogate comes from os.ReadDir as its
// three WTF-8 bytes, so it becomes the three U+FFFD that UnsupportedName matches (#61, #97). A valid name is
// returned as it is.
func LoggedName(name string) string {
	if utf8.ValidString(name) {
		return name
	}
	var b strings.Builder
	for i := 0; i < len(name); {
		r, n := utf8.DecodeRuneInString(name[i:])
		if r == utf8.RuneError && n == 1 {
			b.WriteRune(utf8.RuneError)
		} else {
			b.WriteString(name[i : i+n])
		}
		i += n
	}
	return b.String()
}

// SkippedSourceName reports whether one source entry, by its own raw name as os.ReadDir gives it, is a bad name that
// the nightly pass skips, so the weekly check may skip it too (#97, P273). The decision is made on the raw name, never
// on its logged form: a name that is not valid UTF-8 (a lone surrogate, which os.ReadDir gives as WTF-8 bytes) or a
// name ending in a dot or a space. A valid name that merely holds U+FFFD characters is copied by the nightly pass and
// must be checked, even though its logged form looks like a lone surrogate. On a NAS (nas true) a file with a bare
// device name is listed too (#62), but only as a candidate: the share may take the name, so the weekly check keeps it
// out only when the nightly pass reported it skipped (KeepWeeklyExclude). A folder with a device name is not one (see
// UnsupportedName).
func SkippedSourceName(name string, folder, nas bool) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if !utf8.ValidString(name) || finalDotOrSpace(name) {
		return true
	}
	return nas && !folder && ReservedDeviceName(name)
}

// KeepWeeklyExclude reports whether one bad name the source walk listed (SkippedSourceName; path in logged form,
// '/' separated, relative to the pass root) stays in the weekly check's exclude list (P273). A name ending in a dot
// or a space and a lone surrogate always stay: the nightly pass can never copy them. A file with a bare device name
// stays only when the nightly pass reported it skipped: reported is the unsupported_names list of the newest
// finished backup pass of the same destination and year, matched ignoring letter case. A share that takes the name
// (Samba) copies the file, so the check must compare it; nil reported (no row, no list, unreadable) keeps none.
func KeepWeeklyExclude(path string, folder bool, reported []string) bool {
	if folder || !ReservedDeviceName(path[strings.LastIndex(path, "/")+1:]) {
		return true
	}
	for _, r := range reported {
		if strings.EqualFold(r, path) {
			return true
		}
	}
	return false
}
