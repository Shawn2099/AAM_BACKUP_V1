package guard

import "testing"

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
	}
	for _, c := range cases {
		if got := UnsupportedName(c.path); got != c.want {
			t.Errorf("UnsupportedName(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

// Sample lines from a real rclone v1.76.0 run on Windows (the msg and object fields of the JSON log; the source
// path in the message shortened). Same messages as experiment E4 (docs/experiments/raw/flags/e4.txt).
func TestUnsupportedNameError(t *testing.T) {
	const openFail = `Failed to copy: failed to open source object: GetFileAttributesEx \\?\C:\src\trailing dot．: The system cannot find the file specified.`
	const openFailSp = `Failed to copy: failed to open source object: GetFileAttributesEx \\?\C:\src\trailing space.txt␠: The system cannot find the file specified.`
	const dirFail = "error reading source directory: directory not found"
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
	}
	for _, c := range cases {
		if got := UnsupportedNameError(c.level, c.msg, c.object); got != c.want {
			t.Errorf("%s: UnsupportedNameError = %v, want %v", c.name, got, c.want)
		}
	}
}
