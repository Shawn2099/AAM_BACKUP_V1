//go:build sim

package mailsink

import (
	"strings"
	"testing"
	"time"

	"aam/internal/sim/labca"
)

func TestModes(t *testing.T) {
	ca, _ := labca.NewCA("t")
	other, _ := labca.NewCA("other")
	cert, _ := ca.Leaf("mail", time.Time{}, time.Time{})
	bad, _ := other.Leaf("mail", time.Time{}, time.Time{})
	labNow := func() time.Time { return time.Date(2026, 12, 31, 23, 50, 0, 0, time.UTC) }
	var events []string
	s, err := Start(Options{Addr: "127.0.0.1:0", User: "lab", Pass: "pw", Cert: cert, BadCert: bad, Dir: t.TempDir(),
		LabNow: labNow, SlowWait: 50 * time.Millisecond, OnEvent: func(e Event) { events = append(events, e.Text) }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	addr := s.Addr()
	send := func(pass string, to ...string) error {
		return Send(addr, ca.Pool(), labNow, "lab", pass, "aam@lab", to, "AAM test", "body line\nsecond")
	}
	if err := send("pw", "a@x", "b@x"); err != nil {
		t.Fatalf("up: %v", err)
	}
	if err := send("wrong", "a@x"); err == nil {
		t.Fatal("wrong password accepted")
	}
	_ = s.SetMode(LoginRefused, "")
	if err := send("pw", "a@x"); err == nil || !strings.Contains(err.Error(), "535") {
		t.Fatalf("login_refused: %v", err)
	}
	_ = s.SetMode(RcptRefused, "b@x")
	if err := send("pw", "a@x", "b@x"); err == nil || !strings.Contains(err.Error(), "b@x") {
		t.Fatalf("rcpt_refused: %v", err)
	}
	_ = s.SetMode(BadCert, "")
	if err := send("pw", "a@x"); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("bad_cert: %v", err)
	}
	_ = s.SetMode(DropMid, "")
	if err := send("pw", "a@x"); err == nil {
		t.Fatal("drop_mid: sent")
	}
	_ = s.SetMode(Slow, "")
	start := time.Now()
	if err := send("pw", "a@x"); err != nil || time.Since(start) < 200*time.Millisecond {
		t.Fatalf("slow: %v after %v", err, time.Since(start))
	}
	_ = s.SetMode(Down, "")
	if err := send("pw", "a@x"); err == nil {
		t.Fatal("down: sent")
	}
	_ = s.SetMode(Up, "")
	if err := Send(s.Addr(), ca.Pool(), labNow, "lab", "pw", "aam@lab", []string{"c@x"}, "after", "x"); err != nil {
		t.Fatalf("up again: %v", err)
	}
	ms, err := Load(s.o.Dir)
	if err != nil {
		t.Fatal(err)
	}
	// up, rcpt_refused (a@x accepted), slow, up again
	if len(ms) != 4 {
		t.Fatalf("%d mails kept: %+v", len(ms), ms)
	}
	if ms[0].Subject != "AAM test" || len(ms[0].To) != 2 || !ms[0].TLS || !ms[0].LabTime.Equal(labNow()) || !strings.Contains(ms[0].Body, "second") {
		t.Fatalf("mail 1: %+v", ms[0])
	}
	if len(ms[1].To) != 1 || ms[1].To[0] != "a@x" {
		t.Fatalf("rcpt_refused mail: %+v", ms[1])
	}
	if len(events) == 0 {
		t.Fatal("no events")
	}
}
