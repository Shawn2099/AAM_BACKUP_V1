//go:build windows

package main

import (
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

var (
	user32                         = windows.NewLazySystemDLL("user32.dll")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procRegisterClipboardFormatW   = user32.NewProc("RegisterClipboardFormatW")
	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")

	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalFree   = kernel32.NewProc("GlobalFree")
)

// ourSequence is the clipboard sequence number right after this program set the text. 0 = nothing was set.
var ourSequence uint32

func openClipboard() error {
	// Another program may hold the clipboard for a moment: try a few times.
	for i := 0; i < 20; i++ {
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return errors.New("the clipboard is busy")
}

func closeClipboard() { procCloseClipboard.Call() }

// setGlobal puts bytes in a movable global memory block and gives it to the clipboard (the clipboard owns it after
// SetClipboardData succeeds).
func setGlobal(format uintptr, data []byte) error {
	h, _, e := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return fmt.Errorf("GlobalAlloc: %v", e)
	}
	p, _, e := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return fmt.Errorf("GlobalLock: %v", e)
	}
	copy(unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), len(data)), data) // p is memory from GlobalLock
	procGlobalUnlock.Call(h)
	if r, _, e := procSetClipboardData.Call(format, h); r == 0 {
		procGlobalFree.Call(h)
		return fmt.Errorf("SetClipboardData: %v", e)
	}
	return nil
}

func registerFormat(name string) (uintptr, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	r, _, e := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(n)))
	if r == 0 {
		return 0, fmt.Errorf("RegisterClipboardFormat %s: %v", name, e)
	}
	return r, nil
}

// CopyToClipboard puts the text on the clipboard as CF_UNICODETEXT with the three privacy formats.
func CopyToClipboard(s string) error {
	// The clipboard is opened for the calling thread: the whole open-use-close must stay on one OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return err
	}
	text := make([]byte, len(u)*2)
	for i, c := range u {
		text[2*i], text[2*i+1] = byte(c), byte(c>>8)
	}
	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()
	if r, _, e := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard: %v", e)
	}
	// The privacy formats first: a monitor that is told about the change must find them already there.
	for _, f := range privacyFormats {
		id, err := registerFormat(f.Name)
		if err != nil {
			return err
		}
		if err := setGlobal(id, f.Data); err != nil {
			return err
		}
	}
	if err := setGlobal(cfUnicodeText, text); err != nil {
		return err
	}
	return nil
}

// markOurs remembers the sequence number after the clipboard is closed again (CopyToClipboard changes it).
func markOurs() {
	r, _, _ := procGetClipboardSequenceNumber.Call()
	ourSequence = uint32(r)
}

// ClearOurClipboard empties the clipboard, but only when it still holds what CopyToClipboard put there (the
// sequence number did not change). It never deletes something the person copied after that. It is safe to call twice.
func ClearOurClipboard() {
	if ourSequence == 0 {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, _, _ := procGetClipboardSequenceNumber.Call()
	if uint32(r) != ourSequence {
		ourSequence = 0
		return
	}
	if openClipboard() == nil {
		// Check again with the clipboard open: the person may have copied something between the check and the open.
		if r, _, _ := procGetClipboardSequenceNumber.Call(); uint32(r) == ourSequence {
			procEmptyClipboard.Call()
		}
		closeClipboard()
	}
	ourSequence = 0
}

// CopySecret copies the text and remembers that it is ours, so ClearOurClipboard can remove it.
func CopySecret(s string) error {
	if err := CopyToClipboard(s); err != nil {
		return err
	}
	markOurs()
	return nil
}
