package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

func TestPrivacyFormats(t *testing.T) {
	want := map[string]bool{
		"ExcludeClipboardContentFromMonitorProcessing": false,
		"CanIncludeInClipboardHistory":                 false,
		"CanUploadToCloudClipboard":                    false,
	}
	for _, f := range privacyFormats {
		if _, ok := want[f.Name]; !ok {
			t.Errorf("unexpected format %q", f.Name)
		}
		want[f.Name] = true
		if len(f.Data) == 0 {
			t.Errorf("%s has no data (a format without data is delayed rendering)", f.Name)
		}
		// the two "Can..." formats are a DWORD 0
		if f.Name != "ExcludeClipboardContentFromMonitorProcessing" {
			if len(f.Data) != 4 || binary.LittleEndian.Uint32(f.Data) != 0 {
				t.Errorf("%s must be DWORD 0, got %v", f.Name, f.Data)
			}
		}
	}
	for n, seen := range want {
		if !seen {
			t.Errorf("format %s is missing", n)
		}
	}
}

func TestWaitAndClearClipboardOnEnter(t *testing.T) {
	var out bytes.Buffer
	cleared, copies := 0, 0
	pr := NewPrompter(strings.NewReader("\n"), &out)
	WaitAndClearClipboard(context.Background(), pr, &out, func() error { copies++; return nil }, func() { cleared++ })
	if cleared != 1 || copies != 0 {
		t.Errorf("cleared %d times, copied %d times", cleared, copies)
	}
	for _, w := range []string{ClipOnLine, ClipNoCopy, ClipKeysLine, ClipClearLine, "on the Email Account page"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("missing %q:\n%s", w, out.String())
		}
	}
}

// The installer runs during the wait, and a copy in Explorer replaces the app password on the clipboard.
// C puts it there again, as often as needed; the input after the wait is not read.
func TestWaitAndClearClipboardCopyAgain(t *testing.T) {
	var out bytes.Buffer
	cleared, copies := 0, 0
	in := strings.NewReader("c\n C \n\nlater answer\n")
	pr := NewPrompter(in, &out)
	WaitAndClearClipboard(context.Background(), pr, &out, func() error { copies++; return nil }, func() { cleared++ })
	if copies != 2 || cleared != 1 {
		t.Errorf("copied %d times (want 2), cleared %d times (want 1)", copies, cleared)
	}
	if strings.Count(out.String(), ClipAgainLine) != 2 || strings.Count(out.String(), ClipKeysLine) != 3 {
		t.Errorf("texts:\n%s", out.String())
	}
	if rest, _ := pr.In.ReadString('\n'); rest != "later answer\n" {
		t.Errorf("the wait read past its Enter: next input is %q", rest)
	}
}

func TestWaitAndClearClipboardCopyAgainFails(t *testing.T) {
	var out bytes.Buffer
	cleared := 0
	pr := NewPrompter(strings.NewReader("c\n\n"), &out)
	WaitAndClearClipboard(context.Background(), pr, &out, func() error { return errors.New("busy") }, func() { cleared++ })
	if cleared != 1 || !strings.Contains(out.String(), ClipFailLine) || strings.Contains(out.String(), ClipAgainLine) {
		t.Errorf("cleared %d:\n%s", cleared, out.String())
	}
}

func TestWaitAndClearClipboardEndOfInput(t *testing.T) {
	var out bytes.Buffer
	cleared := 0
	pr := NewPrompter(strings.NewReader("c"), &out) // window closed: the input ends
	WaitAndClearClipboard(context.Background(), pr, &out, func() error { return nil }, func() { cleared++ })
	if cleared != 1 {
		t.Errorf("cleared %d times", cleared)
	}
}

func TestWaitAndClearClipboardOnInterrupt(t *testing.T) {
	var out bytes.Buffer
	cleared := 0
	pr := NewPrompter(blockingReader{}, &out) // no Enter ever
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	WaitAndClearClipboard(ctx, pr, &out, func() error { return nil }, func() { cleared++ })
	if cleared != 1 {
		t.Errorf("cleared %d times", cleared)
	}
}

type blockingReader struct{}

func (blockingReader) Read([]byte) (int, error) { select {} }
