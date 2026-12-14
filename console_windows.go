package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")

// ownConsole closes the console window that Windows opens when the program is
// started by double click. A terminal shared with a shell is left alone.
func ownConsole() {
	var ids [2]uint32
	n, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	if n == 1 {
		kernel32.NewProc("FreeConsole").Call()
	}
}
