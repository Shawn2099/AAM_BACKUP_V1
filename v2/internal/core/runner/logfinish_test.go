package runner

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"aam/internal/store"
)

// The occurrence-finish warning keeps one "event" key (the run-end event) and the failing step in "step".
// A duplicate key would make the JSON line ambiguous for readers of the log.
func TestLogFinishHasOneEventKey(t *testing.T) {
	var buf bytes.Buffer
	r := &Runner{d: Deps{Log: slog.New(slog.NewJSONHandler(&buf, nil))}}
	r.logFinish("occurrence_finish_write_failed", store.Run{ID: 7}, "err", "boom")
	line := strings.TrimSpace(buf.String())
	if n := strings.Count(line, `"event":`); n != 1 {
		t.Fatalf("event key count %d in %s", n, line)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatal(err)
	}
	if m["step"] != "occurrence_finish_write_failed" {
		t.Fatalf("step = %v", m["step"])
	}
}
