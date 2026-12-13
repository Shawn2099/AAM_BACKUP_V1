package runner

import (
	"context"
	"log/slog"

	"aam/internal/core/target"
	"aam/internal/store"
)

// postVersionsPurge is the post phase of a pass on a target that implements target.VersionsPurger
// (spec 07 s6.8.6 step 1, the NAS leg): one PurgeVersions call per pass. A failure is logged as a
// WARN only and never changes the row status. Any other target (cloud) is skipped with no phase write.
func (r *Runner) postVersionsPurge(ctx context.Context, row store.Run, tgt target.Target, log *slog.Logger) {
	purger, ok := tgt.(target.VersionsPurger)
	if !ok {
		return
	}
	r.warnWrite("phase post", row.ID, r.d.Store.Write(ctx, func(tx *store.Tx) error {
		return tx.SetPhase(ctx, row.ID, "post")
	}))
	if err := purger.PurgeVersions(ctx); err != nil {
		log.Warn("versions_purge_failed", "err", err.Error())
	}
}
