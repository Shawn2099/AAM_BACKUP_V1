//go:build !windows

package winsys

import "errors"

func defineDosDevice(uint32, string, string) error {
	return errors.New("winsys: DOS device names need Windows")
}

// QueryDosDevice is not available off Windows.
func QueryDosDevice(string) ([]string, error) {
	return nil, errors.New("winsys: DOS device names need Windows")
}
