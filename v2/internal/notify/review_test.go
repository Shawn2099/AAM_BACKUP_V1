package notify_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/notify"
	"aam/internal/testsupport/tempenv"
)

// Review N1: a failed healthcheck ping must not log the secret ping URL (token path).
func TestReview_N1_PingFailureDoesNotLogURL(t *testing.T) {
	srv := httptest.NewServer(nil)
	base := srv.URL
	srv.Close() // connection refused -> *url.Error carrying the full URL

	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Notifications.HealthcheckURL = base + "/SECRET-PING-TOKEN-1234"
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	n := notify.New(notify.Deps{
		DB:     env.DB,
		Config: func() *config.Config { return &cfg },
		Now:    env.Clock.Now,
		Log:    log,
	})
	n.Ping(context.Background(), notify.PingSuccess)

	out := buf.String()
	if !strings.Contains(out, "healthcheck failed") {
		t.Fatalf("expected a failure log line, got %q", out)
	}
	if strings.Contains(out, "SECRET-PING-TOKEN-1234") {
		t.Fatalf("secret ping token leaked into log: %s", out)
	}
}
