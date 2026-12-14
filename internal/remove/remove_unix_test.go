//go:build linux || darwin

package remove

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func sandbox(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	return home
}

func put(t *testing.T, path string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRefuses(t *testing.T) {
	home := sandbox(t)
	put(t, filepath.Join(home, "Documents", "a"))
	list := []string{"/", "/usr", "/usr/lib", "/etc/hosts", "/bin", "/var", "/tmp", "relative", home,
		filepath.Join(home, "Documents"), filepath.Dir(home)}
	if runtime.GOOS == "darwin" {
		list = append(list, "/System", "/Users", "/users/someone", "/System/Volumes/Data/Users", "/Library")
	} else {
		list = append(list, "/home", "/home/someone", "/proc/1", "/boot", "/run/user")
	}
	// The same places reached through a symlink.
	link := filepath.Join(home, "shortcut")
	os.Symlink("/etc", link)
	list = append(list, link+"/hosts")
	for _, p := range list {
		if err := Check(p); err == nil {
			t.Errorf("Check(%q) allowed it", p)
		}
	}
	for _, p := range []string{link, filepath.Join(home, "Documents", "a")} {
		if err := Check(p); err != nil {
			t.Errorf("Check(%q): %v", p, err)
		}
	}
}

func TestPermanentLeavesLinkTargets(t *testing.T) {
	home := sandbox(t)
	precious := filepath.Join(home, "keep", "precious")
	put(t, precious)
	doomed := filepath.Join(home, "doomed")
	put(t, filepath.Join(doomed, "f"))
	os.Symlink(filepath.Dir(precious), filepath.Join(doomed, "link"))
	if err := Permanent(doomed); err != nil {
		t.Fatal(err)
	}
	if Exists(doomed) || !Exists(precious) {
		t.Fatal("wrong things deleted")
	}
}

func TestRecycleKeepsBothOfTheSameName(t *testing.T) {
	home := sandbox(t)
	target := filepath.Join(home, "work", "report ü #1.txt")
	for range 2 {
		put(t, target)
		if err := Recycle(target); err != nil {
			t.Fatal(err)
		}
		if Exists(target) {
			t.Fatal("still there")
		}
	}
	bin := filepath.Join(home, ".Trash")
	if runtime.GOOS == "linux" {
		bin = filepath.Join(home, ".local", "share", "Trash", "files")
		info, err := os.ReadFile(filepath.Join(home, ".local", "share", "Trash", "info", "report ü #1.txt.2.trashinfo"))
		if err != nil || !strings.Contains(string(info), "Path="+home+"/work/report%20%C3%BC%20%231.txt\n") {
			t.Fatal(string(info), err)
		}
	}
	got, _ := os.ReadDir(bin)
	if len(got) != 2 {
		t.Fatalf("Trash holds %d items", len(got))
	}
}
