//go:build windows

package winsys

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32                   = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW         = shell32.NewProc("ShellExecuteW")
	procSetConsoleCtrlHandler = kernel32.NewProc("SetConsoleCtrlHandler")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
)

// ConsoleOwnedByThisProcess reports whether this process is the only process attached to its console. A console
// that ShellExecute runas creates for a self-elevated copy belongs to that copy alone, and the window closes as soon
// as the copy exits. A console shared with a shell (an already-elevated prompt) returns false, as does no console.
func ConsoleOwnedByThisProcess() bool {
	var pids [2]uint32
	ret, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return ret == 1
}

// RunElevated starts exe with args through ShellExecuteW verb "runas", which shows the UAC prompt.
// It returns an error when the prompt is declined or the process cannot be started (spec 23 s6.1).
func RunElevated(exe string, args []string) error {
	escaped := make([]string, 0, len(args))
	for _, a := range args {
		escaped = append(escaped, windows.EscapeArg(a))
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(strings.Join(escaped, " "))
	if err != nil {
		return err
	}
	const swShowNormal = 1
	ret, _, _ := procShellExecuteW.Call(0,
		uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(params)), 0, swShowNormal)
	// ShellExecute returns a value greater than 32 on success.
	if ret <= 32 {
		return fmt.Errorf("winsys: ShellExecute runas failed (code %d)", ret)
	}
	return nil
}

// NotifyConsoleClose calls fn for Ctrl+C, Ctrl+Break, console close, logoff and shutdown (spec 23 s6.9).
// The returned stop removes the handler; it is safe to call more than once.
func NotifyConsoleClose(fn func()) (stop func()) {
	handler := windows.NewCallback(func(ctrlType uint32) uintptr {
		fn()
		return 1 // handled: the default action (terminate) is suppressed, the caller decides
	})
	procSetConsoleCtrlHandler.Call(handler, 1)
	var once sync.Once
	return func() {
		once.Do(func() { procSetConsoleCtrlHandler.Call(handler, 0) })
	}
}
