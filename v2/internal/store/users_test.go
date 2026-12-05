package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"aam/internal/password"
	"aam/internal/store"
)

// upTo005 is the migration set of the program before users and the audit log.
func upTo005(t *testing.T) fstest.MapFS {
	t.Helper()
	names, err := fs.Glob(os.DirFS("migrations"), "00[1-5]_*.sql")
	if err != nil || len(names) != 5 {
		t.Fatalf("migrations 001..005: %v %v", names, err)
	}
	out := fstest.MapFS{}
	for _, n := range names {
		b, err := os.ReadFile("migrations/" + n)
		if err != nil {
			t.Fatal(err)
		}
		out[n] = &fstest.MapFile{Data: b}
	}
	return out
}

// seedV5 makes a version-5 database that holds the two shared dashboard logins.
func seedV5(t *testing.T, root, adminHash, viewerHash string) {
	t.Helper()
	ctx := context.Background()
	db, rep, err := store.OpenWithMigrations(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: root, Now: fixedNow}, upTo005(t))
	if err != nil || rep.UserVersion != 5 {
		t.Fatalf("open v5: %+v %v", rep, err)
	}
	for k, v := range map[string]string{store.KeyAdminHash: adminHash, store.KeyViewerHash: viewerHash} {
		if err := db.SetSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func wantSetting(t *testing.T, db *store.DB, key, want string) {
	t.Helper()
	got, _, err := db.GetSetting(context.Background(), key)
	if err != nil || got != want {
		t.Errorf("%s = %q (%v), want %q", key, got, err, want)
	}
}

// Migration 006 copies both shared logins to users, keeps the settings, and leaves min_reader_version alone, so
// the older program still opens the database (rollback).
func TestMigration006CopiesLoginsAndKeepsRollback(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	seedV5(t, root, "hash-a", "hash-v")

	db, rep, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeService, Root: root, Now: fixedNow})
	if err != nil || rep.UserVersion != newestMigration || len(rep.Applied) != 1 || rep.Applied[0] != 6 {
		t.Fatalf("upgrade: %+v %v", rep, err)
	}
	users, err := db.ListUsers(ctx, true)
	if err != nil || len(users) != 2 {
		t.Fatalf("users = %+v, %v", users, err)
	}
	for i, want := range []struct{ name, key, role, hash string }{
		{"Admin", "admin", store.RoleAdmin, "hash-a"}, {"User", "user", store.RoleUser, "hash-v"},
	} {
		u := users[i]
		if u.Name != want.name || u.NameKey != want.key || u.Role != want.role || u.Hash != want.hash ||
			!u.FromUpgrade || u.Epoch != 1 || u.MustChange || u.RemovedAt != nil || u.LastLoginAt != nil {
			t.Errorf("user %d = %+v", i, u)
		}
		if age := time.Since(u.CreatedAt); age < -time.Minute || age > time.Hour {
			t.Errorf("created_at %v is not now", u.CreatedAt)
		}
		if _, off := u.CreatedAt.Zone(); off != 5*3600+30*60 {
			t.Errorf("created_at %v is not Indian time", u.CreatedAt)
		}
	}
	wantSetting(t, db, store.KeyAdminHash, "hash-a")
	wantSetting(t, db, store.KeyViewerHash, "hash-v")
	wantSetting(t, db, store.KeyMinReaderVersion, "2")
	_ = db.Close()

	for _, mode := range []store.Mode{store.ModeService, store.ModeTool} {
		old, _, err := store.OpenWithMigrations(ctx, store.OpenOptions{Mode: mode, Root: root, Now: fixedNow}, upTo005(t))
		if err != nil {
			t.Fatalf("the older program (mode %d) cannot open the upgraded database: %v", mode, err)
		}
		wantSetting(t, old, store.KeyAdminHash, "hash-a")
		_ = old.Close()
	}
}

// A cleared viewer password is stored as "" and makes no user; a database with no login makes none.
func TestMigration006SkipsEmptyLogins(t *testing.T) {
	for _, tc := range []struct {
		admin, viewer string
		want          int
	}{{"hash-a", "", 1}, {"", "", 0}} {
		root := t.TempDir()
		seedV5(t, root, tc.admin, tc.viewer)
		db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeService, Root: root, Now: fixedNow})
		if err != nil {
			t.Fatal(err)
		}
		users, err := db.ListUsers(context.Background(), true)
		if err != nil || len(users) != tc.want {
			t.Errorf("admin=%q viewer=%q: users %+v (%v), want %d", tc.admin, tc.viewer, users, err, tc.want)
		}
		_ = db.Close()
	}
}

var testActor = store.Actor{Kind: store.ActorWeb, ID: 7, Name: "Anil", Role: store.RoleAdmin, Remote: "10.0.0.9"}

func TestUsersLifecycle(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())

	if _, err := db.ActiveAdmin(ctx); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ActiveAdmin on a new database: %v", err)
	}
	admin, err := db.CreateUser(ctx, store.NewUser{Name: " Anil ", Role: store.RoleAdmin, Hash: "h1"}, testActor)
	if err != nil || admin.Name != "Anil" || admin.NameKey != "anil" || admin.Epoch != 1 || admin.CreatedBy != "Anil" ||
		admin.FromUpgrade || !admin.CreatedAt.Equal(fixedNow()) || admin.PasswordChangedAt == nil {
		t.Fatalf("create admin: %+v %v", admin, err)
	}
	wantSetting(t, db, store.KeyAdminHash, "h1")

	if _, err := db.CreateUser(ctx, store.NewUser{Name: "Other", Role: store.RoleAdmin, Hash: "hx"}, testActor); !errors.Is(err, store.ErrAdminExists) {
		t.Errorf("second Admin: %v, want ErrAdminExists", err)
	}
	wantSetting(t, db, store.KeyAdminHash, "h1")
	if _, err := db.CreateUser(ctx, store.NewUser{Name: "ANIL", Role: store.RoleUser, Hash: "hx"}, testActor); !errors.Is(err, store.ErrNameTaken) {
		t.Errorf("same name in another case: %v, want ErrNameTaken", err)
	}
	if _, err := db.CreateUser(ctx, store.NewUser{Name: "a@b", Role: store.RoleUser, Hash: "hx"}, testActor); !errors.Is(err, password.ErrNameChars) {
		t.Errorf("bad name: %v", err)
	}
	for _, n := range []store.NewUser{{Name: "x", Role: "viewer", Hash: "h"}, {Name: "x", Role: store.RoleUser}} {
		if _, err := db.CreateUser(ctx, n, testActor); !errors.Is(err, store.ErrBadUser) {
			t.Errorf("CreateUser(%+v) = %v, want ErrBadUser", n, err)
		}
	}

	meera, err := db.CreateUser(ctx, store.NewUser{Name: "Meera", Role: store.RoleUser, Hash: "m1", MustChange: true}, testActor)
	if err != nil || !meera.MustChange {
		t.Fatalf("create user: %+v %v", meera, err)
	}
	ravi, err := db.CreateUser(ctx, store.NewUser{Name: "Ravi", Role: store.RoleUser, Hash: "r1"}, testActor)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := db.UserByNameKey(ctx, "  MEERA "); err != nil || got.ID != meera.ID {
		t.Errorf("UserByNameKey: %+v %v", got, err)
	}

	// A new password raises the epoch; only the Admin's goes to admin_hash.
	if err := db.SetUserPassword(ctx, meera.ID, "m2", false, testActor); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.UserByID(ctx, meera.ID); got.Hash != "m2" || got.Epoch != 2 || got.MustChange {
		t.Errorf("after password: %+v", got)
	}
	wantSetting(t, db, store.KeyAdminHash, "h1")
	wantSetting(t, db, store.KeyViewerHash, "")
	if err := db.SetUserPassword(ctx, admin.ID, "h2", false, testActor); err != nil {
		t.Fatal(err)
	}
	wantSetting(t, db, store.KeyAdminHash, "h2")

	if err := db.RenameUser(ctx, meera.ID, "Ravi", testActor); !errors.Is(err, store.ErrNameTaken) {
		t.Errorf("rename to a used name: %v", err)
	}
	if err := db.RenameUser(ctx, meera.ID, "Meera Nair", testActor); err != nil {
		t.Fatal(err)
	}

	// The viewer login of the old dashboard follows the user whose hash it holds, and ends with that user.
	if err := db.SetSetting(ctx, store.KeyViewerHash, "r1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetUserPassword(ctx, ravi.ID, "r2", false, testActor); err != nil {
		t.Fatal(err)
	}
	wantSetting(t, db, store.KeyViewerHash, "r2")

	if err := db.RemoveUser(ctx, admin.ID, testActor); !errors.Is(err, store.ErrAdminProtected) {
		t.Errorf("remove the Admin: %v", err)
	}
	if err := db.RemoveUser(ctx, ravi.ID, testActor); err != nil {
		t.Fatal(err)
	}
	wantSetting(t, db, store.KeyViewerHash, "")
	gone, err := db.UserByID(ctx, ravi.ID)
	if err != nil || gone.RemovedAt == nil || gone.RemovedBy != "Anil" || gone.Epoch != 3 {
		t.Errorf("removed user: %+v %v", gone, err)
	}
	if _, err := db.UserByNameKey(ctx, "ravi"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a removed user is found by name: %v", err)
	}
	for name, err := range map[string]error{
		"password": db.SetUserPassword(ctx, ravi.ID, "z", false, testActor),
		"rename":   db.RenameUser(ctx, ravi.ID, "Z", testActor),
		"remove":   db.RemoveUser(ctx, ravi.ID, testActor),
		"login":    db.TouchLastLogin(ctx, ravi.ID, fixedNow()),
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s on a removed user: %v, want ErrNotFound", name, err)
		}
	}
	// The name of a removed user is free again.
	if _, err := db.CreateUser(ctx, store.NewUser{Name: "Ravi", Role: store.RoleUser, Hash: "r3"}, testActor); err != nil {
		t.Errorf("reuse of a removed name: %v", err)
	}

	if err := db.TouchLastLogin(ctx, meera.ID, fixedNow()); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.UserByID(ctx, meera.ID); got.LastLoginAt == nil || !got.LastLoginAt.Equal(fixedNow()) || got.Epoch != 2 {
		t.Errorf("last login: %+v", got)
	}
	active, _ := db.ListUsers(ctx, false)
	all, _ := db.ListUsers(ctx, true)
	if len(active) != 3 || len(all) != 4 || active[0].Role != store.RoleAdmin || all[3].RemovedAt == nil {
		t.Errorf("ListUsers: active %+v, all %d", active, len(all))
	}
	if raw, err := json.Marshal(all); err != nil || strings.Contains(string(raw), "m2") || strings.Contains(string(raw), `"Hash"`) {
		t.Errorf("a User marshals its hash: %s %v", raw, err)
	}

	// One audit row per change, none for a refused change or a sign-in: 4 creates, 3 passwords, 1 rename, 1 remove.
	events, err := db.ListAudit(ctx, store.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, e := range events {
		count[e.Action]++
		if e.ActorKind != store.ActorWeb || e.ActorID != 7 || e.ActorName != "Anil" || e.ActorRole != store.RoleAdmin ||
			e.Remote != "10.0.0.9" || e.Outcome != store.OutcomeOK || !e.At.Equal(fixedNow()) {
			t.Errorf("event %+v", e)
		}
		for _, h := range []string{"h1", "h2", "m1", "m2", "r1", "r2", "r3"} {
			if strings.Contains(e.Detail+e.Target, `"`+h+`"`) || e.Target == h {
				t.Errorf("a hash is in event %+v", e)
			}
		}
	}
	if len(events) != 9 || count[store.ActionUserCreate] != 4 || count[store.ActionUserPassword] != 3 ||
		count[store.ActionUserRename] != 1 || count[store.ActionUserRemove] != 1 {
		t.Errorf("audit actions %v (%d events)", count, len(events))
	}
}

// A change and its audit row are one transaction: no audit, no change.
func TestUserChangeNeedsItsAuditRow(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())
	_, err := db.CreateUser(ctx, store.NewUser{Name: "Anil", Role: store.RoleAdmin, Hash: "h1"}, store.Actor{})
	if !errors.Is(err, store.ErrBadAuditEvent) {
		t.Fatalf("create with no actor: %v", err)
	}
	if users, _ := db.ListUsers(ctx, true); len(users) != 0 {
		t.Errorf("a user was made without an audit row: %+v", users)
	}
	wantSetting(t, db, store.KeyAdminHash, "")
}

func TestAuditLog(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())
	base := fixedNow()
	for i, who := range []string{"Anil", "Meera", `HOST\admin`, "Anil"} {
		e := store.AuditEvent{At: base.Add(time.Duration(i) * time.Hour), ActorKind: store.ActorCLI, ActorName: who,
			Action: "test.step", Target: string(rune('a' + i))}
		if err := db.AppendAudit(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	targets := func(events []store.AuditEvent, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var s string
		for _, e := range events {
			s += e.Target
		}
		return s
	}
	for _, tc := range []struct {
		f     store.AuditFilter
		want  string
		count int
	}{
		{store.AuditFilter{}, "dcba", 4},
		{store.AuditFilter{Limit: 2, Offset: 1}, "cb", 4},
		{store.AuditFilter{Actor: "anil"}, "da", 2},
		{store.AuditFilter{Since: base.Add(2 * time.Hour).UTC()}, "dc", 2},
		{store.AuditFilter{Actor: "Anil", Since: base.Add(time.Hour)}, "d", 1},
	} {
		if got := targets(db.ListAudit(ctx, tc.f)); got != tc.want {
			t.Errorf("ListAudit(%+v) = %q, want %q", tc.f, got, tc.want)
		}
		if n, err := db.CountAudit(ctx, tc.f); err != nil || n != tc.count {
			t.Errorf("CountAudit(%+v) = %d %v, want %d", tc.f, n, err, tc.count)
		}
	}
	// [from, to), oldest first.
	if got := targets(db.AuditForPeriod(ctx, base.Add(time.Hour), base.Add(3*time.Hour))); got != "bc" {
		t.Errorf("AuditForPeriod = %q, want bc", got)
	}
	first, _ := db.AuditForPeriod(ctx, base, base.Add(time.Second))
	if len(first) != 1 || first[0].Detail != "{}" || first[0].Outcome != store.OutcomeOK || first[0].ActorID != 0 {
		t.Errorf("defaults: %+v", first)
	}

	for _, bad := range []store.AuditEvent{
		{ActorKind: "robot", Action: "x"}, {ActorKind: store.ActorSystem}, {ActorKind: store.ActorSystem, Action: "x", Detail: "{"},
	} {
		if err := db.AppendAudit(ctx, bad); !errors.Is(err, store.ErrBadAuditEvent) {
			t.Errorf("AppendAudit(%+v) = %v", bad, err)
		}
	}

	err := db.ExecWriterForTest(ctx, `UPDATE audit_events SET actor_name = 'x'`)
	if err == nil || !strings.Contains(err.Error(), "cannot be changed") {
		t.Errorf("UPDATE of an audit row: %v, want the trigger to refuse it", err)
	}

	var n int
	if err := db.Write(ctx, func(tx *store.Tx) error {
		var err error
		n, err = tx.PurgeAuditEvents(ctx, base.Add(2*time.Hour))
		return err
	}); err != nil || n != 2 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if got := targets(db.ListAudit(ctx, store.AuditFilter{})); got != "dc" {
		t.Errorf("after the purge %q, want dc (the cutoff itself is kept)", got)
	}
}
