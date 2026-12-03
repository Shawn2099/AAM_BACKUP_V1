package rclone

import (
	"errors"
	"slices"
	"testing"
)

// Every builder refuses a missing argument; --gcs-no-check-bucket is for GCS only.
func TestBuildersRequireArguments(t *testing.T) {
	d := t.TempDir()
	var tr TreeOpts
	type build func(k Kind, a, b, dir string) ([]string, error)
	two := map[string]build{
		"probe_object": BuildProbeObjectWrite,
		"dryrun":       func(k Kind, a, b, dir string) ([]string, error) { return BuildDryRun(k, a, b, dir, tr) },
		"check":        func(k Kind, a, b, dir string) ([]string, error) { return BuildCheck(k, a, b, dir, tr) },
		"audit":        func(k Kind, a, b, dir string) ([]string, error) { return BuildAudit(k, a, b, dir, tr, false) },
		"restore":      func(k Kind, a, b, dir string) ([]string, error) { return BuildRestore(k, a, "", b, dir, tr) },
	}
	one := map[string]build{
		"probe_object_delete": func(k Kind, a, _, dir string) ([]string, error) { return BuildProbeObjectDelete(k, a, dir) },
		"marker_read":         func(k Kind, a, _, dir string) ([]string, error) { return BuildMarkerRead(k, a, dir) },
		"marker_write":        func(k Kind, a, _, dir string) ([]string, error) { return BuildMarkerWrite(k, a, dir) },
		"size":                func(k Kind, a, _, dir string) ([]string, error) { return BuildSize(k, a, dir, tr) },
		"restore_list":        func(k Kind, a, _, dir string) ([]string, error) { return BuildRestoreList(k, a, dir) },
	}
	check := func(name string, f build, bad [][2]string) {
		if _, err := f(KindGCS, `C:\a`, "gcs:b/p", d); err != nil {
			t.Errorf("%s: valid call: %v", name, err)
		}
		if _, err := f(KindGCS, `C:\a`, "gcs:b/p", ""); err == nil {
			t.Errorf("%s: empty run dir accepted", name)
		}
		for _, b := range bad {
			if _, err := f(KindGCS, b[0], b[1], d); !errors.Is(err, ErrBadArgs) {
				t.Errorf("%s%q: err = %v, want ErrBadArgs", name, b, err)
			}
		}
	}
	for name, f := range two {
		check(name, f, [][2]string{{"", "x"}, {"x", ""}})
	}
	for name, f := range one {
		check(name, f, [][2]string{{"", "x"}})
	}
	for _, name := range []string{"probe_object", "marker_write"} {
		f := two[name]
		if f == nil {
			f = one[name]
		}
		for k, want := range map[Kind]bool{KindGCS: true, KindSMB: false} {
			args, err := f(k, `C:\a`, `\\nas\share`, d)
			if err != nil || slices.Contains(args, "--gcs-no-check-bucket") != want {
				t.Errorf("%s %v: %v %v, want --gcs-no-check-bucket=%v", name, k, args, err, want)
			}
		}
	}
}
