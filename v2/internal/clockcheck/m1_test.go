package clockcheck_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/clockcheck"
)

// B12: the clock check goes through the configured proxy. HTTPS reaches a proxy as CONNECT; the test proxy
// counts it and refuses, so nothing leaves the machine.
func TestM1_ClockCheckThroughProxy(t *testing.T) {
	var connects atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			connects.Add(1)
		}
		http.Error(w, "no", http.StatusBadGateway)
	}))
	defer proxy.Close()

	m := clockcheck.NewWithProxy(proxy.URL).Measure(context.Background(), time.Now())
	if connects.Load() == 0 {
		t.Fatalf("the clock check did not go through the proxy (measurement %+v)", m)
	}
	if m.Err == "" {
		t.Fatal("a refused proxy still gave a time")
	}
}

// With no proxy configured the clock check is direct, whatever the machine's proxy variables say.
func TestM1_ClockCheckIgnoresMachineProxy(t *testing.T) {
	var connects atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { connects.Add(1) }))
	defer proxy.Close()
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("HTTP_PROXY", proxy.URL)
	c := clockcheck.New()
	c.URL, c.URLFallback = "http://127.0.0.1:1/", "" // refused at once, no network
	c.Measure(context.Background(), time.Now())
	if connects.Load() != 0 {
		t.Fatalf("a machine proxy variable was used (%d requests)", connects.Load())
	}
}
