package target

import "context"

// VersionsPurger is the optional interface of a NAS target (spec 07 s6.8.6 step 1). The runner
// type-asserts it in the post phase and calls PurgeVersions once per pass; a failure is logged
// as a WARN only and never changes the row status. A target without it (cloud) is skipped.
type VersionsPurger interface {
	PurgeVersions(ctx context.Context) error
}
