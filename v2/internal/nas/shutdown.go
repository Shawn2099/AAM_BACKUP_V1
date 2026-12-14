package nas

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aam/internal/runlog"
	"aam/internal/winsys"
)

// Shutdown constants (spec 12 s6.8, s6.9, s8). The spec names them without fixing every value;
// the PROPOSED ones are the owner-tunable defaults the tests pin.
const (
	shutdownDelaySeconds         = 60                // ShutdownDelay: the /t value (s6.9 step 6)
	shutdownCommandLimit         = 120 * time.Second // PROPOSED-ADD ShutdownCommandLimit (s8)
	shutdownVerifyTimeout        = 10 * time.Minute  // ShutdownVerifyTimeout (03 s table)
	shutdownClosedProbes         = 2                 // PROPOSED-ADD ShutdownClosedProbes (s8)
	shutdownFailNightsBeforeMail = 3                 // ShutdownFailNightsBeforeMail (value implied by NAS-035)
	nasWokenFlagMaxAge           = 36 * time.Hour    // NASWokenFlagMaxAge PROPOSED default (s5)
	nasWokenFlagFutureSkew       = 5 * time.Minute   // future tolerance of the flag (s6.9 step 3)
)

// shutdownExitAccepted is ERROR_SHUTDOWN_IS_SCHEDULED: a shutdown is already scheduled, which
// counts as accepted (spec 12 s6.9 step 7).
const shutdownExitAccepted = 1190

// FinishInput is the input of Finish (spec 12 s3). It mirrors the field list the spec owns;
// core/target.FinishInput does not carry these fields yet (reconciliation is open, see report).
type FinishInput struct {
	AllPassesGood bool   // every pass row of the occurrence (retry rows included, RETIRED excluded) IsGood
	RetryPending  bool   // a QUEUED transport/after_crash retry row of the occurrence exists
	RunDir        string // run folder of the last pass row (commands.jsonl of the shutdown command)
}

// FinishResult is the outcome of Finish (spec 12 s3). A non-nil error from Finish means
// "shutdown not verified".
type FinishResult struct {
	Attempted bool   // shutdown.exe was run
	Verified  bool   // port 445 closed per s6.9
	Skipped   string // "" | retry_pending | shutdown_off | not_woken_by_us | woken_flag_expired | not_all_good | host_is_local | host_check_failed | settings_unreadable | not_applicable
	Error     string // short text, never a password
	Exit      int    // shutdown.exe exit, -1 if not run / spawn error
}

// ShutdownArgs returns the argv of `shutdown.exe /m \\host /s /t 60 /f /c "AAM Backup finished"`
// (spec 12 s6.9 step 6). The comment is one element.
func ShutdownArgs(host string) []string {
	return []string{
		"/m", `\\` + host,
		"/s",
		"/t", strconv.Itoa(shutdownDelaySeconds),
		"/f",
		"/c", "AAM Backup finished",
	}
}

// NextFailNights returns the new nas_shutdown_fail_nights value and whether AAM-NAS-06 is raised
// (spec 12 s6.10). A verified shutdown resets the counter; an attempted unverified one counts;
// a skip leaves it unchanged.
func NextFailNights(prev int, r FinishResult) (next int, raise bool) {
	switch {
	case r.Verified:
		return 0, false
	case r.Attempted:
		next = prev + 1
		return next, next == shutdownFailNightsBeforeMail
	default:
		return prev, false
	}
}

// Finish runs the shutdown rule of spec 12 s6.9: skip checks in order, DestIsLocal guard,
// shutdown.exe through the tool runner, 445 verify, WNet cancel. A skip returns nil; a non-nil
// error means the shutdown was not verified. Nothing here ever shuts down this machine.
func (s *SMB) Finish(ctx context.Context, in FinishInput) (FinishResult, error) {
	started := s.deps.Now()
	res := FinishResult{Exit: -1}
	err := s.shutdownRule(ctx, in, &res)

	// Step 9: the forced cancel follows the shutdown and every skip except retry_pending, which
	// leaves the session for the retry.
	if res.Skipped != "retry_pending" {
		if cerr := s.deps.WNet.Cancel(s.shareRoot, true); cerr != nil {
			s.deps.Log.Warn("nas_shutdown", "event", "nas_shutdown", "result", "cancel_error", "host", s.host, "win32", winCode(cerr))
		}
	}

	s.logFinish(res, s.deps.Now().Sub(started))
	return res, err
}

// shutdownRule runs steps 1 to 8 of s6.9 and fills res. It returns the error of an unverified
// shutdown; every skip returns nil.
func (s *SMB) shutdownRule(ctx context.Context, in FinishInput, res *FinishResult) error {
	// Step 1.
	if in.RetryPending {
		res.Skipped = "retry_pending"
		return nil
	}
	// Step 2.
	if !s.opts.ShutdownAfterBackup {
		res.Skipped = "shutdown_off"
		return nil
	}
	// Step 3.
	if skip := s.wokenFlagSkip(ctx, res); skip != "" {
		res.Skipped = skip
		return nil
	}
	// Step 4.
	if !in.AllPassesGood {
		res.Skipped = "not_all_good"
		return nil
	}
	// Step 5: never shut down this machine.
	local, err := s.DestIsLocal(ctx, "")
	if err != nil {
		res.Skipped = "host_check_failed"
		res.Error = err.Error()
		return nil
	}
	if local {
		res.Skipped = "host_is_local"
		return nil
	}
	if s.deps.RunTool == nil {
		res.Skipped = "not_applicable"
		return nil
	}

	// Step 6.
	res.Attempted = true
	started := s.deps.Now()
	tr := s.deps.RunTool(ctx, "shutdown", ShutdownArgs(s.host), shutdownCommandLimit)
	res.Exit = tr.Exit
	s.recordShutdownCommand(in.RunDir, tr, s.deps.Now().Sub(started))

	// Step 7.
	if tr.SpawnErr != nil || tr.TimedOut {
		msg := "shutdown command did not run: timed out"
		if tr.SpawnErr != nil {
			msg = "shutdown command did not run: " + tr.SpawnErr.Error()
		}
		res.Error = msg
		return errors.New(msg)
	}
	if tr.Exit != 0 && tr.Exit != shutdownExitAccepted {
		msg := fmt.Sprintf("shutdown refused (exit %d)", tr.Exit)
		if first := firstLine(tr.Stderr); first != "" {
			msg += ": " + first
		}
		res.Error = msg
		return errors.New(msg)
	}

	// Step 8.
	if err := s.verifyShutdown(ctx); err != nil {
		res.Error = err.Error()
		return err
	}
	res.Verified = true
	return nil
}

// wokenFlagSkip applies step 3 to nas_woken_by_us. It returns the skip reason, or "" when the
// flag is fresh. A store error is settings_unreadable; the error text goes to res.Error.
func (s *SMB) wokenFlagSkip(ctx context.Context, res *FinishResult) string {
	if s.deps.Settings == nil {
		res.Error = "no settings store"
		return "settings_unreadable"
	}
	v, ok, err := s.deps.Settings.Get(ctx, wokenFlagKey)
	if err != nil {
		res.Error = "nas_woken_by_us could not be read: " + err.Error()
		return "settings_unreadable"
	}
	if !ok || v == "" {
		return "not_woken_by_us"
	}
	ts, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return "woken_flag_expired"
	}
	now := s.deps.Now()
	if now.Sub(ts) > nasWokenFlagMaxAge || ts.Sub(now) > nasWokenFlagFutureSkew {
		return "woken_flag_expired"
	}
	return ""
}

// verifyShutdown polls port 445 every WakePoll until shutdownClosedProbes closed answers come
// in a row (spec 12 s6.9 step 8). It fails once shutdownVerifyTimeout has passed.
func (s *SMB) verifyShutdown(ctx context.Context) error {
	start := s.deps.Now()
	closedInRow := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.port445Open(ctx) {
			closedInRow = 0
		} else {
			closedInRow++
		}
		if closedInRow >= shutdownClosedProbes {
			return nil
		}
		if s.deps.Now().Sub(start) >= shutdownVerifyTimeout {
			return fmt.Errorf("NAS still answers on port 445 after %d min (shutdown cancelled or ignored)",
				int(shutdownVerifyTimeout/time.Minute))
		}
		if err := s.deps.Sleep(ctx, wakePoll); err != nil {
			return err
		}
	}
}

// recordShutdownCommand appends the one commands.jsonl line of the shutdown command (s6.9
// step 6). A missing run folder or a write error is logged and never changes the result.
func (s *SMB) recordShutdownCommand(runDir string, tr winsys.ToolResult, elapsed time.Duration) {
	if runDir == "" {
		s.deps.Log.Warn("nas_shutdown", "event", "nas_shutdown", "result", "no_run_dir", "host", s.host)
		return
	}
	cmd := runlog.Command{
		Time:       s.deps.Now(),
		Step:       "shutdown",
		Argv:       append([]string{"shutdown"}, ShutdownArgs(s.host)...),
		Exit:       tr.Exit,
		LimitS:     int64(shutdownCommandLimit / time.Second),
		DurationMS: elapsed.Milliseconds(),
	}
	if tr.SpawnErr != nil {
		cmd.SpawnError = tr.SpawnErr.Error()
	}
	if tr.TimedOut {
		cmd.Killed = "timeout"
	}
	if err := runlog.AppendCommand(runlog.Dir{Path: runDir}, cmd, s.RedactValues()); err != nil {
		s.deps.Log.Warn("nas_shutdown", "event", "nas_shutdown", "result", "commands_write_error", "host", s.host, "error", err.Error())
	}
}

// logFinish writes the nas_shutdown event (spec 12 s9). It never carries a password.
func (s *SMB) logFinish(res FinishResult, elapsed time.Duration) {
	args := []any{
		"skipped", res.Skipped,
		"attempted", res.Attempted,
		"verified", res.Verified,
		"exit", res.Exit,
		"elapsed_s", int(elapsed.Seconds()),
		"error", res.Error,
	}
	switch {
	case res.Skipped == "host_is_local" || res.Skipped == "host_check_failed":
		s.deps.Log.Error("nas_shutdown", append([]any{"event", "nas_shutdown"}, args...)...)
	case res.Error != "":
		s.deps.Log.Warn("nas_shutdown", append([]any{"event", "nas_shutdown"}, args...)...)
	default:
		s.deps.Log.Info("nas_shutdown", append([]any{"event", "nas_shutdown"}, args...)...)
	}
}

// firstLine returns the first non-empty line of s with its line ending removed.
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}
