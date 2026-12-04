package report

import (
	"encoding/json"
	"time"

	"aam/internal/config"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/store"
)

// reasonGap is the status_reason of the MISSED row that stands for missed nights (core/sched, runner.GapRow).
const reasonGap = "gap"

// clipGaps fits each gap row to the period (old finding R8). A gap row is dated at its first missed night and
// stands for detail.missed_count nights of the schedule from there, so its nights can lie partly before or after
// the period: kept as it was, a gap that began the week before hid this week's missed nights (the report said
// PROTECTED), and the earlier week counted nights that were not its own. Each gap row is replaced by a copy dated
// at its first night inside the period, standing for its nights inside the period only; a gap with none is
// dropped. Without a usable schedule the nights cannot be placed, and a gap row is kept as it was when it is
// dated inside the period and dropped otherwise (the behaviour before this fix). Other rows pass unchanged.
func clipGaps(rows []store.Run, spec schedule.Spec, specOK bool, p Period) []store.Run {
	out := make([]store.Run, 0, len(rows))
	for _, r := range rows {
		if status.Status(r.Status) != status.Missed || derefStr(r.StatusReason) != reasonGap {
			out = append(out, r)
			continue
		}
		if !specOK {
			if p.Contains(r.ScheduledFor) {
				out = append(out, r)
			}
			continue
		}
		n := missedCount(parseDetail(r.DetailJSON))
		night := r.ScheduledFor
		var first time.Time
		k := 0
		for i := 0; i < n && night.Before(p.End); i++ {
			if p.Contains(night) {
				if k == 0 {
					first = night
				}
				k++
			}
			next := schedule.Next(spec, night)
			if !next.After(night) {
				break // no later occurrence: the spec has no nights
			}
			night = next
		}
		if k == 0 {
			continue
		}
		c := r
		c.ScheduledFor = first
		c.DetailJSON = withMissedCount(r.DetailJSON, k)
		out = append(out, c)
	}
	return out
}

// backupSchedule is the configured backup schedule of a destination ("" when there is none).
func backupSchedule(cfg *config.Config, target string) string {
	switch {
	case target == "cloud":
		return cfg.Cloud.Schedule
	case target == "nas" && cfg.NAS != nil:
		return cfg.NAS.Schedule
	}
	return ""
}

// withMissedCount returns detail_json with missed_count set to n, other keys kept.
func withMissedCount(detail string, n int) string {
	m := map[string]any{}
	_ = json.Unmarshal([]byte(detail), &m)
	if m == nil {
		m = map[string]any{}
	}
	m["missed_count"] = n
	b, err := json.Marshal(m)
	if err != nil {
		return detail
	}
	return string(b)
}
