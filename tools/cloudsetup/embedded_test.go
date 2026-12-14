package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodClient = `{"installed":{"client_id":"abc.apps.googleusercontent.com","client_secret":"GOCSPX-xyz","auth_uri":"a","token_uri":"b"}}`

func withEmbedded(id, sec string, f func()) {
	oi, os_ := embeddedClientID, embeddedClientSecret
	embeddedClientID, embeddedClientSecret = id, sec
	defer func() { embeddedClientID, embeddedClientSecret = oi, os_ }()
	f()
}

func TestParseOAuthClient(t *testing.T) {
	id, sec, err := ParseOAuthClient([]byte(goodClient), "x")
	if err != nil || id != "abc.apps.googleusercontent.com" || sec != "GOCSPX-xyz" {
		t.Errorf("%v %q %q", err, id, sec)
	}
	if _, _, err := ParseOAuthClient([]byte(`{"installed":{}}`), "x"); err == nil {
		t.Error("empty client accepted")
	}
	if _, _, err := ParseOAuthClient([]byte(`nope`), "x"); err == nil {
		t.Error("bad json accepted")
	}
}

func TestResolveOAuthClientOrder(t *testing.T) {
	dir := t.TempDir()
	beside := filepath.Join(dir, "oauth_client.json")
	other := filepath.Join(dir, "other.json")
	os.WriteFile(beside, []byte(strings.Replace(goodClient, "abc", "beside", 1)), 0o600)
	os.WriteFile(other, []byte(strings.Replace(goodClient, "abc", "other", 1)), 0o600)

	withEmbedded("", "", func() {
		if _, _, _, err := ResolveOAuthClient("", "", "", t.TempDir()); err == nil {
			t.Error("no client anywhere must fail")
		}
		if id, _, src, _ := ResolveOAuthClient("", "", "", dir); !strings.HasPrefix(id, "beside") || src != SourceBeside {
			t.Errorf("%s %s", id, src)
		}
	})
	withEmbedded("emb.id", "emb-sec", func() {
		// embedded works with NO file next to the program
		if id, sec, src, err := ResolveOAuthClient("", "", "", t.TempDir()); err != nil || id != "emb.id" || sec != "emb-sec" || src != SourceEmbedded {
			t.Errorf("%v %s %s %s", err, id, sec, src)
		}
		// the file option overrides the embedded client
		if id, _, src, _ := ResolveOAuthClient("", "", other, dir); !strings.HasPrefix(id, "other") || src != SourceFile {
			t.Errorf("%s %s", id, src)
		}
		// flags override everything
		if id, _, src, _ := ResolveOAuthClient("flag.id", "s", other, dir); id != "flag.id" || src != SourceFlags {
			t.Errorf("%s %s", id, src)
		}
		// embedded wins over the file next to the program
		if id, _, _, _ := ResolveOAuthClient("", "", "", dir); id != "emb.id" {
			t.Errorf("%s", id)
		}
		// a bad override file is an error, not a silent fallback
		if _, _, _, err := ResolveOAuthClient("", "", filepath.Join(dir, "missing.json"), dir); err == nil {
			t.Error("missing override accepted")
		}
	})
}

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

func TestSignInCheck(t *testing.T) {
	cases := []struct {
		id, want string
		code     int
	}{
		{"123456789012-abcdefghk3j9.apps.googleusercontent.com", "Sign-in ID: built in (client id ends ...k3j9)", 0},
		{"  123-X9.apps.googleusercontent.com ", "Sign-in ID: built in (client id ends ...3-X9)", 0},
		{"", "Sign-in ID: missing.", 1},
		{"dummy-client.apps.googleusercontent.com", "Sign-in ID: DUMMY test ID (client id ends ...ient)", 1},
		{"abc.example.com", "Sign-in ID: DUMMY test ID", 1},
		{"emb.id", "Sign-in ID: DUMMY test ID (client id ends ...b.id)", 1},
	}
	for _, c := range cases {
		line, code := SignInCheck(c.id)
		if code != c.code || !strings.HasPrefix(line, c.want) {
			t.Errorf("%q: got %d %q, want %d %q", c.id, code, line, c.code, c.want)
		}
		for _, r := range line {
			if r > 126 {
				t.Errorf("%q: not ASCII: %q", c.id, line)
				break
			}
		}
	}
}

func TestCheckFlagUsesOnlyTheBuiltInClient(t *testing.T) {
	// -check never signs in and never reads a file next to the program: with nothing built in it says missing.
	withEmbedded("", "", func() {
		if code := run([]string{"-check"}); code != 1 {
			t.Errorf("no client: exit %d, want 1", code)
		}
	})
	withEmbedded("123-abcd.apps.googleusercontent.com", "s", func() {
		if code := run([]string{"-check"}); code != 0 {
			t.Errorf("real-shaped client: exit %d, want 0", code)
		}
	})
}
