package guard

import "time"

// SnapshotListing is what Windows said about the run's snapshot after a sync attempt.
type SnapshotListing int

const (
	ListingNotChecked SnapshotListing = iota // not asked (yet)
	ListingListed                            // still listed
	ListingGone                              // asked, and not listed: the snapshot was lost
	ListingUnknown                           // the question failed: never taken as "gone" nor as "still there"
)

// MinLiveRetry is the least time left in the pass's share for the live-drive retry: rclone reads a zero
// --max-duration as "no limit", and anything shorter cannot copy a file.
const MinLiveRetry = time.Second

// SnapshotLostInput is the facts after the first sync attempt of a pass (P175).
type SnapshotLostInput struct {
	SnapshotInUse  bool            // the attempt read a snapshot (not the drive)
	AlreadyRetried bool            // this pass already fell back to the drive once
	Exit           int             // rclone exit code of the attempt
	Ended          bool            // spawn error, stop or kill: the attempt did not run to an exit code
	Listing        SnapshotListing // whether Windows still lists the snapshot
	TimeLeft       time.Duration   // what is left of the pass's share (or of the run's deadline)
}

// SnapshotLostDecision says what the runner does.
type SnapshotLostDecision struct {
	// NeedListing: ask Windows whether the snapshot is still listed, then decide again with Listing set.
	NeedListing bool
	// Lost: the snapshot is confirmed gone; the rest of the run reads the drive (P69).
	Lost bool
	// Retry: run the pass once more reading the live drive, guards included (P175). Files still locked are
	// skipped by the usual rerun (P70).
	Retry bool
	// Reason is the trace reason.
	Reason string
}

// Reason codes of DecideSnapshotLost.
const (
	SnapReasonNoSnapshot   = "no_snapshot"     // the attempt read the drive already
	SnapReasonAttemptEnded = "attempt_ended"   // spawn error, stop or kill: no listing is asked
	SnapReasonClean        = "exit_0"          // the attempt finished clean
	SnapReasonTimeLimit    = "time_limit"      // exit 10: the share is used up
	SnapReasonListed       = "snapshot_listed" // still there: the usual rules apply (locked-file rerun)
	SnapReasonUnknown      = "snapshot_listing_failed"
	SnapReasonAlreadyRetry = "already_retried"
	SnapReasonNoTime       = "no_time_left"
	SnapReasonRetryLive    = "snapshot_lost_retry_live_drive"
)

// DecideSnapshotLost is the rule of P175: when the snapshot is lost during a pass, the pass is retried once
// reading the live drive.
//
//	rule                                                           need  lost  retry  reason
//	attempt read the drive                                         -     -     -      no_snapshot
//	spawn error, stop, kill                                        -     -     -      attempt_ended
//	exit 0                                                         -     -     -      exit_0
//	exit 10                                                        -     -     -      time_limit
//	not asked yet                                                  yes   -     -      (ask)
//	still listed                                                   -     -     -      snapshot_listed
//	listing failed (a missing measurement is never "gone")         -     -     -      snapshot_listing_failed
//	gone, pass already retried                                     -     yes   -      already_retried
//	gone, less than MinLiveRetry left                              -     yes   -      no_time_left
//	gone                                                           -     yes   yes    snapshot_lost_retry_live_drive
//
// "listing failed" keeps the pass on the usual rules: DecideRerun then refuses the locked-file rerun because the
// snapshot is not known to be there, and the pass ends FAILED (as before P175).
func DecideSnapshotLost(in SnapshotLostInput) SnapshotLostDecision {
	switch {
	case !in.SnapshotInUse:
		return SnapshotLostDecision{Reason: SnapReasonNoSnapshot}
	case in.Ended:
		return SnapshotLostDecision{Reason: SnapReasonAttemptEnded}
	case in.Exit == 0:
		return SnapshotLostDecision{Reason: SnapReasonClean}
	case in.Exit == 10:
		return SnapshotLostDecision{Reason: SnapReasonTimeLimit}
	}
	switch in.Listing {
	case ListingNotChecked:
		return SnapshotLostDecision{NeedListing: true}
	case ListingListed:
		return SnapshotLostDecision{Reason: SnapReasonListed}
	case ListingGone:
	default:
		return SnapshotLostDecision{Reason: SnapReasonUnknown}
	}
	switch {
	case in.AlreadyRetried:
		return SnapshotLostDecision{Lost: true, Reason: SnapReasonAlreadyRetry}
	case in.TimeLeft < MinLiveRetry:
		return SnapshotLostDecision{Lost: true, Reason: SnapReasonNoTime}
	}
	return SnapshotLostDecision{Lost: true, Retry: true, Reason: SnapReasonRetryLive}
}
