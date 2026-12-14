//go:build livebox

package livebox

import (
	"time"

	"aam/internal/buildinfo"
)

// RunLogsPastRetention reports whether the run-log folder named oldest (YYYY-MM-DD) is older than the product
// keeps it (GO-RET-01). It is runlog.PurgeOlderThan's rule: a folder is removed when its date plus days calendar
// days is before today's IST date, so a folder exactly days old stays and goes the next day. That is a civil-day
// age of days+1 or more, not "now minus midnight of the folder date is more than days*24h" (which is true for
// the whole last day of the folder's life, after the day's own midnight).
func RunLogsPastRetention(oldest string, now time.Time, days int) bool {
	ist := buildinfo.IST()
	d, err := time.ParseInLocation("2006-01-02", oldest, ist)
	if err != nil {
		return false
	}
	n := now.In(ist)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, ist)
	return d.AddDate(0, 0, days).Before(today)
}
