package rclone

import (
	"errors"
	"testing"

	"aam/internal/core/status"
)

func cleanEv(transfers int64) Evidence {
	return Evidence{Stats: &Stats{Transfers: transfers}}
}

func allowedRerun(skipped ...string) RerunDecision {
	in := goodInput()
	in.Class.Candidates, in.Probes = nil, nil
	for _, p := range skipped {
		in.Class.Candidates = append(in.Class.Candidates, SkipCandidate{Path: p, Kind: SkipFile})
		in.Probes = append(in.Probes, ProbeResult{p, false})
	}
	return DecideRerun(in)
}

func refusedRerun(mut func(*RerunInput)) RerunDecision {
	in := deepCopy(goodInput())
	mut(&in)
	return DecideRerun(in)
}

func TestClassifyPassTable(t *testing.T) {
	errEv := Evidence{Stats: &Stats{Errors: 2}, Errors: []ErrLine{{Msg: "x", Object: "a"}}}
	cleanRerun := &AttemptResult{Exit: 0, Evidence: Evidence{Stats: &Stats{Deletes: 2, Transfers: 0}}}
	cases := []struct {
		name   string
		in     PassInput
		status status.Status
		reason string
		fault  string
		retry  bool
		skips  int
	}{
		{"success", PassInput{First: AttemptResult{Evidence: cleanEv(3)}}, status.Success, "", "", false, 0},
		{"success no changes", PassInput{First: AttemptResult{Evidence: cleanEv(0)}}, status.Success, "no_changes", "", false, 0},
		{"exit 0 no stats", PassInput{First: AttemptResult{}}, status.Failed, "unproven", "AAM-TOOL-04", false, 0},
		{"exit 0 stats errors", PassInput{First: AttemptResult{Evidence: Evidence{Stats: &Stats{Errors: 1}}}}, status.Failed, "unproven", "AAM-TOOL-04", false, 0},
		{"exit 0 error line", PassInput{First: AttemptResult{Evidence: Evidence{Stats: &Stats{}, Errors: []ErrLine{{Msg: "x"}}}}}, status.Failed, "unproven", "AAM-TOOL-04", false, 0},
		{"exit 0 generic line", PassInput{First: AttemptResult{Evidence: Evidence{Stats: &Stats{}, Generic: []ErrLine{{Msg: "Attempt 1/1 failed"}}}}}, status.Failed, "unproven", "AAM-TOOL-04", false, 0},
		{"exit 0 fatal flag", PassInput{First: AttemptResult{Evidence: Evidence{Stats: &Stats{FatalError: true}}}}, status.Failed, "unproven", "AAM-TOOL-04", false, 0},
		{"spawn", PassInput{First: AttemptResult{SpawnErr: errors.New("x")}}, status.Failed, "fault", "AAM-TOOL-03", false, 0},
		{"stop", PassInput{First: AttemptResult{Killed: "stop", Exit: -1}}, status.Abandoned, "stop", "", false, 0},
		{"stall", PassInput{First: AttemptResult{Killed: "stall", Exit: -1}}, status.Failed, "fault", "AAM-TOOL-02", true, 0},
		{"wall", PassInput{First: AttemptResult{Killed: "wall"}}, status.Failed, "fault", "AAM-TOOL-02", true, 0},
		{"deadline", PassInput{First: AttemptResult{Killed: "deadline"}}, status.Failed, "fault", "AAM-TOOL-02", true, 0},
		{"unknown kill", PassInput{First: AttemptResult{Killed: "other"}}, status.Failed, "fault", "AAM-TOOL-02", true, 0},
		{"time limit", PassInput{First: AttemptResult{Exit: 10, Evidence: cleanEv(1)}}, status.Partial, "time_limit", "AAM-RUN-01", false, 0},
		{"time limit first upload", PassInput{First: AttemptResult{Exit: 10}, FirstUpload: true}, status.Partial, "first_upload", "", false, 0},
		{"time limit never reruns", PassInput{First: AttemptResult{Exit: 10}, Rerun: allowedRerun("a")}, status.Partial, "time_limit", "AAM-RUN-01", false, 0},
		{"exit 3", PassInput{First: AttemptResult{Exit: 3}}, status.Failed, "fault", "AAM-SRC-01", false, 0},
		{"exit 3 with allowed-looking decision", PassInput{First: AttemptResult{Exit: 3}, Rerun: allowedRerun("a"), Second: cleanRerun}, status.Failed, "fault", "AAM-SRC-01", false, 0},
		{"snapshot lost", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: refusedRerun(func(in *RerunInput) { in.SnapshotStillExists = false })}, status.Failed, "snapshot_lost", "AAM-SRC-01", false, 0},
		{"source root error", PassInput{First: AttemptResult{Exit: 1, Evidence: Evidence{RootErrors: []ErrLine{{Msg: "error reading source root directory"}}}}}, status.Failed, "source_root", "AAM-SRC-01", false, 0},
		{"exit 7", PassInput{First: AttemptResult{Exit: 7}}, status.Failed, "fault", "AAM-TOOL-04", false, 0},
		{"exit 7 auth", PassInput{First: AttemptResult{Exit: 7}, Transport: Fault{Code: "AAM-CLD-03"}}, status.Failed, "fault", "AAM-CLD-03", false, 0},
		{"skipped files", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a", "b"), Second: cleanRerun}, status.SkippedFiles, "skipped", "", false, 2},
		{"rerun not run", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a")}, status.Partial, "rerun_not_run", "AAM-RUN-02", false, 0},
		{"rerun exit 1", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a"), Second: &AttemptResult{Exit: 1, Evidence: errEv}}, status.Partial, "rerun_failed", "AAM-RUN-02", false, 0},
		{"rerun exit 0 with errors", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a"), Second: &AttemptResult{Exit: 0, Evidence: errEv}}, status.Partial, "rerun_unproven", "AAM-RUN-02", false, 0},
		{"rerun exit 0 no stats", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a"), Second: &AttemptResult{}}, status.Partial, "rerun_unproven", "AAM-RUN-02", false, 0},
		{"rerun time limit", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a"), Second: &AttemptResult{Exit: 10}}, status.Partial, "time_limit", "AAM-RUN-01", false, 0},
		{"rerun lost snapshot", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a"), Second: &AttemptResult{Exit: 3}}, status.Failed, "snapshot_lost", "AAM-SRC-01", false, 0},
		{"rerun stopped", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a"), Second: &AttemptResult{Killed: "stop"}}, status.Abandoned, "stop", "", false, 0},
		{"rerun stalled", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a"), Second: &AttemptResult{Killed: "stall"}}, status.Failed, "fault", "AAM-TOOL-02", true, 0},
		{"rerun spawn error", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: allowedRerun("a"), Second: &AttemptResult{SpawnErr: errors.New("x")}}, status.Failed, "fault", "AAM-TOOL-03", false, 0},
		{"not allowed, errors", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: refusedRerun(func(in *RerunInput) { in.Probes[0].Readable = true })}, status.Partial, "errors", "AAM-RUN-02", false, 0},
		{"no decision at all", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}}, status.Partial, "errors", "AAM-RUN-02", false, 0},
		{"second given but decision refused", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Rerun: refusedRerun(func(in *RerunInput) { in.Class.Unknown = []ErrLine{{Msg: "x"}} }), Second: cleanRerun}, status.Partial, "errors", "AAM-RUN-02", false, 0},
		{"exit 6 errors", PassInput{First: AttemptResult{Exit: 6, Evidence: errEv}}, status.Partial, "errors", "AAM-RUN-02", false, 0},
		{"exit 4", PassInput{First: AttemptResult{Exit: 4}}, status.Partial, "errors", "AAM-RUN-02", false, 0},
		{"exit 1 no errors", PassInput{First: AttemptResult{Exit: 1, Evidence: Evidence{Stats: &Stats{}}}}, status.Failed, "fault", "AAM-TOOL-04", false, 0},
		{"exit 1 no stats", PassInput{First: AttemptResult{Exit: 1}}, status.Failed, "fault", "AAM-TOOL-04", false, 0},
		{"exit 1 fatal", PassInput{First: AttemptResult{Exit: 1, Evidence: Evidence{Stats: &Stats{Errors: 2, FatalError: true}}}}, status.Failed, "fault", "AAM-TOOL-04", false, 0},
		{"exit 1 retryable net", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Transport: Fault{Code: "AAM-CLD-01", Retryable: true}}, status.Failed, "fault", "AAM-CLD-01", true, 0},
		{"exit 1 auth", PassInput{First: AttemptResult{Exit: 1, Evidence: errEv}, Transport: Fault{Code: "AAM-CLD-03"}}, status.Failed, "fault", "AAM-CLD-03", false, 0},
		{"exit 2", PassInput{First: AttemptResult{Exit: 2, Evidence: errEv}}, status.Failed, "fault", "AAM-TOOL-04", false, 0},
	}
	for _, tc := range cases {
		got := ClassifyPass(tc.in)
		if got.Status != tc.status || got.Reason != tc.reason || got.Fault != tc.fault || got.Retry != tc.retry || len(got.Skipped) != tc.skips {
			t.Errorf("%s: got %+v, want %s %q %q retry=%v skips=%d", tc.name, got, tc.status, tc.reason, tc.fault, tc.retry, tc.skips)
		}
	}
}

// SKIPPED_FILES needs an allowed rerun AND a clean rerun: nothing else may produce it.
func TestClassifyPassSkippedOnlyThroughAllowedCleanRerun(t *testing.T) {
	errEv := Evidence{Stats: &Stats{Errors: 1}, Errors: []ErrLine{{Msg: "x", Object: "a"}}}
	clean := &AttemptResult{Exit: 0, Evidence: cleanEv(0)}
	for exit := -1; exit <= 11; exit++ {
		for _, killed := range []string{"", "stop", "stall"} {
			for _, rerun := range []RerunDecision{{}, allowedRerun("a"), refusedRerun(func(in *RerunInput) { in.Probes[0].Readable = true })} {
				for _, second := range []*AttemptResult{nil, clean, {Exit: 1, Evidence: errEv}} {
					in := PassInput{First: AttemptResult{Exit: exit, Killed: killed, Evidence: errEv}, Rerun: rerun, Second: second}
					o := ClassifyPass(in)
					if o.Status != status.SkippedFiles {
						continue
					}
					ok := rerun.Allowed && second == clean && killed == "" && (exit == 1 || exit == 4 || exit == 5 || exit == 6)
					if !ok || len(o.Skipped) == 0 {
						t.Errorf("SKIPPED_FILES from exit=%d killed=%q allowed=%v second=%v", exit, killed, rerun.Allowed, second)
					}
				}
			}
		}
	}
}

// The whole story with the real logs: first run, rerun, next night.
func TestClassifyPassRealStory(t *testing.T) {
	first := realLog(t, "e1_first_run_retries1.jsonl")
	c := ClassifyDetailed(first)
	in := RerunInput{Exit: 1, Fatal: first.HasFatal(), Class: c, SourceRootError: first.HasSourceRootError(), SnapshotInUse: true, SnapshotStillExists: true}
	for _, cand := range c.Candidates {
		in.Probes = append(in.Probes, ProbeResult{cand.Path, false})
	}
	dec := DecideRerun(in)
	rerun := realLog(t, "e1_rerun_exclude.jsonl")
	o := ClassifyPass(PassInput{First: AttemptResult{Exit: 1, Evidence: first}, Rerun: dec, Second: &AttemptResult{Exit: 0, Evidence: rerun}})
	if o.Status != status.SkippedFiles || len(o.Skipped) != 5 {
		t.Errorf("story: %+v", o)
	}
	if d := CountDeletions(rerun, KindSMB); d.Files != 2 || !d.Consistent {
		t.Errorf("the rerun applied 2 deletions: %+v", d)
	}
	// without the rerun, the same first attempt is PARTIAL, never good
	if o := ClassifyPass(PassInput{First: AttemptResult{Exit: 1, Evidence: first}, Rerun: dec}); o.Status != status.Partial {
		t.Errorf("no rerun result: %+v", o)
	}
	next := realLog(t, "e1_next_night.jsonl")
	if o := ClassifyPass(PassInput{First: AttemptResult{Exit: 0, Evidence: next}}); o.Status != status.Success {
		t.Errorf("next night: %+v", o)
	}
	cut := realLog(t, "e2_nas_cut.jsonl")
	if o := ClassifyPass(PassInput{First: AttemptResult{Exit: 10, Evidence: cut}}); o.Status != status.Partial || o.Reason != "time_limit" {
		t.Errorf("cut-off night: %+v", o)
	}
	missing := realLog(t, "e1_neg_c_source_missing.jsonl")
	if o := ClassifyPass(PassInput{First: AttemptResult{Exit: 3, Evidence: missing}}); o.Status != status.Failed {
		t.Errorf("source missing: %+v", o)
	}
}
