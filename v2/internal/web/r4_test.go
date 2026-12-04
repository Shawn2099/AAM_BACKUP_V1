package web

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestR4_13_LoginGateRefusesQueueBeyondLimit: a flood of bad logins cannot queue without limit behind the
// gate's mutex and its 1 s failure sleep. Attempts beyond loginMaxQueued get 503 at once; the queued ones are
// still answered 401 when the gate frees up.
func TestR4_13_LoginGateRefusesQueueBeyondLimit(t *testing.T) {
	release := make(chan struct{})
	var sleeping atomic.Int32
	g := newLoginGate(
		func(phc, pw string) (bool, error) { return false, nil },
		func(time.Duration) { sleeping.Add(1); <-release },
		thrLogger(io.Discard),
	)
	const total = 40
	type res struct{ status int }
	out := make(chan res, total)
	for range total {
		go func() {
			r := g.attempt(thrAdminHash, thrViewerHash, "wrong-password-Q9", thrNext, testNow)
			out <- res{r.Status}
		}()
	}
	refused := 0
	deadline := time.After(3 * time.Second)
	for refused < total-loginMaxQueued {
		select {
		case r := <-out:
			if r.status != http.StatusServiceUnavailable {
				t.Fatalf("early answer status %d, want 503", r.status)
			}
			refused++
		case <-deadline:
			t.Fatalf("only %d of %d excess attempts were refused promptly", refused, total-loginMaxQueued)
		}
	}
	close(release)
	for range loginMaxQueued {
		select {
		case r := <-out:
			if r.status != http.StatusUnauthorized {
				t.Fatalf("queued attempt status %d, want 401", r.status)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("queued attempt never answered")
		}
	}
	// With the queue empty a correct password logs in at once.
	g2 := newLoginGate(func(phc, pw string) (bool, error) { return pw == thrAdminPW, nil }, func(time.Duration) {}, thrLogger(io.Discard))
	if r := g2.attempt(thrAdminHash, thrViewerHash, thrAdminPW, thrNext, testNow); r.Status != http.StatusSeeOther {
		t.Fatalf("good login status %d, want 303", r.Status)
	}
}

// TestR4_11_SettingsSavesDoNotOverlap: two concurrent POST /settings never run their read-diff-save-SetConfig
// steps at the same time, so one cannot overwrite the other's .tmp file or live config.
func TestR4_11_SettingsSavesDoNotOverlap(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	var inside, overlaps atomic.Int32
	e := shEnvHook(t, cfg, srvNow, nil, func() {
		if inside.Add(1) > 1 {
			overlaps.Add(1)
		}
		time.Sleep(40 * time.Millisecond)
		inside.Add(-1)
	})
	base := shForm(e.cur)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, hours := range []string{"7", "8"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := shSave(t, e, shWith(base, "cloud.max_hours", hours))
			codes[i] = rec.Code
		}()
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusSeeOther {
			t.Fatalf("save %d: status %d, want 303", i, c)
		}
	}
	if overlaps.Load() != 0 {
		t.Fatalf("two saves were inside SetConfig at once")
	}
	got := shLoad(t, e).Cloud.MaxHours
	if got != 7 && got != 8 {
		t.Fatalf("saved max_hours = %d, want 7 or 8", got)
	}
	if !strings.Contains(string(shFile(t, e)), "max_hours") {
		t.Fatalf("config file lost its content")
	}
}
