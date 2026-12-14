package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The OAuth client is put into the program when it is built:
//
//	go build -ldflags "-X main.embeddedClientID=... -X main.embeddedClientSecret=..."
//
// build.ps1 does this from tools\cloudsetup\oauth_client.json (not in git).
// The program then needs no file next to it.
var (
	embeddedClientID     string
	embeddedClientSecret string
)

// ClientSource says where the OAuth client came from (for the first lines of the output).
type ClientSource string

const (
	SourceFlags    ClientSource = "the -client-id and -client-secret options"
	SourceFile     ClientSource = "the file of -oauth-client"
	SourceEmbedded ClientSource = "built into the program"
	SourceBeside   ClientSource = "oauth_client.json next to the program"
)

// ResolveOAuthClient finds the OAuth client. Order: -client-id/-client-secret,
// -oauth-client file, built into the program, oauth_client.json next to the program.
func ResolveOAuthClient(flagID, flagSecret, flagFile, exeDir string) (id, secret string, src ClientSource, err error) {
	if flagID != "" {
		return flagID, flagSecret, SourceFlags, nil
	}
	if flagFile != "" {
		id, secret, err = LoadOAuthClient(flagFile)
		return id, secret, SourceFile, err
	}
	if embeddedClientID != "" {
		return embeddedClientID, embeddedClientSecret, SourceEmbedded, nil
	}
	beside := filepath.Join(exeDir, "oauth_client.json")
	if _, serr := os.Stat(beside); serr == nil {
		id, secret, err = LoadOAuthClient(beside)
		return id, secret, SourceBeside, err
	}
	return "", "", "", errors.New("this program was built without an OAuth client (no oauth_client.json was given to build.ps1)")
}

func noClientHelp(err error) string {
	return fmt.Sprintf("I cannot find the OAuth client: %v\nThis is a build problem, not a client problem. Get the AAM Support Kit that was built with tools\\cloudsetup\\oauth_client.json (see CLOUD_SETUP_TOOL.md, section 3), or use -oauth-client <file>.", err)
}

// IsDummyClientID says whether a client ID is a test (dummy) ID that cannot sign in to Google: it does not end in
// .apps.googleusercontent.com, or it has the word dummy in it. build_kit.ps1 refuses such a kit unless -AllowDummy.
func IsDummyClientID(id string) bool {
	l := strings.ToLower(strings.TrimSpace(id))
	return !strings.HasSuffix(l, googleClientSuffix) || strings.Contains(l, "dummy")
}

const googleClientSuffix = ".apps.googleusercontent.com"

// SignInCheck is the -check mode: it says whether the program has a REAL sign-in ID (OAuth client) built in.
// It uses no network and no file: only the client built into the program. Exit code 0 = real ID, 1 = missing or dummy.
// The texts are ASCII, so that an old console (code page 437) shows them right. "0 - CHECK THIS KIT.cmd" reads them.
func SignInCheck(id string) (line string, code int) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "Sign-in ID: missing. This AAMCloudSetup.exe was built without the Google sign-in ID. It cannot sign in to Google.", 1
	}
	if IsDummyClientID(id) {
		return "Sign-in ID: DUMMY test ID (client id ends ..." + idEnd(id) + "). This kit is for tests only. It cannot sign in to Google.", 1
	}
	return "Sign-in ID: built in (client id ends ..." + idEnd(id) + ")", 0
}

// idEnd is the last 4 characters of the client ID before .apps.googleusercontent.com (to compare with the Google console).
func idEnd(id string) string {
	s := id
	if strings.HasSuffix(strings.ToLower(s), googleClientSuffix) {
		s = s[:len(s)-len(googleClientSuffix)]
	}
	if len(s) > 4 {
		s = s[len(s)-4:]
	}
	return s
}
