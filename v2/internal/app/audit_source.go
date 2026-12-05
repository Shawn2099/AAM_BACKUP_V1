package app

import (
	"context"

	"aam/internal/core/audit"
	"aam/internal/core/verify"
	"aam/internal/rclone"
	"aam/internal/source"
)

// auditSourceFS is the production audit.SourceFS (spec 09 s3.2, 13 s3.2). The time reads are done by the
// source package (L1); audit takes verify.TimeInfo (L0), which has the same two fields, so the results are
// converted here. The app layer (L4) is the only place that may import both.
type auditSourceFS struct{}

var _ audit.SourceFS = auditSourceFS{}

// SourceTimes returns max(mtime, creation time) of each source file (source.SourceTimes).
func (auditSourceFS) SourceTimes(root string, rel []string) map[string]verify.TimeInfo {
	return toVerifyTimes(source.SourceTimes(root, rel))
}

// AncestorTimes returns the nearest existing source ancestor folder mtime of each path (source.AncestorTimes).
func (auditSourceFS) AncestorTimes(root string, rel []string) map[string]verify.TimeInfo {
	return toVerifyTimes(source.AncestorTimes(root, rel))
}

// DestTimes returns the plain mtime of each destination file, local or UNC (source.DestTimes).
func (auditSourceFS) DestTimes(root string, rel []string) map[string]verify.TimeInfo {
	return toVerifyTimes(source.DestTimes(root, rel))
}

// NewestTime returns the newest time of any entry under folder, folders included (source.NewestTime).
func (auditSourceFS) NewestTime(ctx context.Context, folder string, ignore []string) (verify.TimeInfo, error) {
	t, err := source.NewestTime(ctx, folder, ignore)
	if err != nil {
		return verify.TimeInfo{}, err
	}
	return verify.TimeInfo{T: t.T, Known: t.Known}, nil
}

func toVerifyTimes(in map[string]source.TimeInfo) map[string]verify.TimeInfo {
	out := make(map[string]verify.TimeInfo, len(in))
	for k, v := range in {
		out[k] = verify.TimeInfo{T: v.T, Known: v.Known}
	}
	return out
}

// auditOddNames lists the source bad names of this destination (source.OddNames: a final dot or space, a lone
// surrogate, and on a NAS a file named NUL or another device name) as skip candidates, for the weekly check's
// exclude list (P184, #97). The same names the nightly rerun skips; the audit keeps a device name only when the
// nightly pass reported it skipped (P273).
func auditOddNames(ctx context.Context, root string, nas bool) ([]rclone.SkipCandidate, error) {
	odd, err := source.OddNames(ctx, root, nas)
	if err != nil {
		return nil, err
	}
	out := make([]rclone.SkipCandidate, 0, len(odd))
	for _, o := range odd {
		k := rclone.SkipFile
		if o.Folder {
			k = rclone.SkipFolder
		}
		out = append(out, rclone.SkipCandidate{Path: o.Path, Kind: k, Unsupported: true})
	}
	return out, nil
}
