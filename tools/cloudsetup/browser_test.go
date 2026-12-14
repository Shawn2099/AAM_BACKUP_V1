package main

import (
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
