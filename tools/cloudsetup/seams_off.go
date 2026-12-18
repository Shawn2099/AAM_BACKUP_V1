//go:build !testseams

package main

// testEnv reads a test override. A release build (no build tag testseams) never has one: it always returns "".
func testEnv(string) string { return "" }

const testBuild = false
