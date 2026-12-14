//go:build windows

package main

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
)

// readClipboardText reads CF_UNICODETEXT, or "" when there is none (a headless test machine may have no clipboard).
func readClipboardText(t *testing.T) string {
	t.Helper()
	if err := openClipboard(); err != nil {
		t.Skip("no clipboard in this session: " + err.Error())
	}
	defer closeClipboard()
	if r, _, _ := procIsClipboardFormatAvailable.Call(cfUnicodeText); r == 0 {
		return ""
	}
	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(h)
	return windows.UTF16PtrToString((*uint16)(*(*unsafe.Pointer)(unsafe.Pointer(&p))))
}

func formatAvailable(name string) bool {
	id, err := registerFormat(name)
	if err != nil {
		return false
	}
	r, _, _ := procIsClipboardFormatAvailable.Call(id)
	return r != 0
}

// A real clipboard test: it runs only when the session has a clipboard. It overwrites the clipboard, then clears it.
func TestCopySecretAndClear(t *testing.T) {
	if err := openClipboard(); err != nil {
		t.Skip("no clipboard in this session")
	}
	closeClipboard()
	const pw = "abcd efgh ijkl mnop"
	if err := CopySecret(pw); err != nil {
		t.Fatal(err)
	}
	if got := readClipboardText(t); got != pw {
		t.Errorf("clipboard text %q", got)
	}
	for _, f := range privacyFormats {
		if !formatAvailable(f.Name) {
			t.Errorf("format %s not on the clipboard", f.Name)
		}
	}
	ClearOurClipboard()
	if got := readClipboardText(t); got != "" {
		t.Errorf("clipboard not cleared: %q", got)
	}
	ClearOurClipboard() // twice is safe
}

func TestClearLeavesOtherContent(t *testing.T) {
	if err := openClipboard(); err != nil {
		t.Skip("no clipboard in this session")
	}
	closeClipboard()
	if err := CopySecret("secret"); err != nil {
		t.Fatal(err)
	}
	if err := CopyToClipboard("something else the person copied"); err != nil {
		t.Fatal(err)
	}
	ClearOurClipboard()
	if got := readClipboardText(t); got != "something else the person copied" {
		t.Errorf("foreign clipboard content was deleted: %q", got)
	}
	// clean up the test content
	if err := openClipboard(); err == nil {
		procEmptyClipboard.Call()
		closeClipboard()
	}
}
