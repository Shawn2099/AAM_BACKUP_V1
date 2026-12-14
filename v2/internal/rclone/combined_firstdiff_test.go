package rclone

import (
	"errors"
	"strings"
	"testing"
)

// TestFirstDifferences: '=' lines are skipped, the first max differences are kept in file order, all of them are
// counted, a BOM and CRLF are accepted, and a bad line is ErrUnparsable (UI-H2 run page file list).
func TestFirstDifferences(t *testing.T) {
	in := "\xEF\xBB\xBF= same.txt\r\n+ new.txt\r\n= b.txt\n- extra.txt\n* changed.txt\n! locked.txt\n\n"
	got, total, err := FirstDifferences(strings.NewReader(in), 3)
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 {
		t.Errorf("total = %d, want 4", total)
	}
	want := []CombinedEntry{{'+', "new.txt"}, {'-', "extra.txt"}, {'*', "changed.txt"}}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %v, want %v", i, got[i], want[i])
		}
	}
	if _, _, err := FirstDifferences(strings.NewReader("+ ok\n?? bad\n"), 3); !errors.Is(err, ErrUnparsable) {
		t.Errorf("bad line: err = %v, want ErrUnparsable", err)
	}
	got, total, err = FirstDifferences(strings.NewReader("= a\n= b\n"), 3)
	if err != nil || total != 0 || len(got) != 0 {
		t.Errorf("all equal: %v %d %v, want none", got, total, err)
	}
}
