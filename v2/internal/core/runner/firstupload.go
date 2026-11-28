package runner

import (
	"context"
	"encoding/json"
	"time"

	"aam/internal/config"
	"aam/internal/core/status"
	"aam/internal/store"
)

// FirstUploadSessionHours is the budget cap when a target is in first-upload state (spec 07 s6.10, s9).
const FirstUploadSessionHours = 10

// FirstUploadReader abstracts first-upload queries over *store.DB and *store.Tx.
type FirstUploadReader interface {
	GetTime(ctx context.Context, key string) (*time.Time, error)
	HasGoodSince(ctx context.Context, target string, since time.Time) (bool, error)
}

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

// firstUploadDetail reads detail_json.first_upload of a row. ok is false when the key is absent.
func firstUploadDetail(detailJSON string) (session int, ok bool) {
	var d struct {
		FirstUpload *struct {
			Session int `json:"session"`
		} `json:"first_upload"`
	}
	if err := json.Unmarshal([]byte(detailJSON), &d); err != nil || d.FirstUpload == nil {
		return 0, false
	}
	return d.FirstUpload.Session, true
}

// effectiveSeedBWLimit is the cloud --bwlimit of a row in first-upload state (spec 07 s6.10.6):
// cloud.seed_bwlimit when it is non-empty and not "off", else cloud.bwlimit.
func effectiveSeedBWLimit(cfg *config.Config) string {
	if seed := cfg.Cloud.SeedBWLimit; seed != "" && seed != "off" {
		return seed
	}
	return cfg.Cloud.BWLimit
}

// firstUploadBWLimit reads detail_json.first_upload.bwlimit of a row, the value frozen at enqueue
// (spec 07 s6.10.6). ok is false when the key is absent; an empty frozen value is ok with "".
func firstUploadBWLimit(detailJSON string) (bw string, ok bool) {
	var d struct {
		FirstUpload *struct {
			BWLimit *string `json:"bwlimit"`
		} `json:"first_upload"`
	}
	if err := json.Unmarshal([]byte(detailJSON), &d); err != nil || d.FirstUpload == nil || d.FirstUpload.BWLimit == nil {
		return "", false
	}
	return *d.FirstUpload.BWLimit, true
}

// continuable reports whether a row's final state asks for a first-upload continuation (spec 07 s6.10
// step 4): PARTIAL first_upload, or MISSED budget of a first-upload session.
func continuable(rw store.Run) bool {
	if rw.StatusReason == nil {
		return false
	}
	switch {
	case rw.Status == string(status.Partial) && *rw.StatusReason == "first_upload":
		return true
	case rw.Status == string(status.Missed) && *rw.StatusReason == "budget":
		return true
	}
	return false
}

// firstUploadContinuation writes the first-upload continuation of spec 07 s6.10 step 4 inside the
// caller's terminal tx. It runs after row is finished and writes nothing unless row's occurrence is
// complete (no row of it is QUEUED or RUNNING). Each pass whose newest row is continuable and carries
// detail.first_upload is continued. No continuation is written while a QUEUED row of (job, target)
// exists: that row continues the upload itself.
func (r *Runner) firstUploadContinuation(ctx context.Context, tx *store.Tx, row store.Run, now time.Time) error {
	rows, err := tx.RowsForOccurrence(ctx, row.Job, row.Target, row.ScheduledFor)
	if err != nil {
		return err
	}
	type passKey struct {
		fy    string
		order int
	}
	newest := make(map[passKey]store.Run)
	var order []passKey
	maxSession := 0
	for _, rw := range rows {
		if rw.Status == string(status.Queued) || rw.Status == string(status.Running) {
			return nil
		}
		if s, ok := firstUploadDetail(rw.DetailJSON); ok && s > maxSession {
			maxSession = s
		}
		k := passKey{fy: rw.FY, order: rw.PassOrder}
		if _, seen := newest[k]; !seen {
			order = append(order, k)
		}
		newest[k] = rw // rows are in id order, so the last one is the newest of its pass
	}

	var passes []PassSpec
	for _, k := range order {
		rw := newest[k]
		if _, ok := firstUploadDetail(rw.DetailJSON); ok && continuable(rw) {
			passes = append(passes, PassSpec{FY: rw.FY, Order: rw.PassOrder})
		}
	}
	if len(passes) == 0 {
		return nil
	}

	open, err := tx.QueuedFor(ctx, row.Job, row.Target)
	if err != nil {
		return err
	}
	for _, q := range open {
		if q.Status == string(status.Queued) {
			return nil
		}
	}

	dl := now.Add(time.Duration(FirstUploadSessionHours) * time.Hour)
	_, err = r.WriteOccurrence(ctx, tx, OccurrenceSpec{
		Job:                row.Job,
		Target:             row.Target,
		ScheduledFor:       now,
		Trigger:            "retry",
		Reason:             "first_upload",
		FirstUploadSession: maxSession + 1,
		Passes:             passes,
		DeadlineAt:         &dl,
		EnqueuedAt:         now,
	})
	return err
}
