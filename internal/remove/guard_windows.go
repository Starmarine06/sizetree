// Package remove deletes files and folders, refusing anything Windows needs.
package remove

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// rootOnly names are protected when they sit directly on a drive.
var rootOnly = []string{
	"$recycle.bin", "system volume information", "recovery", "boot", "efi",
	"bootmgr", "pagefile.sys", "hiberfil.sys", "swapfile.sys", "dumpstack.log.tmp",
	"$winreagent",
}

func systemRoot() string { return os.Getenv("SystemRoot") }

func usersDir() string { return os.Getenv("SystemDrive") + `\Users` }

// protected folders cannot be removed, though their contents may be.
func protected() []string {
	list := []string{
		systemRoot(), usersDir(),
		os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramData"),
		os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"), os.Getenv("PUBLIC"), os.Getenv("OneDrive"),
	}
	if home := os.Getenv("USERPROFILE"); home != "" {
		list = append(list, home)
		for _, sub := range []string{"AppData", "Desktop", "Documents", "Downloads", "Pictures", "Music", "Videos"} {
			list = append(list, filepath.Join(home, sub))
		}
	}
	var out []string
	for _, p := range list {
		if len(p) > 3 {
			out = append(out, filepath.Clean(p))
		}
	}
	return out
}

func within(path, dir string) bool {
	path, dir = strings.ToLower(path), strings.ToLower(dir)
	return strings.HasPrefix(path, strings.TrimSuffix(dir, `\`)+`\`)
}

func sameFile(a os.FileInfo, path string) bool {
	b, err := os.Stat(path)
	return err == nil && os.SameFile(a, b)
}

// Check returns an error when path must not be deleted.
func Check(path string) error {
	path = filepath.Clean(path)
	vol := filepath.VolumeName(path)
	if vol == "" || !filepath.IsAbs(path) {
		return errors.New("not a full path")
	}
	rest := strings.Trim(path[len(vol):], `\`)
	if rest == "" {
		return errors.New("a whole drive cannot be deleted")
	}
	parts := strings.Split(rest, `\`)
	for _, p := range parts {
		// Windows silently trims these, which could hit a different item.
		if strings.TrimRight(p, ". ") != p {
			return fmt.Errorf("%q ends in a dot or space, delete it from an admin shell", p)
		}
	}
	for _, name := range rootOnly {
		if strings.EqualFold(parts[0], name) {
			return errors.New("Windows system item")
		}
	}

	if win := systemRoot(); win != "" && (strings.EqualFold(path, win) || within(path, win)) {
		return errors.New("inside the Windows folder, use Disk Cleanup instead")
	}
	if strings.EqualFold(filepath.Dir(path), usersDir()) {
		return errors.New("a user profile, remove the account in Settings instead")
	}
	for _, p := range protected() {
		if strings.EqualFold(path, p) || within(p, path) {
			return errors.New("protected folder (delete items inside it instead)")
		}
	}

	// Catch other spellings of the same folders: subst drives, admin shares,
	// short names and junctions higher up in the path.
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	for _, p := range protected() {
		if sameFile(info, p) {
			return errors.New("protected folder under another name")
		}
	}
	win := systemRoot()
	for dir := filepath.Dir(path); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if di, err := os.Stat(dir); err == nil && sameFile(di, win) {
			return errors.New("inside the Windows folder")
		}
	}
	return nil
}

// Warning describes a risk worth showing before deleting path.
func Warning(path string) string {
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if d := os.Getenv(env); d != "" && within(path, d) {
			return "installed program: its uninstaller is the clean way"
		}
	}
	for _, env := range []string{"ProgramData", "APPDATA", "LOCALAPPDATA"} {
		if d := os.Getenv(env); d != "" && within(path, d) {
			return "app data: settings or saves may be lost"
		}
	}
	lower := strings.ToLower(path) + `\`
	if strings.Contains(lower, `\.git\`) {
		return "git history"
	}
	if strings.Contains(lower, `\steamapps\`) {
		return "game files: uninstalling from Steam is the clean way"
	}
	return ""
}
