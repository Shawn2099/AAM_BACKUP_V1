package app_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"aam/internal/app"
	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/store"
	"aam/internal/winsys"
)

type stubEventLog struct {
	ids []int
}

func (s *stubEventLog) Info(id int, _ string) error    { s.ids = append(s.ids, id); return nil }
func (s *stubEventLog) Warning(id int, _ string) error { s.ids = append(s.ids, id); return nil }
func (s *stubEventLog) Error(id int, _ string) error   { s.ids = append(s.ids, id); return nil }

func validTOML(src string) string {
	return `schema_version = 1
firm_name = "Test Firm"
[source]
mode = "whole_drive"
path = ` + strconv.Quote(src) + `
[cloud]
bucket = "test-bucket"
schedule = "daily 22:00"
[notifications]
smtp_host = "smtp.gmail.com"
smtp_port = 587
smtp_username = "a@example.test"
sender = "a@example.test"
alerts = ["ops@example.test"]
`
}

func TestAPP001_005_ConfigInvalidStopsWithCode5(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	_ = p.EnsureDirs()
	_ = os.MkdirAll(p.Bin, 0o750)
	// Invalid TOML
	_ = os.WriteFile(p.Config(), []byte("bad = "), 0o600)

	el := &stubEventLog{}
	r := make(chan winsys.ChangeRequest, 4)
	s := make(chan winsys.Status, 16)

	svcSpec, code := app.Execute(app.Options{Paths: p, EventLog: el, SkipChdir: true}, nil, r, s)
	if !svcSpec || code != 5 {
		t.Fatalf("Execute bad config: svcSpec=%v code=%d, want true, 5", svcSpec, code)
	}
	if len(el.ids) == 0 || el.ids[0] != 190 {
		t.Fatalf("expected Event Log 190, got %v", el.ids)
	}
}

func TestAPP008_020_StartupRunStopAndFlagDelete(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	_ = p.EnsureDirs()
	_ = os.MkdirAll(p.Bin, 0o750)
	src := filepath.Join(base, "src")
	_ = os.MkdirAll(src, 0o750)

	if err := os.WriteFile(p.Config(), []byte(validTOML(src)), 0o600); err != nil {
		t.Fatal(err)
	}
	// Pre-create DB (ModeService requires existing DB).
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeCreate, Root: p.Root})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// Write maintenance.flag to verify step 7 deletes it.
	if err := os.WriteFile(p.MaintenanceFlag(), []byte(`{"purpose":"upgrade"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	el := &stubEventLog{}
	r := make(chan winsys.ChangeRequest, 8)
	s := make(chan winsys.Status, 32)

	type res struct {
		svc  bool
		code uint32
	}
	done := make(chan res, 1)
	go func() {
		svc, code := app.Execute(app.Options{Paths: p, EventLog: el, SkipChdir: true}, nil, r, s)
		done <- res{svc, code}
	}()

	// Wait for StateRunning.
	deadline := time.Now().Add(5 * time.Second)
	running := false
	var seen []winsys.Status
	for time.Now().Before(deadline) {
		select {
		case st := <-s:
			seen = append(seen, st)
			if st.State == winsys.StateRunning {
				running = true
			}
			if st.State == winsys.StateStopped {
				t.Fatalf("service stopped early: st=%+v el=%v", st, el.ids)
			}
		case <-time.After(10 * time.Millisecond):
		}
		if running {
			break
		}
	}
	if !running {
		t.Fatalf("service did not reach StateRunning; seen=%+v el=%v", seen, el.ids)
	}

	if _, err := os.Stat(p.MaintenanceFlag()); !os.IsNotExist(err) {
		t.Fatalf("expected maintenance.flag deleted at step 7, stat err=%v", err)
	}

	r <- winsys.ChangeRequest{Cmd: winsys.CmdStop}
	out := <-done
	if out.svc || out.code != 0 {
		t.Fatalf("stop result = %+v, want false, 0", out)
	}
	_ = config.Default()
}
