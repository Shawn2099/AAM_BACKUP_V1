package main

import (
	"bytes"
	"context"
	"encoding/binary"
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
	cleared := 0
	pr := NewPrompter(strings.NewReader("\n"), &out)
	WaitAndClearClipboard(context.Background(), pr, &out, func() { cleared++ })
	if cleared != 1 {
		t.Errorf("cleared %d times", cleared)
	}
	for _, w := range []string{"Paste it in the installer, then press Enter here to clear the clipboard.", "The clipboard is cleared."} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("missing %q:\n%s", w, out.String())
		}
	}
}

func TestWaitAndClearClipboardOnInterrupt(t *testing.T) {
	var out bytes.Buffer
	cleared := 0
	pr := NewPrompter(blockingReader{}, &out) // no Enter ever
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	WaitAndClearClipboard(ctx, pr, &out, func() { cleared++ })
	if cleared != 1 {
		t.Errorf("cleared %d times", cleared)
	}
}

type blockingReader struct{}

func (blockingReader) Read([]byte) (int, error) { select {} }
