package app

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"aam/internal/core/runner"
)

type c2EventLog struct {
	mu   sync.Mutex
	errs []string
}

func (e *c2EventLog) Error(id int, msg string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.errs = append(e.errs, msg)
	return nil
}

// #48 (SURF-03): the service's panic guard writes the log line with the worker's own stack and the Event Log entry
// (102), and signals the stop, when the runner raises a worker panic.
func TestC2GuardLogsWorkerPanic(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	el := &c2EventLog{}
	panicCh := make(chan struct{}, 2)
	var wg sync.WaitGroup
	guardGo(&wg, log, el, panicCh, "runner", func() {
		panic(&runner.WorkerPanic{Worker: "light", Value: "boom", Stack: []byte("goroutine 7 [running]:\nworker_frame_marker()")})
	})
	wg.Wait()
	select {
	case <-panicCh:
	default:
		t.Fatal("no stop signalled on panicCh")
	}
	out := buf.String()
	if !strings.Contains(out, `msg="goroutine panic"`) || !strings.Contains(out, "worker_frame_marker") || !strings.Contains(out, "boom") {
		t.Fatalf("log line = %s, want the panic with the worker's stack", out)
	}
	if len(el.errs) != 1 || !strings.Contains(el.errs[0], "service panic in runner") || !strings.Contains(el.errs[0], "runner light worker panic: boom") {
		t.Fatalf("event log = %v", el.errs)
	}
}
