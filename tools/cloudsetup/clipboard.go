package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
)

// The app password goes to the clipboard only for the moment it is pasted in the installer. Windows 10 and 11 can keep
// clipboard history and sync it to the cloud, and other programs may watch the clipboard. So the tool does not use
// clip.exe (it sets none of the privacy formats). It uses the Win32 clipboard API (clipboard_windows.go) and sets
// the three registered formats below next to the text. A program that respects them keeps the text out of the history,
// out of the cloud clipboard and out of clipboard monitoring.

// clipFormat is one registered clipboard format with its data.
type clipFormat struct {
	Name string
	Data []byte
}

func dword(v uint32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return b
}

// privacyFormats are set together with CF_UNICODETEXT. "Any data" for the first one: Windows only looks at its presence.
var privacyFormats = []clipFormat{
	{Name: "ExcludeClipboardContentFromMonitorProcessing", Data: dword(0)},
	{Name: "CanIncludeInClipboardHistory", Data: dword(0)},
	{Name: "CanUploadToCloudClipboard", Data: dword(0)},
}

// WaitAndClearClipboard tells the person to paste the app password in the installer, waits for Enter (or Ctrl+C),
// then clears the clipboard. clear only removes what this program put there.
func WaitAndClearClipboard(ctx context.Context, pr *Prompter, out io.Writer, clear func()) {
	fmt.Fprintln(out, "\nThe app password is on the clipboard. Run the installer (3 - Install AAM Backup.cmd) and paste it with Ctrl+V on the Email page.")
	fmt.Fprintln(out, "Paste it in the installer, then press Enter here to clear the clipboard.")
	fmt.Fprintln(out, "If you install on another PC, the clipboard does not go there: type the 16 letters in the installer there (from the Google App passwords page, before you close it), or make a new app password there.")
	done := make(chan struct{})
	go func() {
		_, _ = pr.In.ReadString('\n')
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	clear()
	fmt.Fprintln(out, "The clipboard is cleared.")
}
