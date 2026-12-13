//go:build windows && (amd64 || arm64)

package remove

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var shFileOperation = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

// shFileOpStruct matches SHFILEOPSTRUCTW on 64-bit Windows.
type shFileOpStruct struct {
	hwnd          uintptr
	wFunc         uint32
	pFrom         *uint16
	pTo           *uint16
	fFlags        uint16
	anyAborted    int32
	nameMappings  uintptr
	progressTitle *uint16
}

const (
	foDelete           = 3
	fofSilent          = 0x0004
	fofNoConfirmation  = 0x0010
	fofAllowUndo       = 0x0040
	fofNoErrorUI       = 0x0400
	fofWantNukeWarning = 0x4000 // ask before destroying what will not fit in the bin
)

// Recycle moves path to the Recycle Bin.
func Recycle(path string) error {
	path = filepath.Clean(path)
	if err := Check(path); err != nil {
		return err
	}
	root := windows.StringToUTF16Ptr(filepath.VolumeName(path) + `\`)
	if windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return errors.New("this drive has no Recycle Bin, use permanent delete (D)")
	}
	from := utf16.Encode([]rune(path))
	if len(from) >= windows.MAX_PATH {
		return errors.New("path too long for the Recycle Bin, use permanent delete (D)")
	}
	from = append(from, 0, 0) // the list is double-null terminated

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil {
		defer windows.CoUninitialize()
	}

	op := shFileOpStruct{
		wFunc:  foDelete,
		pFrom:  &from[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI | fofWantNukeWarning,
	}
	code, _, _ := shFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if code != 0 {
		return fmt.Errorf("Windows refused (code 0x%X), the item may be in use", code)
	}
	if op.anyAborted != 0 {
		return errors.New("cancelled")
	}
	if Exists(path) {
		return errors.New("item is still there")
	}
	return nil
}

// Permanent deletes path for good. Junctions and symlinks are removed without
// touching what they point to.
func Permanent(path string) error {
	path = filepath.Clean(path)
	if err := Check(path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

// Exists reports whether something is still at path.
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
