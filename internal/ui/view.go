package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Starmarine06/sizetree/internal/remove"
	"github.com/Starmarine06/sizetree/internal/scan"
)

var (
	title    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	dim      = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	dirStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	barStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	warn     = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	danger   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("9"))
	selected = lipgloss.NewStyle().Reverse(true)
)

func (m Model) View() string {
	var lines []string
	switch {
	case m.mode == scanning:
		lines = m.scanView()
	case m.root == nil:
		return ""
	case m.mode == helping && m.errors:
		lines = m.errorView()
	case m.mode == helping:
		lines = strings.Split(help, "\n")
	case m.mode == confirming || m.mode == deleting:
		lines = m.confirmView()
	default:
		lines = m.treeView()
	}
	// Never let a line wrap or the screen scroll.
	if len(lines) > m.height {
		lines = lines[:m.height]
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, m.width, "…")
	}
	return strings.Join(lines, "\n")
}

func (m Model) scanView() []string {
	p := m.prog
	return []string{
		title.Render("sizetree · scanning"),
		"",
		fmt.Sprintf("%s files   %s folders   %s", Count(p.Files.Load()), Count(p.Dirs.Load()), Size(p.Bytes.Load())),
		fmt.Sprintf("%s elapsed", time.Since(m.start).Round(100*time.Millisecond)),
		"",
		dim.Render(Clean(p.Current())),
		"",
		dim.Render("q to cancel"),
	}
}

func (m Model) header() string {
	n := m.current()
	if n == nil {
		n = m.root
	}
	for n.Parent != nil && n.Parent.Flags&scan.Virtual == 0 {
		n = n.Parent
	}
	d, ok := scan.DriveOf(m.drives, n.Path())
	if !ok {
		return dim.Render(fmt.Sprintf("total %s", Size(m.root.Size)))
	}
	used := int64(d.Total - d.Free)
	line := fmt.Sprintf("%s %s %s used of %s, %s free", d.Root, barStyle.Render(bar(used, int64(d.Total), 20)),
		Size(used), Size(int64(d.Total)), Size(int64(d.Free)))
	// When a whole drive was scanned, say what could not be attributed.
	if strings.EqualFold(n.Path(), d.Root) && used > n.Size {
		line += dim.Render(fmt.Sprintf("  (%s not visible: system files, restore points, denied)", Size(used-n.Size)))
	}
	return line
}

func (m Model) treeView() []string {
	name := m.list
	if name == "" {
		name = "sorted by " + m.sort.String()
	}
	head := title.Render("sizetree · " + name)
	if len(m.marked) > 0 {
		var total int64
		for _, n := range m.selection() {
			total += n.Size
		}
		head += warn.Render(fmt.Sprintf("  %d marked (%s)", len(m.marked), Size(total)))
	}
	if m.stale {
		head += warn.Render("  " + m.savedNote())
	}
	lines := []string{head, m.header(), dim.Render(fmt.Sprintf("  %9s %6s %-12s %s", "SIZE", "%", "", "NAME"))}

	end := min(len(m.rows), m.offset+m.pageSize())
	for i := m.offset; i < end; i++ {
		lines = append(lines, m.rowView(i))
	}
	for i := end - m.offset; i < m.pageSize(); i++ {
		lines = append(lines, "")
	}

	detail := ""
	if n := m.current(); n != nil {
		detail = Clean(n.Path())
		if n.IsDir() {
			detail += fmt.Sprintf("  ·  %s files, %s folders", Count(int64(n.Files)), Count(int64(n.Dirs)))
		}
		if n.ModTime > 0 {
			t := time.Unix(0, (n.ModTime-116444736000000000)*100)
			detail += "  ·  " + t.Format("2006-01-02 15:04")
		}
		if n.Logical != n.Size {
			detail += "  ·  length " + Size(n.Logical)
		}
	}
	status := m.status
	if m.mode == searching {
		status = "Search: " + m.input + "█"
	}
	lines = append(lines, dim.Render(detail), status,
		dim.Render("↑↓ move  →← open/close  space mark  d recycle  D delete  f files  / search  s sort  ? help  q quit"))
	return lines
}

func (m Model) rowView(i int) string {
	r := m.rows[i]
	n := r.node
	whole := m.root.Size
	if m.list == "" && n.Parent != nil {
		whole = n.Parent.Size
	} else if m.list == "" {
		whole = n.Size
	}

	mark := " "
	if m.marked[n] {
		mark = "*"
	}
	icon := "  "
	if m.list == "" && n.IsDir() && len(n.Children) > 0 {
		icon = "▸ "
		if m.open[n] {
			icon = "▾ "
		}
	}
	name := Clean(n.Name)
	if m.list != "" {
		name = Clean(n.Path())
	}
	if n.IsDir() && !strings.HasSuffix(name, string(filepath.Separator)) && n.Flags&scan.Virtual == 0 {
		name += string(filepath.Separator)
	}
	var tags []string
	for _, t := range []struct {
		flag scan.Flags
		text string
	}{{scan.Link, "link"}, {scan.Denied, "denied"}, {scan.Cloud, "cloud"}, {scan.Hardlink, "hardlink"}, {scan.Mount, "other drive"}} {
		if n.Flags&t.flag != 0 {
			tags = append(tags, t.text)
		}
	}
	suffix := ""
	if len(tags) > 0 {
		suffix = " [" + strings.Join(tags, ",") + "]"
	}

	indent := strings.Repeat("  ", min(r.depth, max(0, (m.width-40)/3)))
	left := fmt.Sprintf("%s %9s %5.1f%% ", mark, Size(n.Size), percent(n.Size, whole))
	b := bar(n.Size, whole, 12)
	if i == m.cursor {
		line := ansi.Truncate(left+b+" "+indent+icon+name+suffix, m.width, "…")
		return selected.Render(line + strings.Repeat(" ", max(0, m.width-lipgloss.Width(line))))
	}
	if n.IsDir() {
		name = dirStyle.Render(name)
	}
	if m.marked[n] {
		left = warn.Render(left)
	}
	return left + barStyle.Render(b) + " " + indent + icon + name + dim.Render(suffix)
}

func (m Model) confirmView() []string {
	head := title.Render("Move to the " + remove.BinName + "?")
	if m.permanent {
		head = danger.Render("PERMANENTLY DELETE? This cannot be undone.")
	}
	lines := []string{head, ""}
	var total int64
	for _, n := range m.targets {
		total += n.Size
	}
	show := max(1, (m.height-10)/2)
	for i, n := range m.targets {
		if i == show {
			lines = append(lines, fmt.Sprintf("  … and %d more", len(m.targets)-show))
			break
		}
		lines = append(lines, fmt.Sprintf("  %9s  %s", Size(n.Size), Clean(n.Path())))
		if w := remove.Warning(n.Path()); w != "" {
			lines = append(lines, warn.Render("             ! "+w))
		}
	}
	lines = append(lines, "", fmt.Sprintf("%d item(s), %s", len(m.targets), Size(total)))
	if len(m.refused) > 0 {
		lines = append(lines, warn.Render(fmt.Sprintf("%d protected item(s) left out: %s", len(m.refused), m.refused[0])))
	}
	if m.stale {
		lines = append(lines, warn.Render("Sizes come from a saved scan. Whatever is in there now goes."))
	}
	lines = append(lines, "")
	switch {
	case m.mode == deleting:
		lines = append(lines, "Deleting…")
	case m.permanent:
		lines = append(lines, "Type "+danger.Render("delete")+" and press Enter (Esc cancels): "+m.input+"█")
	default:
		lines = append(lines, "y to confirm, any other key cancels")
	}
	return lines
}

func (m Model) errorView() []string {
	lines := []string{title.Render("Folders that could not be read"), dim.Render("Run from an admin terminal to see more. Any key returns."), ""}
	if len(m.failed) == 0 {
		return append(lines, "None.")
	}
	for _, f := range m.failed[:min(len(m.failed), max(1, m.height-4))] {
		lines = append(lines, Clean(f))
	}
	return lines
}

const help = `sizetree keys

  ↑ ↓  k j        move              PgUp PgDn  g G   page, top, bottom
  → l  Enter      open folder       ← h              close, or go to parent
  s               sort: size, name, items, newest
  f               500 largest files anywhere
  /               search, biggest first: words .mp4 type:video >1gb older:1y -word
  Enter on a list result shows it in the tree. Esc goes back.

  space           mark several      Esc              clear marks
  d               move to the Recycle Bin or Trash
  D               delete permanently (type "delete")
  o               show in the file manager
  r               rescan the selected folder
  e               folders that could not be read
  q               quit

The last scan is shown at once, then replaced when the new one finishes.
Sizes are space used on disk. Links and junctions are never followed.

Any key returns.`
