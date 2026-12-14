package remove

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// trash moves into the Finder Trash. Finder cannot "Put Back" these, because
// that record can only be written through Finder itself.
func trash(path string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dev, err := deviceOf(path)
	if err != nil {
		return err
	}
	homeDev, err := deviceOf(home)
	if err != nil {
		return err
	}
	bin := filepath.Join(home, ".Trash")
	if homeDev != dev {
		top, err := topDir(path)
		if err != nil {
			return err
		}
		bin = filepath.Join(top, ".Trashes", strconv.Itoa(os.Getuid()))
	}
	if within(path, bin) {
		return errors.New("already in the Trash, delete it permanently to free the space")
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		return fmt.Errorf("this drive has no usable Trash: %w", err)
	}
	name, err := freeName(filepath.Base(path), func(name string) error {
		if _, err := os.Lstat(filepath.Join(bin, name)); err == nil {
			return os.ErrExist
		}
		return nil
	})
	if err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(bin, name))
}
