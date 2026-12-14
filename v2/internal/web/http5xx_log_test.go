package web

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A handler that answers 500 leaves one "http 5xx" line with method, path and status, and no query string
// (logging audit F9). A 200 leaves none.
func TestLOG_Http5xxLine(t *testing.T) {
	var buf bytes.Buffer
	s := &Server{log: slog.New(slog.NewJSONHandler(&buf, nil))}
	h := s.recoverPanics(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/ok?token=secret", nil))
	if buf.Len() != 0 {
		t.Fatalf("a 200 wrote a log line: %s", buf.String())
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/thing?token=secret", nil))
	out := buf.String()
	for _, want := range []string{`"msg":"http 5xx"`, `"method":"POST"`, `"path":"/api/thing"`, `"status":500`, `"level":"WARN"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log %s lacks %s", out, want)
		}
	}
	if strings.Contains(out, "secret") {
		t.Errorf("the query string is in the log: %s", out)
	}
}
