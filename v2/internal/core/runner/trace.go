package runner

import (
	"strings"
	"time"

	"aam/internal/flowtrace"
)

// tracer writes the flow trace records of one run (SIMULATION.md s3.1, s3.1a). Every record carries the
// occurrence (destination and scheduled time) so one night's run groups together.
type tracer struct {
	w      *flowtrace.Writer
	occ    string
	target string
	open   []*span // spans started and not ended, oldest first
}

// occKey is the trace "occ" of an occurrence: destination and scheduled time.
func occKey(target string, scheduledFor time.Time) string {
	return target + "@" + scheduledFor.UTC().Format(time.RFC3339)
}

// span is one step: a start record now and exactly one end record later.
type span struct {
	t     *tracer
	step  string
	run   int64
	fy    string
	ended bool
}

// start writes the start record of step.
func (t *tracer) start(step string, run int64, fy string, data any) *span {
	t.w.Emit(flowtrace.Rec{Step: step, Edge: flowtrace.Start, Run: run, Occ: t.occ, Target: t.target, FY: fy, Data: data})
	s := &span{t: t, step: step, run: run, fy: fy}
	t.open = append(t.open, s)
	return s
}

// end writes the end record once; later calls do nothing. An outcome other than ok needs a reason.
func (s *span) end(outcome, reason string, data any) {
	if s == nil || s.ended {
		return
	}
	s.ended = true
	for i, o := range s.t.open {
		if o == s {
			s.t.open = append(s.t.open[:i], s.t.open[i+1:]...)
			break
		}
	}
	if outcome == "" {
		outcome = flowtrace.OK
	}
	if outcome != flowtrace.OK && reason == "" {
		reason = "unspecified"
	}
	s.t.w.Emit(flowtrace.Rec{Step: s.step, Edge: flowtrace.End, Run: s.run, Occ: s.t.occ, Target: s.t.target, FY: s.fy,
		Outcome: outcome, Reason: reason, Data: data})
}

// endIfOpen closes a span left open by an early return or a panic.
func (s *span) endIfOpen(outcome, reason string) {
	if s != nil && !s.ended {
		s.end(outcome, reason, nil)
	}
}

// redactArgv replaces any argument that is or contains a secret (the rule of runlog's command log).
func redactArgv(argv []string, secrets []string) []string {
	out := make([]string, len(argv))
	for i, a := range argv {
		out[i] = a
		for _, s := range secrets {
			if s == "" {
				continue
			}
			if a == s || (len(s) >= 4 && strings.Contains(a, s)) {
				out[i] = "<redacted>"
				break
			}
		}
	}
	return out
}

// closeAll ends every open span, newest first (a panic or an early return left them open).
func (t *tracer) closeAll(outcome, reason string) {
	for len(t.open) > 0 {
		t.open[len(t.open)-1].end(outcome, reason, nil)
	}
}
