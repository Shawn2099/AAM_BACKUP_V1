package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/notify"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

// 2.1 B12 through the composition root: cfg.Network.Proxy reaches the rclone tool, the healthcheck client of the
// notifier and the production clock checker (maintenance runs it), with no seam replacing any of them.
func TestM1_ComposePassesProxyToThreeClients(t *testing.T) {
	var connects, plain atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			connects.Add(1)
		} else {
			plain.Add(1)
		}
		http.Error(w, "refused by the test proxy", http.StatusBadGateway)
	}))
	defer proxy.Close()

	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	cfg.Source.Path = env.SourceDir
	cfg.Cloud.Bucket = "b"
	cfg.Network.Proxy = proxy.URL
	cfg.Notifications.HealthcheckURL = "http://hc.example.test/token"
	a, err := compose(env.Paths, &cfg, nil, nil, env.DB, env.Clock.Now, nil, composeSeams{diskFree: diskfree.Fake, snapshots: &winsys.FakeSnapshots{}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}

	if a.Tool.Proxy() != proxy.URL {
		t.Errorf("rclone tool proxy = %q, want %q", a.Tool.Proxy(), proxy.URL)
	}

	a.Notify.Ping(context.Background(), notify.PingSuccess)
	if plain.Load() != 1 {
		t.Errorf("healthcheck ping reached the proxy %d times, want 1", plain.Load())
	}

	before := connects.Load()
	if _, err := a.Runner.RunForeground(context.Background(), runner.ManualRequest{Job: "maintenance", Actor: "cli:test"}); err != nil {
		t.Fatalf("RunForeground: %v", err)
	}
	if connects.Load() == before {
		t.Error("the production clock checker did not go through the proxy")
	}
}

// With no proxy configured the three clients are direct.
func TestM1_ComposeNoProxy(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	cfg.Source.Path = env.SourceDir
	cfg.Cloud.Bucket = "b"
	a, err := compose(env.Paths, &cfg, nil, nil, env.DB, env.Clock.Now, nil, composeSeams{diskFree: diskfree.Fake, snapshots: &winsys.FakeSnapshots{}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Tool.Proxy() != "" {
		t.Errorf("rclone tool proxy = %q, want none", a.Tool.Proxy())
	}
}
