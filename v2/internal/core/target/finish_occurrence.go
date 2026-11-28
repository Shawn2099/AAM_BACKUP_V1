package target

import "context"

// OccurrenceFinishInput is the runner's per-occurrence Finish call (spec 07 s6.11 step 4; the field
// list of spec 12 s3 FinishInput). AllPassesGood is the occurrence-good rule of spec 03 s18.1 (the
// newest row per fy, RETIRED excluded). RetryPending is false when the runner calls, because a
// pending transport retry postpones Finish (spec 07 s6.11 step 1). RunDir is the run folder of the
// last pass row (commands.jsonl receives the shutdown command).
type OccurrenceFinishInput struct {
	AllPassesGood bool
	RetryPending  bool
	RunDir        string
}

// OccurrenceFinishResult is the outcome of OccurrenceFinish (spec 12 s3 FinishResult). Skipped is
// "" or one of retry_pending, shutdown_off, not_woken_by_us, woken_flag_expired, not_all_good,
// host_is_local, host_check_failed, settings_unreadable, not_applicable. Error is short text and
// never contains a password.
type OccurrenceFinishResult struct {
	Attempted bool
	Verified  bool
	Skipped   string
	Error     string
	Exit      int
}

// OccurrenceFinisher is the optional Finish contract of a target (spec 07 s6.11, spec 12 s3). The
// runner type-asserts it per occurrence. A non-nil error means "shutdown not verified": the runner
// records it and never treats it as fatal (spec 12 ER-14). Cloud targets return Skipped
// "not_applicable".
type OccurrenceFinisher interface {
	FinishOccurrence(ctx context.Context, in OccurrenceFinishInput) (OccurrenceFinishResult, error)
}
