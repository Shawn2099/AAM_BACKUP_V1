package setup

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The installer wizard (v2/installer/aam.iss) writes the answers file with JAddStr/JAddStrOpt/JAddArr/JAddBool
// calls that carry the key as a literal. ParseAnswers refuses unknown keys, so every such key must be a JSON tag
// of Answers, and the keys a first install needs must be there.

var issKeyRE = regexp.MustCompile(`JAdd(?:Str|StrOpt|Arr|Bool)\(J,\s*'([^']*)'`)

func answersJSONTags(t *testing.T) map[string]bool {
	t.Helper()
	tags := map[string]bool{}
	rt := reflect.TypeOf(Answers{})
	for i := 0; i < rt.NumField(); i++ {
		tag := strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]
		if tag != "" && tag != "-" {
			tags[tag] = true
		}
	}
	return tags
}

func TestInstallerWizardKeysMatchAnswers(t *testing.T) {
	raw, err := os.ReadFile("../../installer/aam.iss")
	if err != nil {
		t.Fatalf("read installer script: %v", err)
	}
	tags := answersJSONTags(t)
	found := map[string]bool{}
	for _, m := range issKeyRE.FindAllStringSubmatch(string(raw), -1) {
		key := m[1]
		if !tags[key] {
			t.Errorf("aam.iss writes answers key %q, which setup.Answers does not have (ParseAnswers would refuse it)", key)
		}
		found[key] = true
	}
	if len(found) == 0 {
		t.Fatal("no answers keys found in aam.iss; the JAdd* helpers or this test's pattern changed")
	}
	for _, k := range []string{
		"firm_name", "source_mode", "source_path", "cloud_bucket", "gcs_key_file",
		"smtp_username", "smtp_password", "alerts", "admin_password",
	} {
		if !found[k] {
			t.Errorf("aam.iss does not write the answers key %q", k)
		}
	}
	// Schedules and hours stay with the program's defaults (P193); the wizard must not send them.
	for _, k := range []string{"cloud_schedule", "cloud_max_hours", "nas_schedule", "nas_max_hours", "gcs_key_json"} {
		if found[k] {
			t.Errorf("aam.iss writes %q; the wizard leaves it to the program's default", k)
		}
	}
}

// TestInstallerWizardJSONShape parses an answers file in the exact form the wizard's JSON writer produces:
// pure ASCII, non-ASCII as \uXXXX per UTF-16 unit, backslashes and quotes escaped, CRLF line breaks.
func TestInstallerWizardJSONShape(t *testing.T) {
	const wizard = "{\r\n" +
		`  "firm_name": "M\u00fcller \"A\" \\ Co \ud83d\ude00",` + "\r\n" +
		`  "source_mode": "fy",` + "\r\n" +
		`  "source_path": "E:\\Data\\",` + "\r\n" +
		`  "cloud_bucket": "example-bucket",` + "\r\n" +
		`  "gcs_key_file": "D:\\keys\\gcs key.json",` + "\r\n" +
		`  "smtp_username": "sender@example.com",` + "\r\n" +
		`  "smtp_password": "abcd efgh ijkl mnop",` + "\r\n" +
		`  "alerts": ["a@example.com", "b@example.com"],` + "\r\n" +
		`  "admin_password": "pa\"ss\\word-10",` + "\r\n" +
		`  "nas_path": "\\\\nas\\share\\main",` + "\r\n" +
		`  "nas_username": "nas\\aambackup",` + "\r\n" +
		`  "nas_password": "nas-secret",` + "\r\n" +
		`  "nas_shutdown_after_backup": false` + "\r\n" +
		"}\r\n"
	a, err := ParseAnswers([]byte(wizard))
	if err != nil {
		t.Fatalf("ParseAnswers: %v", err)
	}
	if want := "Müller \"A\" \\ Co \U0001F600"; a.FirmName != want {
		t.Errorf("firm_name = %q, want %q", a.FirmName, want)
	}
	if a.SourcePath != `E:\Data\` || a.GCSKeyFile != `D:\keys\gcs key.json` || a.NASPath != `\\nas\share\main` ||
		a.NASUsername != `nas\aambackup` || a.AdminPassword != `pa"ss\word-10` {
		t.Errorf("escaped values decoded wrongly: %+v", a)
	}
	if len(a.Alerts) != 2 || a.NASShutdownAfterBackup {
		t.Errorf("alerts/shutdown decoded wrongly: %v %v", a.Alerts, a.NASShutdownAfterBackup)
	}
}
