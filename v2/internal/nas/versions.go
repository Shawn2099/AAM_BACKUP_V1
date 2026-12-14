// Package nas: the `_versions` folder that holds files replaced or deleted by rclone --backup-dir
// (spec 12 s6.7, s6.8). This file holds the pure path/stamp helpers and the os.Root purge.
package nas

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"aam/internal/buildinfo"
)

// Source modes (spec 03 s13.1 `source.mode`).
const (
	ModeFY         = "fy"
	ModeWholeDrive = "whole_drive"
)

// Clock check results passed in PurgeInput.ClockResult (spec 12 s6.8 step 1).
const (
	ClockOK         = "OK"
	ClockSkewed     = "SKEWED"
	ClockUnverified = "UNVERIFIED"
)

const (
	versionsName = "_versions"
	stampLayout  = "2006-01-02_1504"
	// istFallbackOffset is used only if the Asia/Kolkata zone cannot be loaded (Windows Server 2016 may
	// lack the zone database). India has no DST, so a fixed +05:30 is exact for every AAM date.
	istFallbackOffset = 5*3600 + 30*60
)

var (
	istOnce sync.Once
	istLoc  *time.Location
)

// istZone returns Asia/Kolkata, or a fixed +05:30 zone when the zone database is missing.
func istZone() *time.Location {
	istOnce.Do(func() {
		loc, err := time.LoadLocation(buildinfo.Zone)
		if err != nil {
			loc = time.FixedZone("IST", istFallbackOffset)
		}
		istLoc = loc
	})
	return istLoc
}

var (
	fyStampRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}_\d{4})_FY\d{2}-\d{2}$`)
	plainRe   = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}_\d{4})$`)
)

// PurgeInput carries the clock of the run and the instant the age is measured against.
type PurgeInput struct {
	Now         time.Time
	ClockResult string
}

// PurgeResult is what the post-phase purge did. Errors are warnings only.
type PurgeResult struct {
	Root    string
	Skipped string
	Purged  []string
	Failed  []PurgeFailure
	Kept    int
}

// PurgeFailure is one stamp folder that could not be removed.
type PurgeFailure struct {
	Name  string
	Error string
}

// VersionsRoot returns the `_versions` folder for a mirror root (s6.7).
// fy: root + `\_versions`; whole_drive: parent of root + `\_versions`.
func VersionsRoot(root, mode string) string {
	base := strings.TrimRight(root, `\`)
	if mode == ModeWholeDrive {
		if i := strings.LastIndex(base, `\`); i >= 0 {
			base = base[:i]
		}
	}
	return base + `\` + versionsName
}

// VersionsDir returns the --backup-dir value for one occurrence (s6.7), stamp in IST.
// fy: VersionsRoot + `\` + stamp + `_` + fy; whole_drive: VersionsRoot + `\` + stamp.
func VersionsDir(root, mode, fy string, syncStartedAt time.Time) string {
	stamp := syncStartedAt.In(istZone()).Format(stampLayout)
	dir := VersionsRoot(root, mode) + `\` + stamp
	if mode == ModeFY {
		dir += "_" + fy
	}
	return dir
}

// ParseStamp parses a `_versions` child name for the given mode (s6.8). Not ok for any other name.
func ParseStamp(name, mode string) (time.Time, bool) {
	var m []string
	switch mode {
	case ModeFY:
		m = fyStampRe.FindStringSubmatch(name)
	case ModeWholeDrive:
		m = plainRe.FindStringSubmatch(name)
	default:
		return time.Time{}, false
	}
	if m == nil {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(stampLayout, m[1], istZone())
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// civilDay returns the IST calendar date of t as a day number (days since 1970-01-01), so that
// subtracting two of them counts civil days regardless of the clock time.
func civilDay(t time.Time) int64 {
	d := t.In(istZone())
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400
}

// PurgeVersions removes stamp folders under versionsRoot older than retentionDays civil days
// (IST), confined with os.Root (s6.8). Skipped reasons: "clock_skewed", "absent", "unreadable".
func PurgeVersions(versionsRoot, mode string, retentionDays int, in PurgeInput) PurgeResult {
	res := PurgeResult{Root: versionsRoot}
	if in.ClockResult == ClockSkewed {
		res.Skipped = "clock_skewed"
		return res
	}

	r, err := os.OpenRoot(versionsRoot)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			res.Skipped = "absent"
		} else {
			res.Skipped = "unreadable"
			res.Failed = append(res.Failed, PurgeFailure{Name: versionsRoot, Error: err.Error()})
		}
		return res
	}
	defer func() { _ = r.Close() }()

	dir, err := r.Open(".")
	if err != nil {
		res.Skipped = "unreadable"
		res.Failed = append(res.Failed, PurgeFailure{Name: versionsRoot, Error: err.Error()})
		return res
	}
	entries, err := dir.ReadDir(-1)
	_ = dir.Close()
	if err != nil {
		res.Skipped = "unreadable"
		res.Failed = append(res.Failed, PurgeFailure{Name: versionsRoot, Error: err.Error()})
		return res
	}

	today := civilDay(in.Now)
	for _, e := range entries {
		name := e.Name()
		// Lstat, never Stat: a symlink or junction (ModeIrregular) is kept and never followed.
		info, err := r.Lstat(name)
		if err != nil || !info.IsDir() || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			res.Kept++
			continue
		}
		stamp, ok := ParseStamp(name, mode)
		if !ok {
			res.Kept++
			continue
		}
		ageDays := today - civilDay(stamp)
		if ageDays < int64(retentionDays) {
			res.Kept++
			continue
		}
		if err := r.RemoveAll(name); err != nil {
			res.Failed = append(res.Failed, PurgeFailure{Name: name, Error: err.Error()})
			continue
		}
		res.Purged = append(res.Purged, name)
	}
	return res
}
