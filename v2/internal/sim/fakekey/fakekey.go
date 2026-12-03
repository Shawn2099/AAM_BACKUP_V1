//go:build sim

// Package fakekey makes the bucket stand-in's key: a file in the shape of a Google service-account key, so
// that `aam set-secret gcs_key_json --file` and the lab bucket stand-in (cloud.Local) accept it, but clearly
// fake. It holds no key material: the private_key block carries a marker text, not a key, and the account
// is in the reserved .invalid domain. No Google service would accept it.
package fakekey

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Marker is in every fake key's private_key block and in its note.
const Marker = "AAMSIM-LAB-FAKE-KEY-NOT-A-REAL-KEY"

// fakeBlock is the whole private_key value: PEM-shaped, with the marker as its body (not base64, so no PEM
// or key parser can read a key out of it).
const fakeBlock = "-----BEGIN PRIVATE KEY-----\n" + Marker + "\n-----END PRIVATE KEY-----\n"

type file struct {
	Type         string `json:"type"`
	ProjectID    string `json:"project_id"`
	PrivateKeyID string `json:"private_key_id"`
	PrivateKey   string `json:"private_key"`
	ClientEmail  string `json:"client_email"`
	ClientID     string `json:"client_id"`
	Note         string `json:"note"`
}

// New returns the fake key of a lane (deterministic: the same lane always gets the same file).
func New(lane string) []byte {
	short := strings.ToLower(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, lane))
	if short == "" {
		short = "lane"
	}
	f := file{
		Type:         "service_account",
		ProjectID:    "aamsim-lab-not-real",
		PrivateKeyID: "aamsim-fake-" + short,
		// A PEM-shaped block with a marker body: the product's shape checks look only for the BEGIN line.
		PrivateKey:  fakeBlock,
		ClientEmail: "aamsim-" + short + "@lab.invalid",
		ClientID:    "0",
		Note:        "AAMSIM LAB STAND-IN for the bucket stand-in only. " + Marker,
	}
	b, _ := json.MarshalIndent(f, "", "  ")
	return append(b, '\n')
}

// IsFake reports whether b is a fake key made by New: service-account shape, the marker as the whole
// private_key body, and an @lab.invalid account. Anything else (an older stand-in file, a real key) is not.
func IsFake(b []byte) error {
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return fmt.Errorf("not JSON: %w", err)
	}
	if f.Type != "service_account" {
		return fmt.Errorf("type %q is not service_account", f.Type)
	}
	if !strings.HasSuffix(f.ClientEmail, "@lab.invalid") {
		return fmt.Errorf("client_email %q is not in lab.invalid", f.ClientEmail)
	}
	if f.PrivateKey != fakeBlock {
		return fmt.Errorf("private_key is not the fake marker block")
	}
	return nil
}
