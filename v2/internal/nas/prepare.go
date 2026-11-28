package nas

import (
	"context"

	"aam/internal/core/faults"
	"aam/internal/core/target"
)

// FreeBytes returns the free bytes on the share (spec 12 s6.6): DiskFree(ShareRoot + `\`).
// The trailing backslash is required for a UNC path. Zero free bytes is a valid value; a
// measurement error is AAM-NAS-05, retryable, with zero bytes.
func (s *SMB) FreeBytes(ctx context.Context) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	n, err := s.deps.DiskFree(s.shareRoot + `\`)
	if err != nil {
		s.deps.Log.Warn("nas_free", "host", s.host, "error", err.Error())
		return 0, &target.FaultError{
			Code:      faults.CodeNAS05,
			Retryable: true,
			Detail:    "free space on the NAS share could not be measured",
		}
	}
	return n, nil
}
