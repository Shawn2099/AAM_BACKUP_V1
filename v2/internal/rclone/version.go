package rclone

import (
	"context"
	"regexp"
	"strings"
)

var versionLineRe = regexp.MustCompile(`^rclone (v\d+\.\d+\.\d+\S*)$`)

// ParseVersion parses the first line of `rclone version` stdout.
func ParseVersion(stdout []byte) (version string, ok bool) {
	s := strings.ReplaceAll(string(stdout), "\r\n", "\n")
	first, _, _ := strings.Cut(s, "\n")
	first = strings.TrimRight(first, "\r \t")
	m := versionLineRe.FindStringSubmatch(first)
	if len(m) != 2 {
		return "", false
	}
	return m[1], true
}

// CheckVersion runs `rclone version` and verifies it matches RcloneVersion.
func (t *Tool) CheckVersion(ctx context.Context, runDir string) (version string, fault string) {
	res, err := t.Run(ctx, Request{
		Step:   "version",
		Args:   BuildVersion(),
		RunDir: runDir,
		Limit:  StepLimitVersion,
	})
	if err != nil || res.SpawnErr != nil || res.Killed != "" || res.Exit != 0 {
		return "", "AAM-TOOL-03"
	}
	stdout, err := ReadStdout(res, 4096)
	if err != nil {
		return "", "AAM-TOOL-01"
	}
	ver, ok := ParseVersion(stdout)
	if !ok {
		return "", "AAM-TOOL-01"
	}
	if ver != RcloneVersion {
		return ver, "AAM-TOOL-01"
	}
	return ver, ""
}
