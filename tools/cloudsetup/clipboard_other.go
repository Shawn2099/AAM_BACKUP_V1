//go:build !windows

package main

import "errors"

// The tool runs on Windows. Other systems have no clipboard support (tests use fakes).
func CopySecret(string) error { return errors.New("the clipboard is only supported on Windows") }

func ClearOurClipboard() {}
