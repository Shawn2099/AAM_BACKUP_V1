package runner_test

import (
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func (s *syncBuf) lines(t *testing.T) []map[string]any {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(s.b.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad log line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

// Every log line of a pass names its run, job, target and occurrence, and the pass ends with one "pass end"
// line that carries the status (logging audit F2, F4, F6).
func TestLOG_PassLinesCarryRunContextAndPassEnd(t *testing.T) {
	buf := &syncBuf{}
	g := newPipeRig(t, pipeOpts{years: []string{"FY26-27"}, nightRule: neverCheckNight,
		log: slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	rows := g.c3Night("cloud", bdT0)
	id := float64(rows[0].ID)

	var passEnd int
	var guards int
	for _, m := range buf.lines(t) {
		switch m["msg"] {
		case "pass end":
			passEnd++
			if m["run_id"] != id {
				t.Errorf("pass end run_id = %v, want %v", m["run_id"], id)
			}
			for _, k := range []string{"status", "job", "target", "duration_s", "scheduled_for"} {
				if _, ok := m[k]; !ok {
					t.Errorf("pass end line has no %q: %v", k, m)
				}
			}
			if m["status"] != rows[0].Status && g.row(rows[0].ID).Status != m["status"] {
				t.Errorf("pass end status = %v, row status = %v", m["status"], g.row(rows[0].ID).Status)
			}
		case "guards":
			guards++
		}
		if m["run_id"] == id {
			for _, k := range []string{"job", "target", "scheduled_for"} {
				if _, ok := m[k]; !ok {
					t.Errorf("line %q of run %v has no %q: %v", m["msg"], id, k, m)
				}
			}
		}
	}
	if passEnd != 1 {
		t.Fatalf("got %d 'pass end' lines, want 1\n%s", passEnd, buf.b.String())
	}
	if guards == 0 {
		t.Errorf("no 'guards' line\n%s", buf.b.String())
	}
}
