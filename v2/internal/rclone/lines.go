package rclone

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"aam/internal/core/target"
)

var attemptMarkerRe = regexp.MustCompile(`^Attempt (\d+)/(\d+) (failed|succeeded)`)

// Handler receives streaming callbacks while scanning an rclone log.
type Handler interface {
	Copied(path string)
	Progress(p Progress)
}

// Summary aggregates line-class results over the final attempt.
type Summary struct {
	Attempts            int
	FinalAttemptErrors  []LogLine
	FinalErrorCount     int
	FinalNonLockedCount int
	LockedPaths         []string
	NonJSONLines        int
	CopiedCount         int64
}

type segment struct {
	errors      []LogLine
	errCount    int
	nonLocked   int
	lockedPaths []string
	lockedSeen  map[string]bool
}

func newSegment() segment {
	return segment{
		lockedSeen: make(map[string]bool),
	}
}

// Scanner processes parsed rclone LogLines in order.
type Scanner struct {
	handler  Handler
	prev     segment
	cur      segment
	markers  int
	lastStat *Stats
	nonJSON  int
	copied   int64
}

// NewScanner creates a Scanner with an optional streaming Handler.
func NewScanner(h Handler) *Scanner {
	return &Scanner{
		handler: h,
		prev:    newSegment(),
		cur:     newSegment(),
	}
}

// Feed consumes one LogLine in file order.
func (s *Scanner) Feed(l LogLine) {
	if l.Msg == "" && !l.NonJSON && l.Stats == nil && l.Level == "" {
		return
	}
	if l.Stats != nil {
		cp := *l.Stats
		s.lastStat = &cp
	}
	if l.Level == "info" && l.Object != "" && (strings.HasPrefix(l.Msg, "Copied (new)") || strings.HasPrefix(l.Msg, "Copied (replaced existing)")) {
		s.copied++
		if s.handler != nil {
			s.handler.Copied(l.Object)
		}
	}
	if l.NonJSON {
		s.nonJSON++
		return
	}
	if attemptMarkerRe.MatchString(l.Msg) {
		s.markers++
		s.prev = s.cur
		s.cur = newSegment()
		return
	}

	if l.Level == "error" || l.Level == "critical" {
		s.cur.errCount++
		if len(s.cur.errors) < FinalErrorsKept {
			s.cur.errors = append(s.cur.errors, l)
		}
		if isLockedLine(l) {
			low := strings.ToLower(l.Object)
			if !s.cur.lockedSeen[low] {
				s.cur.lockedSeen[low] = true
				s.cur.lockedPaths = append(s.cur.lockedPaths, l.Object)
			}
		} else {
			s.cur.nonLocked++
		}
	}

}

// Finish returns the final Summary and last Stats seen.
func (s *Scanner) Finish() (Summary, *Stats) {
	var seg segment
	if s.markers >= 2 {
		seg = s.prev
	} else if s.markers == 1 {
		seg = mergeSegments(s.prev, s.cur)
	} else {
		seg = s.cur
	}
	return Summary{
		Attempts:            s.markers,
		FinalAttemptErrors:  seg.errors,
		FinalErrorCount:     seg.errCount,
		FinalNonLockedCount: seg.nonLocked,
		LockedPaths:         seg.lockedPaths,
		NonJSONLines:        s.nonJSON,
		CopiedCount:         s.copied,
	}, s.lastStat
}

func mergeSegments(a, b segment) segment {
	out := newSegment()
	out.errCount = a.errCount + b.errCount
	out.nonLocked = a.nonLocked + b.nonLocked
	out.errors = append(out.errors, a.errors...)
	for _, e := range b.errors {
		if len(out.errors) >= FinalErrorsKept {
			break
		}
		out.errors = append(out.errors, e)
	}
	for _, p := range append(append([]string{}, a.lockedPaths...), b.lockedPaths...) {
		low := strings.ToLower(p)
		if !out.lockedSeen[low] {
			out.lockedSeen[low] = true
			out.lockedPaths = append(out.lockedPaths, p)
		}
	}
	return out
}

func isLockedLine(l LogLine) bool {
	if l.Object == "" {
		return false
	}
	low := strings.ToLower(l.Msg)
	for _, txt := range LockedTexts {
		if strings.Contains(low, txt) {
			return true
		}
	}
	return false
}

// RootListing summarizes rclone lsjson --max-depth 1 output.
type RootListing struct {
	MarkerPresent bool
	Others        int
}

// markerPartialRe is rclone's partial file of the marker copy: <name>.<8 hex>.partial (default --partial-suffix).
var markerPartialRe = regexp.MustCompile(`^` + regexp.QuoteMeta(target.MarkerName) + `\.[0-9a-fA-F]{8}\.partial$`)

// ParseLsjsonRoot parses the JSON array from rclone lsjson.
func ParseLsjsonRoot(stdout []byte) (RootListing, error) {
	var items []struct {
		Name  string `json:"Name"`
		IsDir bool   `json:"IsDir"`
	}
	if err := json.Unmarshal(stdout, &items); err != nil {
		return RootListing{}, fmt.Errorf("%w: lsjson: %v", ErrUnparsable, err)
	}
	var out RootListing
	for _, it := range items {
		if it.Name == target.MarkerName && !it.IsDir {
			out.MarkerPresent = true
		} else if !it.IsDir && markerPartialRe.MatchString(it.Name) {
			// A marker write cut off by a power cut leaves rclone's partial file. It is our own leftover, not
			// content: counting it would block the root as "not empty, no marker" (AAM-DST-10, review R1-14).
			continue
		} else {
			out.Others++
		}
	}
	return out, nil
}

// SizeOut holds rclone size --json output.
type SizeOut struct {
	Count int64
	Bytes int64
}

// ParseSizeJSON parses rclone size --json output.
func ParseSizeJSON(stdout []byte) (SizeOut, error) {
	var raw struct {
		Count *int64 `json:"count"`
		Bytes *int64 `json:"bytes"`
	}
	if err := json.Unmarshal(stdout, &raw); err != nil || raw.Count == nil || raw.Bytes == nil {
		return SizeOut{}, fmt.Errorf("%w: size json", ErrUnparsable)
	}
	return SizeOut{Count: *raw.Count, Bytes: *raw.Bytes}, nil
}
