package setup

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The installer wizard (v2/installer/aam.iss) writes the answers file with JAddStr/JAddStrOpt/JAddArr/JAddBool
// calls that carry the key as a literal, and JAddInt for a number (smtp_port, 2.1). ParseAnswers refuses unknown keys, so every such key must be a JSON tag
// of Answers, and the keys a first install needs must be there.

var issKeyRE = regexp.MustCompile(`JAdd(?:Str|StrOpt|Arr|Bool|Int)\(J,\s*'([^']*)'`)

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
		"proxy", "smtp_host", "smtp_port", "smtp_username", "smtp_password", "alerts", "admin_name", "admin_password", "cloud_schedule", "window_start", "weekly_report",
	} {
		if !found[k] {
			t.Errorf("aam.iss does not write the answers key %q", k)
		}
	}
	// Schedules and hours stay with the program's defaults (P193); the wizard must not send them. Nor the night
	// window and the time-limit nights: they have good defaults and are set on the dashboard (2.1 plan 4.2).
	// P291: the Backup Times page now writes the schedule, time limit and window keys, but only when a value is not
	// the program's default; time_limit_nights stays with the default.
	for _, k := range []string{"gcs_key_json", "time_limit_nights"} {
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
		`  "proxy": "http://10.0.0.1:8080",` + "\r\n" +
		`  "smtp_host": "mail.example.com",` + "\r\n" +
		`  "smtp_port": 465,` + "\r\n" +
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
	// P314: ParseAnswers cleans the paths, so the closing backslash of source_path is gone.
	if a.SourcePath != `E:\Data` || a.GCSKeyFile != `D:\keys\gcs key.json` || a.NASPath != `\\nas\share\main` ||
		a.NASUsername != `nas\aambackup` || a.AdminPassword != `pa"ss\word-10` {
		t.Errorf("escaped values decoded wrongly: %+v", a)
	}
	if a.Proxy != "http://10.0.0.1:8080" || a.SMTPHost != "mail.example.com" || a.SMTPPort != 465 {
		t.Errorf("2.1 keys decoded wrongly: proxy %q host %q port %d", a.Proxy, a.SMTPHost, a.SMTPPort)
	}
	if len(a.Alerts) != 2 || a.NASShutdownAfterBackup {
		t.Errorf("alerts/shutdown decoded wrongly: %v %v", a.Alerts, a.NASShutdownAfterBackup)
	}
}

// TestInstallerCheckWiring pins the places where the wizard's check page and test buttons touch `aam check`
// (2.1 Z2): the groups it asks for exist, the preinstall row ids it names exist, the two programs are unpacked
// side by side, the shutdown flag has one use, and the page and report parts are all hooked in.
func TestInstallerCheckWiring(t *testing.T) {
	raw, err := os.ReadFile("../../installer/aam.iss")
	if err != nil {
		t.Fatalf("read installer script: %v", err)
	}
	iss := string(raw)

	// Every group the script names is a real group, and every group a button needs is named.
	known := map[string]bool{}
	for _, g := range CheckGroups {
		known[g] = true
	}
	groupRE := regexp.MustCompile(`(?m)^\s+Grp\w+\s*=\s*'([^']+)';`)
	named := map[string]bool{}
	for _, m := range groupRE.FindAllStringSubmatch(iss, -1) {
		if !known[m[1]] {
			t.Errorf("aam.iss asks for check group %q, which `aam check` does not have", m[1])
		}
		named[m[1]] = true
	}
	for _, g := range CheckGroups {
		if !named[g] {
			t.Errorf("aam.iss never names check group %q", g)
		}
	}

	// The preinstall row ids behind the plain labels exist in check.go.
	src, err := os.ReadFile("check.go")
	if err != nil {
		t.Fatalf("read check.go: %v", err)
	}
	idRE := regexp.MustCompile(`Id = '([a-z_]+)'`)
	ids := idRE.FindAllStringSubmatch(iss, -1)
	if len(ids) < 8 {
		t.Fatalf("CheckLabel in aam.iss names %d ids, want the 8 preinstall rows", len(ids))
	}
	for _, m := range ids {
		if !strings.Contains(string(src), `chk("`+m[1]+`"`) {
			t.Errorf("aam.iss labels check id %q, which check.go never reports", m[1])
		}
	}

	// aam.exe and rclone.exe are unpacked into the same temp folder (aam check finds rclone next to aam).
	if n := strings.Count(iss, "Flags: dontcopy"); n != 2 {
		t.Errorf("aam.iss has %d dontcopy [Files] lines, want 2 (aam.exe and rclone.exe)", n)
	}
	for _, f := range []string{"ExtractTemporaryFile('aam.exe')", "ExtractTemporaryFile('rclone.exe')"} {
		if !strings.Contains(iss, f) {
			t.Errorf("aam.iss does not call %s", f)
		}
	}

	// The shutdown flag is passed by one call only, the one of the shutdown group, behind the ticks.
	if n := strings.Count(iss, "'--i-know-it-shuts-down'"); n != 1 {
		t.Errorf("aam.iss passes --i-know-it-shuts-down %d times, want exactly 1", n)
	}
	if !regexp.MustCompile(`RunAam\(AnsFile, GrpNasShutdown, '--i-know-it-shuts-down'`).MatchString(iss) {
		t.Error("the shutdown flag must go with the nas-shutdown group")
	}
	if !strings.Contains(iss, "if (not NasShutdownBox.Checked) or (not WakeShutTick.Checked) then") {
		t.Error("the shutdown test must be refused unless both boxes are ticked")
	}

	// The page and the report parts are hooked in.
	for _, s := range []string{
		"CheckPage := CreateCustomPage(AfterID", "(PageID = CheckPage.ID)", "PageID = CheckPage.ID then",
		"CurPageID = CheckPage.ID", "CheckFailCount > 0", "'Checks Before Install'", "'What To Do Next'",
		"SaveStringToFile(Kept, Full", "--only ' + Group", "--upgrade",
		// 2.1.1 final: the ready list, the finish-page dashboard link, the oldest supported Windows (Server 2016).
		"function UpdateReadyMemo(", "{code:DashboardUrl}", "Open The Dashboard", "MinVersion=10.0.14393", "InfoBeforeFile=",
	} {
		if !strings.Contains(iss, s) {
			t.Errorf("aam.iss lacks %q", s)
		}
	}
}
