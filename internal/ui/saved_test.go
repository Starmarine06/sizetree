package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func write(t *testing.T, path string, size int) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

// start runs begin but holds back the new scan so the saved tree can be tested.
func start(t *testing.T, dir, file string) (Model, tea.Msg) {
	t.Helper()
	m := drive(t, New([]string{dir}).Cache(file, true), tea.WindowSizeMsg{Width: 140, Height: 30})
	next, cmd := m.Update(begin{})
	m = next.(Model)
	outer := cmd().(tea.BatchMsg) // the scan batch and the cache load
	scanning := outer[0]().(tea.BatchMsg)
	m = drive(t, m, outer[1]())
	return m, scanning[0]()
}

func TestSavedScanThenRefresh(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(t.TempDir(), "scan.szt")
	write(t, filepath.Join(dir, "big", "huge.bin"), 2<<20)
	write(t, filepath.Join(dir, "mid", "m.bin"), 1<<20)

	// First run: nothing saved yet, so it scans and saves.
	m := drive(t, New([]string{dir}).Cache(file, true), begin{})
	if m.stale || m.root == nil {
		t.Fatal("first run should be a plain scan", m.status)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("not saved:", err)
	}

	write(t, filepath.Join(dir, "new.bin"), 3<<20)
	m, done := start(t, dir, file)
	if !m.stale || !m.refreshing || m.mode != browsing {
		t.Fatalf("saved tree not shown:\n%s", screen(m))
	}
	if s := screen(m); !strings.Contains(s, "saved scan") || strings.Contains(s, "new.bin") {
		t.Fatalf("wrong screen:\n%s", s)
	}
	m = press(t, m, "D")
	if m.mode != browsing {
		t.Fatal("permanent delete offered on a saved tree")
	}

	// Open "big", mark "mid", leave the cursor on it, then let the scan arrive
	// while a delete dialog is open.
	m = press(t, m, "down", "right", "down", "down", " ")
	m.cursor = 3
	if m.current().Name != "mid" {
		t.Fatalf("cursor on %q:\n%s", m.current().Name, screen(m))
	}
	m = press(t, m, "d")
	m = drive(t, m, done)
	if !m.stale || m.mode != confirming {
		t.Fatal("tree swapped under the dialog")
	}
	m = press(t, m, "n")
	if m.stale || m.refreshing {
		t.Fatalf("not refreshed: %s", m.status)
	}
	s := screen(m)
	if !strings.Contains(s, "new.bin") || !strings.Contains(s, "huge.bin") || strings.Contains(s, "saved scan") {
		t.Fatalf("refresh lost state:\n%s", s)
	}
	if m.current().Name != "mid" || len(m.marked) != 1 || !m.marked[m.current()] {
		t.Fatalf("cursor or mark moved:\n%s", s)
	}
}

func TestDeleteDuringRefresh(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(t.TempDir(), "scan.szt")
	write(t, filepath.Join(dir, "gone.bin"), 2<<20)
	write(t, filepath.Join(dir, "kept.bin"), 1<<20)
	drive(t, New([]string{dir}).Cache(file, true), begin{})

	// The new scan has already read gone.bin when it is deleted.
	m, done := start(t, dir, file)
	m = press(t, m, "down", "d", "y")
	if _, err := os.Stat(filepath.Join(dir, "gone.bin")); !os.IsNotExist(err) {
		t.Fatalf("not recycled: %s", m.status)
	}
	m = drive(t, m, done)
	if s := screen(m); m.stale || strings.Contains(s, "gone.bin") || m.root.Size != 1<<20 {
		t.Fatalf("deleted file came back, size %d:\n%s", m.root.Size, s)
	}

	m, _ = start(t, dir, file)
	if strings.Contains(screen(m), "gone.bin") {
		t.Fatal("saved copy still lists the deleted file")
	}
}
