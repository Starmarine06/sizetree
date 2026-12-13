package ui

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"sizetree/internal/remove"
	"sizetree/internal/scan"
)

type mode int

const (
	scanning mode = iota
	browsing
	confirming
	deleting
	searching // typing a search query
	helping
)

type row struct {
	node  *scan.Node
	depth int
}

const listLimit = 500

// Model holds the whole interface state.
type Model struct {
	roots []string

	mode   mode
	width  int
	height int

	root   *scan.Node
	prog   *scan.Progress
	cancel context.CancelFunc
	start  time.Time
	took   time.Duration
	drives map[string]scan.Drive

	open   map[*scan.Node]bool
	marked map[*scan.Node]bool
	rows   []row
	cursor int
	offset int
	sort   scan.SortKey

	list      string // title of the flat list view, empty in the tree view
	listQuery string
	input     string

	targets   []*scan.Node
	refused   []string
	permanent bool

	status string
	note   string // delete failure to keep on screen through a rescan
	failed []string
	errors bool // showing the unreadable folders

	cache      string // where the scan is saved, empty to keep nothing
	showSaved  bool
	scanned    time.Time // when the tree on screen was read
	stale      bool      // the tree came from disk and is not yet re-read
	refreshing bool      // a full scan is running behind the tree
	dirty      bool      // the tree differs from the saved copy
	removed    []string  // deleted while the tree was stale
	pending    *scanDone // a new tree waiting for a dialog to close
}

// New prepares an interface that scans roots.
func New(roots []string) Model {
	return Model{roots: roots, width: 100, height: 30}
}

type scanDone struct {
	node   *scan.Node
	err    error
	target *scan.Node // set for a partial rescan
	prog   *scan.Progress
}

type deleteDone struct {
	gone    []*scan.Node
	partial []*scan.Node
	errs    []string
}

type tick time.Time

func ticker() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(t time.Time) tea.Msg { return tick(t) })
}

func (m *Model) startScan(target *scan.Node) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	prog := &scan.Progress{}
	m.cancel, m.prog, m.start, m.mode = cancel, prog, time.Now(), scanning
	roots := m.roots
	if target != nil {
		roots = []string{target.Path()}
	}
	run := func() tea.Msg {
		node, err := scan.Scan(ctx, roots, prog)
		return scanDone{node, err, target, prog}
	}
	return tea.Batch(run, ticker())
}

type begin struct{}

func (m Model) Init() tea.Cmd { return func() tea.Msg { return begin{} } }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case begin:
		cmd = m.startScan(nil)
		if m.cache != "" && m.showSaved {
			cmd = tea.Batch(cmd, m.loadCache())
		}
	case cacheLoaded:
		m.showCache(msg)
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tick:
		if m.mode == scanning || m.refreshing {
			cmd = ticker()
		}
	case scanDone:
		if m.refreshing {
			if msg.prog == m.prog {
				m.pending = &msg
			}
			break
		}
		m.finishScan(msg)
		if m.root == nil {
			m.status = fmt.Sprint(msg.err)
			cmd = tea.Quit
		}
	case deleteDone:
		cmd = m.finishDelete(msg)
	case tea.KeyMsg:
		cmd = m.key(msg)
	}
	// Never swap the tree under an open delete dialog.
	if p := m.pending; p != nil && m.mode != confirming && m.mode != deleting {
		m.pending = nil
		if p.prog == m.prog {
			m.finishRefresh(*p)
		}
	}
	m.clamp()
	return m, cmd
}

// Err is non-empty when the first scan failed.
func (m Model) Err() string {
	if m.root == nil {
		return m.status
	}
	return ""
}

func (m *Model) finishScan(msg scanDone) {
	if msg.prog != m.prog {
		return // a cancelled scan finishing late
	}
	m.mode = browsing
	m.took = time.Since(m.start)
	note := m.note
	m.note = ""
	if msg.err != nil && msg.target != nil && !remove.Exists(msg.target.Path()) {
		m.forget(msg.target)
		msg.target.Detach()
		m.status = "That folder no longer exists, removed from the tree"
		m.rows = m.rows[:0]
		m.rebuild()
		return
	}
	if msg.err != nil {
		m.status = "Scan failed: " + msg.err.Error()
		return
	}
	switch {
	case msg.target == nil || msg.target == m.root:
		if m.root != nil {
			msg.node.Name = m.root.Name
		}
		m.root = msg.node
		m.open = map[*scan.Node]bool{m.root: true}
		m.marked = map[*scan.Node]bool{}
		m.cursor, m.list = 0, ""
	default:
		wasOpen := m.open[msg.target]
		scan.Replace(msg.target, msg.node)
		m.open[msg.node] = wasOpen
		m.forget(msg.target)
	}
	m.failed = msg.prog.Failed()
	m.status = fmt.Sprintf("Scanned %s files and %s folders in %s",
		Count(msg.prog.Files.Load()), Count(msg.prog.Dirs.Load()), m.took.Round(10*time.Millisecond))
	if n := msg.prog.Errors.Load(); n > 0 {
		m.status += fmt.Sprintf(" · %s unreadable (press e)", Count(n))
	}
	if note != "" {
		m.status = note
	}
	m.loadDrives()
	m.rebuild()
	if msg.target != nil {
		m.jump(msg.node)
		// A partial rescan does not make the rest of the tree any newer.
		m.dirty = true
		return
	}
	m.stale, m.scanned, m.removed = false, time.Now(), nil
	m.saveNow()
}

func (m *Model) loadDrives() {
	m.drives = map[string]scan.Drive{}
	for _, d := range scan.Drives(true) {
		m.drives[strings.ToUpper(d.Root)] = d
	}
}

// forget drops marks and open state for n and everything under it.
func (m *Model) forget(n *scan.Node) {
	for x := range m.marked {
		if x == n || x.Within(n) {
			delete(m.marked, x)
		}
	}
	for x := range m.open {
		if x == n || x.Within(n) {
			delete(m.open, x)
		}
	}
}

// rebuild recomputes the visible rows, keeping the cursor on the same item.
func (m *Model) rebuild() {
	current := m.current()
	m.rows = m.rows[:0]
	if m.list != "" {
		for _, n := range scan.Largest(m.root, listLimit, m.listQuery) {
			m.rows = append(m.rows, row{node: n})
		}
	} else {
		var add func(*scan.Node, int)
		add = func(n *scan.Node, depth int) {
			m.rows = append(m.rows, row{n, depth})
			if m.open[n] {
				for _, c := range n.Sorted(m.sort) {
					add(c, depth+1)
				}
			}
		}
		add(m.root, 0)
	}
	if i := slices.IndexFunc(m.rows, func(r row) bool { return r.node == current }); i >= 0 {
		m.cursor = i
	}
}

func (m *Model) current() *scan.Node {
	if m.cursor >= 0 && m.cursor < len(m.rows) {
		return m.rows[m.cursor].node
	}
	return nil
}

func (m *Model) pageSize() int { return max(1, m.height-6) }

func (m *Model) clamp() {
	m.cursor = max(0, min(m.cursor, len(m.rows)-1))
	page := m.pageSize()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+page {
		m.offset = m.cursor - page + 1
	}
	m.offset = max(0, min(m.offset, len(m.rows)-page))
}

// jump shows n in the tree view.
func (m *Model) jump(n *scan.Node) {
	m.list, m.listQuery = "", ""
	for p := n.Parent; p != nil; p = p.Parent {
		m.open[p] = true
	}
	m.rows, m.cursor = m.rows[:0], 0
	m.rebuild()
	m.cursor = max(0, slices.IndexFunc(m.rows, func(r row) bool { return r.node == n }))
}

func (m *Model) showList(title, query string) {
	m.list, m.listQuery = title, query
	m.rows, m.cursor, m.offset = m.rows[:0], 0, 0
	m.rebuild()
}

func (m *Model) key(k tea.KeyMsg) tea.Cmd {
	s := k.String()
	if m.mode == deleting {
		return nil // never interrupt a delete half way
	}
	if s == "ctrl+c" {
		if m.cancel != nil {
			m.cancel()
		}
		return tea.Quit
	}
	switch m.mode {
	case scanning:
		if s == "q" || s == "esc" {
			m.cancel()
			if m.root == nil {
				return tea.Quit
			}
			m.prog, m.mode, m.status = nil, browsing, "Rescan cancelled"
		}
	case helping:
		m.mode, m.errors = browsing, false
	case searching:
		m.searchKey(k)
	case confirming:
		return m.confirmKey(k)
	case browsing:
		return m.browseKey(s)
	}
	return nil
}

func (m *Model) searchKey(k tea.KeyMsg) {
	switch k.Type {
	case tea.KeyEsc:
		m.mode = browsing
	case tea.KeyEnter:
		m.mode = browsing
		if q := strings.TrimSpace(m.input); q != "" {
			m.showList(`Matches for "`+q+`"`, q)
		}
	case tea.KeyBackspace:
		if r := []rune(m.input); len(r) > 0 {
			m.input = string(r[:len(r)-1])
		}
	case tea.KeyRunes, tea.KeySpace:
		m.input += string(k.Runes)
	}
}

func (m *Model) browseKey(s string) tea.Cmd {
	n := m.current()
	switch s {
	case "q":
		if m.cancel != nil {
			m.cancel()
		}
		return tea.Quit
	case "?":
		m.mode = helping
	case "e":
		m.mode, m.errors = helping, true
	case "up", "k":
		m.cursor--
	case "down", "j":
		m.cursor++
	case "pgup", "ctrl+u":
		m.cursor -= m.pageSize()
	case "pgdown", "ctrl+d":
		m.cursor += m.pageSize()
	case "home", "g":
		m.cursor = 0
	case "end", "G":
		m.cursor = len(m.rows) - 1
	case "right", "l", "enter":
		switch {
		case n == nil:
		case m.list != "":
			m.jump(n)
		case n.IsDir() && len(n.Children) > 0:
			if s == "enter" && m.open[n] {
				delete(m.open, n)
			} else {
				m.open[n] = true
			}
			m.rebuild()
		}
	case "left", "h":
		switch {
		case n == nil || m.list != "":
		case m.open[n] && n != m.root:
			delete(m.open, n)
			m.rebuild()
		case n.Parent != nil:
			m.cursor = max(0, slices.IndexFunc(m.rows, func(r row) bool { return r.node == n.Parent }))
		}
	case "s":
		if m.list == "" {
			m.sort = (m.sort + 1) % 4
			m.rebuild()
		}
	case "f":
		m.showList("Largest files", "")
	case "/":
		m.mode, m.input = searching, ""
	case "esc":
		if m.list != "" {
			m.list, m.listQuery = "", ""
			m.rows, m.cursor = m.rows[:0], 0
			m.rebuild()
		} else {
			clear(m.marked)
		}
	case " ":
		if n != nil && n != m.root {
			if m.marked[n] {
				delete(m.marked, n)
			} else {
				m.marked[n] = true
			}
			m.cursor++
		}
	case "d", "delete":
		m.askDelete(false)
	case "D", "shift+delete":
		m.askDelete(true)
	case "o":
		if n != nil && n.Path() != "" {
			reveal(n.Path())
		}
	case "r":
		if m.refreshing {
			m.status = "Already refreshing everything"
			break
		}
		if m.stale {
			return m.refresh()
		}
		if m.list != "" || n == nil {
			break
		}
		for !n.IsDir() || n.Flags&scan.Link != 0 {
			n = n.Parent
		}
		if n.Flags&scan.Virtual != 0 || n.Parent == nil {
			n = nil
		}
		return m.startScan(n)
	}
	return nil
}

func reveal(path string) {
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

// selection returns the marked items, or the one under the cursor, leaving out
// anything already covered by a selected parent.
func (m *Model) selection() []*scan.Node {
	var picked []*scan.Node
	for n := range m.marked {
		covered := false
		for p := n.Parent; p != nil; p = p.Parent {
			covered = covered || m.marked[p]
		}
		if !covered {
			picked = append(picked, n)
		}
	}
	if len(m.marked) == 0 {
		if n := m.current(); n != nil {
			picked = append(picked, n)
		}
	}
	slices.SortFunc(picked, func(a, b *scan.Node) int { return int(min(1, max(-1, b.Size-a.Size))) })
	return picked
}

func (m *Model) askDelete(permanent bool) {
	if permanent && m.stale {
		m.status = "D waits for the fresh scan. d (Recycle Bin) works now"
		return
	}
	m.targets, m.refused = nil, nil
	for _, n := range m.selection() {
		var err error
		if n == m.root || n.Parent == nil {
			err = fmt.Errorf("this is the folder being scanned")
		} else {
			err = remove.Check(n.Path())
		}
		if err != nil {
			m.refused = append(m.refused, fmt.Sprintf("%s: %v", Clean(n.Path()), err))
			continue
		}
		m.targets = append(m.targets, n)
	}
	if len(m.targets) == 0 {
		m.status = "Cannot delete"
		if len(m.refused) > 0 {
			m.status += " " + m.refused[0]
		}
		return
	}
	m.permanent, m.input, m.mode = permanent, "", confirming
}

func (m *Model) confirmKey(k tea.KeyMsg) tea.Cmd {
	cancel := func() {
		m.mode, m.status = browsing, "Nothing deleted"
	}
	if k.Type == tea.KeyEsc {
		cancel()
		return nil
	}
	if !m.permanent {
		if s := k.String(); s == "y" || s == "Y" {
			return m.runDelete()
		}
		cancel()
		return nil
	}
	// Permanent deletion needs the word typed out. Pasted text does not count.
	switch k.Type {
	case tea.KeyEnter:
		if m.input == "delete" {
			return m.runDelete()
		}
		cancel()
	case tea.KeyBackspace:
		if len(m.input) > 0 {
			m.input = m.input[:len(m.input)-1]
		}
	case tea.KeyRunes:
		if !k.Paste {
			m.input += string(k.Runes)
		}
	}
	return nil
}

func (m *Model) runDelete() tea.Cmd {
	m.mode = deleting
	targets := m.targets
	paths := make([]string, len(targets))
	for i, n := range targets {
		paths[i] = n.Path()
	}
	del := remove.Recycle
	if m.permanent {
		del = remove.Permanent
	}
	return func() tea.Msg {
		var done deleteDone
		for i, path := range paths {
			err := del(path)
			switch {
			case !remove.Exists(path):
				done.gone = append(done.gone, targets[i])
			case targets[i].IsDir() && m.permanent:
				done.partial = append(done.partial, targets[i])
			}
			if err != nil {
				done.errs = append(done.errs, fmt.Sprintf("%s: %v", Clean(path), err))
			}
		}
		return done
	}
}

func (m *Model) finishDelete(d deleteDone) tea.Cmd {
	m.mode = browsing
	var freed int64
	// Remember where the cursor was so it stays put after rows disappear.
	at := m.cursor
	for _, n := range d.gone {
		freed += n.Size
		if m.stale {
			m.removed = append(m.removed, n.Path())
		}
		m.dirty = true
		m.forget(n)
		n.Detach()
	}
	m.loadDrives()
	m.rows = m.rows[:0]
	m.rebuild()
	m.cursor = at

	verb := "Moved %d item(s), %s, to the Recycle Bin. Empty it to free the space"
	if m.permanent {
		verb = "Permanently deleted %d item(s), %s"
	}
	m.status = fmt.Sprintf(verb, len(d.gone), Size(freed))
	if len(d.errs) > 0 {
		m.status = fmt.Sprintf("%d failed. %s", len(d.errs), d.errs[0])
	}
	// A half-deleted folder has new contents, so read it again.
	if len(d.partial) > 0 {
		if m.stale {
			return m.refresh()
		}
		m.note = m.status
		target := d.partial[0]
		if len(d.partial) > 1 {
			target = nil // several changed, read everything once
		}
		return m.startScan(target)
	}
	return nil
}
