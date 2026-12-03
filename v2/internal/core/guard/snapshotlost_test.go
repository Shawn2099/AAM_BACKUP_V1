package guard

import (
	"testing"
	"time"
)

func TestDecideSnapshotLost(t *testing.T) {
	gone := SnapshotLostInput{SnapshotInUse: true, Exit: 3, Listing: ListingGone, TimeLeft: time.Hour}
	with := func(f func(*SnapshotLostInput)) SnapshotLostInput { in := gone; f(&in); return in }
	cases := []struct {
		name string
		in   SnapshotLostInput
		want SnapshotLostDecision
	}{
		{"drive read", with(func(i *SnapshotLostInput) { i.SnapshotInUse = false }), SnapshotLostDecision{Reason: SnapReasonNoSnapshot}},
		{"spawn/stop/kill", with(func(i *SnapshotLostInput) { i.Ended = true }), SnapshotLostDecision{Reason: SnapReasonAttemptEnded}},
		{"exit 0", with(func(i *SnapshotLostInput) { i.Exit = 0 }), SnapshotLostDecision{Reason: SnapReasonClean}},
		{"exit 10", with(func(i *SnapshotLostInput) { i.Exit = 10 }), SnapshotLostDecision{Reason: SnapReasonTimeLimit}},
		{"not asked", with(func(i *SnapshotLostInput) { i.Listing = ListingNotChecked }), SnapshotLostDecision{NeedListing: true}},
		{"not asked, exit 1", with(func(i *SnapshotLostInput) { i.Listing, i.Exit = ListingNotChecked, 1 }), SnapshotLostDecision{NeedListing: true}},
		{"still listed", with(func(i *SnapshotLostInput) { i.Listing = ListingListed }), SnapshotLostDecision{Reason: SnapReasonListed}},
		{"listing failed", with(func(i *SnapshotLostInput) { i.Listing = ListingUnknown }), SnapshotLostDecision{Reason: SnapReasonUnknown}},
		{"bad listing value", with(func(i *SnapshotLostInput) { i.Listing = 99 }), SnapshotLostDecision{Reason: SnapReasonUnknown}},
		{"already retried", with(func(i *SnapshotLostInput) { i.AlreadyRetried = true }), SnapshotLostDecision{Lost: true, Reason: SnapReasonAlreadyRetry}},
		{"no time", with(func(i *SnapshotLostInput) { i.TimeLeft = 999 * time.Millisecond }), SnapshotLostDecision{Lost: true, Reason: SnapReasonNoTime}},
		{"zero time", with(func(i *SnapshotLostInput) { i.TimeLeft = 0 }), SnapshotLostDecision{Lost: true, Reason: SnapReasonNoTime}},
		{"exactly the minimum", with(func(i *SnapshotLostInput) { i.TimeLeft = MinLiveRetry }), SnapshotLostDecision{Lost: true, Retry: true, Reason: SnapReasonRetryLive}},
		{"gone, exit 3", gone, SnapshotLostDecision{Lost: true, Retry: true, Reason: SnapReasonRetryLive}},
		{"gone, exit 1 (read errors)", with(func(i *SnapshotLostInput) { i.Exit = 1 }), SnapshotLostDecision{Lost: true, Retry: true, Reason: SnapReasonRetryLive}},
		{"gone, exit 7", with(func(i *SnapshotLostInput) { i.Exit = 7 }), SnapshotLostDecision{Lost: true, Retry: true, Reason: SnapReasonRetryLive}},
	}
	for _, c := range cases {
		if got := DecideSnapshotLost(c.in); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}
