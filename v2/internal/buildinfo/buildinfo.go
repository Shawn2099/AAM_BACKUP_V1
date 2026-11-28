// Package buildinfo holds build-time metadata, embedded tzdata, and shared IST timestamp helpers.
package buildinfo

import (
	"fmt"
	"sync"
	"time"
)

// Build-time metadata overridden via -ldflags -X.
var (
	Version   = "0.0.0-dev"
	Commit    = "unknown"
	BuildDate = ""
)

// Zone is the canonical IANA timezone for all AAM dates and schedules.
const Zone = "Asia/Kolkata"

var (
	istOnce sync.Once
	istLoc  *time.Location
)

// IST returns the Asia/Kolkata time.Location loaded from embedded tzdata.
func IST() *time.Location {
	istOnce.Do(func() {
		loc, err := time.LoadLocation(Zone)
		if err != nil {
			panic(fmt.Sprintf("buildinfo: load %s: %v", Zone, err))
		}
		istLoc = loc
	})
	return istLoc
}

// TS formats t in IST truncated to second precision as RFC3339.
func TS(t time.Time) string {
	return t.In(IST()).Truncate(time.Second).Format(time.RFC3339)
}

// ParseTS parses an RFC3339 timestamp and converts it to IST.
func ParseTS(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.In(IST()), nil
}

// String returns the human-readable version banner.
func String() string {
	return fmt.Sprintf("aam %s (commit %s, built %s)", Version, Commit, BuildDate)
}
