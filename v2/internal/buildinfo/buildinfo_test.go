package buildinfo_test

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
)

// TestPTH012_ISTEmbeddedTzdata verifies IST() loads from embedded time/tzdata
// even when ZONEINFO points at an empty directory.
func TestPTH012_ISTEmbeddedTzdata(t *testing.T) {
	t.Setenv("ZONEINFO", t.TempDir())

	loc := buildinfo.IST()
	if loc == nil {
		t.Fatal("IST() returned nil")
	}
	if loc.String() != "Asia/Kolkata" {
		t.Fatalf("IST().String() = %q, want %q", loc.String(), "Asia/Kolkata")
	}

	const wantOffset = 5*3600 + 30*60
	for _, yr := range []int{2000, 2100} {
		d := time.Date(yr, time.January, 1, 0, 0, 0, 0, loc)
		_, offset := d.Zone()
		if offset != wantOffset {
			t.Fatalf("year %d offset = %d, want %d", yr, offset, wantOffset)
		}
	}
}

// TestPTH013_TSAndParseTS verifies second-precision IST formatting and parsing.
func TestPTH013_TSAndParseTS(t *testing.T) {
	inUTC := time.Date(2026, time.November, 27, 12, 30, 0, 987654321, time.UTC)
	got := buildinfo.TS(inUTC)
	want := "2026-11-27T18:00:00+05:30"
	if got != want {
		t.Fatalf("TS(%v) = %q, want %q", inUTC, got, want)
	}

	parsed, err := buildinfo.ParseTS(want)
	if err != nil {
		t.Fatalf("ParseTS(%q) unexpected error: %v", want, err)
	}
	if !parsed.Equal(inUTC.Truncate(time.Second)) {
		t.Fatalf("ParseTS(%q) = %v, want %v", want, parsed, inUTC.Truncate(time.Second))
	}
	if parsed.Location().String() != "Asia/Kolkata" {
		t.Fatalf("ParseTS location = %q, want Asia/Kolkata", parsed.Location().String())
	}

	if _, err := buildinfo.ParseTS("2026-11-27 18:00"); err == nil {
		t.Fatal("ParseTS(\"2026-11-27 18:00\") succeeded, want error")
	}
}

// TestPTH014_StringDefaults verifies String() output with default ldflags values.
func TestPTH014_StringDefaults(t *testing.T) {
	got := buildinfo.String()
	want := "aam 0.0.0-dev (commit unknown, built )"
	if got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

// TestPTH015_LdflagsBuild verifies -ldflags -X overrides Version in the built binary.
func TestPTH015_LdflagsBuild(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go toolchain on PATH")
	}
	exeName := "aam"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	outExe := filepath.Join(t.TempDir(), exeName)
	modRoot := filepath.Join("..", "..")

	buildCmd := exec.Command("go", "build", "-ldflags", "-X aam/internal/buildinfo.Version=9.9.9", "-o", outExe, "./cmd/aam")
	buildCmd.Dir = modRoot
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}

	runCmd := exec.Command(outExe, "version")
	out, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s version failed: %v\n%s", outExe, err, out)
	}
	if !strings.Contains(string(out), "9.9.9") {
		t.Fatalf("version output = %q, want it to contain 9.9.9", string(out))
	}
}
