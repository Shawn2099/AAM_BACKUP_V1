package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindBrowserChromeFirstThenEdgeThenNone(t *testing.T) {
	env := map[string]string{"ProgramFiles": `C:\PF`, "ProgramFiles(x86)": `C:\PF86`}
	getenv := func(k string) string { return env[k] }
	chrome := filepath.Join(`C:\PF`, `Google\Chrome\Application`, "chrome.exe")
	edge := filepath.Join(`C:\PF86`, `Microsoft\Edge\Application`, "msedge.exe")
	has := map[string]bool{chrome: true, edge: true}
	exists := func(p string) bool { return has[p] }
	if p, f, ok := findBrowser(getenv, exists); !ok || p != chrome || f != "--incognito" {
		t.Errorf("%s %s %v", p, f, ok)
	}
	delete(has, chrome)
	if p, f, ok := findBrowser(getenv, exists); !ok || p != edge || f != "--inprivate" {
		t.Errorf("%s %s %v", p, f, ok)
	}
	delete(has, edge)
	if _, _, ok := findBrowser(getenv, exists); ok {
		t.Error("found a browser that is not there")
	}
	if !strings.Contains(ErrNoBrowser.Error(), "Chrome or Microsoft Edge") || strings.Contains(strings.ToLower(ErrNoBrowser.Error()), "internet explorer") {
		t.Error("message")
	}
}

func TestBrowserOpensOneWindowThenTabs(t *testing.T) {
	var calls [][]string
	b := &Browser{Path: "chrome.exe", Flag: "--incognito", run: func(p string, a ...string) error { calls = append(calls, a); return nil }}
	b.Open("https://a")
	b.Open("https://b")
	if strings.Join(calls[0], " ") != "--incognito --new-window https://a" || strings.Join(calls[1], " ") != "--incognito https://b" {
		t.Errorf("%v", calls)
	}
}

// P312: Python's webbrowser cannot start a BROWSER path with ";" or "%s" (proved with gcloud's bundled Python); every
// other odd kit path is used as it is, and for those two a copy in the session folder is used.
func TestBrowserForGcloudOddKitPaths(t *testing.T) {
	var copied []string
	cp := func(src, dst string) error { copied = append(copied, src+">"+dst); return nil }
	dir := `C:\Users\x\AppData\Local\Temp\aam-gcloud-123`
	for _, p := range []string{`E:\AAM Kit\AAMCloudSetup.exe`, `E:\50% off\AAMCloudSetup.exe`, `E:\a&b (c) d'e f^g\AAMCloudSetup.exe`, `E:\K` + "\u00eft \u00dcn" + `\AAMCloudSetup.exe`, `E:\5%S\AAMCloudSetup.exe`} {
		if got := browserForGcloud(p, dir, cp); got != p {
			t.Errorf("%s: got %q", p, got)
		}
	}
	if len(copied) != 0 {
		t.Fatalf("copied for a usable path: %v", copied)
	}
	for _, p := range []string{`E:\a;b\AAMCloudSetup.exe`, `E:\5%sale\AAMCloudSetup.exe`} {
		want := filepath.Join(dir, "aam-browser.exe")
		if got := browserForGcloud(p, dir, cp); got != want {
			t.Errorf("%s: got %q, want the copy %q", p, got, want)
		}
	}
	if len(copied) != 2 {
		t.Errorf("copies: %v", copied)
	}
	if got := browserForGcloud(`E:\a;b\AAMCloudSetup.exe`, `C:\T;emp\aam-gcloud-1`, cp); got != "" {
		t.Errorf("a session folder with ; too: got %q, want the default browser", got)
	}
	fail := func(src, dst string) error { return errors.New("disk full") }
	if got := browserForGcloud(`E:\a;b\AAMCloudSetup.exe`, dir, fail); got != "" {
		t.Errorf("a failed copy: got %q", got)
	}
}
