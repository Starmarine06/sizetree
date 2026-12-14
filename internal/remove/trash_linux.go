package remove

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// trash follows the freedesktop.org Trash specification.
func trash(path string) error {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	dev, err := deviceOf(path)
	if err != nil {
		return err
	}
	dataDev, err := deviceOf(data)
	if err != nil {
		return err
	}

	bin, recorded := filepath.Join(data, "Trash"), path
	if dev != dataDev {
		top, err := topDir(path)
		if err != nil {
			return err
		}
		uid := strconv.Itoa(os.Getuid())
		bin = filepath.Join(top, ".Trash-"+uid)
		shared := filepath.Join(top, ".Trash")
		if info, err := os.Lstat(shared); err == nil && info.IsDir() && info.Mode()&os.ModeSticky != 0 {
			bin = filepath.Join(shared, uid)
		}
		if recorded, err = filepath.Rel(top, path); err != nil {
			return err
		}
	}
	if within(path, bin) {
		return errors.New("already in the Trash, delete it permanently to free the space")
	}
	files, infos := filepath.Join(bin, "files"), filepath.Join(bin, "info")
	for _, dir := range []string{files, infos} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("this drive has no usable Trash: %w", err)
		}
	}

	// Slashes stay, everything else unusual is percent-encoded.
	escaped := (&url.URL{Path: "/" + recorded}).EscapedPath()[1:]
	text := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n", escaped, time.Now().Format("2006-01-02T15:04:05"))
	name, err := freeName(filepath.Base(path), func(name string) error {
		if _, err := os.Lstat(filepath.Join(files, name)); err == nil {
			return os.ErrExist
		}
		f, err := os.OpenFile(filepath.Join(infos, name+".trashinfo"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = f.WriteString(text)
		return err
	})
	if err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(files, name)); err != nil {
		os.Remove(filepath.Join(infos, name+".trashinfo"))
		return err
	}
	return nil
}
