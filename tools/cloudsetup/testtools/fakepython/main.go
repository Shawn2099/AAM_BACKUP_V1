// Command fakepython is a stand-in for the bundled python.exe of a gcloud folder, for the support kit tests only
// (tools\support_kit\make_fake_gcloud.ps1). AAMCloudSetup.exe starts gcloud as
// "python.exe -S <gcloud>\lib\gcloud.py <args>". This program answers "version --format=json" with the version in the
// VERSION file of that gcloud folder and "config list"; everything else fails. It never signs in and has no network.
// A kit with it is a TEST KIT (build_kit.ps1 -TestGcloudDir): it cannot set up a client.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "-S" {
		args = args[1:]
	}
	if len(args) == 0 || !strings.HasSuffix(strings.ToLower(args[0]), ".py") {
		fmt.Fprintln(os.Stderr, "fakepython: start me as python.exe -S <gcloud>\\lib\\gcloud.py <args>")
		os.Exit(2)
	}
	root := filepath.Dir(filepath.Dir(args[0]))
	args = args[1:]
	cmd := strings.Join(args, " ")
	switch {
	case strings.HasPrefix(cmd, "version"):
		b, err := os.ReadFile(filepath.Join(root, "VERSION"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "ERROR: (gcloud) fake gcloud: no VERSION file")
			os.Exit(1)
		}
		fmt.Printf("{\"Google Cloud SDK\": %q, \"fake\": true}\n", strings.TrimSpace(string(b)))
	case strings.HasPrefix(cmd, "config list"):
		fmt.Println("[core]\ndisable_usage_reporting = True")
	default:
		fmt.Fprintf(os.Stderr, "ERROR: (gcloud) This is the FAKE gcloud of a test kit. It cannot run: gcloud %s\n", cmd)
		os.Exit(1)
	}
}
