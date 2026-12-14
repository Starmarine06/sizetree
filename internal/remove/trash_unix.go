//go:build linux || darwin

package remove

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf8"
)

// BinName is what this system calls the place Recycle moves things to.
const BinName = "Trash"

func deviceOf(path string) (uint64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("no device information")
	}
	return uint64(st.Dev), nil
}

// topDir is the root of the drive holding path.
func topDir(path string) (string, error) {
	dev, err := deviceOf(path)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	for dir != "/" {
		up, err := deviceOf(filepath.Dir(dir))
		if err != nil || up != dev {
			break
		}
		dir = filepath.Dir(dir)
	}
	return dir, nil
}

// freeName finds a name that reserve accepts, adding a number when taken.
func freeName(base string, reserve func(string) error) (string, error) {
	for len(base) > 200 { // leave room for the number and ".trashinfo"
		_, size := utf8.DecodeLastRuneInString(base)
		base = base[:len(base)-size]
	}
	name := base
	for i := 2; i < 10000; i++ {
		err := reserve(name)
		if err == nil {
			return name, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		name = fmt.Sprintf("%s.%d", base, i)
	}
	return "", errors.New("too many items with this name in the Trash")
}

// Recycle moves path to the Trash on the same drive. It only ever renames, so a
// failure leaves the item where it was.
func Recycle(path string) error {
	path = filepath.Clean(path)
	if err := Check(path); err != nil {
		return err
	}
	return trash(path)
}
