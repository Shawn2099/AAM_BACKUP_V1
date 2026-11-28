package secrets

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

type fakeCipher struct {
	failUnprotect bool
	failProtect   bool
}

const fakeMagic = "FAKE_DPAPI:"

func (f *fakeCipher) Protect(plain []byte) ([]byte, error) {
	if f.failProtect {
		return nil, errors.New("protect failed")
	}
	out := make([]byte, len(fakeMagic)+len(plain))
	copy(out, fakeMagic)
	copy(out[len(fakeMagic):], plain)
	return out, nil
}

func (f *fakeCipher) Unprotect(blob []byte) ([]byte, error) {
	if f.failUnprotect {
		return nil, errors.New("unprotect failed")
	}
	if !bytes.HasPrefix(blob, []byte(fakeMagic)) {
		return nil, errors.New("bad magic")
	}
	out := make([]byte, len(blob)-len(fakeMagic))
	copy(out, blob[len(fakeMagic):])
	return out, nil
}

func TestCFG201_to_214_SecretsStore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.dpapi")
	c := &fakeCipher{}
	st := Open(path, c)

	// CFG-202: Load missing -> ErrNotFound
	if _, err := st.Snapshot(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CFG-202 got %v, want ErrNotFound", err)
	}

	// CFG-214: RestrictFile hook called on Create/Save
	var restrictedPath string
	st.RestrictFile = func(p string) error {
		restrictedPath = p
		return nil
	}
	if err := st.Create(); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if restrictedPath != path {
		t.Fatalf("CFG-214 RestrictFile = %q, want %q", restrictedPath, path)
	}
	// Create again refuses
	if err := st.Create(); err == nil {
		t.Fatalf("Create on existing file should fail")
	}

	// CFG-201: Set each name, Snapshot, IsSet, Get, SessionKey
	if warns, err := st.Set(NameSMTPPassword, []byte("abcd efgh ijkl mnop")); err != nil || len(warns) != 0 {
		t.Fatalf("Set smtp: %v %v", warns, err)
	}
	gcsJSON := `{"type":"service_account","client_email":"aam@proj.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nABC\n-----END PRIVATE KEY-----\n"}`
	if _, err := st.Set(NameGCSKeyJSON, []byte(gcsJSON)); err != nil {
		t.Fatalf("Set gcs: %v", err)
	}
	if _, err := st.Set(NameNASPassword, []byte("nas-pass-123")); err != nil {
		t.Fatalf("Set nas: %v", err)
	}

	snap, err := st.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snap.SMTPPassword != "abcdefghijklmnop" || snap.NASPassword != "nas-pass-123" || len(snap.SessionKey) != 32 {
		t.Fatalf("CFG-201 snapshot mismatch: %+v", snap)
	}
	if ok, err := st.IsSet(NameSMTPPassword); err != nil || !ok {
		t.Fatalf("IsSet = (%v, %v)", ok, err)
	}
	if got, err := st.Get(NameSMTPPassword); err != nil || got != "abcdefghijklmnop" {
		t.Fatalf("Get = (%q, %v)", got, err)
	}
	if _, err := st.Get("session_key"); !errors.Is(err, ErrUnknownName) {
		t.Fatalf("Get session_key got %v, want ErrUnknownName", err)
	}

	// CFG-212: RotateSessionKey
	oldKey, err := st.SessionKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RotateSessionKey(); err != nil {
		t.Fatal(err)
	}
	newKey, err := st.SessionKey()
	if err != nil || bytes.Equal(oldKey, newKey) || len(newKey) != 32 {
		t.Fatalf("CFG-212 RotateSessionKey failed")
	}

	// CFG-203: Unprotect fails -> ErrUnreadable
	c.failUnprotect = true
	if _, err := st.Snapshot(); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("CFG-203 got %v, want ErrUnreadable", err)
	}
	c.failUnprotect = false

	// CFG-206: SMTP password normalization
	if v, w, err := NormalizeSMTPPassword("abcd\tefgh\u00a0ijkl mnop"); err != nil || len(w) != 0 || v != "abcdefghijklmnop" {
		t.Fatalf("CFG-206 spaces/nbsp: (%q, %v, %v)", v, w, err)
	}
	if _, w, err := NormalizeSMTPPassword("abc"); err != nil || len(w) == 0 {
		t.Fatalf("CFG-206 short expected warning: (%v, %v)", w, err)
	}
	if _, w, err := NormalizeSMTPPassword("abcd1234efgh5678"); err != nil || len(w) == 0 {
		t.Fatalf("CFG-206 digits expected warning: (%v, %v)", w, err)
	}
	if _, _, err := NormalizeSMTPPassword("   "); err == nil {
		t.Fatalf("CFG-206 empty expected error")
	}

	// ValidateGCSKey
	if email, err := ValidateGCSKey([]byte("  " + gcsJSON + "  ")); err != nil || email != "aam@proj.iam.gserviceaccount.com" {
		t.Fatalf("ValidateGCSKey valid: (%q, %v)", email, err)
	}
	if _, err := ValidateGCSKey([]byte(`{"type":"authorized_user"}`)); err == nil || !strings.Contains(err.Error(), "authorized_user") {
		t.Fatalf("ValidateGCSKey wrong type: %v", err)
	}
}
