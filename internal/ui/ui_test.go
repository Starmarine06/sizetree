package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// drive runs a command chain to completion, skipping the progress ticker.
func drive(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, cmd := m.Update(msg)
	m = next.(Model)
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch out := c().(type) {
		case tea.BatchMsg:
			for _, c := range out {
				run(c)
			}
		case tick, tea.QuitMsg, nil:
		default:
			m = drive(t, m, out)
		}
	}
	run(cmd)
	return m
}

func press(t *testing.T, m Model, keys ...string) Model {
	special := map[string]tea.KeyType{"down": tea.KeyDown, "enter": tea.KeyEnter, "esc": tea.KeyEsc, "right": tea.KeyRight, " ": tea.KeySpace}
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if kt, ok := special[k]; ok {
			msg = tea.KeyMsg{Type: kt}
			if kt == tea.KeySpace {
				msg.Runes = []rune(" ")
			}
		}
		m = drive(t, m, msg)
	}
	return m
}

func screen(m Model) string { return ansi.Strip(m.View()) }

func TestBrowseSearchAndDelete(t *testing.T) {
	dir := t.TempDir()
	for name, size := range map[string]int{"big/huge.bin": 2 << 20, "mid/m.bin": 1 << 20, "tiny.txt": 4096} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, make([]byte, size), 0o644)
	}
	m := New([]string{dir})
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = drive(t, m, begin{})
	s := screen(m)
	big, mid := "big"+string(filepath.Separator), "mid"+string(filepath.Separator)
	if !strings.Contains(s, big) || strings.Index(s, big) > strings.Index(s, mid) {
		t.Fatalf("not sorted by size:\n%s", s)
	}
	t.Log("\n" + s)

	m = press(t, m, "down", "right")
	if !strings.Contains(screen(m), "huge.bin") {
		t.Fatal("folder did not open")
	}

	// A wrong word must not delete anything.
	m = press(t, m, "D", "n", "o", "enter")
	if _, err := os.Stat(filepath.Join(dir, "big")); err != nil {
		t.Fatal("deleted without confirmation")
	}
	m = press(t, m, "D")
	t.Log("\n" + screen(m))
	m = press(t, m, "d", "e", "l", "e", "t", "e", "enter")
	if _, err := os.Stat(filepath.Join(dir, "big")); !os.IsNotExist(err) {
		t.Fatalf("not deleted: %s", m.status)
	}
	if strings.Contains(screen(m), big) || m.root.Size != 1<<20+4096 {
		t.Fatalf("tree not updated, size %d:\n%s", m.root.Size, screen(m))
	}

	m = press(t, m, "/", "m", ".", "b", "enter")
	if len(m.rows) != 1 || m.current().Name != "m.bin" {
		t.Fatalf("search: %s", screen(m))
	}
	m = press(t, m, "enter")
	if m.list != "" || m.current().Name != "m.bin" {
		t.Fatalf("did not jump to result:\n%s", screen(m))
	}

	// Mark two items and recycle both.
	m = press(t, m, " ")
	m = press(t, m, " ", "d", "y")
	if _, err := os.Stat(filepath.Join(dir, "tiny.txt")); !os.IsNotExist(err) {
		t.Fatalf("marked file kept: %s\n%s", m.status, screen(m))
	}

	// The scanned folder itself can never be deleted.
	m = press(t, m, "g", "D")
	if m.mode != browsing {
		t.Fatal("offered to delete the scan root")
	}

	for _, size := range [][2]int{{20, 5}, {1, 1}, {200, 60}} {
		m = drive(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if n := strings.Count(screen(m), "\n") + 1; n > size[1] {
			t.Errorf("%v: %d lines", size, n)
		}
		press(t, m, "?", "esc", "f", "esc", "s", "r")
	}
}
