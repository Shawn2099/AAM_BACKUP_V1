//go:build windows

package winsys

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// The real DefineDosDeviceW / QueryDosDeviceW on this machine, with a target that is no snapshot (the Null
// device): define, query, remove only the exact target, and removing a name that is not defined is success.
func TestRealDosDeviceAlias(t *testing.T) {
	id := fmt.Sprintf("{%08X-0000-4000-8000-%012X}", os.Getpid(), time.Now().UnixNano()&0xFFFFFFFFFFFF)
	name, _ := SnapshotAliasName(id)
	dev := `\\?\GLOBALROOT\Device\Null`
	v := VSS{}
	t.Cleanup(func() {
		_ = defineDosDevice(dddRawTargetPath|dddRemoveDefinition|dddExactMatchOnRemove, name, `\Device\Null`)
		_ = defineDosDevice(dddRawTargetPath|dddRemoveDefinition|dddExactMatchOnRemove, name, `\Device\Beep`)
	})
	root, err := v.AliasSnapshot(Snapshot{ID: id, DevicePath: dev})
	if err != nil {
		t.Fatal(err)
	}
	if root != `\\?\`+name+`\` {
		t.Fatalf("root = %q", root)
	}
	if got, err := QueryDosDevice(name); err != nil || len(got) != 1 || got[0] != `\Device\Null` {
		t.Fatalf("QueryDosDevice = %v, %v", got, err)
	}
	// Another snapshot's device path does not remove the name.
	if err := v.UnaliasSnapshot(id, `\\?\GLOBALROOT\Device\Beep`); err != nil {
		t.Fatal(err)
	}
	if got, _ := QueryDosDevice(name); len(got) != 1 {
		t.Fatalf("name removed with the wrong target: %v", got)
	}
	if err := v.UnaliasSnapshot(id, dev); err != nil {
		t.Fatal(err)
	}
	if got, err := QueryDosDevice(name); err != nil || len(got) != 0 {
		t.Fatalf("after removal QueryDosDevice = %v, %v", got, err)
	}
	if err := v.UnaliasSnapshot(id, dev); err != nil {
		t.Fatalf("second removal = %v", err)
	}
}
