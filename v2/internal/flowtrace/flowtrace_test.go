package flowtrace

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func readLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, m)
	}
	return out
}

func TestEmitFieldsAndDailyFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "trace")
	// 20:00 UTC is 01:30 the next day in Indian time: the file is named by the program's own (IST) date.
	now := time.Date(2026, 12, 3, 20, 0, 0, 123e6, time.UTC)
	w := New(dir, "boot1", func() time.Time { return now }, nil)
	w.Emit(Rec{Step: "S7a", Edge: Start, Run: 7, Occ: "nas@x", Target: "nas", FY: "FY26-27"})
	w.Emit(Rec{Step: "S7a", Edge: End, Run: 7, Occ: "nas@x", Target: "nas", FY: "FY26-27", Outcome: Fail, Reason: "exit_code", Data: map[string]any{"exit": 3}})
	_ = w.Close()

	recs := readLines(t, filepath.Join(dir, "2026-12-04.jsonl"))
	if len(recs) != 2 {
		t.Fatalf("records = %d, want 2", len(recs))
	}
	first, second := recs[0], recs[1]
	if first["ts"] != "2026-12-04T01:30:00.123+05:30" || first["seq"].(float64) != 1 || first["boot"] != "boot1" {
		t.Fatalf("first = %v", first)
	}
	if _, has := first["outcome"]; has {
		t.Fatalf("start record carries an outcome: %v", first)
	}
	if second["seq"].(float64) != 2 || second["outcome"] != "fail" || second["reason"] != "exit_code" {
		t.Fatalf("second = %v", second)
	}
	for _, k := range []string{"ts", "seq", "boot", "step", "edge", "run", "occ", "target", "fy", "outcome", "reason", "data"} {
		if _, ok := second[k]; !ok {
			t.Errorf("field %q missing", k)
		}
	}
}

func TestNilWriterIsSafe(t *testing.T) {
	var w *Writer
	w.Emit(Rec{Step: "S1", Edge: Start})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteErrorNeverPanicsAndLogsOnce(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "trace")
	// A file where the folder should be: every open fails.
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	w := New(blocker, "b", nil, log)
	for i := 0; i < 5; i++ {
		w.Emit(Rec{Step: "S1", Edge: Start})
	}
	if n := strings.Count(buf.String(), "flow trace write failed"); n != 1 {
		t.Fatalf("logged %d times, want 1:\n%s", n, buf.String())
	}
	// The folder becomes usable: tracing continues by itself.
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	w.Emit(Rec{Step: "S1", Edge: End, Outcome: OK})
	_ = w.Close()
	ents, _ := os.ReadDir(blocker)
	if len(ents) != 1 {
		t.Fatalf("trace files = %d, want 1", len(ents))
	}
	recs := readLines(t, filepath.Join(blocker, ents[0].Name()))
	if len(recs) != 1 || recs[0]["seq"].(float64) != 6 {
		t.Fatalf("records after recovery = %v (seq keeps rising)", recs)
	}
	if !strings.Contains(buf.String(), "flow trace writes again") {
		t.Fatalf("recovery not logged:\n%s", buf.String())
	}
}

func TestConcurrentEmitKeepsWholeLinesAndUniqueSeq(t *testing.T) {
	dir := t.TempDir()
	w := New(dir, "b", nil, nil)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				w.Emit(Rec{Step: "S7", Edge: Start, Data: map[string]any{"pad": strings.Repeat("x", 300)}})
			}
		}()
	}
	wg.Wait()
	_ = w.Close()
	ents, _ := os.ReadDir(dir)
	seen := map[float64]bool{}
	for _, e := range ents {
		for _, r := range readLines(t, filepath.Join(dir, e.Name())) {
			s := r["seq"].(float64)
			if seen[s] {
				t.Fatalf("seq %v twice", s)
			}
			seen[s] = true
		}
	}
	if len(seen) != 200 {
		t.Fatalf("records = %d, want 200", len(seen))
	}
}

func TestUnmarshalableDataStillWritesARecord(t *testing.T) {
	dir := t.TempDir()
	w := New(dir, "b", nil, nil)
	w.Emit(Rec{Step: "S1", Edge: Start, Data: map[string]any{"ch": make(chan int)}})
	_ = w.Close()
	ents, _ := os.ReadDir(dir)
	recs := readLines(t, filepath.Join(dir, ents[0].Name()))
	if len(recs) != 1 || !strings.Contains(recs[0]["data"].(map[string]any)["marshal_error"].(string), "chan") {
		t.Fatalf("records = %v", recs)
	}
}
