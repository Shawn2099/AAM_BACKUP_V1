package cloud

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"aam/internal/core/target"
)

// localEnv turns rclone's named remote aam_gcs into the local backend, so the GCS argv branch of the runner,
// the audit and the restore runs against a folder (the same switch the live-box simulator used).
const localEnv = "RCLONE_CONFIG_AAM_GCS_TYPE=local"

// Local is the lab build's bucket stand-in (lab key cloud_root, docs/HARNESS.md "The substitutions"). It is
// the GCS target with one change: the remote is a local folder. Name, Kind, the key check of Prepare and
// every other answer are the GCS target's, so the product takes exactly its cloud code paths. Only the lab
// composition builds it (app.CloudTarget with a lab file active).
type Local struct {
	gcs  *GCS
	root string
}

var _ target.Target = (*Local)(nil)

// NewLocal returns the stand-in for the folder root (absolute, no ".." element). o is what cloud.New would
// get: its secrets give the key the stand-in checks like the real target. Bucket and Prefix are not used.
func NewLocal(root string, o Options) (*Local, error) {
	if root == "" || !filepath.IsAbs(root) {
		return nil, fmt.Errorf("cloud stand-in: %q is not an absolute folder", root)
	}
	for _, part := range strings.FieldsFunc(root, func(r rune) bool { return r == '\\' || r == '/' }) {
		if part == ".." {
			return nil, fmt.Errorf("cloud stand-in: %q contains ..", root)
		}
	}
	return &Local{gcs: New(o), root: filepath.Clean(root)}, nil
}

func (l *Local) Name() string { return "cloud" }
func (l *Local) Kind() string { return "gcs" }

// Root is aam_gcs:<folder>.
func (l *Local) Root() string { return "aam_gcs:" + l.root }

// Remote is Root() or aam_gcs:<folder>\<fy>. An FY that is not one path element gives "", so rclone fails
// loudly instead of leaving the folder.
func (l *Local) Remote(p target.Pass) string {
	if p.FY == "" {
		return l.Root()
	}
	if d := p.Dir(); d == "." || d == ".." || strings.ContainsAny(d, `\/:`) {
		return ""
	}
	return "aam_gcs:" + filepath.Join(l.root, p.Dir())
}

// Env returns the local-backend switch once Prepare succeeded (nil before, as the GCS target).
func (l *Local) Env() []string {
	if l.gcs.Env() == nil {
		return nil
	}
	return []string{localEnv}
}

// RedactValues is the GCS target's (the stored key).
func (l *Local) RedactValues() []string { return l.gcs.RedactValues() }

// Prepare checks the stored key exactly as the GCS target does (missing or malformed key: the same
// faults). The key is never handed to rclone. The folder is not created here: rclone creates it on the
// first copy, as the first upload creates a bucket path; a denied folder is the stand-in's "unreachable".
func (l *Local) Prepare(ctx context.Context, log *slog.Logger, o target.PrepareOptions) error {
	return l.gcs.Prepare(ctx, log, o)
}

// FreeBytes is -1, as for GCS.
func (l *Local) FreeBytes(context.Context) (int64, error) { return -1, nil }

// DestIsLocal is false, as for GCS: the destination is a named remote.
func (l *Local) DestIsLocal(context.Context, string) (bool, error) { return false, nil }

// Finish is a no-op, as for GCS.
func (l *Local) Finish(context.Context, target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{Skipped: "not_applicable"}, nil
}
