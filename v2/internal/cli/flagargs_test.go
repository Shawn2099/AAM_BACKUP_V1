package cli

import (
	"flag"
	"io"
	"reflect"
	"testing"
)

func TestParseFlags(t *testing.T) {
	newFS := func() (*flag.FlagSet, *string, *bool, *int) {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		file := fs.String("file", "", "")
		yes := fs.Bool("yes", false, "")
		n := fs.Int("n", 0, "")
		return fs, file, yes, n
	}
	cases := []struct {
		name    string
		args    []string
		file    string
		yes     bool
		n       int
		pos     []string
		wantErr bool
	}{
		{name: "empty"},
		{name: "positional only", args: []string{"a", "b"}, pos: []string{"a", "b"}},
		{name: "flag before", args: []string{"--file", "p", "a"}, file: "p", pos: []string{"a"}},
		{name: "flag after", args: []string{"a", "--file", "p"}, file: "p", pos: []string{"a"}},
		{name: "flag between", args: []string{"a", "--file", "p", "b"}, file: "p", pos: []string{"a", "b"}},
		{name: "single dash and equals", args: []string{"a", "-file=p", "-yes"}, file: "p", yes: true, pos: []string{"a"}},
		{name: "bool does not eat positional", args: []string{"--yes", "a"}, yes: true, pos: []string{"a"}},
		{name: "bool after positional", args: []string{"a", "--yes", "b"}, yes: true, pos: []string{"a", "b"}},
		{name: "value starting with dash", args: []string{"a", "--file", "-weird"}, file: "-weird", pos: []string{"a"}},
		{name: "value is double dash", args: []string{"--file", "--", "a"}, file: "--", pos: []string{"a"}},
		{name: "negative int value", args: []string{"a", "--n", "-5"}, n: -5, pos: []string{"a"}},
		{name: "double dash ends flags", args: []string{"--yes", "--", "--file", "x"}, yes: true, pos: []string{"--file", "x"}},
		{name: "flag-like after double dash stays positional", args: []string{"a", "--", "--yes"}, pos: []string{"a", "--yes"}},
		{name: "lone dash is positional", args: []string{"-", "--yes"}, yes: true, pos: []string{"-"}},
		{name: "unknown flag is an error", args: []string{"a", "--nope"}, wantErr: true},
		{name: "missing value is an error", args: []string{"a", "--file"}, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fs, file, yes, n := newFS()
			err := parseFlags(fs, c.args)
			if (err != nil) != c.wantErr {
				t.Fatalf("err=%v, wantErr=%v", err, c.wantErr)
			}
			if c.wantErr {
				return
			}
			if *file != c.file || *yes != c.yes || *n != c.n {
				t.Errorf("file=%q yes=%v n=%d, want %q %v %d", *file, *yes, *n, c.file, c.yes, c.n)
			}
			got := fs.Args()
			if len(got) == 0 && len(c.pos) == 0 {
				return
			}
			if !reflect.DeepEqual(got, c.pos) {
				t.Errorf("positionals %q, want %q", got, c.pos)
			}
		})
	}
}
