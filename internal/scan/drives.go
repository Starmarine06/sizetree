package scan

import "strings"

// Drive is a mounted volume.
type Drive struct {
	Root        string // like C:\ or /home
	Total, Free uint64
}

// DriveOf picks the drive holding path: the one with the longest matching root.
func DriveOf(drives []Drive, path string) (best Drive, ok bool) {
	for _, d := range drives {
		prefix := strings.TrimSuffix(d.Root, separator) + separator
		p := path + separator
		if len(p) >= len(prefix) && samePath(p[:len(prefix)], prefix) && len(d.Root) > len(best.Root) {
			best, ok = d, true
		}
	}
	return best, ok
}
