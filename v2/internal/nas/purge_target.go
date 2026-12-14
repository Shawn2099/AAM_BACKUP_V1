package nas

import (
	"context"
	"fmt"

	"aam/internal/core/target"
)

// SMB is the target.VersionsPurger of the post phase (spec 07 s6.8.6 step 1). The runner
// type-asserts it and logs a returned error as a WARN only.
var _ target.VersionsPurger = (*SMB)(nil)

// PurgeVersions removes the stamp folders under this share's `_versions` folder that are older than
// nas.versions_retention_days (spec 12 s6.8). It calls the free function PurgeVersions with the SMB
// root, the source mode, the retention, Now and the clock result of Deps.ClockResult (UNVERIFIED
// when nil). A skipped clock_skewed or absent folder is not an error. An unreadable folder or a
// folder that could not be removed is returned as an error.
func (s *SMB) PurgeVersions(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	res := PurgeVersions(VersionsRoot(s.root, s.opts.SourceMode), s.opts.SourceMode, s.opts.VersionsRetentionDays, PurgeInput{
		Now:         s.deps.Now(),
		ClockResult: s.clockResult(),
	})
	s.deps.Log.Info("versions_purge",
		"root", res.Root,
		"skipped", res.Skipped,
		"purged", len(res.Purged),
		"kept", res.Kept,
		"failed", len(res.Failed),
	)
	if res.Skipped == "unreadable" {
		return fmt.Errorf("versions purge: %s unreadable", res.Root)
	}
	if len(res.Failed) > 0 {
		f := res.Failed[0]
		return fmt.Errorf("versions purge: %d folder(s) not removed, first %q: %s", len(res.Failed), f.Name, f.Error)
	}
	return nil
}

// clockResult returns Deps.ClockResult, or UNVERIFIED when no clock check is wired.
func (s *SMB) clockResult() string {
	if s.deps.ClockResult == nil {
		return ClockUnverified
	}
	return s.deps.ClockResult()
}
