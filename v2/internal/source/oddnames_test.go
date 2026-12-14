package source

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOddNames(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows names")
	}
	root := t.TempDir()
	long := func(p string) string { return `\\?\` + p }
	for _, d := range []string{"ok", "dir dot.", "dir space ", filepath.Join("ok", "sub ")} {
		if err := os.MkdirAll(long(filepath.Join(root, d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"a.txt", "b.", filepath.Join("ok", "c "), filepath.Join("dir dot.", "in.txt")} {
		if err := os.WriteFile(long(filepath.Join(root, f)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := OddNames(context.Background(), root, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []OddName{{"b.", false}, {"dir dot.", true}, {"dir space ", true}, {"ok/c ", false}, {"ok/sub ", true}}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
}
