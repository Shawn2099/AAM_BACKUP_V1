package source

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"unicode/utf16"
)

// winName is a path with one lone surrogate (U+D800) between before and after, as UTF-16 for the Windows API: Go
// strings cannot carry a lone surrogate into os.Mkdir or os.WriteFile.
func winName(before, after string) []uint16 {
	p := utf16.Encode([]rune(`\\?\` + before))
	p = append(p, 0xD800)
	return append(append(p, utf16.Encode([]rune(after))...), 0)
}

// #97: the weekly check skips what the nightly pass skips. A lone surrogate (os.ReadDir gives its WTF-8 bytes) is
// listed in the form rclone logs and filters it, each bad byte as U+FFFD (#61). A file with a bare device name such
// as NUL is listed on a NAS only (#62); a folder named so, and CON.txt, are not bad names. A valid name with three
// U+FFFD is not a bad name (P273).
func TestOddNamesSurrogateAndDeviceNames(t *testing.T) {
	root := t.TempDir()
	long := func(p string) string { return `\\?\` + p }
	dir := winName(filepath.Join(root, "d"), "r")
	if err := syscall.CreateDirectory(&dir[0], nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range [][]uint16{winName(filepath.Join(root, "a"), "b.txt"), winName(filepath.Join(root, "d"), `r\in.txt`)} {
		h, err := syscall.CreateFile(&f[0], syscall.GENERIC_WRITE, 0, nil, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			t.Fatal(err)
		}
		syscall.CloseHandle(h)
	}
	// A valid name holding three U+FFFD characters is not a lone surrogate (P273): the nightly pass copies it, so it is
	// not listed, and a folder named so is entered (its own bad name inside is listed).
	const fffd3 = "���"
	for _, d := range []string{"Aux", "f" + fffd3 + "g"} {
		if err := os.Mkdir(long(filepath.Join(root, d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"one �.txt", "NUL", filepath.Join("Aux", "in.txt"), "CON.txt", "x" + fffd3 + "y.txt",
		filepath.Join("f"+fffd3+"g", "in.")} {
		if err := os.WriteFile(long(filepath.Join(root, f)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const logged = "���"
	for _, c := range []struct {
		nas  bool
		want []OddName
	}{
		{true, []OddName{{"NUL", false}, {"a" + logged + "b.txt", false}, {"d" + logged + "r", true}, {"f" + fffd3 + "g/in.", false}}},
		{false, []OddName{{"a" + logged + "b.txt", false}, {"d" + logged + "r", true}, {"f" + fffd3 + "g/in.", false}}},
	} {
		got, err := OddNames(context.Background(), root, c.nas)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("nas %v: got %+v, want %+v", c.nas, got, c.want)
		}
	}
}
