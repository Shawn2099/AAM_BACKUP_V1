package verify

import "time"

// DecideRetiredWatch reports whether the newest source change is strictly after the folder's
// retirement time (spec 13 s3.1, VER-080). An unknown time never counts as a change (fail closed:
// the caller then does not raise retired_changed on a guess).
func DecideRetiredWatch(newest TimeInfo, retiredAt time.Time) (changed bool) {
	return newest.Known && newest.T.After(retiredAt)
}
