package runner

import (
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/store"
)

// HardKillGrace is how long a pass may run past its deadline_at before rclone is killed (spec 07
// s6.4). The spec names it only; 30 min comes from GO_ARCHITECTURE_V3 and is fixed by D-075.
const HardKillGrace = 30 * time.Minute

// transferModeSync is the runs.mode value of every transfer: rclone sync (P43; COPY_ONLY is gone).
const transferModeSync = "SYNC"

// budgetGone reports whether the occurrence deadline leaves no usable budget at now: the remaining
// time is at most BudgetMinRemaining (spec 07 s6.4 head check and transfer-start check). A nil
// deadline never runs out.
func budgetGone(deadline *time.Time, now time.Time) bool {
	return deadline != nil && deadline.Sub(now) <= BudgetMinRemaining
}

// headBudgetGone is the head check before the first phase of row (spec 07 s6.4). Backup and
// weekly_audit rows use budgetGone. Light rows (weekly_report, monthly_report, maintenance) skip the
// head check: spec 07 s6.4 and s6.1 T9 allow MISSED only for backup and weekly_audit, and the
// store refuses MISSED for light jobs (03 s4.1). An overdue light row runs late; its report period
// is derived from scheduled_for, not from the start time (D-235). The caller has checked that
// row.DeadlineAt is set.
func headBudgetGone(row store.Run, now time.Time) bool {
	if row.Job == "backup" || row.Job == "weekly_audit" {
		return budgetGone(row.DeadlineAt, now)
	}
	return false
}

// transferMaxDuration is the --max-duration of a transfer that starts at now (spec 07 s6.4): the
// configured cap, reduced to the whole seconds left before deadline. A nil deadline keeps the cap.
// Callers check budgetGone first, so the remaining time is positive here.
func transferMaxDuration(maxCap time.Duration, deadline *time.Time, now time.Time) time.Duration {
	if deadline == nil {
		return maxCap
	}
	left := deadline.Sub(now) / time.Second * time.Second
	if left < maxCap {
		return left
	}
	return maxCap
}

// stepBudget caps the pre-transfer steps of one pass by the occurrence deadline (spec 07 s6.4).
type stepBudget struct {
	deadline *time.Time
	now      func() time.Time
}

// budgetOf returns the step budget of row.
func (r *Runner) budgetOf(row store.Run) stepBudget {
	return stepBudget{deadline: row.DeadlineAt, now: r.now}
}

// limit returns min(own, deadline + HardKillGrace - now), measured when the step starts. ok is
// false when that cap is <= 0: the step must not start and the pass is MISSED/budget. A nil
// deadline leaves own unchanged.
func (b stepBudget) limit(own time.Duration) (time.Duration, bool) {
	if b.deadline == nil {
		return own, true
	}
	left := b.deadline.Add(HardKillGrace).Sub(b.now())
	if left <= 0 {
		return 0, false
	}
	if left < own {
		return left, true
	}
	return own, true
}

// budgetMissedTerminal is the terminal row of a pass that ran out of budget (spec 07 s5.1 T9).
// started_at stays as it is: NULL when no phase ran.
func budgetMissedTerminal(now time.Time) store.Terminal {
	return store.Terminal{
		Status:       string(status.Missed),
		StatusReason: "budget",
		FaultCode:    ptrStr(faults.CodeRUN03),
		EndedAt:      now,
	}
}
