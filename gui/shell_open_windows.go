//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	modShell32        = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = modShell32.NewProc("ShellExecuteW")
)

// openURIOnOS launches a URI using Win32 ShellExecuteW so protocol handlers
// such as ms-windows-store:// open their registered app directly without
// explorer.exe argument-parsing quirks.
func openURIOnOS(uri string) error {
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	uriPtr, err := syscall.UTF16PtrFromString(uri)
	if err != nil {
		return err
	}
	const swShowNormal = 1
	r, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(uriPtr)),
		0,
		0,
		swShowNormal,
	)
	if r <= 32 {
		return fmt.Errorf("ShellExecuteW failed with code %d", r)
	}
	return nil
}
