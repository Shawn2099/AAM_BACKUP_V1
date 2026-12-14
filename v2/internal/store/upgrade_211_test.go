package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"aam/internal/store"
)

// released211Migrations are the migrations as shipped in 2.1.1 (tag v2.1.1), the version on client servers. A
// later program upgrades such a database by running only the migrations after these. A released migration
// must never change: a server that already ran it would not run it again, and its database would differ from
// a new install. Add a new numbered migration instead. (The files are LF in git: .gitattributes.)
var released211Migrations = map[string]string{
	"001_init.sql":           "5af28e556c36f48e343a15bea6e4bb116511395c0270ce3fc1fa6a311268b234",
	"002_statuses_p43.sql":   "d6003c1e91b4de0c54315c0fad03c7dd6d282bbacd2378384224b9fc38c0ed0b",
	"003_snapshots.sql":      "22c602b4f56af6c58e5cb2b19d433c43a9b0c99a953ce88b14bcc0e48e4019f1",
	"004_incident_claim.sql": "f387838205b6669f524d313f9a6ee1ac0bfed50a089f5151134aa1e93602ad5c",
	"005_skipped_paths.sql":  "493880a97a71f2b2017c2be1f2eccee19c7367ac65fe3516aa074394ed20e032",
	"006_users_audit.sql":    "b30a24b502bddaa5f1c6c3b0d3836646ede64e23672b7ffc9ba5646b2a17f017",
}

func readReleased211(t *testing.T) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	for name, want := range released211Migrations {
		raw, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatalf("migration %s shipped in 2.1.1 is missing: %v", name, err)
		}
		sum := sha256.Sum256(raw)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Fatalf("migration %s shipped in 2.1.1 changed (sha256 %s, want %s). Never edit a released migration: "+
				"servers that ran it do not run it again. Add a new numbered migration instead.", name, got, want)
		}
		fsys[name] = &fstest.MapFile{Data: raw}
	}
	return fsys
}

// TestReleasedMigrationsUnchanged: every migration of 2.1.1 is still in the program, byte for byte.
func TestReleasedMigrationsUnchanged(t *testing.T) {
	readReleased211(t)
}

// TestUpgradeOpens211Database: a database made by the 2.1.1 migrations, with the dashboard users and roles of
// P281 and stored settings, opens with this program as the service does after `aam install --upgrade`
// (ModeService: it applies the newer migrations, if any) and then as a tool (the watchdog, `aam status`).
// The users, their roles, password hashes and epochs and the settings stay as they were.
func TestUpgradeOpens211Database(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	now := func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }

	old, rep, err := store.OpenWithMigrations(ctx, store.OpenOptions{Mode: store.ModeCreate, Root: root, Now: now}, readReleased211(t))
	if err != nil {
		t.Fatalf("open with the 2.1.1 migrations: %v", err)
	}
	if rep.UserVersion != len(released211Migrations) {
		t.Fatalf("2.1.1 database user_version = %d, want %d", rep.UserVersion, len(released211Migrations))
	}
	setup := store.Actor{Kind: store.ActorSetup, Name: "setup"}
	for _, n := range []store.NewUser{
		{Name: "Admin", Role: store.RoleAdmin, Hash: "hash-admin"},
		{Name: "User", Role: store.RoleUser, Hash: "hash-user"},
		{Name: "Accounts", Role: store.RoleUser, Hash: "hash-accounts", MustChange: true},
	} {
		if _, err := old.CreateUser(ctx, n, setup); err != nil {
			t.Fatalf("create %s: %v", n.Name, err)
		}
	}
	if err := old.SetSetting(ctx, "p281_upgrade_probe", "kept"); err != nil {
		t.Fatal(err)
	}
	before, err := old.ListUsers(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	svc, rep, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeService, Root: root, Now: now})
	if err != nil {
		t.Fatalf("the new program cannot open the 2.1.1 database as the service: %v", err)
	}
	if rep.RestoredFrom != "" || rep.CorruptMovedTo != "" {
		t.Fatalf("the 2.1.1 database was treated as damaged: %+v", rep)
	}
	after, err := svc.ListUsers(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("users after the upgrade = %d, want %d", len(after), len(before))
	}
	for i := range before {
		b, a := before[i], after[i]
		if a.ID != b.ID || a.Name != b.Name || a.Role != b.Role || a.Hash != b.Hash || a.Epoch != b.Epoch || a.MustChange != b.MustChange {
			t.Errorf("user %d changed by the upgrade: %+v, want %+v", i, a, b)
		}
	}
	if v, ok, err := svc.GetSetting(ctx, "p281_upgrade_probe"); err != nil || !ok || v != "kept" {
		t.Fatalf("setting after the upgrade = %q %v %v", v, ok, err)
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	tool, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: root, Now: now})
	if err != nil {
		t.Fatalf("the watchdog and the tools cannot open the upgraded database: %v", err)
	}
	_ = tool.Close()
}
