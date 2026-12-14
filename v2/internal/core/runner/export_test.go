package runner

import (
	"context"

	"aam/internal/store"
)

// ExecuteRowForTest runs one already-QUEUED row synchronously.
func (r *Runner) ExecuteRowForTest(ctx context.Context, row store.Run) { r.executeRow(ctx, row) }
