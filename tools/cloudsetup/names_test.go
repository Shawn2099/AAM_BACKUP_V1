package main

import (
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Sole Copy & Co.":  "sole-copy-co",
		"  ABC  Traders ":  "abc-traders",
		"---":              "",
		"Ünï 99":           "n-99",
		"The Project Shop": "the-project-shop",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q)=%q want %q", in, got, want)
		}
	}
}

func TestValidateBucket(t *testing.T) {
	good := []string{"abc", "my-firm-aam-backup-x1y2z3", "a_b-c9", strings.Repeat("a", 63)}
	bad := []string{"ab", strings.Repeat("a", 64), "-abc", "abc-", "ABC", "a.b.c", "192.168.1.1", "goog-x", "my-google-bkt", "a b", "_abc"}
	for _, g := range good {
		if err := ValidateBucket(g); err != nil {
			t.Errorf("%q should be valid: %v", g, err)
		}
	}
	for _, b := range bad {
		if err := ValidateBucket(b); err == nil {
			t.Errorf("%q should be invalid", b)
		}
	}
}

func TestSuggestBucketAlwaysValid(t *testing.T) {
	for _, firm := range []string{"Sole Copy", "x", strings.Repeat("Long Firm Name ", 10), "Google Traders", "Googlers", "123", "!!!a"} {
		b := SuggestBucket(firm, "abc123")
		if err := ValidateBucket(b); err != nil {
			t.Errorf("SuggestBucket(%q)=%q invalid: %v", firm, b, err)
		}
	}
	if got := SuggestBucket("Sole Copy", "abc123"); got != "sole-copy-aam-backup-abc123" {
		t.Errorf("got %q", got)
	}
}

func TestSuggestProjectID(t *testing.T) {
	for _, firm := range []string{"Sole Copy", "x", strings.Repeat("Long Firm Name ", 10), "123 Traders", "!!!"} {
		id := SuggestProjectID(firm, "abc123")
		if err := ValidateProjectID(id); err != nil {
			t.Errorf("SuggestProjectID(%q)=%q invalid: %v", firm, id, err)
		}
	}
}

func TestProjectDisplayName(t *testing.T) {
	if got := ProjectDisplayName("Sole Copy"); got != "AAM Backup Sole Copy" {
		t.Errorf("got %q", got)
	}
	if got := ProjectDisplayName("A very long firm name that is too long"); len(got) > 30 {
		t.Errorf("too long: %q", got)
	}
	if got := ProjectDisplayName("Ab&c/d"); got != "AAM Backup Abcd" {
		t.Errorf("got %q", got)
	}
}

func TestValidatePrefix(t *testing.T) {
	for _, ok := range []string{"", "aam", "clients/abc", "a b"} {
		if err := ValidatePrefix(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"/a", "a/", `a\b`, "a/../b", "a//b", "..", "a\x01", strings.Repeat("a", 201)} {
		if err := ValidatePrefix(bad); err == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestValidateSAAndLocation(t *testing.T) {
	if ValidateSAName("aam-backup") != nil {
		t.Error("aam-backup should be valid")
	}
	for _, b := range []string{"ab", "Aam-backup", "1aam-backup", "aam-backup-", "aam_backup"} {
		if ValidateSAName(b) == nil {
			t.Errorf("%q should be invalid", b)
		}
	}
	if ValidateLocation("asia-south1") != nil || ValidateLocation("Asia-South2") != nil {
		t.Error("locations should be valid")
	}
	if ValidateLocation("mumbai") == nil || ValidateLocation("") == nil {
		t.Error("bad locations accepted")
	}
}

func TestRetentionValidate(t *testing.T) {
	if err := DefaultRetention().Validate(); err != nil {
		t.Fatal(err)
	}
	r := DefaultRetention()
	r.KeepNewerVersions = 0
	if r.Validate() == nil {
		t.Error("0 newer versions accepted")
	}
	r = DefaultRetention()
	r.DeleteNoncurrentAfterDays = 1
	if r.Validate() == nil {
		t.Error("delete before coldline accepted")
	}
	r = DefaultRetention()
	r.ArchiveAfterAgeDays = 99999
	if r.Validate() == nil {
		t.Error("huge value accepted")
	}
}
