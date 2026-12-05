package web

// Logout ends the session on the server (UI-L1). The cookie stays the stateless token of 03 s10.9 / 17 s6.4;
// POST /logout adds the token's id to a revoked set in the settings table (store.KeyWebRevokedSessions), and the
// role wrapper refuses a cookie whose id is in it. An entry lives until its cookie would expire anyway
// (issued + SessionMaxAge), so the set stays small: one entry per logout in the last 12 hours. The set is in the
// database, so a revoked cookie stays refused after a service restart. Only the logged-out cookie ends; other
// browsers' sessions go on (a password change still ends them all, WEB-104).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"aam/internal/store"
)

// revokedSessions maps a token id (sessionID) to the unix second its cookie expires.
type revokedSessions map[string]int64

// revokeMu serialises the read-modify-write of the revoked set (one dashboard server per process).
var revokeMu sync.Mutex

// sessionID is the id of a cookie value in the revoked set: the first 16 bytes of SHA-256 of the value, in hex.
// The cookie itself is not stored.
func sessionID(cookieValue string) string {
	sum := sha256.Sum256([]byte(cookieValue))
	return hex.EncodeToString(sum[:16])
}

// parseRevoked reads the stored set. An empty or unreadable value is an empty set (ok=false for unreadable).
func parseRevoked(raw string) (revokedSessions, bool) {
	out := revokedSessions{}
	if raw == "" {
		return out, true
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return revokedSessions{}, false
	}
	if out == nil { // a stored JSON null: treat as empty, so updateRevoked never writes into a nil map
		out = revokedSessions{}
	}
	return out, true
}

// isRevoked reports whether the cookie value was logged out and its entry has not expired.
func (r revokedSessions) isRevoked(cookieValue string, now time.Time) bool {
	exp, ok := r[sessionID(cookieValue)]
	return ok && exp > now.Unix()
}

// updateRevoked applies change to the stored set under revokeMu, drops the expired entries and writes the set
// back when it changed.
func updateRevoked(ctx context.Context, db *store.DB, now time.Time, change func(revokedSessions) bool) error {
	revokeMu.Lock()
	defer revokeMu.Unlock()
	raw, _, err := db.GetSetting(ctx, store.KeyWebRevokedSessions)
	if err != nil {
		return err
	}
	set, _ := parseRevoked(raw)
	changed := change(set)
	for id, exp := range set {
		if exp <= now.Unix() {
			delete(set, id)
			changed = true
		}
	}
	if capRevoked(set) {
		changed = true
	}
	if !changed {
		return nil
	}
	b, err := json.Marshal(set)
	if err != nil {
		return err
	}
	return db.SetSetting(ctx, store.KeyWebRevokedSessions, string(b))
}

// maxRevoked is the most entries the revoked set keeps (#80 L4). Only a logged-in user can add one, and an entry
// ends with its cookie after 12 hours, so the cap is never reached in normal use.
const maxRevoked = 1000

// capRevoked drops the entries that expire soonest until at most maxRevoked are left, and reports whether it did.
func capRevoked(set revokedSessions) bool {
	if len(set) <= maxRevoked {
		return false
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if set[ids[i]] != set[ids[j]] {
			return set[ids[i]] < set[ids[j]]
		}
		return ids[i] < ids[j]
	})
	for _, id := range ids[:len(set)-maxRevoked] {
		delete(set, id)
	}
	return true
}

// revokeSession adds the cookie value to the revoked set until its cookie would expire (issued + SessionMaxAge).
func revokeSession(ctx context.Context, db *store.DB, cookieValue string, issued int64, now time.Time) error {
	exp := issued + int64(SessionMaxAge/time.Second)
	if exp <= now.Unix() {
		return nil
	}
	return updateRevoked(ctx, db, now, func(set revokedSessions) bool {
		set[sessionID(cookieValue)] = exp
		return true
	})
}

// unrevokeSession removes the cookie value from the revoked set. A login issues a cookie from (role, second,
// fingerprint) only, so a login in the same second as the logout of that role yields the same value; the new
// password entry makes it valid again.
func unrevokeSession(ctx context.Context, db *store.DB, cookieValue string, now time.Time) error {
	return updateRevoked(ctx, db, now, func(set revokedSessions) bool {
		id := sessionID(cookieValue)
		if _, ok := set[id]; !ok {
			return false
		}
		delete(set, id)
		return true
	})
}
