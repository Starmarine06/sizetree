package remove

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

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
