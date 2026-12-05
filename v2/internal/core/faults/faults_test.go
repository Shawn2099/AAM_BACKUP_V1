package faults

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"time"
)

var expectedFaults = []struct {
	code     string
	title    string
	kind     Kind
	critical bool
	class    string
}{
	// Source (4)
	{"AAM-SRC-01", "Source folder not found", KindAction, false, "run_failed"},
	{"AAM-SRC-02", "Source folder cannot be read", KindAction, false, "run_failed"},
	{"AAM-SRC-03", "Source looks empty but the backup has files", KindAction, false, "blocked"},
	{"AAM-SRC-04", "Financial-year folder could not be created", KindAction, false, "run_failed"},
	{"AAM-SRC-05", "The source drive has changed", KindAction, true, "serial"},
	// Target (8)
	{"AAM-DST-07", "Backup target is this server", KindAction, false, "blocked"},
	{"AAM-DST-08", "Backup target is a different disk or bucket", KindAction, false, "blocked"},
	{"AAM-DST-09", "New empty backup target", KindAction, false, "blocked"},
	{"AAM-DST-10", "Backup target has files but no backup marker", KindAction, false, "blocked"},
	{"AAM-DST-11", "NAS is full", KindAction, false, "run_failed"},
	{"AAM-DST-12", "Backup target could not be checked", KindAction, false, "run_failed"},
	{"AAM-DST-13", "Backup marker file is unreadable", KindAction, false, "run_failed"},
	{"AAM-DST-14", "Backup destination turned off with open problems", KindWarning, false, ""},
	{"AAM-DST-15", "Source layout changed", KindAction, false, "blocked"},
	// NAS (7)
	{"AAM-NAS-01", "NAS not reachable", KindAction, false, "run_failed"},
	{"AAM-NAS-02", "NAS did not wake up", KindAction, false, "run_failed"},
	{"AAM-NAS-03", "NAS refused the login", KindAction, false, "run_failed"},
	{"AAM-NAS-04", "NAS connection conflict (error 1219)", KindAction, false, "run_failed"},
	{"AAM-NAS-05", "NAS free space could not be measured", KindAction, false, "run_failed"},
	{"AAM-NAS-06", "NAS was not confirmed switched off", KindWarning, false, "shutdown"},
	{"AAM-NAS-07", "Network or share error on the NAS", KindAction, false, "run_failed"},
	// Cloud (7)
	{"AAM-CLD-01", "Cannot reach Google Cloud", KindAction, false, "run_failed"},
	{"AAM-CLD-02", "Secure connection to Google blocked (firewall/antivirus)", KindAction, false, "run_failed"},
	{"AAM-CLD-03", "Google Cloud refused the login", KindAction, false, "run_failed"},
	{"AAM-CLD-04", "Cloud key missing or invalid", KindAction, false, "run_failed"},
	{"AAM-CLD-05", "Not allowed to save in the bucket", KindAction, false, "run_failed"},
	{"AAM-CLD-06", "Bucket not found", KindAction, false, "run_failed"},
	{"AAM-CLD-07", "Google Cloud account or quota problem", KindAction, false, "run_failed"},
	// Deletions (1)
	{"AAM-DEL-01", "Many files were deleted from the backup", KindAction, true, "deletion"},
	// Snapshot (1)
	{"AAM-SNP-01", "Backups are running without a snapshot", KindAction, true, "snapshot"},
	// Checks (2)
	{"AAM-CHK-01", "Daily check found differences after the copy", KindAction, false, "run_failed"},
	{"AAM-CHK-02", "Daily check could not run", KindAction, false, "run_failed"},
	// Clock (2)
	{"AAM-CLK-02", "Backups paused: the server clock could not be checked", KindInfo, false, "clock"},
	{"AAM-CLK-03", "Backups paused: the server clock is wrong", KindAction, true, "clock"}, // critical (P49, P188)
	// FY (5; FY-02 is the removed retired_changed)
	{"AAM-FY-01", "Final backup of the previous financial year never succeeded", KindAction, true, "final"},
	{"AAM-FY-04", "Previous financial-year folder is empty at its final backup", KindAction, true, "final"},
	{"AAM-FY-03", "Next financial-year folder could not be created", KindWarning, false, "system"},
	{"AAM-FY-05", "Financial-year folder missing or renamed", KindAction, true, "yearfolder"},
	{"AAM-FY-06", "Two folders for one financial year", KindAction, true, "yearfolder"},
	// Audit (2)
	{"AAM-AUD-01", "Weekly safety audit found differences", KindAction, false, "audit"},
	{"AAM-AUD-02", "Weekly safety audit could not finish", KindWarning, false, "audit"},
	// Locked (1)
	{"AAM-LCK-01", "Files have not been backed up for 3 nights or more", KindAction, true, "locked"},
	{"AAM-NAM-01", "Some file or folder names cannot be backed up", KindAction, false, "names"},
	// Runs (7)
	{"AAM-RUN-01", "Backup reached its time limit", KindWarning, false, "run_failed"},
	{"AAM-RUN-02", "Some files could not be copied", KindWarning, false, "run_failed"},
	{"AAM-RUN-03", "A financial year was skipped: no time left in the backup window", KindWarning, false, "run_failed"},
	{"AAM-RUN-04", "Backup was interrupted", KindAction, false, "run_failed"},
	{"AAM-RUN-05", "Backup was interrupted twice and was stopped", KindAction, true, "crash_loop"},
	{"AAM-RUN-06", "Scheduled backup did not run", KindWarning, false, "run_failed"},
	{"AAM-RUN-07", "Initial backup complete: nightly protection active", KindInfo, false, ""},
	// System (6)
	{"AAM-SYS-03", "Backup overdue", KindAction, true, "stale"}, // P226 a: critical (was false)
	{"AAM-SYS-05", "Server disk almost full", KindAction, false, "run_failed"},
	{"AAM-SYS-10", "Backup database was restored from last night's copy", KindWarning, false, ""},
	{"AAM-SYS-11", "Backup database is damaged and could not be restored", KindAction, true, "system"},
	{"AAM-SYS-12", "Settings file is invalid: backups stopped", KindAction, true, "system"},
	{"AAM-SYS-13", "Unexpected program error", KindAction, false, "run_failed"},
	{"AAM-SYS-14", "Stored passwords cannot be read", KindAction, false, "run_failed"},
	{"AAM-SYS-15", "Watchdog cannot save its notes: no automatic restarts", KindAction, false, "service"},
	// Service (4)
	{"AAM-SVC-01", "Backup service stopped and could not be restarted", KindAction, true, "service"},
	{"AAM-SVC-02", "Backup service hung while stopping and was killed", KindWarning, false, "service"},
	{"AAM-SVC-03", "Automatic restart paused (already restarted in the last 24 hours)", KindAction, true, "service"},
	{"AAM-SVC-04", "Backup service stopped responding and was restarted", KindWarning, false, "service"},
	// Dashboard (1)
	{"AAM-WEB-01", "The dashboard cannot start: its port is in use", KindAction, false, "service"},
	// Tool (4)
	{"AAM-TOOL-01", "Backup tool version mismatch", KindAction, false, "run_failed"},
	{"AAM-TOOL-02", "Backup tool stopped making progress and was stopped", KindAction, false, "run_failed"},
	{"AAM-TOOL-03", "Backup tool missing or cannot start", KindAction, false, "run_failed"},
	{"AAM-TOOL-04", "Backup tool result could not be trusted", KindAction, false, "run_failed"},
	// Mail and reports (3)
	{"AAM-MAIL-01", "Gmail rejected the app password", KindNone, false, "mail"},
	{"AAM-MAIL-02", "Mail could not be sent", KindNone, false, "mail"},
	{"AAM-RPT-01", "No backups recorded in this period", KindNone, false, ""},
}

func TestFLT001_002_003_Catalogue(t *testing.T) {
	all := All()
	if len(all) != 70 {
		t.Fatalf("FLT-001: All() len = %d, want 70", len(all))
	}
	byCode := make(map[string]Fault, len(all))
	for _, f := range all {
		if _, dup := byCode[f.Code]; dup {
			t.Fatalf("FLT-001: duplicate code %s", f.Code)
		}
		byCode[f.Code] = f
	}
	for _, exp := range expectedFaults {
		f, ok := byCode[exp.code]
		if !ok {
			t.Fatalf("FLT-001: missing code %s", exp.code)
		}
		if f.Kind != exp.kind || f.Critical != exp.critical || f.Class != exp.class {
			t.Errorf("FLT-002 %s: got (Kind=%q, Critical=%v, Class=%q), want (%q, %v, %q)",
				exp.code, f.Kind, f.Critical, f.Class, exp.kind, exp.critical, exp.class)
		}
		if f.Title != exp.title {
			t.Errorf("FLT-003 %s: Title = %q, want %q", exp.code, f.Title, exp.title)
		}
		if strings.Contains(f.Title, "{") {
			t.Errorf("FLT-003 %s: Title contains '{': %q", exp.code, f.Title)
		}
	}
}

func TestFLT006_LookupUnknown(t *testing.T) {
	for _, in := range []string{"", "AAM-XXX-99", "aam-src-01"} {
		f, ok := Lookup(in)
		if ok || f.Code != UnknownCode {
			t.Fatalf("FLT-006 Lookup(%q) = (%s, %v), want (%s, false)", in, f.Code, ok, UnknownCode)
		}
	}
}

func TestFLT012_TargetPhrase(t *testing.T) {
	cases := map[string]string{
		"cloud": "online backup (Google Cloud)",
		"nas":   "office NAS backup",
		"":      "backup",
		"CLOUD": "backup",
	}
	for in, want := range cases {
		if got := TargetPhrase(in); got != want {
			t.Errorf("FLT-012 TargetPhrase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFLT013_FormatBytes(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1048575, "1024.0 KiB"},
		{5 * 1024 * 1024 * 1024, "5.0 GiB"},
		{1024*1024*1024*1024 + 1, "1.0 TiB"},
	}
	for _, tc := range cases {
		if got := FormatBytes(tc.n); got != tc.want {
			t.Errorf("FLT-013 FormatBytes(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestFLT014_FormatCount(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1,000"},
		{1234567, "1,234,567"},
		{-5, "-5"},
	}
	for _, tc := range cases {
		if got := FormatCount(tc.n); got != tc.want {
			t.Errorf("FLT-014 FormatCount(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestFLT015_FormatDateAndDateTime(t *testing.T) {
	utc := time.Date(2027, 4, 30, 20, 0, 0, 0, time.UTC) // 2027-05-01 01:30 IST
	if got := FormatDate(utc); got != "1 May 2027" {
		t.Errorf("FLT-015 FormatDate = %q, want %q", got, "1 May 2027")
	}
	if got := FormatDateTime(utc); got != "1 May 2027 01:30" {
		t.Errorf("FLT-015 FormatDateTime = %q, want %q", got, "1 May 2027 01:30")
	}
}

func TestFLT017_WhoWords(t *testing.T) {
	r := Render(CodeSRC01, nil) // Who: you, support
	if len(r.Who) != 2 || r.Who[0] != "You" || r.Who[1] != "Support (AAM)" {
		t.Fatalf("FLT-017 SRC-01 Who = %v", r.Who)
	}
	r2 := Render(CodeSRC02, nil) // Who: support, it
	if len(r2.Who) != 2 || r2.Who[0] != "Support (AAM)" || r2.Who[1] != "Your IT person" {
		t.Fatalf("FLT-017 SRC-02 Who = %v", r2.Who)
	}
	r3 := Render(CodeRUN07, nil) // Who: nobody
	if len(r3.Who) != 1 || r3.Who[0] != "Nobody: it fixes itself" {
		t.Fatalf("FLT-017 RUN-07 Who = %v", r3.Who)
	}
}

func TestFLT018_AllSortedAndCopy(t *testing.T) {
	a := All()
	for i := 1; i < len(a); i++ {
		if a[i-1].Code >= a[i].Code {
			t.Fatalf("FLT-018 All() not sorted at %d: %s >= %s", i, a[i-1].Code, a[i].Code)
		}
	}
	origTitle := a[0].Title
	a[0].Title = "MUTATED"
	a[0].Steps[0] = "MUTATED"
	b := All()
	if b[0].Title != origTitle || b[0].Steps[0] == "MUTATED" {
		t.Fatalf("FLT-018 mutating All() affected catalogue")
	}
}

func TestFLT020_RetryableAndFatalTransport(t *testing.T) {
	fatalSet := map[string]bool{
		CodeCLD03: true, CodeCLD04: true, CodeCLD05: true, CodeCLD06: true, CodeCLD07: true,
		CodeNAS03: true, CodeDST11: true,
	}
	for _, f := range All() {
		if got := Retryable(f.Code); got != (f.Retry == "yes") {
			t.Errorf("FLT-020 Retryable(%s) = %v, Retry=%q", f.Code, got, f.Retry)
		}
		if got := FatalTransport(f.Code); got != fatalSet[f.Code] {
			t.Errorf("FLT-020 FatalTransport(%s) = %v, want %v", f.Code, got, fatalSet[f.Code])
		}
	}
	if Retryable("UNKNOWN") || FatalTransport("UNKNOWN") {
		t.Fatalf("FLT-020 unknown code returned true")
	}
	if !Retryable(CodeCLD01) || Retryable(CodeCLD03) || Retryable("AAM-DEL-02") {
		t.Fatalf("FLT-020 specific Retryable checks failed")
	}
}

func TestFLT021_CodeConstantsMatchCatalogue(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "codes.go", nil, 0)
	if err != nil {
		t.Fatalf("FLT-021 parse codes.go: %v", err)
	}
	consts := make(map[string]bool)
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, "Code") {
					continue
				}
				bl, ok := vs.Values[i].(*ast.BasicLit)
				if !ok {
					continue
				}
				val := strings.Trim(bl.Value, `"`)
				consts[val] = true
			}
		}
	}
	all := All()
	if len(consts) != len(all) {
		t.Fatalf("FLT-021 consts=%d, All()=%d", len(consts), len(all))
	}
	for _, f := range all {
		if !consts[f.Code] {
			t.Errorf("FLT-021 missing constant for %s", f.Code)
		}
	}
}

func TestRenderTargetList(t *testing.T) {
	r := Render(CodeSYS03, map[string]string{"target": "cloud,nas", "last_good": "their scheduled times"})
	if len(r.Missing) != 0 {
		t.Fatalf("missing = %v", r.Missing)
	}
	if !strings.Contains(r.What, "online backup (Google Cloud) and office NAS backup") {
		t.Fatalf("what = %q", r.What)
	}
	// An unknown name anywhere in the list falls back to the plain word, as a single unknown target does.
	r = Render(CodeSYS03, map[string]string{"target": "cloud,tape", "last_good": "x"})
	if strings.Contains(r.What, "Google Cloud") || len(r.Missing) != 1 || r.Missing[0] != "target" {
		t.Fatalf("bad list: what = %q missing = %v", r.What, r.Missing)
	}
}

func TestWatchdogTexts(t *testing.T) {
	r := Render(CodeSYS15, nil)
	if len(r.Missing) != 0 || strings.Contains(r.What+r.Risk, "{") {
		t.Fatalf("SYS-15 render: %+v", r)
	}
	f, _ := Lookup(CodeSVC03)
	if strings.Contains(f.Title+f.What, "per hour") || strings.Contains(f.Title+f.What, "one hour") || !strings.Contains(f.What, "24 hours") {
		t.Fatalf("SVC-03 still describes the old rule: %q / %q", f.Title, f.What)
	}
}

// The clock texts describe the pause (P29, P55, P72): backups are paused, start again by themselves, and no step
// asks for Run now. CLK-03 without variables reads the skew fallback.
func TestClockTextsSayPaused(t *testing.T) {
	for _, code := range []string{CodeCLK02, CodeCLK03} {
		r := Render(code, nil)
		all := r.Title + " " + r.What + " " + r.Risk + " " + strings.Join(r.Steps, " ")
		for _, want := range []string{"paused", "by themselves", "safe"} {
			if !strings.Contains(all, want) {
				t.Errorf("%s text lacks %q: %s", code, want, all)
			}
		}
		for _, bad := range []string{"Run now", "ran normally", "did not start"} {
			if strings.Contains(all, bad) {
				t.Errorf("%s text still says %q: %s", code, bad, all)
			}
		}
	}
	if r := Render(CodeCLK03, nil); !strings.Contains(r.What, "is not right") {
		t.Errorf("CLK-03 What = %q, want the skew fallback", r.What)
	}
}

// P212: the large-deletion subject names the destination, whether the caller passes the name or the phrase.
func TestDeletionTitleNamesDestination(t *testing.T) {
	for _, c := range []struct{ target, want string }{
		{"nas", "Many files were deleted from the backup (NAS)"},
		{"cloud", "Many files were deleted from the backup (cloud)"},
		{TargetPhrase("nas"), "Many files were deleted from the backup (NAS)"},
		{TargetPhrase("cloud"), "Many files were deleted from the backup (cloud)"},
		{"", "Many files were deleted from the backup"},
	} {
		if got := Render(CodeDEL01, map[string]string{"target": c.target}).Title; got != c.want {
			t.Errorf("target %q: title %q, want %q", c.target, got, c.want)
		}
	}
	if got := Render(CodeDEL01, map[string]string{"target": TargetPhrase("nas"), "fy": "FY26-27"}).What; !strings.Contains(got, "office NAS backup of FY26-27") {
		t.Errorf("body lost the destination: %q", got)
	}
}

// P212: no mail text says "tonight": a mail can arrive the next morning after a mail outage.
func TestNoTonightInMailText(t *testing.T) {
	for _, f := range catalog {
		all := f.Title + " " + f.What + " " + f.Risk + " " + strings.Join(f.Steps, " ")
		if strings.Contains(strings.ToLower(all), "tonight") {
			t.Errorf("%s says tonight: %s", f.Code, all)
		}
	}
}
