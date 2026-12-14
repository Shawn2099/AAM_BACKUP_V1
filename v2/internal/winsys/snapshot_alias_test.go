package winsys

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

const tAliasID = "{7e416b10-f657-4518-98ae-7984225e637c}"

func TestSnapshotAliasNameAndPaths(t *testing.T) {
	n, err := SnapshotAliasName(tAliasID)
	if err != nil || n != "AAMSNAP_7E416B10-F657-4518-98AE-7984225E637C" {
		t.Fatalf("name = %q, %v", n, err)
	}
	if _, err := SnapshotAliasName(`..\x`); !errors.Is(err, ErrSnapBadID) {
		t.Fatalf("bad id: %v", err)
	}
	root, _ := SnapshotAliasRoot(tAliasID)
	if root != `\\?\AAMSNAP_7E416B10-F657-4518-98AE-7984225E637C\` {
		t.Fatalf("root = %q", root)
	}
	s := Snapshot{ID: tAliasID, DevicePath: tDev}
	for _, c := range []struct{ mount, src, want string }{
		{`E:\`, `E:\`, root},
		{`E:\`, `E:\Accounts Data\FY`, root + `Accounts Data\FY`},
		{`C:\mnt\data\`, `C:\mnt\data`, root},
	} {
		got, err := SnapshotPathUnder(s, root, c.mount, c.src)
		if err != nil || got != c.want {
			t.Errorf("SnapshotPathUnder(%q, %q) = %q, %v; want %q", c.mount, c.src, got, err, c.want)
		}
	}
	if _, err := SnapshotPathUnder(s, root, `E:\`, `F:\x`); err == nil {
		t.Error("source on another volume accepted")
	}
	if _, err := SnapshotPathUnder(s, strings.TrimSuffix(root, `\`), `E:\`, `E:\x`); err == nil {
		t.Error("root without trailing backslash accepted")
	}
}

type dosCall struct {
	flags        uint32
	name, target string
}

// dosStack scripts DefineDosDevice: a stack of targets per name, exact-match removal as Windows does it.
type dosStack struct {
	defs  map[string][]string
	calls []dosCall
	fail  error
}

func (d *dosStack) call(flags uint32, name, target string) error {
	d.calls = append(d.calls, dosCall{flags, name, target})
	if d.fail != nil {
		return d.fail
	}
	if d.defs == nil {
		d.defs = map[string][]string{}
	}
	if flags&dddRemoveDefinition == 0 {
		d.defs[name] = append([]string{target}, d.defs[name]...)
		return nil
	}
	for i, t := range d.defs[name] {
		if t == target {
			d.defs[name] = append(d.defs[name][:i], d.defs[name][i+1:]...)
			return nil
		}
	}
	return errDosDeviceNotFound
}

func TestAliasSnapshotDefinesRawTarget(t *testing.T) {
	d := &dosStack{}
	v := VSS{DosDevice: d.call}
	root, err := v.AliasSnapshot(Snapshot{ID: tAliasID, DevicePath: tDev})
	if err != nil || root != `\\?\AAMSNAP_7E416B10-F657-4518-98AE-7984225E637C\` {
		t.Fatalf("AliasSnapshot = %q, %v", root, err)
	}
	want := dosCall{dddRawTargetPath | dddNoBroadcastSystem, "AAMSNAP_7E416B10-F657-4518-98AE-7984225E637C", `\Device\HarddiskVolumeShadowCopy7`}
	if len(d.calls) != 1 || d.calls[0] != want {
		t.Fatalf("calls = %+v, want %+v", d.calls, want)
	}
	for _, bad := range []Snapshot{{ID: tAliasID, DevicePath: `C:\Windows`}, {ID: tAliasID, DevicePath: `\\?\GLOBALROOT\Device\..\x`}, {ID: "x", DevicePath: tDev}} {
		if _, err := v.AliasSnapshot(bad); err == nil {
			t.Errorf("AliasSnapshot(%+v) accepted", bad)
		}
	}
	if len(d.calls) != 1 {
		t.Fatalf("a bad snapshot reached DefineDosDevice: %+v", d.calls)
	}
	d.fail = errors.New("access denied")
	if _, err := v.AliasSnapshot(Snapshot{ID: tAliasID, DevicePath: tDev}); !errors.Is(err, ErrSnapAlias) {
		t.Fatalf("define failure = %v", err)
	}
}

func TestUnaliasSnapshotRemovesOnlyOurTarget(t *testing.T) {
	d := &dosStack{}
	v := VSS{DosDevice: d.call}
	name, _ := SnapshotAliasName(tAliasID)
	// Not defined: success, one exact-match removal tried.
	if err := v.UnaliasSnapshot(tAliasID, tDev); err != nil {
		t.Fatal(err)
	}
	if len(d.calls) != 1 || d.calls[0].flags != dddRawTargetPath|dddRemoveDefinition|dddExactMatchOnRemove|dddNoBroadcastSystem {
		t.Fatalf("calls = %+v", d.calls)
	}
	// Defined twice with our target and once with another: both of ours go, the other stays.
	d.defs = map[string][]string{name: {`\Device\HarddiskVolumeShadowCopy7`, `\Device\Other`, `\Device\HarddiskVolumeShadowCopy7`}}
	if err := v.UnaliasSnapshot(tAliasID, tDev); err != nil {
		t.Fatal(err)
	}
	if got := d.defs[name]; len(got) != 1 || got[0] != `\Device\Other` {
		t.Fatalf("left = %v", got)
	}
	// No device path: no name was ever made; nothing is called.
	n := len(d.calls)
	if err := v.UnaliasSnapshot(tAliasID, ""); err != nil || len(d.calls) != n {
		t.Fatalf("empty device path: %v, calls %d -> %d", err, n, len(d.calls))
	}
	d.fail = fmt.Errorf("access denied")
	if err := v.UnaliasSnapshot(tAliasID, tDev); !errors.Is(err, ErrSnapAlias) {
		t.Fatalf("remove failure = %v", err)
	}
}
