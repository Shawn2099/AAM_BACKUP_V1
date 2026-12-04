package rclone

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Messages of rclone v1.76.0 that the run rules rely on. They are not documented as stable; the pinned
// version and the golden logs in testdata/real are the authority (docs/experiments/2026-12-03_local_rclone.md).
const (
	msgMovedIntoBackupDir = "Moved into backup dir" // NAS deletion (operations.go:590)
	msgDeleted            = "Deleted"               // cloud deletion, same code line
	msgRemovingDirectory  = "Removing directory"
	msgRenamedFrom        = `Renamed from "`
	msgNotDeletingFiles   = "not deleting files as there were IO errors"
	msgNotDeletingDirs    = "not deleting directories as there were IO errors"
	msgFailedToSync       = "Failed to sync"
	msgSrcRootError       = "error reading source root directory"
)

// Companion line prefixes: they mark trouble on the destination side for the same object (local exp, finding 3).
var companionPrefixes = []string{
	"Not deleting source as copy failed",
	"Couldn't move",
	"Couldn't delete",
}

var fatalMsgRe = regexp.MustCompile(`(?i)fatal error`)

// ErrLine is one error-level line of a run log.
type ErrLine struct {
	Msg        string
	Object     string
	ObjectType string
	Level      string
}

// Rename is one `Renamed from "<old>"` line: Object is the new name.
type Rename struct {
	From string
	To   string
}

// Evidence is what one rclone sync attempt's JSON log says. Error lines are sorted into groups:
//   - Errors: primary error lines (the ones that decide eligibility for the skip rerun);
//   - Companions: `Not deleting source as copy failed`, `Couldn't move`, `Couldn't delete` (destination trouble);
//   - RootErrors: `error reading source root directory`;
//   - Generic: the always-present harmless lines (`not deleting ... IO errors`, `Attempt n/n failed`, `Failed to sync`);
//   - Fatal: critical-level lines and lines saying "fatal error".
//
// Identical error lines repeated by `--retries` attempts are kept once. Everything not recognised stays in
// Errors, so an unknown text can never disappear.
type Evidence struct {
	Errors     []ErrLine
	Companions []ErrLine
	RootErrors []ErrLine
	Generic    []ErrLine
	Fatal      []ErrLine

	Copied       []string // `Copied (new)` and `Copied (replaced existing)`, distinct
	NASDeleted   []string // distinct objects with msg exactly "Moved into backup dir"
	CloudDeleted []string // distinct objects with msg exactly "Deleted"
	Renames      []Rename
	RemovedDirs  []string
	// SourceDuplicates are the objects of "Duplicate object found in source" lines (U1), distinct; "" when a
	// line named none. Each line is also kept in Errors, so the attempt is never clean.
	SourceDuplicates []string

	Stats *Stats // the last stats object in the log (periodic or final); nil when none was seen

	Attempts int // `Attempt n/n failed|succeeded` markers seen
	Lines    int // non-empty lines read
	NonJSON  int // lines that were not JSON (including a torn last line)
	TornLast bool

	// SourceRoot is set by the caller (not by the parser): the root rclone read from, as it passes it
	// (the drive path or the snapshot path). It lets ClassifySourceErrors check `read <path>` messages.
	SourceRoot string
}

// HasFatal reports a fatal error: a stats object with fatalError, or a critical or "fatal error" line.
func (ev Evidence) HasFatal() bool {
	return len(ev.Fatal) > 0 || (ev.Stats != nil && ev.Stats.FatalError)
}

// HasSourceRootError reports an `error reading source root directory` line.
func (ev Evidence) HasSourceRootError() bool { return len(ev.RootErrors) > 0 }

// ErrorLineCount is the number of distinct error lines of every group except Generic.
func (ev Evidence) ErrorLineCount() int {
	return len(ev.Errors) + len(ev.Companions) + len(ev.RootErrors) + len(ev.Fatal)
}

type evSets struct {
	err, comp, root, gen, fat, copied, nas, cloud, dirs, dup map[string]bool
}

// ParseRunEvidence reads one attempt's rclone JSON log. It never panics: non-JSON lines and a torn last line
// are counted and skipped. It returns an error only when the reader fails (other than EOF).
func ParseRunEvidence(log io.Reader) (Evidence, error) {
	var ev Evidence
	seen := evSets{
		err: map[string]bool{}, comp: map[string]bool{}, root: map[string]bool{}, gen: map[string]bool{},
		fat: map[string]bool{}, copied: map[string]bool{}, nas: map[string]bool{}, cloud: map[string]bool{},
		dirs: map[string]bool{}, dup: map[string]bool{},
	}
	br := bufio.NewReaderSize(log, 64*1024)
	var readErr error
	for {
		line, complete, err := readLogLine(br)
		if len(line) > 0 || complete {
			ev.addLine(line, complete, seen)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			break
		}
	}
	return ev, readErr
}

// readLogLine returns one line without its newline. complete is true when a newline ended it. Lines longer
// than MaxLogLineBytes are cut (the rest is discarded) so that a hostile or broken log cannot use all memory.
func readLogLine(br *bufio.Reader) (line []byte, complete bool, err error) {
	var buf []byte
	for {
		part, e := br.ReadSlice('\n')
		if len(buf) < MaxLogLineBytes+1 {
			room := MaxLogLineBytes + 1 - len(buf)
			if len(part) > room {
				part = part[:room]
			}
			buf = append(buf, part...)
		}
		switch {
		case e == nil:
			return bytes.TrimRight(buf, "\r\n"), true, nil
		case errors.Is(e, bufio.ErrBufferFull):
			continue
		default:
			return buf, false, e
		}
	}
}

func (ev *Evidence) addLine(raw []byte, complete bool, s evSets) {
	l := ParseLine(raw)
	if l.NonJSON {
		ev.Lines++
		ev.NonJSON++
		if !complete {
			ev.TornLast = true
		}
		return
	}
	if l.Msg == "" && l.Level == "" && l.Stats == nil {
		return // blank or empty object
	}
	ev.Lines++
	if l.Stats != nil {
		cp := *l.Stats
		ev.Stats = &cp
	}
	if attemptMarkerRe.MatchString(l.Msg) {
		ev.Attempts++
		ev.addGeneric(l, s)
		return
	}
	if IsSourceDuplicateLine(l) {
		// A NOTICE at exit 0, yet one source file was neither copied nor checked (U1): an error line.
		if !s.dup[l.Object] {
			s.dup[l.Object] = true
			ev.SourceDuplicates = append(ev.SourceDuplicates, l.Object)
		}
		ev.addErrorLine(l, s)
		return
	}
	switch l.Level {
	case "error", "critical":
		ev.addErrorLine(l, s)
	case "info":
		ev.addInfoLine(l, s)
	default:
		if strings.HasPrefix(l.Msg, msgFailedToSync) {
			ev.addGeneric(l, s) // the closing notice
		}
	}
}

func (ev *Evidence) addGeneric(l LogLine, s evSets) {
	e := toErrLine(l)
	if k := errKey(e); !s.gen[k] {
		s.gen[k] = true
		ev.Generic = append(ev.Generic, e)
	}
}

func toErrLine(l LogLine) ErrLine {
	return ErrLine{Msg: l.Msg, Object: l.Object, ObjectType: l.ObjectType, Level: l.Level}
}

func errKey(e ErrLine) string {
	return e.Level + "\x00" + e.ObjectType + "\x00" + e.Object + "\x00" + e.Msg
}

func (ev *Evidence) addErrorLine(l LogLine, s evSets) {
	e := toErrLine(l)
	k := errKey(e)
	switch {
	case l.Level == "critical" || fatalMsgRe.MatchString(l.Msg):
		if !s.fat[k] {
			s.fat[k] = true
			ev.Fatal = append(ev.Fatal, e)
		}
	case strings.HasPrefix(l.Msg, msgFailedToSync), l.Msg == msgNotDeletingFiles, l.Msg == msgNotDeletingDirs:
		ev.addGeneric(l, s)
	case strings.HasPrefix(l.Msg, msgSrcRootError):
		if !s.root[k] {
			s.root[k] = true
			ev.RootErrors = append(ev.RootErrors, e)
		}
	case hasAnyPrefix(l.Msg, companionPrefixes):
		if !s.comp[k] {
			s.comp[k] = true
			ev.Companions = append(ev.Companions, e)
		}
	default:
		if !s.err[k] {
			s.err[k] = true
			ev.Errors = append(ev.Errors, e)
		}
	}
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func (ev *Evidence) addInfoLine(l LogLine, s evSets) {
	if l.Object == "" {
		return
	}
	switch {
	case l.Msg == msgMovedIntoBackupDir:
		if !s.nas[l.Object] {
			s.nas[l.Object] = true
			ev.NASDeleted = append(ev.NASDeleted, l.Object)
		}
	case l.Msg == msgDeleted:
		if !s.cloud[l.Object] {
			s.cloud[l.Object] = true
			ev.CloudDeleted = append(ev.CloudDeleted, l.Object)
		}
	case strings.HasPrefix(l.Msg, "Copied (new)"), strings.HasPrefix(l.Msg, "Copied (replaced existing)"):
		if !s.copied[l.Object] {
			s.copied[l.Object] = true
			ev.Copied = append(ev.Copied, l.Object)
		}
	case strings.HasPrefix(l.Msg, msgRenamedFrom):
		from := strings.TrimPrefix(l.Msg, "Renamed from ")
		if u, err := strconv.Unquote(from); err == nil {
			from = u
		}
		ev.Renames = append(ev.Renames, Rename{From: from, To: l.Object})
	case l.Msg == msgRemovingDirectory:
		if !s.dirs[l.Object] {
			s.dirs[l.Object] = true
			ev.RemovedDirs = append(ev.RemovedDirs, l.Object)
		}
	}
}
