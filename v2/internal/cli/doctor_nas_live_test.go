package cli

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"strings"
	"testing"

	"aam/internal/doctor"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/testsupport/fakewin"
)

// The live NAS probe runs setup's probe code through fakes only: no real NAS, share or packet is touched.

const (
	liveTestShare = `\\nas.test\aam`
	liveTestPath  = `\\nas.test\aam\backups`
	liveTestDial  = "nas.test:445"
)

// memCanaryFS is an in-memory setup.CanaryFS.
type memCanaryFS struct {
	files     map[string][]byte
	createErr error
	removeErr error
	ops       []string
}

func (m *memCanaryFS) Create(p string, data []byte) error {
	m.ops = append(m.ops, "create")
	if m.createErr != nil {
		return m.createErr
	}
	m.files[p] = data
	return nil
}
func (m *memCanaryFS) ReadFile(p string) ([]byte, error) {
	m.ops = append(m.ops, "read")
	b, ok := m.files[p]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return b, nil
}
func (m *memCanaryFS) Remove(p string) error {
	m.ops = append(m.ops, "remove")
	if m.removeErr != nil {
		return m.removeErr
	}
	delete(m.files, p)
	return nil
}
func (m *memCanaryFS) ReadDir(string) ([]string, error) { return nil, nil }

func newTestLiveNAS(t *testing.T) (*liveNASProbe, *fakewin.FW, *memCanaryFS) {
	t.Helper()
	fw := fakewin.New(t, nil)
	mem := &memCanaryFS{files: map[string][]byte{}}
	p := &liveNASProbe{
		path: liveTestPath,
		deps: setup.ProbeDeps{
			Dial:    fw.Dial,
			WNet:    fw,
			ARP:     fw,
			RunTool: fw.RunSystemTool,
			LookupIP: func(context.Context, string) ([]net.IP, error) {
				return []net.IP{net.ParseIP("192.168.1.50")}, nil
			},
			LocalCIDRs:   func() ([]string, error) { return []string{"192.168.1.20/24"}, nil },
			ComputerName: "AAM-TEST-PC",
			FS:           mem,
			Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		},
	}
	return p, fw, mem
}

var _ doctor.NASProbe = (*liveNASProbe)(nil)

func TestLiveNASProbeConnect(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		p, fw, _ := newTestLiveNAS(t)
		if err := p.Connect(context.Background()); err != nil {
			t.Fatalf("Connect = %v", err)
		}
		for _, c := range fw.Calls("Tool") {
			t.Errorf("a tool ran during the connect probe: %v", c)
		}
	})
	t.Run("off maps to ErrNASOff", func(t *testing.T) {
		p, fw, _ := newTestLiveNAS(t)
		fw.ScriptDial(liveTestDial, false)
		if err := p.Connect(context.Background()); !errors.Is(err, doctor.ErrNASOff) {
			t.Fatalf("Connect = %v, want ErrNASOff", err)
		}
	})
	t.Run("refused maps to ErrNASRefused", func(t *testing.T) {
		p, fw, _ := newTestLiveNAS(t)
		fw.ScriptAdd(liveTestShare, 5) // ERROR_ACCESS_DENIED
		if err := p.Connect(context.Background()); !errors.Is(err, doctor.ErrNASRefused) {
			t.Fatalf("Connect = %v, want ErrNASRefused", err)
		}
	})
	t.Run("other error passes through", func(t *testing.T) {
		p, fw, _ := newTestLiveNAS(t)
		fw.ScriptAdd(liveTestShare, 67) // ERROR_BAD_NET_NAME: AAM-NAS-07
		err := p.Connect(context.Background())
		if err == nil || errors.Is(err, doctor.ErrNASOff) || errors.Is(err, doctor.ErrNASRefused) {
			t.Fatalf("Connect = %v, want an unmapped error", err)
		}
	})
	t.Run("explicit user reads the stored password only", func(t *testing.T) {
		p, fw, _ := newTestLiveNAS(t)
		p.user = "backup"
		p.sec = nil // no secrets store: the password cannot be read
		if err := p.Connect(context.Background()); err == nil {
			t.Fatal("Connect with a user and no stored password succeeded")
		}
		_ = fw
	})
}

func TestNASPasswordServesOnlyTheNASPassword(t *testing.T) {
	if _, err := (nasPassword{}).Get(secrets.NameNASPassword); !errors.Is(err, secrets.ErrNotFound) {
		t.Errorf("no store: err = %v, want ErrNotFound", err)
	}
	if _, err := (nasPassword{}).Get(secrets.NameSMTPPassword); !errors.Is(err, secrets.ErrUnknownName) {
		t.Errorf("other name: err = %v, want ErrUnknownName", err)
	}
}

func TestLiveNASProbeWrite(t *testing.T) {
	t.Run("ok creates and deletes only its own file", func(t *testing.T) {
		p, _, mem := newTestLiveNAS(t)
		res, err := p.WriteProbe(context.Background())
		if err != nil || res.Leftover != "" || res.File == "" {
			t.Fatalf("WriteProbe = %+v, %v", res, err)
		}
		if got := strings.Join(mem.ops, ","); got != "create,read,remove" {
			t.Errorf("ops = %s, want create,read,remove", got)
		}
		if len(mem.files) != 0 {
			t.Errorf("probe file left behind: %v", mem.files)
		}
	})
	t.Run("refused create maps to ErrNASRefused", func(t *testing.T) {
		p, _, mem := newTestLiveNAS(t)
		mem.createErr = fs.ErrPermission
		if _, err := p.WriteProbe(context.Background()); !errors.Is(err, doctor.ErrNASRefused) {
			t.Fatalf("WriteProbe = %v, want ErrNASRefused", err)
		}
	})
	t.Run("other create failure is a plain error", func(t *testing.T) {
		p, _, mem := newTestLiveNAS(t)
		mem.createErr = errors.New("disk full")
		_, err := p.WriteProbe(context.Background())
		if err == nil || errors.Is(err, doctor.ErrNASRefused) {
			t.Fatalf("WriteProbe = %v, want a plain error", err)
		}
	})
	t.Run("failed delete reports the leftover", func(t *testing.T) {
		p, _, mem := newTestLiveNAS(t)
		mem.removeErr = errors.New("locked")
		res, err := p.WriteProbe(context.Background())
		if err != nil || res.Leftover == "" {
			t.Fatalf("WriteProbe = %+v, %v; want a leftover and no error", res, err)
		}
	})
	t.Run("cancelled context does not write", func(t *testing.T) {
		p, _, mem := newTestLiveNAS(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := p.WriteProbe(ctx); err == nil {
			t.Fatal("WriteProbe on a cancelled context succeeded")
		}
		if len(mem.ops) != 0 {
			t.Errorf("ops = %v, want none", mem.ops)
		}
	})
}
