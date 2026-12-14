//go:build testseams

package main

import "os"

// testEnv reads a test override. Only a TEST build has it (build tag testseams: build_kit.ps1 -TestGcloudDir, the kit
// tests). Overrides: AAM_TEST_GCLOUD_SHA256 (the SHA256 of the fake gcloud zip, taken instead of the pinned one, and
// only while a test sets it) and AAM_TEST_TOOLS_FALLBACK (the second place for the Google tools, instead of
// %SystemDrive%\AAMgcloud).
func testEnv(k string) string { return os.Getenv(k) }

const testBuild = true
