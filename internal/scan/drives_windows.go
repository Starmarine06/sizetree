package scan

import "golang.org/x/sys/windows"

// Drive is a mounted volume with a drive letter.
type Drive struct {
	Root        string // like C:\
	Total, Free uint64
}

// Drives lists local drives. Network drives are included only when asked.
func Drives(network bool) []Drive {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out []Drive
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		switch windows.GetDriveType(windows.StringToUTF16Ptr(root)) {
		case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
		case windows.DRIVE_REMOTE:
			if !network {
				continue
			}
		default:
			continue
		}
		if d, ok := Space(root); ok {
			out = append(out, d)
		}
	}
	return out
}

// Space returns the capacity of the drive at root.
func Space(root string) (Drive, bool) {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return Drive{}, false
	}
	d := Drive{Root: root}
	var avail uint64
	if windows.GetDiskFreeSpaceEx(p, &avail, &d.Total, &d.Free) != nil {
		return Drive{}, false
	}
	return d, true
}
