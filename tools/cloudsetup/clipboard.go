package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"strings"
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

// Texts of the clipboard wait (doc_texts_test.ps1 checks that the hand-over docs use the same words).
const (
	ClipOnLine    = "The app password is on the clipboard. Run the installer (3 - Install AAM Backup.cmd) and paste it with Ctrl+V on the Email Account page."
	ClipNoCopy    = "Do not copy other text or files until you have pasted it in the installer (or press C to copy it again)."
	ClipKeysLine  = "Press C and Enter to copy the app password again. Press Enter when it is pasted in the installer."
	ClipAgainLine = "The app password is on the clipboard again."
	ClipFailLine  = "The clipboard did not work. Type the 16 letters in the installer (from the Google App passwords page), or make a new app password."
	ClipClearLine = "The clipboard is cleared."
)

// WaitAndClearClipboard is the last step of a READY run when the app password was copied. The installer runs while
// it waits, and the person may copy something else in between (a file in Explorer, for example): the copy is then
// lost. So the app password stays in this program's memory only (copyAgain), and C + Enter puts it on the clipboard
// again, as often as needed. Enter (or Ctrl+C) ends the wait and clears the clipboard. clear only removes what
// this program put there.
func WaitAndClearClipboard(ctx context.Context, pr *Prompter, out io.Writer, copyAgain func() error, clear func()) {
	fmt.Fprintln(out, "\n"+ClipOnLine)
	fmt.Fprintln(out, ClipNoCopy)
	fmt.Fprintln(out, "If you install on another PC, the clipboard does not go there: type the 16 letters in the installer there (from the Google App passwords page, before you close it), or make a new app password there.")
wait:
	for {
		fmt.Fprintln(out, ClipKeysLine)
		// One line is read per round, so nothing reads the input after the wait ends.
		line := make(chan string, 1)
		go func() {
			s, err := pr.In.ReadString('\n')
			if err != nil && s == "" {
				close(line) // no more input: end the wait
				return
			}
			line <- s
		}()
		select {
		case s, ok := <-line:
			if !ok || !strings.EqualFold(strings.TrimSpace(s), "c") {
				break wait
			}
			if copyAgain == nil || copyAgain() != nil {
				fmt.Fprintln(out, ClipFailLine)
				continue
			}
			fmt.Fprintln(out, ClipAgainLine)
		case <-ctx.Done():
			break wait
		}
	}
	clear()
	fmt.Fprintln(out, ClipClearLine)
}
