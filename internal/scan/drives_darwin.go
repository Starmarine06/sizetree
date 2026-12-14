package scan

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Drives lists the data volume (the system volume is sealed and read only) and
// everything under /Volumes. Network volumes are included only when asked.
func Drives(network bool) []Drive {
	main := "/System/Volumes/Data"
	if _, ok := device(main); !ok {
		main = "/"
	}
	roots := []string{main}
	entries, _ := os.ReadDir("/Volumes")
	for _, e := range entries {
		if e.IsDir() { // the startup disk appears here as a symlink
			roots = append(roots, filepath.Join("/Volumes", e.Name()))
		}
	}
	var out []Drive
	seen := map[uint64]bool{}
	for _, root := range roots {
		dev, ok := device(root)
		var fs unix.Statfs_t
		if !ok || seen[dev] || unix.Statfs(root, &fs) != nil || !network && fs.Flags&unix.MNT_LOCAL == 0 {
			continue
		}
		seen[dev] = true
		if d, ok := Space(root); ok {
			out = append(out, d)
		}
	}
	return out
}
