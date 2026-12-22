package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Starmarine06/sizetree/internal/scan"
)

func same(t *testing.T, a, b *scan.Node) {
	t.Helper()
	if a.Name != b.Name || a.Size != b.Size || a.Logical != b.Logical || a.ModTime != b.ModTime ||
		a.Flags != b.Flags || a.Files != b.Files || a.Dirs != b.Dirs || len(a.Children) != len(b.Children) {
		t.Fatalf("differs:\n%+v\n%+v", a, b)
	}
	for i := range a.Children {
		if b.Children[i].Parent != b {
			t.Fatal("parent not set", b.Children[i].Name)
		}
		same(t, a.Children[i], b.Children[i])
	}
}

func TestRoundTripAndDamage(t *testing.T) {
	var roots []string
	for range 2 {
		dir := t.TempDir()
		os.MkdirAll(filepath.Join(dir, "sub", "deeper"), 0o755)
		os.WriteFile(filepath.Join(dir, "sub", "deeper", "ünïcode 名.bin"), make([]byte, 70000), 0o644)
		os.WriteFile(filepath.Join(dir, "empty"), nil, 0o644)
		roots = append(roots, dir)
	}
	tree, err := scan.Scan(t.Context(), roots, &scan.Progress{}) // two roots: virtual top
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "x", "scan.szt")
	at := time.Unix(1_700_000_000, 0)
	for range 2 { // the second save replaces the first
		if err := Save(file, tree, at); err != nil {
			t.Fatal(err)
		}
	}
	got, scanned, err := Load(file)
	if err != nil || !scanned.Equal(at) {
		t.Fatal(scanned, err)
	}
	same(t, tree, got)

	whole, _ := os.ReadFile(file)
	for cut := range len(whole) {
		os.WriteFile(file, whole[:cut], 0o600)
		if _, _, err := Load(file); err == nil {
			t.Fatalf("accepted a file cut at %d of %d", cut, len(whole))
		}
	}
}

func TestRejectsPathsInNames(t *testing.T) {
	file := filepath.Join(t.TempDir(), "scan.szt")
	for _, name := range []string{"..", ".", "", "a" + string(filepath.Separator) + "b", "a/b"} {
		root := &scan.Node{Name: `C:\x`, Flags: scan.Dir}
		root.Children = []*scan.Node{{Name: name, Parent: root}}
		if err := Save(file, root, time.Now()); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Load(file); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}
