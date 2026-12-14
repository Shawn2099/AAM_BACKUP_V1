package secrets

// ---------------------------------------------------------------------------
// M5-C14 secrets test: CFG-212 RotateSessionKey (01 s3.2 / s6.10). secrets_test.go already checks that
// the key differs and is 32 bytes; this file adds the rule "other fields unchanged", which that test
// does not check. The fake cipher of secrets_test.go is reused.
// ---------------------------------------------------------------------------

import (
	"bytes"
	"path/filepath"
	"testing"
)

// CFG-212 (C14 sub-case): after RotateSessionKey the session key differs and is 32 bytes, and the SMTP
// password, the NAS password and the GCS key are unchanged.
func TestCFG212_C14_RotateKeepsOtherSecrets(t *testing.T) {
	st := Open(filepath.Join(t.TempDir(), "secrets.dpapi"), &fakeCipher{})
	if err := st.Create(); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := st.Set(NameSMTPPassword, []byte("abcdefghijklmnop")); err != nil {
		t.Fatalf("Set smtp_password: %v", err)
	}
	if _, err := st.Set(NameNASPassword, []byte("nas-service-pass-1")); err != nil {
		t.Fatalf("Set nas_password: %v", err)
	}
	before, err := st.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot before: %v", err)
	}
	if err := st.RotateSessionKey(); err != nil {
		t.Fatalf("RotateSessionKey: %v", err)
	}
	after, err := st.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot after: %v", err)
	}
	if bytes.Equal(before.SessionKey, after.SessionKey) || len(after.SessionKey) != 32 {
		t.Fatalf("session key after rotate: changed=%v len=%d, want changed and 32 bytes",
			!bytes.Equal(before.SessionKey, after.SessionKey), len(after.SessionKey))
	}
	if after.SMTPPassword != before.SMTPPassword {
		t.Errorf("smtp_password changed by RotateSessionKey: %q -> %q", before.SMTPPassword, after.SMTPPassword)
	}
	if after.NASPassword != before.NASPassword {
		t.Errorf("nas_password changed by RotateSessionKey: %q -> %q", before.NASPassword, after.NASPassword)
	}
	if after.GCSKeyJSON != before.GCSKeyJSON {
		t.Errorf("gcs_key_json changed by RotateSessionKey")
	}
}
