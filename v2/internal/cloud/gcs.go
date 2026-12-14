// Package cloud implements the Google Cloud Storage backup target using rclone's named remote aam_gcs.
package cloud

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"aam/internal/core/target"
)

// SecretGetter reads named secrets (satisfied by secrets.Store).
type SecretGetter interface {
	Get(name string) (string, error)
}

// Options configures a GCS target.
type Options struct {
	Bucket     string
	Prefix     string
	SourceMode string
	Secrets    SecretGetter
	Log        *slog.Logger
}

// GCS implements target.Target for Google Cloud Storage.
type GCS struct {
	bucket  string
	prefix  string
	mode    string
	secrets SecretGetter
	log     *slog.Logger

	mu     sync.Mutex
	env    []string
	redact []string
}

// New constructs a GCS target.
func New(o Options) *GCS {
	return &GCS{
		bucket:  o.Bucket,
		prefix:  strings.Trim(o.Prefix, "/"),
		mode:    o.SourceMode,
		secrets: o.Secrets,
		log:     o.Log,
	}
}

func (g *GCS) Name() string { return "cloud" }
func (g *GCS) Kind() string { return "gcs" }

// Root returns "aam_gcs:<bucket>[/<prefix>]".
func (g *GCS) Root() string {
	if g.prefix == "" {
		return "aam_gcs:" + g.bucket
	}
	return "aam_gcs:" + g.bucket + "/" + g.prefix
}

// Remote returns Root() or Root()/<fy>.
func (g *GCS) Remote(p target.Pass) string {
	if p.FY == "" {
		return g.Root()
	}
	return g.Root() + "/" + p.Dir()
}

// Env returns the rclone named-remote environment variables populated by Prepare.
func (g *GCS) Env() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.env == nil {
		return nil
	}
	out := make([]string, len(g.env))
	copy(out, g.env)
	return out
}

// RedactValues returns sensitive credential strings that must be redacted in command logs.
func (g *GCS) RedactValues() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, len(g.redact))
	copy(out, g.redact)
	return out
}

// Prepare loads and validates gcs_key_json and prepares the rclone environment.
func (g *GCS) Prepare(_ context.Context, _ *slog.Logger, _ target.PrepareOptions) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.env = nil
	g.redact = nil

	if g.secrets == nil {
		return &target.FaultError{Code: "AAM-CLD-04", Detail: "no secret store configured"}
	}
	raw, err := g.secrets.Get("gcs_key_json")
	if err != nil {
		return &target.FaultError{Code: "AAM-SYS-14", Detail: "cannot read gcs_key_json", Err: err}
	}
	compacted, valErr := validateAndCompactKey(raw)
	if valErr != nil {
		return &target.FaultError{Code: "AAM-CLD-04", Detail: valErr.Error(), Err: valErr}
	}
	g.env = buildEnv(compacted)
	g.redact = []string{compacted}
	return nil
}

// FreeBytes returns -1 (not applicable to GCS).
func (g *GCS) FreeBytes(_ context.Context) (int64, error) {
	return -1, nil
}

// DestIsLocal always returns false for GCS.
func (g *GCS) DestIsLocal(_ context.Context, _ string) (bool, error) {
	return false, nil
}

// Finish is a no-op for GCS.
func (g *GCS) Finish(_ context.Context, _ target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{Skipped: "not_applicable"}, nil
}
