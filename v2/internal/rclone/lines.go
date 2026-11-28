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

// PlanSummary holds dry-run planned operation counts and top delete folders.
type PlanSummary struct {
	Deletes     int64
	Moves       int64
	Copies      int64
	CopyBytes   int64
	DeleteBytes int64
	Folders     map[string]FolderCount
}

// FolderCount holds delete count and bytes for one top-level folder.
type FolderCount struct {
	Deletes int64
	Bytes   int64
}

// Summary aggregates line-class results over the final attempt.
type Summary struct {
	Attempts            int
	FinalAttemptErrors  []LogLine
	FinalErrorCount     int
	FinalNonLockedCount int
	LockedPaths         []string
	MaxDeleteHit        bool
	Plan                PlanSummary
	NonJSONLines        int
	CopiedCount         int64
}

type segment struct {
	errors        []LogLine
	errCount      int
	nonLocked     int
	lockedPaths   []string
	lockedSeen    map[string]bool
	plan          PlanSummary
}

func newSegment() segment {
	return segment{
		lockedSeen: make(map[string]bool),
		plan: PlanSummary{
			Folders: make(map[string]FolderCount),
		},
	}
}

// Scanner processes parsed rclone LogLines in order.
type Scanner struct {
	handler  Handler
	prev     segment
	cur      segment
	markers  int
	lastStat *Stats
	maxDel   bool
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
	if strings.Contains(l.Msg, MaxDeleteText) {
		s.maxDel = true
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

	if l.Level == "notice" {
		switch {
		case strings.HasPrefix(l.Msg, "Skipped delete as --dry-run is set"):
			s.cur.plan.Deletes++
			s.cur.plan.DeleteBytes += l.Size
			top := topFolder(l.Object)
			fc := s.cur.plan.Folders[top]
			fc.Deletes++
			fc.Bytes += l.Size
			s.cur.plan.Folders[top] = fc
		case strings.HasPrefix(l.Msg, "Skipped move as --dry-run is set"):
			s.cur.plan.Moves++
		case strings.HasPrefix(l.Msg, "Skipped copy as --dry-run is set"):
			s.cur.plan.Copies++
			s.cur.plan.CopyBytes += l.Size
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
		MaxDeleteHit:        s.maxDel,
		Plan:                seg.plan,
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
	out.plan.Deletes = a.plan.Deletes + b.plan.Deletes
	out.plan.Moves = a.plan.Moves + b.plan.Moves
	out.plan.Copies = a.plan.Copies + b.plan.Copies
	out.plan.CopyBytes = a.plan.CopyBytes + b.plan.CopyBytes
	out.plan.DeleteBytes = a.plan.DeleteBytes + b.plan.DeleteBytes
	for k, v := range a.plan.Folders {
		out.plan.Folders[k] = v
	}
	for k, v := range b.plan.Folders {
		cur := out.plan.Folders[k]
		cur.Deletes += v.Deletes
		cur.Bytes += v.Bytes
		out.plan.Folders[k] = cur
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

func topFolder(obj string) string {
	norm := strings.ReplaceAll(obj, `\`, "/")
	norm = strings.TrimPrefix(norm, "/")
	idx := strings.IndexByte(norm, '/')
	if idx < 0 {
		return "."
	}
	return norm[:idx]
}

// RootListing summarizes rclone lsjson --max-depth 1 output.
type RootListing struct {
	MarkerPresent bool
	Others        int
}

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
