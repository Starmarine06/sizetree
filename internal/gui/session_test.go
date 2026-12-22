package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Starmarine06/sizetree/internal/remove"
)

func write(t *testing.T, path string, size int) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

// queued gives a session whose background results wait for step.
func queued(roots []string, file string, showSaved bool) (*session, func()) {
	s := newSession(roots, file, showSaved)
	queue := make(chan func(), 16)
	s.post = func(f func()) { queue <- f }
	return s, func() {
		select {
		case f := <-queue:
			f()
		case <-time.After(10 * time.Second):
			panic("no result arrived")
		}
	}
}

func TestSessionScanListAndDelete(t *testing.T) {
	dir := t.TempDir()
	big, small := filepath.Join(dir, "big"), filepath.Join(dir, "small.bin")
	write(t, filepath.Join(big, "huge.bin"), 2<<20)
	write(t, small, 4096)

	s, step := queued([]string{dir}, "", false)
	s.start()
	step()
	top := s.children("")
	if len(top) != 1 {
		t.Fatal(top)
	}
	kids := s.children(top[0])
	if len(kids) != 2 || filepath.Base(kids[0]) != "big" {
		t.Fatal("not sorted by size", kids)
	}
	if _, why := s.ask(top[0], false); why == "" {
		t.Fatal("offered to delete the scanned folder")
	}

	// Ticking a folder and something inside it deletes the folder once.
	s.mark(kids[0], true)
	s.mark(s.children(kids[0])[0], true)
	req, why := s.ask("", true)
	if why != "" || len(req.paths) != 1 || req.total != 2<<20 {
		t.Fatal(why, req)
	}
	s.delete(req)
	step()
	if remove.Exists(big) || len(s.marked) != 0 || s.root.Size != 4096 || len(s.children(top[0])) != 1 {
		t.Fatalf("after delete: size %d marks %v %s", s.root.Size, s.marked, s.status)
	}
}

func TestSessionSavedScan(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(t.TempDir(), "s.szt")
	write(t, filepath.Join(dir, "gone.bin"), 2<<20)
	write(t, filepath.Join(dir, "kept.bin"), 1<<20)
	s, step := queued([]string{dir}, file, true)
	s.refresh()
	step()
	s.close()

	s, step = queued([]string{dir}, file, true)
	s.held = true // as if a dialog were open, so the new scan waits
	s.start()
	step()
	step()
	if !s.stale || !s.scanning || s.pending == nil {
		t.Fatal("saved tree not shown", s.status)
	}
	gone := filepath.Join(s.children("")[0], "gone.bin")
	if _, why := s.ask(gone, true); why == "" {
		t.Fatal("permanent delete offered on a saved tree")
	}
	req, why := s.ask(gone, false)
	if why != "" {
		t.Fatal(why)
	}
	s.delete(req)
	step()
	if s.stale || s.scanning || s.node(gone) != nil || s.root.Size != 1<<20 {
		t.Fatalf("deleted file came back: stale %v size %d %s", s.stale, s.root.Size, s.status)
	}
}

func TestSessionSearchAndDelete(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a", "report.pdf"), 1<<20)
	s, step := queued([]string{dir}, "", false)
	s.start()
	step()
	s.search("repo", time.Hour) // replaced before it runs
	s.search("report", 0)
	step()
	if s.searching || len(s.result.Nodes) != 1 {
		t.Fatal("search found", s.result.Nodes)
	}
	s.search("report", time.Hour)
	req, why := s.ask(s.result.Nodes[0].Path(), true)
	if why != "" {
		t.Fatal(why)
	}
	s.delete(req)
	step()
	s.search("report", 0)
	step()
	if len(s.result.Nodes) != 0 {
		t.Fatal("deleted file still found")
	}
}
