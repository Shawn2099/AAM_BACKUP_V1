package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// ErrNoBrowser is the message when neither Chrome nor Edge is found.
var ErrNoBrowser = errors.New("AAM Cloud Setup needs Google Chrome or Microsoft Edge, and none was found. It does not use another browser: the sign-in must be in a private window, so that the client is signed out of this PC after.")

// Browser opens pages in ONE private window: Chrome Incognito first, then
// Edge InPrivate. The first page opens the window; later pages open as tabs
// of the same window. The client's login stays out of the PC and closing the
// window signs the client out. Internet Explorer is never used.
type Browser struct {
	Path, Flag string
	started    bool
	run        func(path string, args ...string) error
}

type browserSpec struct{ dir, exe, flag string }

var browserSpecs = []browserSpec{
	{`Google\Chrome\Application`, "chrome.exe", "--incognito"},
	{`Microsoft\Edge\Application`, "msedge.exe", "--inprivate"},
}

// findBrowser looks for Chrome, then Edge, in the usual folders.
func findBrowser(getenv func(string) string, exists func(string) bool) (path, flag string, ok bool) {
	for _, b := range browserSpecs {
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			d := getenv(env)
			if d == "" {
				continue
			}
			p := filepath.Join(d, b.dir, b.exe)
			if exists(p) {
				return p, b.flag, true
			}
		}
	}
	return "", "", false
}

// FindBrowser returns the private-window browser, or ErrNoBrowser.
func FindBrowser() (*Browser, error) {
	if runtime.GOOS != "windows" {
		return nil, ErrNoBrowser
	}
	p, f, ok := findBrowser(os.Getenv, func(p string) bool { _, err := os.Stat(p); return err == nil })
	if !ok {
		return nil, ErrNoBrowser
	}
	return &Browser{Path: p, Flag: f, run: func(path string, a ...string) error { return exec.Command(path, a...).Start() }}, nil
}

// Open shows the page in the private window.
func (b *Browser) Open(url string) error {
	args := []string{b.Flag}
	if !b.started {
		args = append(args, "--new-window")
	}
	args = append(args, url)
	if err := b.run(b.Path, args...); err != nil {
		return err
	}
	b.started = true
	return nil
}
