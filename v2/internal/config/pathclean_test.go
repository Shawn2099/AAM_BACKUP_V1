package config

import (
	"strings"
	"testing"
)

func TestCleanSourcePath(t *testing.T) {
	cases := []struct{ in, want string }{
		{`D:\Data`, `D:\Data`},
		{`d:\data`, `d:\data`}, // letter case stays
		{`D:\`, `D:\`},
		{`D:`, `D:\`},
		{`D:/`, `D:\`},
		{`D:\Data\`, `D:\Data`},
		{`D:\Data\\`, `D:\Data`},
		{`D:/Data/Tally/`, `D:\Data\Tally`},
		{`D:\\Data`, `D:\\Data`}, // valid as it is: unchanged
		{`D://Data//Tally`, `D:\Data\Tally`},
		{`"D:\Data"`, `D:\Data`},
		{`  "D:\Data\"  `, `D:\Data`},
		{`" D:\My Data "`, `D:\My Data`},
		{`D:\My Data\`, `D:\My Data`},
		// Not guessed: Validate refuses these.
		{`D:Data`, `D:Data`},
		{`\\nas\share`, `\\nas\share`},
		{`Data`, `Data`},
		{`D:\a\..\b\`, `D:\a\..\b`},
		{``, ``},
	}
	for _, c := range cases {
		if got := CleanSourcePath(c.in); got != c.want {
			t.Errorf("CleanSourcePath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanNASPath(t *testing.T) {
	cases := []struct{ in, want string }{
		{`\\nas\backups`, `\\nas\backups`},
		{`\\NAS\Backups\AAM`, `\\NAS\Backups\AAM`},
		{`\\nas\backups\`, `\\nas\backups`},
		{`//nas/backups/`, `\\nas\backups`},
		{`\nas\backups`, `\\nas\backups`},
		{`nas\backups`, `\\nas\backups`},
		{`\\\nas\\backups\\aam\`, `\\nas\backups\aam`},
		{`"\\nas\backups"`, `\\nas\backups`},
		{` \\192.168.1.20\backup\AAM\ `, `\\192.168.1.20\backup\AAM`},
		{`\\nas\my backups\`, `\\nas\my backups`},
		{``, ``},
		{`""`, ``},
		// Not guessed: Validate refuses these.
		{`E:\backup`, `E:\backup`},
		{`\\nas`, `\\nas`},
		{`\\nas\..\x`, `\\nas\..\x`},
	}
	for _, c := range cases {
		if got := CleanNASPath(c.in); got != c.want {
			t.Errorf("CleanNASPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanCloudPrefix(t *testing.T) {
	cases := []struct{ in, want string }{
		{``, ``},
		{`backups/client1`, `backups/client1`},
		{`a//b`, `a//b`}, // valid as it is: a different folder from a/b, so unchanged
		{`/backups/client1/`, `backups/client1`},
		{`backups\client1`, `backups/client1`},
		{`\backups\client1\`, `backups/client1`},
		{` client1/ `, `client1`},
		{`/`, ``},
	}
	for _, c := range cases {
		if got := CleanCloudPrefix(c.in); got != c.want {
			t.Errorf("CleanCloudPrefix(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanFilePath(t *testing.T) {
	if got := CleanFilePath(` "C:\Keys\aam key.json" `); got != `C:\Keys\aam key.json` {
		t.Errorf("CleanFilePath = %q", got)
	}
}

// TestCleanKeepsValidAndIsStable: a value that Validate accepts is never changed, and cleaning twice gives the
// same value as cleaning once. A changed valid value would show a change on every Settings save.
func TestCleanKeepsValidAndIsStable(t *testing.T) {
	inputs := []string{
		``, ` `, `"`, `""`, `D:`, `d:`, `D:\`, `D:/`, `D:\Data`, `D:\Data\`, `D:\\Data`, `D:/a//b/`, `"D:\x"`, `D:x`,
		`\\nas\b`, `\\nas\b\`, `//nas/b`, `\nas\b`, `nas\b`, `\\\a\\b\\c\`, `E:\b`, `\\a`, `\\`, `\`, `/`, `//`,
		`a/b`, `a//b`, `/a/`, `a\b`, `\a\b\`, `a/../b`, "D:\\a\tb", `"\\nas\b\"`, `\\nas\..\b`,
	}
	type fn struct {
		name  string
		clean func(string) string
		valid func(string) bool
	}
	for _, f := range []fn{
		{"source", CleanSourcePath, validSourcePath},
		{"nas", CleanNASPath, func(s string) bool { return s == "" || validUNC(s) }},
		{"prefix", CleanCloudPrefix, validPrefix},
	} {
		for _, in := range inputs {
			once := f.clean(in)
			if twice := f.clean(once); twice != once {
				t.Errorf("%s: clean(%q) = %q, clean again = %q", f.name, in, once, twice)
			}
			// Spaces around a value are always removed (the Settings page did that before P314 too).
			if f.valid(in) && in == strings.TrimSpace(in) && once != in {
				t.Errorf("%s: valid %q was changed to %q", f.name, in, once)
			}
		}
	}
}
