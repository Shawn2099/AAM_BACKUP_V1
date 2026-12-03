package rclone

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// realLog parses testdata/real/<name> (a golden log of the local experiments with rclone v1.76.0).
func realLog(t testing.TB, name string) Evidence {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "real", name))
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	defer f.Close()
	ev, err := ParseRunEvidence(f)
	if err != nil {
		t.Fatalf("ParseRunEvidence(%s): %v", name, err)
	}
	return ev
}

type truthFile struct {
	D []string   `json:"D"`
	R [][]string `json:"R"`
	C []string   `json:"C"`
	N []string   `json:"N"`
}

func realTruth(t testing.TB, name string) truthFile {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "real", name))
	if err != nil {
		t.Fatalf("truth: %v", err)
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var tf truthFile
	if err := json.Unmarshal(b, &tf); err != nil {
		t.Fatalf("truth %s: %v", name, err)
	}
	return tf
}

func sortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

func sameSet(a, b []string) bool {
	return strings.Join(sortedCopy(a), "\x00") == strings.Join(sortedCopy(b), "\x00")
}
