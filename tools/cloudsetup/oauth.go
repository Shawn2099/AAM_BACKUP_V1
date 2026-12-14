package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"golang.org/x/oauth2"
)

const Scope = "https://www.googleapis.com/auth/cloud-platform"

type clientFile struct {
	Installed *clientInfo `json:"installed"`
	Web       *clientInfo `json:"web"`
}
type clientInfo struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	AuthURI      string `json:"auth_uri"`
	TokenURI     string `json:"token_uri"`
}

// LoadOAuthClient reads the Desktop-app client JSON from the Google console.
func LoadOAuthClient(path string) (id, secret string, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	var f clientFile
	if err := json.Unmarshal(b, &f); err != nil {
		return "", "", fmt.Errorf("%s is not a valid client JSON file", path)
	}
	c := f.Installed
	if c == nil {
		c = f.Web
	}
	if c == nil || c.ClientID == "" {
		return "", "", fmt.Errorf("%s has no client_id. Use the JSON of a Desktop app client.", path)
	}
	return c.ClientID, c.ClientSecret, nil
}

// SignIn runs the installed-app flow with a loopback redirect and PKCE.
// Tokens stay in memory.
func SignIn(ctx context.Context, clientID, clientSecret string, out func(string, ...any), open func(string) error) (oauth2.TokenSource, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer ln.Close()
	cfg := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Endpoint:     oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token"},
		RedirectURL:  fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port),
		Scopes:       []string{Scope},
	}
	verifier := oauth2.GenerateVerifier()
	state := RandSuffix(24)
	url := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("prompt", "select_account consent"))

	type result struct {
		code string
		err  error
	}
	ch := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("state") == "" && q.Get("code") == "" && q.Get("error") == "" {
			http.NotFound(w, r) // browsers ask for /favicon.ico etc.
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch {
		case q.Get("state") != state:
			fmt.Fprint(w, "<p>Wrong sign-in state. Go back to AAM Cloud Setup and try again.</p>")
			ch <- result{err: errors.New("the sign-in answer had a wrong state value")}
		case q.Get("error") != "":
			fmt.Fprintf(w, "<p>Sign-in stopped: %s. You can close this window.</p>", html.EscapeString(q.Get("error")))
			ch <- result{err: fmt.Errorf("sign-in stopped: %s", q.Get("error"))}
		default:
			fmt.Fprint(w, "<p>Signed in. You can close this window and go back to AAM Cloud Setup.</p>")
			ch <- result{code: q.Get("code")}
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()

	out("A private browser window opens. Sign in there with the CLIENT's Gmail and password.")
	out("If Google asks for a code or a phone check, the client gets it on their phone.")
	out("Close that window after setup: the client is then signed out of your PC.")
	out("If it does not open, copy this address into a browser:\n\n%s\n", url)
	if open != nil {
		_ = open(url)
	}
	var r result
	select {
	case r = <-ch:
	case <-time.After(5 * time.Minute):
		return nil, errors.New("no sign-in after 5 minutes")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if r.err != nil {
		return nil, r.err
	}
	tok, err := cfg.Exchange(ctx, r.code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("sign-in code exchange failed: %w", err)
	}
	return cfg.TokenSource(ctx, tok), nil
}

// OpenBrowser opens the sign-in page in a private window: Chrome Incognito
// if Chrome is installed, else Edge InPrivate (always on Windows 10/11).
// A private window keeps the client's Google login off the support PC and
// apart from the support person's own Google accounts; closing it signs the
// client out. If neither starts, the default browser is used.
func OpenBrowser(url string) error {
	if runtime.GOOS != "windows" {
		return errors.New("no browser opener")
	}
	for _, b := range []struct{ dir, exe, flag string }{
		{`Google\Chrome\Application`, "chrome.exe", "--incognito"},
		{`Microsoft\Edge\Application`, "msedge.exe", "--inprivate"},
	} {
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			d := os.Getenv(env)
			if d == "" {
				continue
			}
			p := filepath.Join(d, b.dir, b.exe)
			if _, err := os.Stat(p); err == nil {
				if exec.Command(p, b.flag, "--new-window", url).Start() == nil {
					return nil
				}
			}
		}
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
