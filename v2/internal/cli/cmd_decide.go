package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"aam/internal/app"
	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/nas"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/store"
	"aam/internal/web"
)

// DecisionRequest is the shared decision request (07 s3.1; 22 s6.4 uses the same type).
type DecisionRequest = runner.DecisionRequest

// ApplyResult is runner.ApplyDecision's result (07 s3.1).
type ApplyResult = runner.ApplyResult

// PreparedDecision is the preview from web.PrepareDecision (17 s3).
type PreparedDecision = web.PreparedDecision

// Sentinels for the decide error mapping (22 s6.4), aliases of the runner sentinels so errors.Is works.
var (
	ErrBadRequest = runner.ErrBadRequest
	ErrStale      = runner.ErrStale
	ErrClockWrong = runner.ErrClockWrong
	ErrNotAllowed = runner.ErrNotAllowed
)

// DecisionOps is the seam used by `decide` (22 s3.1: web.PrepareDecision, runner.ApplyDecision).
type DecisionOps interface {
	PrepareDecision(ctx context.Context, r DecisionRequest) (PreparedDecision, error)
	ApplyDecision(ctx context.Context, r DecisionRequest) (ApplyResult, error)
}

// decideWords are the confirmation words of 22 s6.4 step 3, keyed by kind. allow_deletes is gone: deletions
// are never held (P43).
var decideWords = map[string]string{
	"adopt_target":  "ADOPT",
	"retire_folder": "RETIRE",
	"extend_final":  "EXTEND",
	// P183: close the open faults of a switched-off destination (--target only).
	"close_off_faults": "CLOSE",
}

const decideUsage = "Usage: aam decide <adopt_target|retire_folder|extend_final|close_off_faults> --target <cloud|nas> [--fy FYyy-yy] [--from-run id] [--yes]"

// cmdDecide implements `aam decide` (22 s6.4).
func cmdDecide(env Env, args []string) int {
	kind := ""
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		kind, rest = args[0], args[1:]
	}
	fs := flag.NewFlagSet("decide", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	targetName := fs.String("target", "", "backup target (cloud or nas)")
	fyName := fs.String("fy", "", "financial year FYyy-yy, for the kinds that take one")
	fromRun := fs.Int64("from-run", 0, "id of the run row the decision is based on (0 = newest)")
	yes := fs.Bool("yes", false, "skip the confirmation prompt")
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "unexpected arguments: %v\n", fs.Args())
		return ExitUsage
	}
	word, known := decideWords[kind]
	if !known || *targetName == "" || *fromRun < 0 {
		fmt.Fprintln(env.Stderr, decideUsage)
		return ExitUsage
	}
	if _, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv()); err != nil {
		fmt.Fprintf(env.Stderr, "config error: %v\n", err)
		return ExitConfig
	}
	if env.Decide == nil {
		fmt.Fprintln(env.Stderr, "decide is not available in this build.")
		return ExitFail
	}

	ctx := context.Background()
	req := DecisionRequest{
		Kind:      kind,
		Target:    *targetName,
		FY:        *fyName,
		FromRunID: *fromRun,
		Actor:     "cli:" + env.Win.CurrentUser(),
	}
	prep, err := env.Decide.PrepareDecision(ctx, req)
	if err != nil {
		return decideFailure(env, err)
	}
	fmt.Fprintln(env.Stdout, prep.Summary)

	if !*yes {
		fmt.Fprintf(env.Stdout, "Type %s to confirm: ", word)
		if !readConfirmation(env.Stdin, word) {
			fmt.Fprintln(env.Stdout, "Not confirmed. Nothing changed.")
			return ExitFail
		}
	}

	res, err := env.Decide.ApplyDecision(ctx, req)
	if err != nil {
		return decideFailure(env, err)
	}
	fmt.Fprintf(env.Stdout, "Saved (decision %d).\n", res.DecisionID)
	return ExitOK
}

// readConfirmation reads one line and reports whether its trimmed text equals word exactly.
func readConfirmation(in io.Reader, word string) bool {
	if in == nil {
		return false
	}
	line, _ := bufio.NewReader(in).ReadString('\n')
	return strings.TrimSpace(line) == word
}

// decideFailure prints the reason and maps it to an exit code (22 s6.4 step 2 and 4).
func decideFailure(env Env, err error) int {
	fmt.Fprintf(env.Stderr, "Not saved: %v\n", err)
	if errors.Is(err, ErrBadRequest) {
		return ExitUsage
	}
	return ExitFail
}

// liveDecisionOps is the production DecisionOps: it opens the store itself for each call.
type liveDecisionOps struct {
	paths paths.Paths
	now   func() time.Time
}

func (o liveDecisionOps) openDB(ctx context.Context) (*store.DB, error) {
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: o.paths.Root, Now: o.now})
	if err != nil {
		return nil, fmt.Errorf("store error: %w", err)
	}
	return db, nil
}

// loadConfig reads the configuration the FY decisions use (the previous-FY default deadline).
func (o liveDecisionOps) loadConfig() (*config.Config, error) {
	cfg, _, err := config.LoadAndValidate(o.paths.Config(), config.DefaultEnv())
	if err != nil {
		return nil, fmt.Errorf("config error: %w", err)
	}
	return cfg, nil
}

func (o liveDecisionOps) PrepareDecision(ctx context.Context, r DecisionRequest) (PreparedDecision, error) {
	cfg, err := o.loadConfig()
	if err != nil {
		return PreparedDecision{}, err
	}
	db, err := o.openDB(ctx)
	if err != nil {
		return PreparedDecision{}, err
	}
	defer func() { _ = db.Close() }()
	return web.PrepareDecision(ctx, web.Deps{Store: db, Now: o.now, Config: func() *config.Config { return cfg }}, r)
}

type decideNASTarget struct{ *nas.SMB }

func (decideNASTarget) Finish(context.Context, target.FinishInput) (target.FinishResult, error) {
	return target.FinishResult{Skipped: "not_applicable"}, nil
}

func (o liveDecisionOps) ApplyDecision(ctx context.Context, r DecisionRequest) (ApplyResult, error) {
	cfg, err := o.loadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	db, err := o.openDB(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	defer func() { _ = db.Close() }()
	// Targets are only checked for existence here; no transfer happens in decide.
	targets := map[string]target.Target{}
	if cfg.Cloud.Bucket != "" {
		ct, cerr := app.CloudTarget(cloud.Options{Bucket: cfg.Cloud.Bucket, Prefix: cfg.Cloud.Prefix})
		if cerr != nil {
			return ApplyResult{}, cerr
		}
		targets["cloud"] = ct
	}
	if cfg.NAS != nil {
		if n, nerr := nas.New(nas.Options{Path: cfg.NAS.Path, SourceMode: cfg.Source.Mode}); nerr == nil {
			targets["nas"] = decideNASTarget{n}
		}
	}
	confFn := func() *config.Config { return cfg }
	// The notifier only closes incidents here (decision note, no mail), so no Secrets or Send is wired.
	ntf := notify.New(notify.Deps{DB: db, Config: confFn, Paths: o.paths, Now: o.now})
	rn, err := runner.New(runner.Deps{Store: db, Targets: targets, Notify: ntf, Config: confFn, Paths: o.paths, Now: o.now})
	if err != nil {
		return ApplyResult{}, err
	}
	return rn.ApplyDecision(ctx, r)
}
