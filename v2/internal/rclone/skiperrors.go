package rclone

import (
	"regexp"
	"strconv"
	"strings"

	"aam/internal/core/guard"
)

// SkipKind says whether a skipped path is a file or a folder (with everything below it).
type SkipKind string

const (
	SkipFile   SkipKind = "file"
	SkipFolder SkipKind = "folder"
)

// SkipCandidate is a path that failed to read at the source and may be excluded from the rerun.
type SkipCandidate struct {
	Path string   // rclone object: relative to the sync root, with '/'
	Kind SkipKind // file or folder
	Msg  string   // the log message that named it
	// Unsupported is true when the path has a name Windows cannot hand to rclone (ends in a dot or a space or
	// holds a lone surrogate: guard.UnsupportedNameError, P159, #61) or the NAS share refuses (a bare device name
	// such as NUL: deviceNameRename, #62). Such a path is skipped without a source probe (the probe cannot open it
	// either and reads it as missing) and is not a locked file: it is listed in its own mail, not in AAM-LCK-01.
	Unsupported bool
}

// CappedCount is the number of candidates that count toward the rerun cap: locked or unreadable files only.
// Names ending in a dot or a space do not count (P159, P184): they are never a sign of a broken source.
func (c Classification) CappedCount() int {
	n := 0
	for _, x := range c.Candidates {
		if !x.Unsupported {
			n++
		}
	}
	return n
}

// Classification is the sorting of a log's error lines for the skip rerun.
type Classification struct {
	// Candidates are proven source-read errors with an object and no destination companion line.
	Candidates []SkipCandidate
	// Unknown are error lines that are not proven source-read errors (and orphan companion lines, root
	// errors). One of them makes the pass ineligible for the rerun.
	Unknown []ErrLine
	// DestCompanion are source-looking error lines whose object has a destination companion line
	// (`Not deleting source as copy failed`, `Couldn't move`, `Couldn't delete`): destination trouble.
	DestCompanion []ErrLine
	// StatsGap is true when the log cannot account for every error: no stats object, or stats.errors is
	// higher than the error lines seen (a torn or cut log). The pass is then ineligible.
	StatsGap       bool
	StatsGapDetail string
}

// ClassifyDetailed sorts ev's error lines. See ClassifySourceErrors for the rule.
func ClassifyDetailed(ev Evidence) Classification {
	var c Classification
	companionObj := map[string]bool{}
	for _, e := range ev.Companions {
		companionObj[objKey(e.Object)] = true
	}
	primaryObj := map[string]bool{}
	for _, e := range ev.Errors {
		primaryObj[objKey(e.Object)] = true
	}
	seen := map[string]bool{}
	for _, e := range ev.Errors {
		if path, ok := deviceNameRename(e); ok {
			// #62: the NAS share refused a bare device name such as NUL. A destination line, but only the name is
			// at fault: the file is skipped and named like a source name rclone cannot open.
			switch k := string(SkipFile) + "\x00" + path; {
			case companionObj[objKey(e.Object)]:
				c.DestCompanion = append(c.DestCompanion, e)
			case !seen[k]:
				seen[k] = true
				c.Candidates = append(c.Candidates, SkipCandidate{Path: path, Kind: SkipFile, Msg: e.Msg, Unsupported: true})
			}
			continue
		}
		kind, ok := sourceReadKind(e, ev.SourceRoot)
		switch {
		case !ok || e.Object == "":
			c.Unknown = append(c.Unknown, e)
		case companionObj[objKey(e.Object)]:
			c.DestCompanion = append(c.DestCompanion, e)
		default:
			k := string(kind) + "\x00" + e.Object
			if !seen[k] {
				seen[k] = true
				c.Candidates = append(c.Candidates, SkipCandidate{Path: e.Object, Kind: kind, Msg: e.Msg,
					Unsupported: guard.UnsupportedNameError(e.Level, e.Msg, e.Object)})
			}
		}
	}
	// A companion line whose object has no primary error line is destination trouble that no candidate
	// explains (for example `Couldn't move: mkdir _versions\...` for every changed file): unknown.
	for _, e := range ev.Companions {
		if !primaryObj[objKey(e.Object)] {
			c.Unknown = append(c.Unknown, e)
		}
	}
	c.Unknown = append(c.Unknown, ev.RootErrors...)
	c.Unknown = append(c.Unknown, ev.Fatal...)

	switch {
	case ev.Stats == nil:
		c.StatsGap, c.StatsGapDetail = true, "no stats object in the log"
	case ev.Stats.Errors > int64(ev.ErrorLineCount()):
		c.StatsGap = true
		c.StatsGapDetail = "stats.errors=" + strconv.FormatInt(ev.Stats.Errors, 10) + " but " + strconv.Itoa(ev.ErrorLineCount()) + " error lines seen"
	}
	return c
}

// ClassifySourceErrors implements the proven part of ARCHITECTURE section 6. A candidate is an error line
// that (1) matches a source-read message seen in the experiments:
//
//	file:   `Failed to copy: failed to open source object:`, `Failed to copy: read <path>:` (the path must
//	        end with the object and, when ev.SourceRoot is set, start with it), `Failed to calculate src hash`
//	folder: `failed to open directory`, `error reading source directory`
//
// (2) has a non-empty object, and (3) has no destination companion line for the same object. Everything else
// (including lines with a companion, orphan companion lines, root and fatal errors) is returned in unknown.
// The message alone is never enough: the caller must also probe each candidate at the source.
func ClassifySourceErrors(ev Evidence) (candidates []SkipCandidate, unknown []ErrLine) {
	c := ClassifyDetailed(ev)
	unknown = append(unknown, c.Unknown...)
	unknown = append(unknown, c.DestCompanion...)
	return c.Candidates, unknown
}

func objKey(o string) string { return strings.ToLower(o) }

const (
	msgCopyOpenSource = "Failed to copy: failed to open source object:"
	msgCopyRead       = "Failed to copy: read "
	msgSrcHash        = "Failed to calculate src hash"
	msgOpenDir        = "failed to open directory"
	msgReadSrcDir     = "error reading source directory"
)

// sourceReadKind reports whether e matches a proven source-read message, and which kind.
func sourceReadKind(e ErrLine, sourceRoot string) (SkipKind, bool) {
	if e.Level != "error" {
		return "", false
	}
	m := e.Msg
	switch {
	case strings.HasPrefix(m, msgCopyOpenSource), strings.HasPrefix(m, msgSrcHash):
		return SkipFile, true
	case strings.HasPrefix(m, msgCopyRead):
		if readPathUnderSource(m[len(msgCopyRead):], e.Object, sourceRoot) {
			return SkipFile, true
		}
		return "", false
	case strings.HasPrefix(m, msgOpenDir), strings.HasPrefix(m, msgReadSrcDir):
		return SkipFolder, true
	}
	return "", false
}

// msgPartialRename is rclone's message when the finished partial file cannot be renamed to its real name.
const msgPartialRename = "partial file rename failed:"

// partialObject is the object rclone names in that message: the partial file `<path>.<8 hex>.aampartial`.
var partialObject = regexp.MustCompile(`^(.+)\.[0-9a-f]{8}` + regexp.QuoteMeta(PartialSuffix) + `$`)

// deviceNameRename reports whether e is the NAS share's refusal of a bare reserved device name (#62), as in
//
//	msg    partial file rename failed: CreateFile \\?\UNC\nas\share\FY26-27\WeirdNames\NUL: Access is denied.
//	object WeirdNames/NUL.b5cf14f1.aampartial
//
// and returns the file's path: the object without the partial suffix. The last name must be a device name
// (guard.ReservedDeviceName) and the message must name that same path; any other rename failure is not matched
// and stays an unknown error. The Windows error text after the path is not read: it depends on the language.
func deviceNameRename(e ErrLine) (string, bool) {
	if e.Level != "error" || !strings.HasPrefix(e.Msg, msgPartialRename) {
		return "", false
	}
	m := partialObject.FindStringSubmatch(e.Object)
	if m == nil {
		return "", false
	}
	path := m[1]
	if !guard.ReservedDeviceName(path[strings.LastIndex(path, "/")+1:]) {
		return "", false
	}
	if !strings.Contains(normWinPath(e.Msg), `\`+normWinPath(path)+": ") {
		return "", false
	}
	return path, true
}

// readPathUnderSource checks the `<path>: <error>` rest of a `Failed to copy: read` message: the path must end
// with the object and, when a source root is known, begin with that root.
func readPathUnderSource(rest, object, sourceRoot string) bool {
	if object == "" {
		return false
	}
	norm := normWinPath(rest)
	obj := normWinPath(object)
	idx := strings.Index(norm, "\\"+obj+": ")
	if idx < 0 {
		return false
	}
	if sourceRoot == "" {
		return true
	}
	root := strings.TrimRight(normWinPath(sourceRoot), `\`)
	return norm[:idx] == root
}

// normWinPath lowercases, turns '/' into '\', and drops a leading \\?\ or //?/ prefix.
func normWinPath(p string) string {
	p = strings.ToLower(strings.ReplaceAll(p, "/", `\`))
	if strings.HasPrefix(p, `\\?\unc\`) {
		return `\\` + p[len(`\\?\unc\`):]
	}
	return strings.TrimPrefix(p, `\\?\`)
}
