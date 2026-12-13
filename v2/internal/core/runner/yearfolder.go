package runner

import (
	"context"
	"encoding/json"
	"errors"

	"aam/internal/applog"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/source"
	"aam/internal/store"
)

// planYearFolder resolves the folder of a year-mode pass (fy.PlanPass, the one rule): the source root as the pass
// reads it is listed, and the destination name remembered for the year on this destination is read (P117).
// It returns nil for whole-drive mode and for a row without a year. fault is set when the facts cannot be read:
// an unlistable source root is FAILED, never "no folder found". A root that does not exist gives no folders; the
// walk then reports it (AAM-SRC-01).
func (r *Runner) planYearFolder(ctx context.Context, row store.Run, mode, readRoot string) (plan *fy.PassPlan, fault string) {
	if mode != fy.ModeFY || row.FY == "" {
		return nil, ""
	}
	f, err := fy.Parse(row.FY)
	if err != nil {
		return nil, faults.CodeSYS13
	}
	dirs, err := r.sourceFS().ListDirs(readRoot)
	if err != nil && !errors.Is(err, source.ErrSourceMissing) {
		r.d.Log.Warn("source root not listable", applog.KeyRunID, row.ID, "err", err.Error())
		return nil, faults.CodeSRC02
	}
	rem, copied, err := r.d.Store.YearDestName(ctx, row.Target, row.FY)
	if err != nil {
		r.d.Log.Warn("remembered year folder unreadable", applog.KeyRunID, row.ID, "err", err.Error())
		return nil, faults.CodeSYS13
	}
	anywhere, err := r.d.Store.YearBackedUpAnywhere(ctx, row.FY)
	if err != nil {
		r.d.Log.Warn("year backed-up state unreadable", applog.KeyRunID, row.ID, "err", err.Error())
		return nil, faults.CodeSYS13
	}
	known := fy.RememberedOrLegacy(rem, f, copied)
	p := fy.PlanPass(dirs, f, known, anywhere)
	if rem == "" && known != "" && !p.Missing {
		// A year copied before P117: its canonical destination name is stored at this pass's copy.
		p.Remember = known
	}
	return &p, ""
}

// yearFolderDetail is the year folder fact of a row (detail_json "year_folder"), read by notify for the mail of
// AAM-FY-05 and AAM-FY-06.
func yearFolderDetail(p *fy.PassPlan) map[string]any {
	d := map[string]any{"source": p.Folder.Source, "dest": p.Folder.Dest, "missing": p.Missing, "backed_up": p.BackedUp}
	if len(p.Several) > 0 {
		d["several"] = p.Several
	}
	return d
}

// recordYearFolder merges the year folder fact into the row's detail.
func (r *Runner) recordYearFolder(ctx context.Context, id int64, p *fy.PassPlan) {
	if p == nil {
		return
	}
	bs, err := json.Marshal(map[string]any{"year_folder": yearFolderDetail(p)})
	if err != nil {
		return
	}
	r.warnWrite("year_folder detail", id, r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.MergeDetail(ctx, id, string(bs)) }))
}

// rememberYearFolder fixes the year's destination folder name when the pass starts copying (P117): at the year's
// first backup to this destination it is the source folder's own name (FY-3). A failed write is returned and the
// copy must not start: a copy with no name remembered makes the next night read the year as copied before P117
// (fy.RememberedOrLegacy) and upload it again under the standard name (review R1-12).
func (r *Runner) rememberYearFolder(ctx context.Context, row store.Run, p *fy.PassPlan) error {
	if p == nil || p.Remember == "" || p.Missing || len(p.Several) > 0 {
		return nil
	}
	if err := r.d.Store.RememberYearDestName(ctx, row.Target, row.FY, p.Remember); err != nil {
		r.d.Log.Warn("year folder name not remembered", applog.KeyRunID, row.ID, "err", err.Error())
		return err
	}
	p.Remember = ""
	return nil
}
