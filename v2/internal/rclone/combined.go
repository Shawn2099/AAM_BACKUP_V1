package rclone

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
)

// CombinedEntry is one line from rclone check --combined.
type CombinedEntry struct {
	Sym  byte
	Path string
}

// Combined holds all parsed entries and symbol counts from a --combined file.
type Combined struct {
	Entries []CombinedEntry
	Count   map[byte]int
}

// ParseCombined parses an rclone --combined output stream (10 s6.12).
func ParseCombined(r io.Reader) (Combined, error) {
	out := Combined{
		Count: make(map[byte]int),
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), MaxLogLineBytes)
	first := true
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if first {
			first = false
			line = string(bytes.TrimPrefix([]byte(line), []byte{0xEF, 0xBB, 0xBF}))
		}
		if line == "" {
			continue
		}
		if len(line) < 3 || line[1] != ' ' {
			return Combined{}, fmt.Errorf("%w: invalid combined line %q", ErrUnparsable, line)
		}
		sym := line[0]
		switch sym {
		case '=', '*', '+', '-', '!':
		default:
			return Combined{}, fmt.Errorf("%w: unknown combined symbol %q", ErrUnparsable, sym)
		}
		out.Entries = append(out.Entries, CombinedEntry{Sym: sym, Path: line[2:]})
		out.Count[sym]++
	}
	if err := sc.Err(); err != nil {
		return Combined{}, fmt.Errorf("%w: %v", ErrUnparsable, err)
	}
	return out, nil
}

// FirstDifferences streams a --combined file and returns its first max entries that are not '=' (in file order)
// and the count of all such entries. It keeps at most max entries in memory, so the diff.txt of a full audit,
// which lists every file, can be read for the run page. A line that does not parse is an ErrUnparsable error.
func FirstDifferences(r io.Reader, max int) ([]CombinedEntry, int, error) {
	var first []CombinedEntry
	total := 0
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), MaxLogLineBytes)
	start := true
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if start {
			start = false
			line = string(bytes.TrimPrefix([]byte(line), []byte{0xEF, 0xBB, 0xBF}))
		}
		if line == "" {
			continue
		}
		if len(line) < 3 || line[1] != ' ' {
			return nil, 0, fmt.Errorf("%w: invalid combined line %q", ErrUnparsable, line)
		}
		switch line[0] {
		case '=':
			continue
		case '*', '+', '-', '!':
		default:
			return nil, 0, fmt.Errorf("%w: unknown combined symbol %q", ErrUnparsable, line[0])
		}
		total++
		if len(first) < max {
			first = append(first, CombinedEntry{Sym: line[0], Path: line[2:]})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrUnparsable, err)
	}
	return first, total, nil
}
