package web

import (
	"strconv"
	"testing"
	"time"

	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// TestRevokedSetCap (#80 L4): the pure cap drops the entries that expire soonest.
func TestRevokedSetCap(t *testing.T) {
	small := revokedSessions{"a": 1, "b": 2}
	if capRevoked(small) || len(small) != 2 {
		t.Errorf("a small set changed: %v", small)
	}
	big := revokedSessions{}
	for i := 0; i < maxRevoked+5; i++ {
		big["id"+strconv.Itoa(i)] = int64(1000 + i)
	}
	if !capRevoked(big) || len(big) != maxRevoked {
		t.Fatalf("len after cap = %d, want %d", len(big), maxRevoked)
	}
	for i := 0; i < 5; i++ {
		if _, ok := big["id"+strconv.Itoa(i)]; ok {
			t.Errorf("id%d (soonest to expire) was kept", i)
		}
	}
	if _, ok := big["id"+strconv.Itoa(maxRevoked+4)]; !ok {
		t.Errorf("the newest entry was dropped")
	}
}

// TestRevokedSetStoredIsCapped: through revokeSession, the real logout path, the stored set never passes the cap
// and the newest logout is still refused.
func TestRevokedSetStoredIsCapped(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{Now: srvNow})
	ctx := t.Context()
	n := maxRevoked + 20
	for i := 0; i < n; i++ {
		if err := revokeSession(ctx, env.DB, "cookie"+strconv.Itoa(i), srvNow.Unix()+int64(i), srvNow); err != nil {
			t.Fatal(err)
		}
	}
	raw, _, err := env.DB.GetSetting(ctx, store.KeyWebRevokedSessions)
	if err != nil {
		t.Fatal(err)
	}
	set, ok := parseRevoked(raw)
	if !ok || len(set) != maxRevoked {
		t.Fatalf("stored set has %d entries (ok %v), want %d", len(set), ok, maxRevoked)
	}
	if !set.isRevoked("cookie"+strconv.Itoa(n-1), srvNow.Add(time.Second)) {
		t.Errorf("the newest logout is not refused")
	}
	if set.isRevoked("cookie0", srvNow.Add(time.Second)) {
		t.Errorf("the oldest logout was kept over newer ones")
	}
}
