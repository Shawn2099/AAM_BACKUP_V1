//go:build sim

package fakekey

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"

	"aam/internal/secrets"
)

func TestFakeKeyPassesShapeChecks(t *testing.T) {
	b := New("L00_demo")
	// set-secret's check (secrets.Store.Set uses it for gcs_key_json).
	email, err := secrets.ValidateGCSKey(b)
	if err != nil {
		t.Fatalf("set-secret shape check: %v", err)
	}
	if email != "aamsim-l00-demo@lab.invalid" {
		t.Fatalf("client_email %q", email)
	}
	// The cloud target's check (internal/cloud validateAndCompactKey, unexported): service_account, an @ in
	// client_email, "PRIVATE KEY" in private_key.
	var obj map[string]string
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	if obj["type"] != "service_account" || !strings.Contains(obj["client_email"], "@") || !strings.Contains(obj["private_key"], "PRIVATE KEY") {
		t.Fatalf("cloud shape: %v", obj)
	}
	if err := IsFake(b); err != nil {
		t.Fatalf("IsFake(New): %v", err)
	}
	if string(New("L00_demo")) != string(b) {
		t.Fatal("not deterministic")
	}
}

func TestFakeKeyIsClearlyFake(t *testing.T) {
	b := New("L00_demo")
	var obj map[string]string
	_ = json.Unmarshal(b, &obj)
	if !strings.Contains(obj["private_key"], Marker) || !strings.Contains(obj["note"], Marker) {
		t.Fatal("marker missing")
	}
	if !strings.HasSuffix(obj["client_email"], "@lab.invalid") {
		t.Fatal("account not in .invalid")
	}
	// No key can be read out of it.
	if blk, _ := pem.Decode([]byte(obj["private_key"])); blk != nil {
		if _, err := x509.ParsePKCS8PrivateKey(blk.Bytes); err == nil {
			t.Fatal("private_key parses as a real key")
		}
	}
}

func TestIsFakeRefuses(t *testing.T) {
	for name, b := range map[string]string{
		"old stand-in":           `{"type":"aamsim_lab_stand_in","note":"not a real key"}`,
		"real-looking":           `{"type":"service_account","client_email":"x@proj.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nMIIE\n-----END PRIVATE KEY-----\n"}`,
		"lab email but key body": `{"type":"service_account","client_email":"a@lab.invalid","private_key":"-----BEGIN PRIVATE KEY-----\nMIIE\n-----END PRIVATE KEY-----\n"}`,
		"not json":               `nope`,
	} {
		if err := IsFake([]byte(b)); err == nil {
			t.Errorf("%s: accepted as fake", name)
		}
	}
}
