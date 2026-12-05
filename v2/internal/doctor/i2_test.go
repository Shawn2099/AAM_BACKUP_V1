package doctor

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"aam/internal/store"
)

// I2: the doctor gaps. #51 (gcs_access predicts the target guard), the proxy row and the supplied-certificate row.

// seedFirstRun sets first_run:cloud as an install does.
func seedFirstRun(f *fixture) {
	f.t.Helper()
	ctx := context.Background()
	must(f.t, f.env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetSetting(ctx, store.KeyFirstRun("cloud"), "1")
	}))
}

// #51: gcs_access gives the verdict the target guard will give (core/guard TargetGuard T5 to T10), through the real
// row and the real settings.
func TestI2_GCSAccessPredictsTargetGuard(t *testing.T) {
	cases := []struct {
		name   string
		list   ListResult
		adopt  string
		first  bool
		want   State
		expect string
	}{
		{"T5 empty, first run: silent adopt", ListResult{Empty: true}, "", true, Pass, "new cloud destination"},
		{"T5b empty, no flag, nothing adopted", ListResult{Empty: true}, "", false, Warn, "AAM-DST-09"},
		{"T6 empty prefix, id adopted", ListResult{Empty: true}, "marker-a", false, Warn, "used it before"},
		{"T6 empty prefix, id adopted, first run flag too", ListResult{Empty: true}, "marker-a", true, Warn, "AAM-DST-09"},
		{"T7 data, no marker, id adopted", ListResult{}, "marker-a", false, Warn, "AAM-DST-10"},
		{"T7 data, no marker, nothing adopted", ListResult{}, "", true, Warn, "AAM-DST-10"},
		{"T8 marker, nothing adopted: adopt", ListResult{MarkerPresent: true, MarkerID: "marker-a"}, "", false, Pass, "no adopted id"},
		{"T9 marker differs", ListResult{MarkerPresent: true, MarkerID: "marker-b"}, "marker-a", false, Warn, "not the same"},
		{"T10 marker matches", ListResult{MarkerPresent: true, MarkerID: "marker-a"}, "marker-a", false, Pass, "same as the adopted id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.cloud.list = c.list
			if c.adopt != "" {
				seedAdoptedMarker(f, c.adopt)
			}
			if c.first {
				seedFirstRun(f)
			}
			got := wantImplemented(t, f.run(false), "gcs_access", c.want)
			wantContains(t, got, c.expect)
		})
	}
}

func TestI2_NetworkProxyRow(t *testing.T) {
	t.Run("none set", func(t *testing.T) {
		f := newFixture(t)
		wantRow(t, f.run(false), "network_proxy", Pass)
	})
	t.Run("answers", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		must(t, err)
		defer l.Close()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_ = c.Close()
			}
		}()
		f := newFixture(t)
		f.cfg.Network.Proxy = "http://" + l.Addr().String()
		wantRow(t, f.run(false), "network_proxy", Pass)
	})
	t.Run("does not answer", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		must(t, err)
		addr := l.Addr().String()
		l.Close()
		f := newFixture(t)
		f.cfg.Network.Proxy = "http://" + addr
		c := wantRow(t, f.run(false), "network_proxy", Fail)
		wantContains(t, c, addr, "does not answer")
	})
	t.Run("not a quick row", func(t *testing.T) {
		f := newFixture(t)
		for _, c := range f.run(true) {
			if c.ID == "network_proxy" || c.ID == "tls_supplied" {
				t.Errorf("quick mode returned %s", c.ID)
			}
		}
	})
}

func TestI2_SuppliedCertRow(t *testing.T) {
	cases := []struct {
		name    string
		seam    func(time.Time) (bool, string)
		want    State
		contain string
	}{
		{"not wired", nil, Skipped, "not wired"},
		{"none supplied", func(time.Time) (bool, string) { return false, "" }, Pass, "no certificate supplied"},
		{"good pair", func(time.Time) (bool, string) { return true, "" }, Pass, "is used"},
		{"bad pair", func(time.Time) (bool, string) { return true, "it expired on 2026-01-01" }, Warn, "The supplied certificate is not used: it expired on 2026-01-01"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			d := f.deps()
			d.SuppliedCert = c.seam
			got := wantRow(t, Run(context.Background(), d, false), "tls_supplied", c.want)
			if !strings.Contains(got.Message, c.contain) {
				t.Errorf("message %q lacks %q", got.Message, c.contain)
			}
		})
	}
}
