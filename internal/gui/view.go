//go:build cgo

package gui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"sizetree/internal/remove"
	"sizetree/internal/scan"
	"sizetree/internal/shell"
	"sizetree/internal/ui"
)

const listLimit = 500

type view struct {
	s   *session
	win fyne.Window

	tree   *keyTree
	list   *keyList
	body   *fyne.Container
	search *widget.Entry
	drives *widget.Label
	status *widget.Label

	trash, erase, rescan *widget.Button

	selected string // path of the highlighted row
	found    []*scan.Node
	listing  bool
	query    string
	opened   bool      // the top folder has been expanded once
	spaces   time.Time // when drive space was last read
}

func newView(s *session, win fyne.Window) *view {
	v := &view{s: s, win: win, drives: widget.NewLabel(""), status: widget.NewLabel("")}
	v.drives.Truncation, v.status.Truncation = fyne.TextTruncateEllipsis, fyne.TextTruncateEllipsis

	v.tree = &keyTree{key: v.key}
	v.tree.Tree = widget.Tree{
		ChildUIDs: func(id widget.TreeNodeID) []widget.TreeNodeID { return s.children(id) },
		IsBranch: func(id widget.TreeNodeID) bool {
			if id == "" {
				return true
			}
			n := s.node(id)
			return n != nil && n.IsDir() && len(n.Children) > 0
		},
		CreateNode: func(bool) fyne.CanvasObject { return newRow(v) },
		UpdateNode: func(id widget.TreeNodeID, _ bool, o fyne.CanvasObject) {
			if n := s.node(id); n != nil {
				o.(*row).show(n, n.Name, s.share(n))
			}
		},
	}
	v.tree.ExtendBaseWidget(v.tree)
	v.tree.OnSelected = func(id widget.TreeNodeID) { v.selected = id }

	v.list = &keyList{key: v.key}
	v.list.List = widget.List{
		Length:     func() int { return len(v.found) },
		CreateItem: func() fyne.CanvasObject { return newRow(v) },
		UpdateItem: func(i widget.ListItemID, o fyne.CanvasObject) {
			if i < len(v.found) {
				n := v.found[i]
				share := 0.0
				if s.root.Size > 0 {
					share = float64(n.Size) / float64(s.root.Size)
				}
				o.(*row).show(n, n.Path(), share)
			}
		},
	}
	v.list.ExtendBaseWidget(v.list)
	v.list.OnSelected = func(i widget.ListItemID) {
		if i < len(v.found) {
			v.selected = v.found[i].Path()
		}
	}
	v.body = container.NewStack(v.tree)

	v.search = widget.NewEntry()
	v.search.SetPlaceHolder("Search names, then press Enter")
	v.search.OnSubmitted = func(q string) {
		if q = strings.TrimSpace(q); q != "" {
			v.showList(q)
		}
	}

	v.rescan = widget.NewButtonWithIcon("Rescan", theme.ViewRefreshIcon(), s.refresh)
	largest := widget.NewButtonWithIcon("Largest files", theme.ListIcon(), func() { v.showList("") })
	back := widget.NewButtonWithIcon("Tree", theme.FolderIcon(), v.showTree)
	v.trash = widget.NewButtonWithIcon("Move to "+remove.BinName, theme.DeleteIcon(), func() { v.askDelete(false) })
	v.erase = widget.NewButtonWithIcon("Delete for good", theme.CancelIcon(), func() { v.askDelete(true) })
	v.erase.Importance = widget.DangerImportance
	sorting := widget.NewSelect([]string{"Size", "Name", "Items", "Newest"}, nil)
	sorting.SetSelectedIndex(int(scan.BySize))
	sorting.OnChanged = func(string) { s.sortBy(scan.SortKey(sorting.SelectedIndex())) }

	bar := container.NewBorder(nil, nil,
		container.NewHBox(back, largest, v.rescan, sorting),
		container.NewHBox(v.trash, v.erase), v.search)

	columns := container.NewBorder(nil, nil, widget.NewLabelWithStyle("Name", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		rowColumns(heading("Share of folder"), heading("Size"), heading("Items")))

	win.SetContent(container.NewBorder(container.NewVBox(bar, v.drives, columns, widget.NewSeparator()), v.status, nil, nil, v.body))
	v.shortcuts()
	s.changed = v.update
	return v
}

func heading(text string) *widget.Label {
	return widget.NewLabelWithStyle(text, fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
}

func (v *view) shortcuts() {
	c := v.win.Canvas()
	c.SetOnTypedKey(func(k *fyne.KeyEvent) { v.key(k) })
	// The toolkit reports Shift+Delete as the other way of saying "cut".
	c.AddShortcut(&fyne.ShortcutCut{}, v.cut)
	c.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierShortcutDefault},
		func(fyne.Shortcut) { c.Focus(v.search) })
}

func (v *view) cut(sh fyne.Shortcut) {
	if c, ok := sh.(*fyne.ShortcutCut); ok && c.Secondary {
		v.askDelete(true)
	}
}

// key handles the window's own keys and reports whether it used this one.
func (v *view) key(k *fyne.KeyEvent) bool {
	switch k.Name {
	case fyne.KeyDelete:
		v.askDelete(false)
	case fyne.KeyF5:
		v.s.refresh()
	case fyne.KeyEscape:
		v.showTree()
	default:
		return false
	}
	return true
}

// update redraws after the session changes.
func (v *view) update() {
	s := v.s
	v.status.SetText(s.summary())
	if s.scanning {
		v.rescan.Disable()
	} else {
		v.rescan.Enable()
	}
	for _, b := range []*widget.Button{v.trash, v.erase} {
		if s.root == nil || s.held {
			b.Disable()
		} else {
			b.Enable()
		}
	}
	if s.root == nil {
		return
	}
	if time.Since(v.spaces) > 2*time.Second {
		v.spaces = time.Now()
		var parts []string
		for _, d := range scan.Drives(false) {
			parts = append(parts, fmt.Sprintf("%s  %s free of %s", d.Root, ui.Size(int64(d.Free)), ui.Size(int64(d.Total))))
		}
		v.drives.SetText(strings.Join(parts, "      "))
	}
	if v.listing {
		v.found = scan.Largest(s.root, listLimit, v.query)
		v.list.Refresh()
		return
	}
	v.tree.Refresh()
	if !v.opened {
		v.opened = true
		if top := s.children(""); len(top) == 1 {
			v.tree.OpenBranch(top[0])
		}
	}
}

// tick keeps the progress line moving during a scan.
func (v *view) tick() {
	if v.s.scanning {
		v.status.SetText(v.s.summary())
	}
}

func (v *view) showList(query string) {
	if v.s.root == nil {
		return
	}
	v.listing, v.query, v.selected = true, query, ""
	v.list.UnselectAll()
	v.body.Objects = []fyne.CanvasObject{v.list}
	v.body.Refresh()
	v.list.ScrollToTop()
	v.update()
}

func (v *view) showTree() {
	if !v.listing {
		return
	}
	v.listing = false
	v.search.SetText("")
	v.body.Objects = []fyne.CanvasObject{v.tree}
	v.body.Refresh()
	v.update()
}

// jump shows a path in the tree, opening everything above it.
func (v *view) jump(path string) {
	n := v.s.node(path)
	if n == nil {
		return
	}
	v.showTree()
	var above []string
	for p := n.Parent; p != nil && p.Flags&scan.Virtual == 0; p = p.Parent {
		above = append(above, p.Path())
	}
	for i := len(above) - 1; i >= 0; i-- {
		v.tree.OpenBranch(above[i])
	}
	v.tree.Select(path)
	v.tree.ScrollTo(path)
}

func (v *view) menu(path string, at fyne.Position) {
	n := v.s.node(path)
	if n == nil {
		return
	}
	v.selected = path
	items := []*fyne.MenuItem{
		fyne.NewMenuItem("Show in file manager", func() { shell.Reveal(path) }),
		fyne.NewMenuItem("Copy path", func() { fyne.CurrentApp().Clipboard().SetContent(path) }),
	}
	if v.listing {
		items = append(items, fyne.NewMenuItem("Show in tree", func() { v.jump(path) }))
	}
	items = append(items, fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Move to "+remove.BinName, func() { v.askDelete(false) }),
		fyne.NewMenuItem("Delete for good", func() { v.askDelete(true) }))
	widget.ShowPopUpMenuAtPosition(fyne.NewMenu("", items...), v.win.Canvas(), at)
}

func (v *view) askDelete(permanent bool) {
	s := v.s
	if s.held || s.root == nil {
		return
	}
	req, why := s.ask(v.selected, permanent)
	if why != "" {
		dialog.ShowInformation("Cannot delete", why, v.win)
		return
	}

	lines := []string{}
	for i, p := range req.paths {
		if i == 8 {
			lines = append(lines, fmt.Sprintf("… and %d more", len(req.paths)-i))
			break
		}
		lines = append(lines, fmt.Sprintf("%s    %s", ui.Size(req.sizes[i]), ui.Clean(p)))
		if req.warnings[i] != "" {
			lines = append(lines, "      Warning: "+req.warnings[i])
		}
	}
	lines = append(lines, "", fmt.Sprintf("%d item(s), %s", len(req.paths), ui.Size(req.total)))
	if len(req.refused) > 0 {
		lines = append(lines, fmt.Sprintf("%d protected item(s) left out: %s", len(req.refused), req.refused[0]))
	}
	if s.stale {
		lines = append(lines, "Sizes come from a saved scan. Whatever is in there now goes.")
	}
	text := widget.NewLabel(strings.Join(lines, "\n"))
	text.Wrapping = fyne.TextWrapBreak

	title, verb := "Move to the "+remove.BinName+"?", "Move to "+remove.BinName
	if permanent {
		title, verb = "Permanently delete? This cannot be undone.", "Delete for good"
	}
	var d *dialog.CustomDialog
	confirmed := false
	confirm := widget.NewButton(verb, func() {
		confirmed = true
		d.Hide()
		s.delete(req)
	})
	confirm.Importance = widget.DangerImportance
	content := container.NewVBox(text)
	if permanent {
		word := widget.NewEntry()
		word.SetPlaceHolder("Type delete to enable the button")
		word.OnChanged = func(t string) {
			if t == "delete" {
				confirm.Enable()
			} else {
				confirm.Disable()
			}
		}
		confirm.Disable()
		content.Add(word)
	}
	d = dialog.NewCustomWithoutButtons(title, content, v.win)
	d.SetButtons([]fyne.CanvasObject{widget.NewButton("Cancel", func() { d.Hide() }), confirm})
	s.held = true
	d.SetOnClosed(func() {
		if !confirmed {
			s.release()
			v.update()
		}
	})
	d.Resize(fyne.NewSize(640, 0))
	d.Show()
}

// row is one line of the tree or the list.
type row struct {
	widget.BaseWidget
	view *view
	path string

	check             *widget.Check
	icon              *widget.Icon
	name, size, count *widget.Label
	fill              *canvas.Rectangle
	bar               *share
	box               *fyne.Container
}

func newRow(v *view) *row {
	r := &row{view: v, check: widget.NewCheck("", nil), icon: widget.NewIcon(theme.FileIcon()),
		name: widget.NewLabel("template"), size: widget.NewLabel(""), count: widget.NewLabel("")}
	r.name.Truncation = fyne.TextTruncateEllipsis
	r.size.Alignment, r.count.Alignment = fyne.TextAlignTrailing, fyne.TextAlignTrailing
	r.fill = canvas.NewRectangle(color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 0xff})
	back := canvas.NewRectangle(color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0x40})
	r.bar = &share{}
	r.box = container.NewBorder(nil, nil, container.NewHBox(r.check, r.icon),
		rowColumns(container.New(r.bar, back, r.fill), r.size, r.count), r.name)
	r.ExtendBaseWidget(r)
	return r
}

func (r *row) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.box) }

// TappedSecondary opens the right click menu.
func (r *row) TappedSecondary(e *fyne.PointEvent) { r.view.menu(r.path, e.AbsolutePosition) }

func (r *row) show(n *scan.Node, label string, part float64) {
	s := r.view.s
	r.path = n.Path()
	name := ui.Clean(label)
	for _, t := range []struct {
		flag scan.Flags
		text string
	}{{scan.Link, "link"}, {scan.Denied, "denied"}, {scan.Cloud, "cloud"}, {scan.Hardlink, "hardlink"}, {scan.Mount, "other drive"}} {
		if n.Flags&t.flag != 0 {
			name += "  [" + t.text + "]"
		}
	}
	r.name.SetText(name)
	r.size.SetText(ui.Size(n.Size))
	if n.IsDir() {
		r.icon.SetResource(theme.FolderIcon())
		r.count.SetText(ui.Count(int64(n.Files) + int64(n.Dirs)))
	} else {
		r.icon.SetResource(theme.FileIcon())
		r.count.SetText("")
	}
	r.bar.part = float32(part)
	r.bar.Layout(nil, r.fill.Size())
	r.box.Refresh()

	path := r.path
	r.check.OnChanged = nil
	r.check.SetChecked(s.marked[path])
	r.check.OnChanged = func(on bool) {
		s.mark(path, on)
		r.view.status.SetText(s.summary())
	}
}

// share lays out a bar: the track fills the space and the fill takes part of it.
type share struct {
	part float32
	full fyne.Size
	fill fyne.CanvasObject
}

func (b *share) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(120, 10) }

func (b *share) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 2 {
		b.fill, b.full = objects[1], size
		top := (size.Height - 10) / 2
		objects[0].Resize(fyne.NewSize(size.Width, 10))
		objects[0].Move(fyne.NewPos(0, top))
		objects[1].Move(fyne.NewPos(0, top))
	}
	if b.fill != nil {
		b.fill.Resize(fyne.NewSize(b.full.Width*min(1, max(0, b.part)), 10))
	}
}

// rowColumns gives the headings and every row the same right hand columns.
func rowColumns(bar, size, count fyne.CanvasObject) *fyne.Container {
	wide := func(w float32, o fyne.CanvasObject) fyne.CanvasObject {
		gap := canvas.NewRectangle(color.Transparent)
		gap.SetMinSize(fyne.NewSize(w, 1))
		return container.NewStack(gap, o)
	}
	return container.NewHBox(wide(150, bar), wide(90, size), wide(90, count))
}
