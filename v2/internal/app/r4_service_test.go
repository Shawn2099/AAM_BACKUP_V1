package app_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"aam/internal/app"
	"aam/internal/winsys"
)

// TestR4_4_ServiceStartAppliesLiveListenToFirewall: the service start hands the listen address from the
// current config to the firewall step, so a dashboard port changed on the settings page and applied by a
// restart moves the rule too (R4-4). The same hook is what app.RunService wires to setup.EnsureFirewall.
func TestR4_4_ServiceStartAppliesLiveListenToFirewall(t *testing.T) {
	p := wwPaths(t)
	addr := wwFreeAddr(t)
	wwWriteConfig(t, p, addr)
	wwCreateDB(t, p, nil)
	wwCreateSecrets(t, p)

	var mu sync.Mutex
	var got []string
	r := make(chan winsys.ChangeRequest, 8)
	s := make(chan winsys.Status, 256)
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.Execute(app.Options{
			Paths: p, EventLog: &wwEventLog{}, SkipChdir: true,
			EnsureFirewall: func(_ context.Context, listen string) error {
				mu.Lock()
				got = append(got, listen)
				mu.Unlock()
				return nil
			},
		}, nil, r, s)
	}()
	deadline := time.After(30 * time.Second)
wait:
	for {
		select {
		case st := <-s:
			if st.State == winsys.StateRunning {
				break wait
			}
			if st.State == winsys.StateStopped {
				t.Fatalf("service stopped before running: %+v", st)
			}
		case <-deadline:
			t.Fatal("service never reached Running")
		}
	}
	r <- winsys.ChangeRequest{Cmd: winsys.CmdStop}
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("service did not stop")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != addr {
		t.Fatalf("firewall hook called with %v, want exactly [%s]", got, addr)
	}
}
