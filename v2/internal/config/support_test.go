package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Review finding G (P94): notifications.support is optional, empty by default, validated like the other
// address lists, read from TOML and written back by Save's marshalling.
func TestNotificationsSupport(t *testing.T) {
	if d := Default(); len(d.Notifications.Support) != 0 {
		t.Fatalf("default support = %v, want empty", d.Notifications.Support)
	}

	c := validTestConfig()
	b, err := marshalConfig(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "support") {
		t.Fatalf("empty support list written to config.toml:\n%s", b)
	}

	c.Notifications.Support = []string{"help@vendor.example.com"}
	if probs := Validate(c, Env{}); len(probs) != 0 {
		t.Fatalf("valid support list: %+v", probs)
	}
	b, err = marshalConfig(c)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !slices.Equal(loaded.Notifications.Support, []string{"help@vendor.example.com"}) {
		t.Fatalf("loaded support = %v", loaded.Notifications.Support)
	}

	c.Notifications.Support = []string{"not an address"}
	found := false
	for _, p := range Validate(c, Env{}) {
		found = found || (p.Key == "notifications.support" && p.Severity == SevError)
	}
	if !found {
		t.Fatal("invalid support address accepted")
	}
}
