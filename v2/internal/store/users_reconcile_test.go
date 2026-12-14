package store_test

import (
	"context"
	"testing"

	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

func recReconcile(t *testing.T, db *store.DB, want bool) {
	t.Helper()
	got, err := db.ReconcileSharedLogins(context.Background())
	if err != nil {
		t.Fatalf("ReconcileSharedLogins: %v", err)
	}
	if got != want {
		t.Fatalf("changed = %v, want %v", got, want)
	}
}

func recSet(t *testing.T, db *store.DB, key, value string) {
	t.Helper()
	if err := db.SetSetting(context.Background(), key, value); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
}

func recUser(t *testing.T, db *store.DB, name string) store.User {
	t.Helper()
	u, err := db.UserByNameKey(context.Background(), name)
	if err != nil {
		t.Fatalf("user %q: %v", name, err)
	}
	return u
}

// The upgrade path: an older program changes only the settings hashes (before the upgrade, or after a
// rollback). The next start copies them to the users, once.
func TestReconcileSharedLogins_SettingsOnlyChange(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	db := env.DB
	recReconcile(t, db, false) // nothing set up

	recSet(t, db, store.KeyAdminHash, "a1")
	recSet(t, db, store.KeyViewerHash, "v1")
	recReconcile(t, db, true)
	admin, user := recUser(t, db, "Admin"), recUser(t, db, "User")
	if admin.Role != store.RoleAdmin || admin.Hash != "a1" || user.Role != store.RoleUser || user.Hash != "v1" {
		t.Fatalf("users = %+v / %+v", admin, user)
	}
	recReconcile(t, db, false)

	recSet(t, db, store.KeyAdminHash, "a2")
	recSet(t, db, store.KeyViewerHash, "v2")
	recReconcile(t, db, true)
	admin2, user2 := recUser(t, db, "Admin"), recUser(t, db, "User")
	if admin2.Hash != "a2" || user2.Hash != "v2" || admin2.Epoch <= admin.Epoch || user2.Epoch <= user.Epoch {
		t.Fatalf("after a legacy change: %+v / %+v", admin2, user2)
	}
	recReconcile(t, db, false)
	if again := recUser(t, db, "Admin"); again.Epoch != admin2.Epoch {
		t.Error("a second run raised the epoch")
	}
}

// A password that this program set is never overwritten, and a removed user does not come back.
func TestReconcileSharedLogins_NewerPasswordKept(t *testing.T) {
	ctx := context.Background()
	env := tempenv.New(t, tempenv.Options{})
	db := env.DB
	recSet(t, db, store.KeyAdminHash, "a1")
	recSet(t, db, store.KeyViewerHash, "v1")
	recReconcile(t, db, true)
	by := store.Actor{Kind: store.ActorWeb, Name: "Admin"}
	if err := db.SetUserPassword(ctx, recUser(t, db, "Admin").ID, "new-admin", false, by); err != nil {
		t.Fatal(err)
	}
	if err := db.SetUserPassword(ctx, recUser(t, db, "User").ID, "new-user", false, by); err != nil {
		t.Fatal(err)
	}
	recReconcile(t, db, false)
	if recUser(t, db, "Admin").Hash != "new-admin" || recUser(t, db, "User").Hash != "new-user" {
		t.Error("a newer password was overwritten")
	}
	if err := db.RemoveUser(ctx, recUser(t, db, "User").ID, by); err != nil {
		t.Fatal(err)
	}
	recReconcile(t, db, false)
	if _, err := db.UserByNameKey(ctx, "User"); err != store.ErrNotFound {
		t.Errorf("a removed user came back: %v", err)
	}
}

// The older program's "clear the User password" removes the upgraded user.
func TestReconcileSharedLogins_LegacyClear(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	db := env.DB
	recSet(t, db, store.KeyAdminHash, "a1")
	recSet(t, db, store.KeyViewerHash, "v1")
	recReconcile(t, db, true)
	// Make the user row look like a row of migration 006: from_upgrade, password never changed here.
	if err := db.MarkFromUpgradeForTest(context.Background(), "user"); err != nil {
		t.Fatal(err)
	}
	recSet(t, db, store.KeyViewerHash, "")
	recReconcile(t, db, true)
	if _, err := db.UserByNameKey(context.Background(), "User"); err != store.ErrNotFound {
		t.Errorf("user after a legacy clear: %v", err)
	}
	recReconcile(t, db, false)
}
