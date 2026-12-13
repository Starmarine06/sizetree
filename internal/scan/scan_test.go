package scan

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func write(t testing.TB, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func child(t *testing.T, n *Node, name string) *Node {
	t.Helper()
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("%s not found under %s", name, n.Name)
	return nil
}

func TestScan(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	write(t, filepath.Join(outside, "elsewhere.bin"), 5<<20)
	write(t, filepath.Join(dir, "a", "big.bin"), 1<<20)
	write(t, filepath.Join(dir, "a", "deep", "small.bin"), 100<<10)
	write(t, filepath.Join(dir, "b", "unicode ünï 日本.txt"), 8<<10)
	if err := os.Link(filepath.Join(dir, "a", "big.bin"), filepath.Join(dir, "b", "again.bin")); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "jump"), outside).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
	long := filepath.Join(dir, "long")
	for range 12 {
		long = filepath.Join(long, "abcdefghijklmnopqrstuvwxyz")
	}
	write(t, filepath.Join(long, "end.bin"), 4<<10)

	prog := &Progress{}
	root, err := Scan(context.Background(), []string{dir}, prog)
	if err != nil {
		t.Fatal(err)
	}
	if n := prog.Errors.Load(); n != 0 {
		t.Fatalf("errors: %v", prog.Failed())
	}
	jump := child(t, root, "jump")
	if jump.Flags&Link == 0 || len(jump.Children) != 0 || jump.Size != 0 {
		t.Errorf("junction was followed: %+v", jump)
	}
	// big.bin is counted once even though it has two names.
	want := int64(1<<20 + 100<<10 + 8<<10 + 4<<10)
	if root.Size != want {
		t.Errorf("size = %d, want %d", root.Size, want)
	}
	if want := want + 1<<20; root.Logical != want {
		t.Errorf("logical = %d, want %d", root.Logical, want)
	}
	if root.Files != 5 { // big, again, small, unicode, end (junction is a dir)
		t.Errorf("files = %d, want 5", root.Files)
	}
	child(t, child(t, root, "b"), "unicode ünï 日本.txt")

	a := child(t, root, "a")
	before := root.Size
	a.Detach()
	if root.Size != before-a.Size || len(Largest(root, 10, "deep")) != 0 {
		t.Errorf("detach did not update totals")
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Scan(ctx, []string{t.TempDir()}, &Progress{}); err == nil {
		t.Fatal("expected cancellation")
	}
}

// Set SIZETREE_BENCH to a folder to compare against the standard library walk.
func BenchmarkScan(b *testing.B) {
	dir := os.Getenv("SIZETREE_BENCH")
	if dir == "" {
		b.Skip("SIZETREE_BENCH not set")
	}
	b.Run("sizetree", func(b *testing.B) {
		for b.Loop() {
			if _, err := Scan(context.Background(), []string{dir}, &Progress{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("filepath.WalkDir", func(b *testing.B) {
		for b.Loop() {
			var total int64
			filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					if i, err := d.Info(); err == nil {
						total += i.Size()
					}
				}
				return nil
			})
		}
	})
}
