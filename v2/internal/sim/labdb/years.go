//go:build sim

package labdb

import (
	"context"
	"time"

	"aam/internal/store"
)

// The year-state oracle's reads (audit F9) and the skipped-file names (F6), read-only through the store.

// ReadYearStates returns the product's stored year state (fy_state) of each "FY/target" key asked for, in the
// form of timeline.YearObs.States: a key the product has not written is absent from the map (that is a value,
// "unset", not an error). An error means the database could not be read.
func ReadYearStates(ctx context.Context, home string, now time.Time, keys [][2]string) (map[string]string, error) {
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeReadOnly, Root: home, Now: func() time.Time { return now }})
	if err != nil {
		return nil, err
	}
	defer db.Close()
	out := map[string]string{}
	for _, k := range keys {
		fy, target := k[0], k[1]
		v, ok, err := db.GetSetting(ctx, store.KeyFYState(target, fy))
		if err != nil {
			return nil, err
		}
		if ok {
			out[fy+"/"+target] = v
		}
	}
	return out, nil
}

// ReadSkipped returns the product's skipped-path rows of the given years (every target).
func ReadSkipped(ctx context.Context, home string, now time.Time, fys []string) ([]store.SkippedPath, error) {
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeReadOnly, Root: home, Now: func() time.Time { return now }})
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var out []store.SkippedPath
	for _, fy := range fys {
		rows, err := db.SkippedPaths(ctx, "", fy)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}
