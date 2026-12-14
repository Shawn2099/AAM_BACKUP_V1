package cli

import (
	"flag"
	"strings"
)

// parseFlags parses args into fs like fs.Parse, but accepts flags both before and after positional arguments
// (`set-secret gcs_key_json --file p` and `set-secret --file p gcs_key_json`). The Go flag package stops at the first
// non-flag argument; this helper moves every flag (with its value) in front of the positional arguments first.
//
// Rules: `--` ends the flags (everything after it is positional, and stays positional); the argument after a
// non-boolean flag written without `=` is its value even when it starts with `-`; a lone `-` is positional; an unknown
// flag is passed on unchanged so fs.Parse reports it. After a successful call fs.Args() holds the positionals in order.
func parseFlags(fs *flag.FlagSet, args []string) error {
	flags, pos, dangling := splitFlagArgs(fs, args)
	if dangling {
		// The last flag has no value: parse the flags alone so that it is reported, not given the "--" below.
		return fs.Parse(flags)
	}
	out := make([]string, 0, len(args)+1)
	out = append(out, flags...)
	out = append(out, "--")
	out = append(out, pos...)
	return fs.Parse(out)
}

func splitFlagArgs(fs *flag.FlagSet, args []string) (flags, pos []string, dangling bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			return
		}
		if len(a) < 2 || a[0] != '-' {
			pos = append(pos, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		} else {
			dangling = true
		}
	}
	return
}
