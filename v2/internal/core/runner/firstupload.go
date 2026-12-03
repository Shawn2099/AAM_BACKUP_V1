package runner

import (
	"context"
	"time"

	"aam/internal/store"
)

// FirstUploadReader abstracts first-upload queries over *store.DB and *store.Tx.
type FirstUploadReader interface {
	GetTime(ctx context.Context, key string) (*time.Time, error)
	HasGoodSince(ctx context.Context, target string, since time.Time) (bool, error)
}

// The first upload has no session of its own any more (P58, ARCHITECTURE s15): no 10-hour budget, no
// continuation occurrence and no seed bandwidth limit. Nightly runs continue it within their normal
// budget; FirstUploadState only keeps "not finished" mails quiet (PARTIAL first_upload, P76).

// FirstUploadState reports whether target is in first-upload state (spec 07 s6.10.1): true while no
// good backup row started at or after baseline_since. A missing baseline_since is the zero time, so
// the state holds until a good row ever exists.
func FirstUploadState(ctx context.Context, st FirstUploadReader, target string) (bool, error) {
	if target == "" || st == nil {
		return false, nil
	}
	since, err := st.GetTime(ctx, store.KeyBaselineSince(target))
	if err != nil {
		return false, err
	}
	var bound time.Time
	if since != nil {
		bound = *since
	}
	good, err := st.HasGoodSince(ctx, target, bound)
	if err != nil {
		return false, err
	}
	return !good, nil
}
