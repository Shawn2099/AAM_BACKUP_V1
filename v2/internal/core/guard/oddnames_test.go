package guard

import (
	"strings"
	"testing"
)

func TestUnsupportedName(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"trailing dot.", true},
		{"trailing space.txt ", true},
		{"dir dot.", true},
		{"dir space ", true},
		{"a/dir dot./in.txt", true},
		{"a/dir space /in.txt", true},
		{"plain.txt", false},
		{"a/b/c.txt", false},
		{".hidden", false},
		{"a/./b", false},
		{"a/../b", false},
		{"", false},
		{"ends/", false},
		{"caf\u00e9.txt", false},
		{"cafe\u0301.txt", false},
		{"name\u3002", false}, // ideographic full stop is a different character
		{"tab\t", false},
		// #61: a lone surrogate, as rclone logs it (three U+FFFD, the object field of the real log).
		{"a\uFFFD\uFFFD\uFFFDb.txt", true},
		{"d\uFFFD\uFFFD\uFFFDr", true},
		{"Clients/d\uFFFD\uFFFD\uFFFDr/in.txt", true},
		{"one \uFFFD replacement.txt", false}, // a legal character
		{"emoji \U0001F600.txt", false},       // a surrogate pair is a normal character
		// #62: rclone reads a device name at the source; only the NAS rename refusal makes it a bad name.
		{"NUL", false},
		{"Aux/Ledger.mdb", false},
	}
	for _, c := range cases {
		if got := UnsupportedName(c.path); got != c.want {
			t.Errorf("UnsupportedName(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

// #62: a bare reserved device name, any case; with an extension or another suffix it is a normal name.
func TestReservedDeviceName(t *testing.T) {
	for _, n := range []string{"NUL", "nul", "CON", "con", "Prn", "aux", "AUX", "COM1", "com9", "LPT1", "lpt9"} {
		if !ReservedDeviceName(n) {
			t.Errorf("ReservedDeviceName(%q) = false, want true", n)
		}
	}
	for _, n := range []string{"CON.txt", "aux.doc", "COM1.log", "NUL2", "COM0", "COM10", "LPT", "nullable", "a/NUL", "NUL ", "", "CONIN"} {
		if ReservedDeviceName(n) {
			t.Errorf("ReservedDeviceName(%q) = true, want false", n)
		}
	}
}

// Sample lines from a real rclone v1.76.0 run on Windows (the msg and object fields of the JSON log; the source
// path in the message shortened). Same messages as experiment E4 (docs/experiments/raw/flags/e4.txt).
func TestUnsupportedNameError(t *testing.T) {
	const openFail = `Failed to copy: failed to open source object: GetFileAttributesEx \\?\C:\src\trailing dot．: The system cannot find the file specified.`
	const openFailSp = `Failed to copy: failed to open source object: GetFileAttributesEx \\?\C:\src\trailing space.txt␠: The system cannot find the file specified.`
	const dirFail = "error reading source directory: directory not found"
	const surrogateFile = `Failed to copy: failed to open source object: GetFileAttributesEx \\?\E:\aam_lab\l1\src\a‛ED‛A0‛80b.txt: The system cannot find the file specified.`
	cases := []struct {
		name               string
		level, msg, object string
		want               bool
	}{
		{"file trailing dot", "error", openFail, "trailing dot.", true},
		{"file trailing space", "error", openFailSp, "trailing space.txt ", true},
		{"folder trailing space", "error", dirFail, "dir space ", true},
		{"folder trailing dot", "error", dirFail, "dir dot.", true},
		{"nested folder", "error", dirFail, "a/dir dot.", true},
		{"other language error text", "error", "Failed to copy: failed to open source object: Das System kann die Datei nicht finden.", "x.", true},
		{"locked file, normal name", "error", "Failed to copy: failed to open source object: The process cannot access the file", "Tally.mdb", false},
		{"normal folder not found", "error", dirFail, "dir", false},
		{"no object", "error", openFail, "", false},
		{"not an error line", "info", openFail, "trailing dot.", false},
		{"source root error", "error", "error reading source root directory: directory not found", "x.", false},
		{"destination trouble", "error", "Couldn't move: rename failed", "trailing dot.", false},
		{"generic line", "error", "not deleting files as there were IO errors", "Local file system at //?/C:/dst", false},
		{"read error", "error", `Failed to copy: read \\?\C:\src\x.: I/O error`, "x.", false},
		// #61: the real lines of a lone surrogate (rclone v1.76.0, testdata/real/l1_bad_names_nas.jsonl in rclone).
		{"lone surrogate file", "error", surrogateFile, "a\uFFFD\uFFFD\uFFFDb.txt", true},
		{"lone surrogate folder", "error", dirFail, "d\uFFFD\uFFFD\uFFFDr", true},
		{"locked file with one U+FFFD", "error", "Failed to copy: failed to open source object: The process cannot access the file", "one \uFFFD.mdb", false},
		// #62: a device name on a source-read line is not a bad name (a locked file in a folder named Aux is still
		// probed as locked); the NAS line is rclone.deviceNameRename's.
		{"device name source line", "error", openFail, "NUL", false},
		{"locked file under a device-named folder", "error", "Failed to copy: failed to open source object: The process cannot access the file", "Aux/Ledger.mdb", false},
		{"device name with extension", "error", openFail, "CON.txt", false},
		{"NAS rename refusal is not a source line", "error", `partial file rename failed: CreateFile \\?\UNC\nas\aam_nas\l1\dst\NUL: Access is denied.`, "NUL.e5d9092a.aampartial", false},
	}
	for _, c := range cases {
		if got := UnsupportedNameError(c.level, c.msg, c.object); got != c.want {
			t.Errorf("%s: UnsupportedNameError = %v, want %v", c.name, got, c.want)
		}
	}
}

// #97: the weekly check's view of one source name (os.ReadDir form): what the nightly pass skips on that destination.
func TestSkippedSourceName(t *testing.T) {
	const sur = "\xed\xa0\x80" // a lone U+D800 as os.ReadDir returns it (WTF-8)
	cases := []struct {
		name         string
		folder, nas  bool
		want         bool
		wantLoggedAs string
	}{
		{"a" + sur + "b.txt", false, false, true, "a���b.txt"},
		{"d" + sur + "r", true, true, true, "d���r"},
		{"two" + sur + sur, false, false, true, "two" + strings.Repeat("�", 6)},
		{"one �.txt", false, true, false, "one �.txt"}, // a legal character
		// A valid name that holds three U+FFFD characters is copied by the nightly pass (rclone v1.76.0 opens it), so
		// the weekly check must compare it: only a raw name that is not valid UTF-8 is a lone surrogate.
		{"x���y.txt", false, false, false, "x���y.txt"},
		{"x���y.txt", false, true, false, "x���y.txt"},
		{"d���r", true, true, false, "d���r"},
		{"���", false, false, false, "���"},
		{"x���.", false, false, true, "x���."}, // still a final dot
		{"trailing dot.", false, false, true, "trailing dot."},
		{"dir space ", true, false, true, "dir space "},
		{"NUL", false, true, true, "NUL"},
		{"nul", false, true, true, "nul"},
		{"COM1", false, true, true, "COM1"},
		{"NUL", false, false, false, "NUL"}, // the cloud takes it
		{"Aux", true, true, false, "Aux"},   // a folder named so copies
		{"CON.txt", false, true, false, "CON.txt"},
		{"plain.txt", false, true, false, "plain.txt"},
	}
	for _, c := range cases {
		if got := SkippedSourceName(c.name, c.folder, c.nas); got != c.want {
			t.Errorf("SkippedSourceName(%q, folder %v, nas %v) = %v, want %v", c.name, c.folder, c.nas, got, c.want)
		}
		if got := LoggedName(c.name); got != c.wantLoggedAs {
			t.Errorf("LoggedName(%q) = %q, want %q", c.name, got, c.wantLoggedAs)
		}
	}
}

// P273: the weekly check keeps a device-named file excluded only when the newest nightly pass reported it skipped.
func TestKeepWeeklyExclude(t *testing.T) {
	reported := []string{"WeirdNames/NUL", "Clients/a���b.txt"}
	cases := []struct {
		path     string
		folder   bool
		reported []string
		want     bool
	}{
		{"WeirdNames/NUL", false, reported, true},
		{"weirdnames/nul", false, reported, true},  // Windows names: letter case ignored
		{"WeirdNames/CON", false, reported, false}, // the share took it: copied, so compared
		{"NUL", false, reported, false},            // another path with the same name
		{"WeirdNames/NUL", false, nil, false},      // no record: compared (a difference, never a false green)
		{"WeirdNames/NUL", false, []string{}, false},
		{"trailing dot.", false, nil, true},
		{"dir space ", true, nil, true},
		{"d���r", true, nil, true},
		{"Aux", true, nil, true}, // a folder is never listed for a device name; kept as listed
	}
	for _, c := range cases {
		if got := KeepWeeklyExclude(c.path, c.folder, c.reported); got != c.want {
			t.Errorf("KeepWeeklyExclude(%q, folder %v, %q) = %v, want %v", c.path, c.folder, c.reported, got, c.want)
		}
	}
}
