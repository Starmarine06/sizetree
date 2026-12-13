package remove

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCheckRefuses(t *testing.T) {
	home, win, drive := os.Getenv("USERPROFILE"), os.Getenv("SystemRoot"), os.Getenv("SystemDrive")
	for _, p := range []string{
		drive + `\`, win, win + `\System32`, win + `\System32\drivers\etc\hosts`,
		drive + `\Users`, home, home + `\`, filepath.Join(home, "Documents"), filepath.Join(home, "AppData"),
		os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles"), os.Getenv("ProgramData"),
		drive + `\pagefile.sys`, drive + `\System Volume Information\x`, drive + `\$Recycle.Bin`,
		drive + `\Users\Public`, `relative\path`, drive + `\temp\name. `, `\\localhost\c$\Windows`,
	} {
		if err := Check(p); err == nil {
			t.Errorf("Check(%q) allowed it", p)
		}
	}
}

func TestCheckRefusesJunctionRoute(t *testing.T) {
	link := filepath.Join(t.TempDir(), "w")
	junction(t, link, os.Getenv("SystemRoot"))
	if err := Check(link + `\System32\notepad.exe`); err == nil {
		t.Error("reached the Windows folder through a junction")
	}
	if err := Check(link); err != nil {
		t.Errorf("removing just the junction should be allowed: %v", err)
	}
	os.Remove(link)
}

func junction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
}

func TestPermanentLeavesJunctionTargets(t *testing.T) {
	keep, dir := t.TempDir(), filepath.Join(t.TempDir(), "doomed")
	precious := filepath.Join(keep, "precious.txt")
	os.WriteFile(precious, []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub", "readonly.txt"), []byte("x"), 0o444)
	junction(t, filepath.Join(dir, "sub", "link"), keep)

	if err := Permanent(dir); err != nil {
		t.Fatal(err)
	}
	if Exists(dir) {
		t.Error("folder still there")
	}
	if !Exists(precious) {
		t.Fatal("deleted through the junction")
	}
}

func TestRecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sizetree recycle test ü")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "f.txt"), []byte("hello"), 0o644)
	if err := Recycle(dir); err != nil {
		t.Fatal(err)
	}
	if Exists(dir) {
		t.Error("folder still there")
	}
}
