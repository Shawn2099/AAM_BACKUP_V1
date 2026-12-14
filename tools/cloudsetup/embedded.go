package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	return fmt.Sprintf("I cannot find the OAuth client: %v\nThis is a build problem, not a client problem. Get the AAM Support Kit that was built with tools\\cloudsetup\\oauth_client.json (see CLOUD_SETUP_TOOL.md, section 2), or use -oauth-client <file>.", err)
}
