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
	{"AAM-SRC-03", "The source folder is empty but the backup has files", KindAction, false, "blocked"},
	{"AAM-SRC-04", "Financial-year folder could not be created", KindAction, false, "run_failed"},
	{"AAM-SRC-05", "The source drive is different", KindAction, true, "serial"},
	// Target (8)
	{"AAM-DST-07", "The destination is the main server", KindAction, false, "blocked"},
	{"AAM-DST-08", "The destination is a different disk or cloud storage", KindAction, false, "blocked"},
	{"AAM-DST-09", "New empty destination", KindAction, false, "blocked"},
	{"AAM-DST-10", "The destination has files but no backup marker", KindAction, false, "blocked"},
	{"AAM-DST-11", "NAS is full", KindAction, false, "run_failed"},
	{"AAM-DST-12", "The destination cannot be checked", KindAction, false, "run_failed"},
	{"AAM-DST-13", "AAM Backup cannot read the backup marker file", KindAction, false, "run_failed"},
	{"AAM-DST-14", "The destination is turned off and has open problems", KindWarning, false, ""},
	{"AAM-DST-15", "The source layout is different", KindAction, false, "blocked"},
	// NAS (7)
	{"AAM-NAS-01", "NAS not reachable", KindAction, false, "run_failed"},
	{"AAM-NAS-02", "The NAS did not start", KindAction, false, "run_failed"},
	{"AAM-NAS-03", "The NAS did not accept the login", KindAction, false, "run_failed"},
	{"AAM-NAS-04", "NAS connection conflict (error 1219)", KindAction, false, "run_failed"},
	{"AAM-NAS-05", "AAM Backup cannot measure the free space on the NAS", KindAction, false, "run_failed"},
	{"AAM-NAS-06", "The NAS did not confirm that it turned off", KindWarning, false, "shutdown"},
	{"AAM-NAS-07", "Network error on the NAS", KindAction, false, "run_failed"},
	// Cloud (7)
	{"AAM-CLD-01", "Cannot reach Google Cloud", KindAction, false, "run_failed"},
	{"AAM-CLD-02", "A firewall or antivirus blocks the secure connection to Google", KindAction, false, "run_failed"},
	{"AAM-CLD-03", "Google Cloud did not accept the login", KindAction, false, "run_failed"},
	{"AAM-CLD-04", "Cloud key missing or invalid", KindAction, false, "run_failed"},
	{"AAM-CLD-05", "AAM Backup is not allowed to write in the cloud storage", KindAction, false, "run_failed"},
	{"AAM-CLD-06", "Cloud storage not found", KindAction, false, "run_failed"},
	{"AAM-CLD-07", "Google Cloud account or quota problem", KindAction, false, "run_failed"},
	// Deletions (1)
	{"AAM-DEL-01", "Many files were deleted from the backup", KindAction, true, "deletion"},
	// Snapshot (1)
	{"AAM-SNP-01", "Backups run without a snapshot", KindAction, true, "snapshot"},
	// Checks (2)
	{"AAM-CHK-01", "Daily check found differences after the copy", KindAction, false, "run_failed"},
	{"AAM-CHK-02", "The daily check did not run", KindAction, false, "run_failed"},
	// Clock (2)
	{"AAM-CLK-02", "Backups are paused: AAM Backup cannot check the clock of the main server", KindInfo, false, "clock"},
	{"AAM-CLK-03", "Backups are paused: the clock of the main server is wrong", KindAction, true, "clock"}, // critical (P49, P188)
	// FY (5; FY-02 is the removed retired_changed)
	{"AAM-FY-01", "The final backup of the previous financial year did not succeed", KindAction, true, "final"},
	{"AAM-FY-04", "The folder of the previous financial year is empty at its final backup", KindAction, true, "final"},
	{"AAM-FY-03", "AAM Backup could not make the next financial-year folder", KindWarning, false, "system"},
	{"AAM-FY-05", "Financial-year folder missing or renamed", KindAction, true, "yearfolder"},
	{"AAM-FY-06", "Two folders for one financial year", KindAction, true, "yearfolder"},
	// Audit (2)
	{"AAM-AUD-01", "The weekly check found differences", KindAction, false, "audit"},
	{"AAM-AUD-02", "The weekly check did not finish", KindWarning, false, "audit"},
	// Locked (1)
	{"AAM-LCK-01", "AAM Backup did not back up some files for 3 or more nights", KindAction, true, "locked"},
	{"AAM-NAM-01", "Some file or folder names cannot be backed up", KindAction, false, "names"},
	// Runs (7)
	{"AAM-RUN-01", "Backup reached its time limit", KindWarning, false, "run_failed"},
	{"AAM-RUN-02", "Some files could not be copied", KindWarning, false, "run_failed"},
	{"AAM-RUN-03", "AAM Backup skipped a financial year because of the time limit", KindWarning, false, "run_failed"},
	{"AAM-RUN-04", "The backup stopped before the end", KindAction, false, "run_failed"},
	{"AAM-RUN-05", "The backup stopped before the end two times. AAM Backup did not start it again", KindAction, true, "crash_loop"},
	{"AAM-RUN-06", "Scheduled backup did not run", KindWarning, false, "run_failed"},
	{"AAM-RUN-07", "The first full backup is complete", KindInfo, false, ""},
	// System (6)
	{"AAM-SYS-03", "Backup overdue", KindAction, true, "stale"}, // P226 a: critical (was false)
	{"AAM-SYS-05", "The disk of the main server is almost full", KindAction, false, "run_failed"},
	{"AAM-SYS-10", "AAM Backup restored its records from an earlier copy", KindWarning, false, ""},
	{"AAM-SYS-11", "The AAM Backup records are damaged and AAM Backup could not restore them", KindAction, true, "system"},
	{"AAM-SYS-12", "The settings file is not valid: backups stopped", KindAction, true, "system"},
	{"AAM-SYS-13", "AAM Backup had an unexpected error", KindAction, false, "run_failed"},
	{"AAM-SYS-14", "AAM Backup cannot read the stored passwords", KindAction, false, "run_failed"},
	{"AAM-SYS-15", "Watchdog cannot save its notes: no automatic restarts", KindAction, false, "service"},
	// Service (4)
	{"AAM-SVC-01", "AAM Backup stopped and could not be started again", KindAction, true, "service"},
	{"AAM-SVC-02", "AAM Backup did not stop correctly and the watchdog ended it by force", KindWarning, false, "service"},
	{"AAM-SVC-03", "Automatic restart paused (AAM Backup already restarted in the last 24 hours)", KindAction, true, "service"},
	{"AAM-SVC-04", "AAM Backup stopped responding and the watchdog restarted it", KindWarning, false, "service"},
	// Dashboard (1)
	{"AAM-WEB-01", "The dashboard cannot start: its port is in use", KindAction, false, "service"},
	// Tool (4)
	{"AAM-TOOL-01", "The copy tool has a wrong version", KindAction, false, "run_failed"},
	{"AAM-TOOL-02", "The copy tool made no progress and AAM Backup stopped it", KindAction, false, "run_failed"},
	{"AAM-TOOL-03", "The copy tool is missing or cannot start", KindAction, false, "run_failed"},
	{"AAM-TOOL-04", "AAM Backup cannot trust the result of the copy tool", KindAction, false, "run_failed"},
	// Mail and reports (3)
	{"AAM-MAIL-01", "The email server did not accept the user name or password", KindNone, false, "mail"},
	{"AAM-MAIL-02", "AAM Backup could not send an email", KindNone, false, "mail"},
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
		"cloud": "cloud backup",
		"nas":   "NAS backup",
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
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1048575, "1024.0 KB"},
		{5 * 1024 * 1024 * 1024, "5.0 GB"},
		{1024*1024*1024*1024 + 1, "1.0 TB"},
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
	if len(r.Who) != 2 || r.Who[0] != "You" || r.Who[1] != "Support (AAM Backup)" {
		t.Fatalf("FLT-017 SRC-01 Who = %v", r.Who)
	}
	r2 := Render(CodeSRC02, nil) // Who: support, it
	if len(r2.Who) != 2 || r2.Who[0] != "Support (AAM Backup)" || r2.Who[1] != "Your IT person" {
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
	if !strings.Contains(r.What, "cloud backup and NAS backup") {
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
	if got := Render(CodeDEL01, map[string]string{"target": TargetPhrase("nas"), "fy": "FY26-27"}).What; !strings.Contains(got, "NAS backup of FY26-27") {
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

// Without the NAS address the " ({nas_host})" bracket is left out; with it the bracket is filled.
func TestRenderNASHostBracket(t *testing.T) {
	r := Render(CodeNAS02, map[string]string{})
	if strings.Contains(r.What, "(the NAS)") || !strings.Contains(r.What, "turn on the NAS with Wake-on-LAN. The NAS did not start") {
		t.Errorf("What without nas_host = %q, want no bracket", r.What)
	}
	r = Render(CodeNAS02, map[string]string{"nas_host": "backupbox"})
	if !strings.Contains(r.What, "turn on the NAS (backupbox) with Wake-on-LAN.") {
		t.Errorf("What with nas_host = %q, want the address in brackets", r.What)
	}
}
