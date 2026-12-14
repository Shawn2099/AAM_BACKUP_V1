package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	bucketRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*[a-z0-9]$`)
	dottedQuad = regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`)
	saNameRe   = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)
	projectRe  = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)
)

// Locations that the person may pick. The first is the default.
var Locations = []string{"asia-south1", "asia-south2", "asia-southeast1", "europe-west1", "us-central1"}

var LocationNames = map[string]string{
	"asia-south1":     "Mumbai",
	"asia-south2":     "Delhi",
	"asia-southeast1": "Singapore",
	"europe-west1":    "Belgium",
	"us-central1":     "Iowa",
}

// Slug turns a firm name into lowercase letters, digits and single dashes.
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// RandSuffix returns n random lowercase letters and digits.
func RandSuffix(n int) string {
	const al = "abcdefghijklmnopqrstuvwxyz0123456789"
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	out := make([]byte, n)
	for i := range buf {
		out[i] = al[int(buf[i])%len(al)]
	}
	return string(out)
}

// ValidateFirm checks the firm name the person typed.
func ValidateFirm(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("The firm name is empty.")
	}
	if Slug(s) == "" {
		return errors.New("The firm name must have at least one letter or digit (a to z, 0 to 9).")
	}
	return nil
}

// ValidateBucket applies the Google Cloud Storage naming rules for names
// without dots (we never make dotted names).
func ValidateBucket(b string) error {
	switch {
	case len(b) < 3 || len(b) > 63:
		return errors.New("A cloud storage name must have 3 to 63 characters.")
	case !bucketRe.MatchString(b):
		return errors.New("A cloud storage name can only have lowercase letters, digits, dashes and underscores. It must start and end with a letter or digit.")
	case strings.Contains(b, "."):
		return errors.New("Do not use dots in the cloud storage name.")
	case dottedQuad.MatchString(b):
		return errors.New("A cloud storage name must not look like an IP address.")
	case strings.HasPrefix(b, "goog"):
		return errors.New(`A cloud storage name must not start with "goog".`)
	case strings.Contains(b, "google") || strings.Contains(b, "g00gle"):
		return errors.New(`A cloud storage name must not contain "google".`)
	}
	return nil
}

// SuggestBucket gives "<slug>-aam-backup-<suffix>" cut to fit 63 characters.
func SuggestBucket(firm, suffix string) string {
	s := Slug(firm)
	tail := "-aam-backup-" + suffix
	if len(s)+len(tail) > 63 {
		s = strings.Trim(s[:63-len(tail)], "-")
	}
	if s == "" {
		s = "client"
	}
	name := s + tail
	// Avoid reserved words in the firm part.
	name = strings.ReplaceAll(name, "google", "goo-gle")
	if strings.HasPrefix(name, "goog") {
		name = "x" + name
	}
	return name
}

// SuggestProjectID gives a project ID: 6 to 30 characters.
func SuggestProjectID(firm, suffix string) string {
	s := Slug(firm)
	tail := "-aam-" + suffix
	if len(s)+len(tail) > 30 {
		s = s[:30-len(tail)]
	}
	s = strings.Trim(s, "-")
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		s = "c" + s
	}
	return s + tail
}

func ValidateProjectID(p string) error {
	if len(p) < 6 || len(p) > 30 || !projectRe.MatchString(p) {
		return errors.New("A project ID has 6 to 30 characters: lowercase letters, digits and dashes. It starts with a letter and does not end with a dash.")
	}
	return nil
}

// ProjectDisplayName is "AAM Backup <firm>", cut to the 30 characters that
// Google allows, with only the characters Google allows.
func ProjectDisplayName(firm string) string {
	var b strings.Builder
	for _, r := range firm {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' || r == '-' || r == '\'' || r == '"' || r == '!' {
			b.WriteRune(r)
		}
	}
	n := "AAM Backup " + strings.TrimSpace(b.String())
	if len(n) > 30 {
		n = strings.TrimSpace(n[:30])
	}
	return strings.TrimSpace(n)
}

func ValidateSAName(n string) error {
	if !saNameRe.MatchString(n) {
		return errors.New("A service account name has 6 to 30 characters: lowercase letters, digits and dashes. It starts with a letter and does not end with a dash.")
	}
	return nil
}

func ValidateLocation(l string) error {
	l = strings.ToLower(l)
	if !regexp.MustCompile(`^[a-z]+-[a-z]+[0-9]+$`).MatchString(l) {
		return errors.New("A location looks like asia-south1.")
	}
	return nil
}

// ValidatePrefix follows the AAM Backup rule for cloud.prefix
// (v2/internal/config/validate.go validPrefix): empty, or a path of at most
// 200 characters with no leading or trailing "/", no "\", no "..", no control
// characters.
func ValidatePrefix(p string) error {
	if p == "" {
		return nil
	}
	if len(p) > 200 || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.Contains(p, `\`) {
		return errors.New("The folder must have at most 200 characters, with no slash at the start or the end and no backslash.")
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return errors.New("The folder must not have control characters.")
		}
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." || seg == "" {
			return errors.New(`The folder must not have ".." or empty parts.`)
		}
	}
	return nil
}

// ValidateDays checks a retention number.
func ValidateDays(name string, n, min int) error {
	if n < min || n > 3650 {
		return fmt.Errorf("%s must be a whole number from %d to 3650.", name, min)
	}
	return nil
}

func SAEmail(name, project string) string {
	return name + "@" + project + ".iam.gserviceaccount.com"
}
