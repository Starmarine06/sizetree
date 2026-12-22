package ui

// The last scan is shown straight away while a new one runs behind it.

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Starmarine06/sizetree/internal/cache"
	"github.com/Starmarine06/sizetree/internal/remove"
	"github.com/Starmarine06/sizetree/internal/scan"
)

type cacheLoaded struct {
	node    *scan.Node
	scanned time.Time
	err     error
}

// Cache keeps scans in file. With show set, a saved one is displayed on start.
func (m Model) Cache(file string, show bool) Model {
	m.cache, m.showSaved = file, show
	return m
}

// Save writes the tree out if it changed since it was last written.
func (m Model) Save() error {
	if m.cache == "" || m.root == nil || !m.dirty {
		return nil
	}
	return cache.Save(m.cache, m.root, m.scanned)
}

func (m *Model) saveNow() {
	m.dirty = true
	if err := m.Save(); err != nil {
		m.status = "Could not save the scan: " + err.Error()
		return
	}
	m.dirty = false
}

func (m Model) loadCache() tea.Cmd {
	file := m.cache
	return func() tea.Msg {
		node, scanned, err := cache.Load(file)
		return cacheLoaded{node, scanned, err}
	}
}

func (m *Model) showCache(c cacheLoaded) {
	// Too late if the new scan already finished.
	if c.err != nil || m.root != nil || m.mode != scanning {
		return
	}
	m.root, m.scanned = c.node, c.scanned
	m.open = map[*scan.Node]bool{m.root: true}
	m.marked = map[*scan.Node]bool{}
	m.mode, m.stale, m.refreshing = browsing, true, true
	m.loadDrives()
	m.rebuild()
}

// refresh scans everything again while the current tree stays usable.
func (m *Model) refresh() tea.Cmd {
	if m.cancel != nil {
		m.cancel()
	}
	cmd := m.startScan(nil)
	m.mode, m.refreshing = browsing, true
	return cmd
}

// finishRefresh swaps the new tree in, keeping the cursor, open folders and
// marks on the same paths.
func (m *Model) finishRefresh(msg scanDone) {
	m.refreshing = false
	if msg.err != nil {
		m.status = "Refresh failed (r to retry): " + msg.err.Error()
		return
	}

	current := ""
	if n := m.current(); n != nil {
		current = n.Path()
	}
	paths := func(set map[*scan.Node]bool) (out []string) {
		for n := range set {
			out = append(out, n.Path())
		}
		return out
	}
	open, marked := paths(m.open), paths(m.marked)

	m.root = msg.node
	// Things deleted while the scan ran may still be in its result.
	for _, p := range m.removed {
		if n := scan.Find(m.root, p); n != nil && !remove.Exists(p) {
			n.Detach()
		}
	}
	m.removed = nil

	nodes := func(list []string) map[*scan.Node]bool {
		set := map[*scan.Node]bool{}
		for _, p := range list {
			if n := scan.Find(m.root, p); n != nil {
				set[n] = true
			}
		}
		return set
	}
	m.open, m.marked = nodes(open), nodes(marked)
	m.open[m.root] = true

	at := m.cursor
	m.rows = m.rows[:0]
	m.rebuild()
	m.cursor = at
	if n := scan.Find(m.root, current); n != nil {
		for i, r := range m.rows {
			if r.node == n {
				m.cursor = i
			}
		}
	}

	m.stale, m.scanned = false, time.Now()
	m.failed = msg.prog.Failed()
	m.loadDrives()
	m.status = fmt.Sprintf("Sizes are up to date (scan took %s)", time.Since(m.start).Round(10*time.Millisecond))
	m.saveNow()
}

// savedNote says how old the tree on screen is.
func (m Model) savedNote() string {
	note := "saved scan from " + ago(time.Since(m.scanned))
	if !m.refreshing {
		return note + " · r to refresh"
	}
	return fmt.Sprintf("%s · refreshing, %s files so far", note, Count(m.prog.Files.Load()))
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}
