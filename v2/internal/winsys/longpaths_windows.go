//go:build windows

package winsys

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// LongPathsEnabled reads HKLM\...\FileSystem\LongPathsEnabled. A missing value reads as not enabled.
func LongPathsEnabled() (bool, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, LongPathsKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("winsys: open %s: %w", LongPathsKey, err)
	}
	defer func() { _ = k.Close() }()
	v, _, err := k.GetIntegerValue(LongPathsValue)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("winsys: read %s\\%s: %w", LongPathsKey, LongPathsValue, err)
	}
	return v == 1, nil
}

// EnableLongPaths writes LongPathsEnabled = 1 (DWORD). It needs administrator rights.
func EnableLongPaths() error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, LongPathsKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("winsys: open %s: %w", LongPathsKey, err)
	}
	defer func() { _ = k.Close() }()
	if err := k.SetDWordValue(LongPathsValue, 1); err != nil {
		return fmt.Errorf("winsys: write %s\\%s: %w", LongPathsKey, LongPathsValue, err)
	}
	return nil
}
