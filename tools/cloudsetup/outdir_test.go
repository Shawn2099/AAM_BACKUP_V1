package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProbeOutputDirDeletesProbe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "sub")
	var seen string
	w := func(p string, d []byte) error { seen = p; return os.WriteFile(p, d, 0o600) }
	if err := ProbeOutputDir(dir, w); err != nil {
		t.Fatal(err)
	}
	if seen == "" || filepath.Dir(seen) != dir {
		t.Errorf("probe path %q", seen)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("probe file left: %v", left)
	}
}

func TestProbeOutputDirFailureReasons(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"icacls: could not limit the file to your Windows user: exit status 1": "FAT or exFAT",
		"open x: Access is denied.": "read-only",
	}
	for msg, want := range cases {
		err := ProbeOutputDir(dir, func(string, []byte) error { return errors.New(msg) })
		if err == nil {
			t.Fatal("no error")
		}
		if e := OutputFolderError(dir, err); !strings.Contains(e.Error(), want) {
			t.Errorf("%q: %v", msg, e)
		}
	}
}

func TestCheckOutputFolderAsksForAnotherFolder(t *testing.T) {
	bad, good := filepath.Join(t.TempDir(), "bad"), filepath.Join(t.TempDir(), "good")
	var tried []string
	w := func(p string, d []byte) error {
		tried = append(tried, filepath.Dir(p))
		if filepath.Dir(p) == bad {
			return errors.New("could not limit the file to your Windows user")
		}
		return os.WriteFile(p, d, 0o600)
	}
	var out bytes.Buffer
	pr := NewPrompter(strings.NewReader("\n"), &out) // Enter takes the default (the fallback)
	got, err := CheckOutputFolder(pr, bad, good, w)
	if err != nil || got != good {
		t.Fatalf("got %q err %v\n%s", got, err, out.String())
	}
	if !strings.Contains(out.String(), "cannot hold the key file") || !strings.Contains(out.String(), "FAT or exFAT") {
		t.Errorf("no reason shown:\n%s", out.String())
	}
	if len(tried) != 2 || tried[0] != bad || tried[1] != good {
		t.Errorf("tried %v", tried)
	}
}

func TestCheckOutputFolderWithYesFailsAtOnce(t *testing.T) {
	var out bytes.Buffer
	pr := NewPrompter(strings.NewReader(""), &out)
	pr.Yes = true
	_, err := CheckOutputFolder(pr, t.TempDir(), "x", func(string, []byte) error { return errors.New("access is denied") })
	if err == nil {
		t.Fatal("expected an error with -yes")
	}
}

func TestKeyDeletedAgainWhenFileCannotBeSaved(t *testing.T) {
	h := newHarness()
	h.r.Write = func(string, []byte) error { return errors.New("disk is read-only") }
	res := h.r.Run(context.Background(), testPlan())
	if res.OK {
		t.Fatal("must not be OK")
	}
	if len(h.f.deletedKeys) != 1 || !strings.HasSuffix(h.f.deletedKeys[0], "/kid-1") {
		t.Errorf("key not deleted again: %v", h.f.deletedKeys)
	}
	if !strings.Contains(h.out.String(), "deleted in Google again") {
		t.Errorf("screen does not say it:\n%s", h.out)
	}
	if strings.Contains(h.out.String(), "SECRET-KEY") {
		t.Error("the key was printed")
	}
}

func TestKeyDeleteFailureIsSaid(t *testing.T) {
	h := newHarness()
	h.r.Write = func(string, []byte) error { return errors.New("disk is read-only") }
	h.f.deleteKeyErr = errors.New("no right")
	h.r.Run(context.Background(), testPlan())
	if !strings.Contains(h.out.String(), "could not be deleted again") || !strings.Contains(h.out.String(), "Delete it in the console") {
		t.Errorf("failure of the delete not said:\n%s", h.out)
	}
}
