package nas

import (
	"context"

	"aam/internal/core/target"
)

// SMB is an optional occurrence Finish target: the runner type-asserts target.OccurrenceFinisher
// once per occurrence (spec 07 s6.11, D-063).
var _ target.OccurrenceFinisher = (*SMB)(nil)

// FinishOccurrence is the runner-facing adapter over Finish (spec 12 s3). It maps the core/target
// input and result onto the nas FinishInput and FinishResult and changes no rule: the shutdown
// decision and every skip stay in Finish. A non-nil error still means "shutdown not verified".
func (s *SMB) FinishOccurrence(ctx context.Context, in target.OccurrenceFinishInput) (target.OccurrenceFinishResult, error) {
	res, err := s.Finish(ctx, FinishInput{
		AllPassesGood: in.AllPassesGood,
		RetryPending:  in.RetryPending,
		RunDir:        in.RunDir,
	})
	out := target.OccurrenceFinishResult{
		Attempted: res.Attempted,
		Verified:  res.Verified,
		Skipped:   res.Skipped,
		Error:     res.Error,
		Exit:      res.Exit,
	}
	if err != nil && out.Error == "" {
		out.Error = err.Error()
	}
	return out, err
}
