//go:build linux || darwin

package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScanUnix(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	put := func(path string, size int) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i*7 + 1)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(outside, "elsewhere"), 5<<20)
	put(filepath.Join(dir, "a", "big"), 1<<20)
	put(filepath.Join(dir, "b", `back\slash`), 8<<10)
	os.Link(filepath.Join(dir, "a", "big"), filepath.Join(dir, "b", "again"))
	os.Symlink(outside, filepath.Join(dir, "jump"))

	prog := &Progress{}
	root, err := Scan(context.Background(), []string{dir}, prog)
	if err != nil || prog.Errors.Load() != 0 {
		t.Fatal(err, prog.Failed())
	}
	if root.Logical != 2<<20+8<<10+int64(len(outside)) || root.Files != 4 {
		t.Errorf("logical %d files %d", root.Logical, root.Files)
	}
	if root.Size < 1<<20 || root.Size > 1<<20+64<<10 {
		t.Errorf("size %d: hard link counted twice or symlink followed", root.Size)
	}
	want := filepath.Join(root.Name, "b", `back\slash`)
	if odd := Find(root, want); odd == nil || odd.Path() != want {
		t.Error("odd name not found")
	}
}
