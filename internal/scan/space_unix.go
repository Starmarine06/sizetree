//go:build linux || darwin

package scan

import "golang.org/x/sys/unix"

// Space returns the capacity of the drive at root.
func Space(root string) (Drive, bool) {
	var fs unix.Statfs_t
	if unix.Statfs(root, &fs) != nil || fs.Blocks == 0 {
		return Drive{}, false
	}
	block := uint64(fs.Bsize)
	return Drive{Root: root, Total: uint64(fs.Blocks) * block, Free: uint64(fs.Bfree) * block}, true
}

func device(path string) (uint64, bool) {
	var st unix.Stat_t
	if unix.Lstat(path, &st) != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFDIR {
		return 0, false
	}
	return uint64(st.Dev), true
}
