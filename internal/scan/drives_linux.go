package scan

import (
	"os"
	"slices"
	"strings"
)

var (
	localFS = []string{"ext2", "ext3", "ext4", "btrfs", "xfs", "f2fs", "zfs", "bcachefs", "jfs", "reiserfs",
		"ntfs", "ntfs3", "fuseblk", "vfat", "exfat"}
	networkFS = []string{"nfs", "nfs4", "cifs", "smb3", "fuse.sshfs"}
)

var unescape = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

// Drives lists "/" and every other mounted disk. Network mounts are included
// only when asked.
func Drives(network bool) []Drive {
	data, _ := os.ReadFile("/proc/self/mounts")
	roots := []string{"/"}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		dir := unescape.Replace(f[1])
		if strings.HasPrefix(dir, "/snap/") || strings.HasPrefix(dir, "/var/lib/docker/") {
			continue
		}
		if slices.Contains(localFS, f[2]) || network && slices.Contains(networkFS, f[2]) {
			roots = append(roots, dir)
		}
	}
	var out []Drive
	seen := map[uint64]bool{}
	for _, root := range roots {
		dev, ok := device(root)
		if !ok || seen[dev] { // bind mounts show the same files twice
			continue
		}
		seen[dev] = true
		if d, ok := Space(root); ok {
			out = append(out, d)
		}
	}
	return out
}
