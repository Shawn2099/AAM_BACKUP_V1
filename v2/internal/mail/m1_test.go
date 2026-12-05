package mail

import (
	"context"
	"testing"

	"aam/internal/testsupport/smtpsink"
)

var m1Mail = Mail{To: []string{"a@example.test"}, Subject: "s", Text: "t"}

// withImplicitPort makes the sink's port the implicit-TLS port for one test, as 465 is in production.
func withImplicitPort(t *testing.T, port int) {
	old := implicitTLSPort
	implicitTLSPort = port
	t.Cleanup(func() { implicitTLSPort = old })
}

// 2.1 B11: port 465 is TLS from the first byte (the sink cannot bind 465, so its port stands in for it).
func TestM1_ImplicitTLS465(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "pw", ImplicitTLS: true})
	_, port := s.Addr()
	withImplicitPort(t, port)
	res := SendWith(context.Background(), sinkSettings(s), "pw", m1Mail, tinyOpts)
	if res.Outcome != SENT || len(s.Mails()) != 1 || !s.Mails()[0].TLS {
		t.Fatalf("implicit TLS send: %+v mails=%d", res, len(s.Mails()))
	}
	if pr := Probe(context.Background(), sinkSettings(s), "pw", tinyOpts); !pr.OK {
		t.Fatalf("implicit TLS probe: %+v", pr)
	}
}

func TestM1_STARTTLS587StillWorks(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "pw", STARTTLS: true})
	res := SendWith(context.Background(), sinkSettings(s), "pw", m1Mail, tinyOpts)
	if res.Outcome != SENT || !s.Mails()[0].TLS {
		t.Fatalf("starttls send: %+v", res)
	}
}

// Never a plain connection: the implicit-TLS client refuses a plain server, and the STARTTLS client refuses an
// implicit-TLS server.
func TestM1_NeverPlain(t *testing.T) {
	plain := smtpsink.Start(t, smtpsink.Options{})
	_, pp := plain.Addr()
	withImplicitPort(t, pp)
	if res := SendWith(context.Background(), sinkSettings(plain), "pw", m1Mail, tinyOpts); res.Outcome == SENT || len(plain.Mails()) != 0 {
		t.Fatalf("implicit client sent to a plain server: %+v", res)
	}
	imp := smtpsink.Start(t, smtpsink.Options{ImplicitTLS: true})
	withImplicitPort(t, 465)
	if res := SendWith(context.Background(), sinkSettings(imp), "pw", m1Mail, tinyOpts); res.Outcome == SENT || len(imp.Mails()) != 0 {
		t.Fatalf("starttls client sent to an implicit-TLS server: %+v", res)
	}
}

func TestM1_ImplicitTLSByPort(t *testing.T) {
	for port, want := range map[int]bool{465: true, 587: false, 25: false, 2525: false, 0: false} {
		if got := implicitTLS(port); got != want {
			t.Errorf("implicitTLS(%d) = %v, want %v", port, got, want)
		}
	}
}
