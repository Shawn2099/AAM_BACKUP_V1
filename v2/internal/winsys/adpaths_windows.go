//go:build windows

package winsys

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// ReadADPaths reads the domain controller paths from the registry. A missing key or value leaves that field
// empty; any other failure is an error. Read only.
func ReadADPaths() (ADPaths, error) {
	var p ADPaths
	var err error
	if p.DatabaseFile, err = regString(ntdsParametersKey, "DSA Database file"); err != nil {
		return ADPaths{}, err
	}
	if p.LogFilesDir, err = regString(ntdsParametersKey, "Database log files path"); err != nil {
		return ADPaths{}, err
	}
	if p.SysVol, err = regString(netlogonParametersKey, "SysVol"); err != nil {
		return ADPaths{}, err
	}
	return p, nil
}

func regString(key, name string) (string, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("winsys: open %s: %w", key, err)
	}
	defer func() { _ = k.Close() }()
	v, _, err := k.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("winsys: read %s\\%s: %w", key, name, err)
	}
	return v, nil
}
