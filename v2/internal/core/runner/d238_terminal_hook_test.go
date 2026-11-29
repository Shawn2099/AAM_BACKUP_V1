package runner

// D-238 test hook: exposes finishTerminalRetry so the refused-terminal fallback can be driven with a
// status/reason pair the store refuses for the row's job kind. Test-only; no production code.

import (
	"context"

	"aam/internal/store"
)

// FinishTerminalRetryForTest calls finishTerminalRetry with retry false.
func (r *Runner) FinishTerminalRetryForTest(ctx context.Context, row store.Run, term store.Terminal) error {
	return r.finishTerminalRetry(ctx, row, term, false)
}
