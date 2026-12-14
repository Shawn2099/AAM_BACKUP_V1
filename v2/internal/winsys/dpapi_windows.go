//go:build windows

package winsys

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cryptprotectUIForbidden  = 0x01
	cryptprotectLocalMachine = 0x04
)

// Protect encrypts plain using Windows DPAPI with machine scope and no UI.
func Protect(plain []byte) ([]byte, error) {
	var inBlob windows.DataBlob
	if len(plain) > 0 {
		inBlob.Data = &plain[0]
		inBlob.Size = uint32(len(plain))
	} else {
		var zero byte
		inBlob.Data = &zero
		inBlob.Size = 0
	}
	var outBlob windows.DataBlob
	err := windows.CryptProtectData(&inBlob, nil, nil, 0, nil, cryptprotectLocalMachine|cryptprotectUIForbidden, &outBlob)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDPAPI, err)
	}
	defer func() {
		if outBlob.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
		}
	}()
	out := make([]byte, outBlob.Size)
	if outBlob.Size > 0 {
		copy(out, unsafe.Slice(outBlob.Data, outBlob.Size))
	}
	return out, nil
}

// Unprotect decrypts a DPAPI blob protected by Protect.
func Unprotect(blob []byte) ([]byte, error) {
	if len(blob) == 0 {
		return nil, fmt.Errorf("%w: empty blob", ErrDPAPI)
	}
	inBlob := windows.DataBlob{
		Data: &blob[0],
		Size: uint32(len(blob)),
	}
	var outBlob windows.DataBlob
	err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, cryptprotectUIForbidden, &outBlob)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDPAPI, err)
	}
	defer func() {
		if outBlob.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
		}
	}()
	out := make([]byte, outBlob.Size)
	if outBlob.Size > 0 {
		copy(out, unsafe.Slice(outBlob.Data, outBlob.Size))
	}
	return out, nil
}
