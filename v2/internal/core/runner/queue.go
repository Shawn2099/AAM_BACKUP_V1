package runner

import (
	"context"
	"time"

	"aam/internal/store"
)

var (
	heavyJobs = []string{"backup", "weekly_audit"}
	lightJobs = []string{"weekly_report", "monthly_report", "maintenance"}
)

func (r *Runner) nextRunnable(ctx context.Context, jobs []string, now time.Time) (*store.Run, error) {
	return r.d.Store.NextRunnable(ctx, jobs, now)
}

func (r *Runner) earliestNotBefore(ctx context.Context, jobs []string) (*time.Time, error) {
	return r.d.Store.EarliestNotBefore(ctx, jobs)
}
