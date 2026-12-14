package web

// Helpers of the tests that need dashboard users and their session cookies (P281).

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"aam/internal/store"
)

const srvUserHash = "fake$user"

var tstSetup = store.Actor{Kind: store.ActorSetup, Name: "test"}

// seedUser makes the user, or gives the user of that name the hash.
func seedUser(t testing.TB, db *store.DB, name, role, hash string) store.User {
	t.Helper()
	ctx := context.Background()
	u, err := db.UserByNameKey(ctx, name)
	switch {
	case errors.Is(err, store.ErrNotFound):
		u, err = db.CreateUser(ctx, store.NewUser{Name: name, Role: role, Hash: hash}, tstSetup)
	case err == nil && u.Hash != hash:
		if err = db.SetUserPassword(ctx, u.ID, hash, false, tstSetup); err == nil {
			u, err = db.UserByID(ctx, u.ID)
		}
	}
	if err != nil {
		t.Fatalf("seed user %s: %v", name, err)
	}
	return u
}

// userCookie is the aam_s cookie of the named user, issued at issued with the password login at the same time.
// A name that is not a user gives a cookie of a user id that does not exist.
func userCookie(db *store.DB, key []byte, name string, issued time.Time) *http.Cookie {
	c := sessionClaims{UserID: 999999, Issued: issued.Unix(), PwUnix: issued.Unix()}
	if u, err := db.UserByNameKey(context.Background(), name); err == nil {
		c.UserID, c.Epoch = u.ID, int64(u.Epoch)
	}
	return &http.Cookie{Name: sessionCookieName, Value: encodeSession(key, c)}
}
