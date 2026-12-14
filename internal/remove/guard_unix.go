//go:build linux || darwin

package remove

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// rules describe one system. Paths are absolute.
type rules struct {
	sealed  []string // nothing at or below these may be deleted
	open    []string // exceptions inside sealed folders
	keep    []string // the folder itself stays, its contents may go
	homes   string   // the folder holding user profiles
	inHome  []string // kept folders inside the user's home
	appData []string // deleting inside these deserves a warning
}

func current() rules {
	if runtime.GOOS == "darwin" {
		return rules{
			sealed: []string{"/System", "/bin", "/sbin", "/usr", "/dev", "/etc", "/private/etc", "/private/var/db"},
			open:   []string{"/usr/local"},
			keep: []string{"/Applications", "/Library", "/Users", "/Volumes", "/private", "/private/var",
				"/private/tmp", "/var", "/tmp", "/opt", "/cores", "/usr/local"},
			homes: "/Users",
			inHome: []string{"Desktop", "Documents", "Downloads", "Pictures", "Music", "Movies",
				"Library", "Library/Application Support"},
			appData: []string{"Library"},
		}
	}
	return rules{
		sealed: []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/libx32", "/proc",
			"/run", "/sbin", "/snap", "/sys", "/usr"},
		open: []string{"/usr/local", "/run/media"}, // removable drives live in /run/media
		keep: []string{"/home", "/root", "/var", "/var/lib", "/var/log", "/opt", "/srv", "/mnt", "/media",
			"/tmp", "/usr/local", "/run/media"},
		homes: "/home",
		inHome: []string{"Desktop", "Documents", "Downloads", "Pictures", "Music", "Videos",
			".config", ".local", ".local/share"},
		appData: []string{".config", ".local/share"},
	}
}

// canonical rewrites the macOS data volume spelling and, on macOS, ignores case.
func canonical(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "darwin" {
		path = strings.ToLower(path)
		if rest, ok := strings.CutPrefix(path, "/system/volumes/data"); ok && rest != "" {
			path = rest
		}
	}
	return path
}

func same(a, b string) bool { return canonical(a) == canonical(b) }

func within(path, dir string) bool {
	return strings.HasPrefix(canonical(path), strings.TrimSuffix(canonical(dir), "/")+"/")
}

func (r rules) kept() []string {
	list := r.keep
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		list = append(list, home)
		for _, sub := range r.inHome {
			list = append(list, filepath.Join(home, sub))
		}
	}
	return list
}

// refuse applies the rules to one spelling of a path.
func (r rules) refuse(path string) error {
	if same(path, "/") {
		return errors.New("the whole system cannot be deleted")
	}
	for _, s := range r.sealed {
		if same(path, s) {
			return errors.New("system folder")
		}
		if !within(path, s) {
			continue
		}
		exempt := false
		for _, o := range r.open {
			exempt = exempt || same(path, o) || within(path, o)
		}
		if !exempt {
			return errors.New("inside a system folder")
		}
	}
	if same(filepath.Dir(path), r.homes) {
		return errors.New("a user's home folder, remove the account instead")
	}
	for _, k := range r.kept() {
		if same(path, k) || within(k, path) {
			return errors.New("protected folder (delete items inside it instead)")
		}
	}
	return nil
}

// Check returns an error when path must not be deleted.
func Check(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("not a full path")
	}
	path = filepath.Clean(path)
	r := current()
	if err := r.refuse(path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	// A symlink higher up can give a protected place another name.
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	real := filepath.Join(parent, filepath.Base(path))
	if err := r.refuse(real); err != nil {
		return err
	}
	for _, k := range r.kept() {
		if other, err := os.Lstat(k); err == nil && os.SameFile(info, other) {
			return errors.New("protected folder under another name")
		}
	}
	// Deleting or moving a folder takes the drives mounted inside it along.
	mounts, err := mountPoints()
	if err != nil {
		return errors.New("cannot tell which drives are mounted, not deleting")
	}
	for _, m := range mounts {
		if same(m, real) || within(m, real) {
			return errors.New("a drive is mounted here: " + m)
		}
	}
	return nil
}

// Warning describes a risk worth showing before deleting path.
func Warning(path string) string {
	if runtime.GOOS == "darwin" && (within(path, "/Applications") || within(path, "/Library")) {
		return "installed software: its uninstaller is the clean way"
	}
	if runtime.GOOS == "linux" && (within(path, "/var") || within(path, "/opt")) {
		return "system data: your package manager may own this"
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, sub := range current().appData {
			if within(path, filepath.Join(home, sub)) {
				return "app data: settings or saves may be lost"
			}
		}
	}
	if strings.Contains(path+"/", "/.git/") {
		return "git history"
	}
	if strings.Contains(strings.ToLower(path)+"/", "/steamapps/") {
		return "game files: uninstalling from Steam is the clean way"
	}
	return ""
}
