//go:build cgo

package gui

import (
	"cmp"
	"fmt"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/Starmarine06/sizetree/internal/remove"
	"github.com/Starmarine06/sizetree/internal/scan"
	"github.com/Starmarine06/sizetree/internal/shell"
	"github.com/Starmarine06/sizetree/internal/ui"
)

const listLimit = 500

// typingPause is how long the search box must be quiet before searching.
const typingPause = 120 * time.Millisecond

var (
	typeChoices = []string{"All types", "video", "image", "audio", "archive", "game", "document", "code", "program", "other", "folder"}
	sizeChoices = []string{"Any size", ">10 MB", ">100 MB", ">1 GB", ">10 GB"}
)

type view struct {
	s   *session
	win fyne.Window

	tree    *keyTree
	list    *keyList
	blocks  *mapView
	mapPane *fyne.Container
	legend  *fyne.Container
	crumbs  *widget.Label
	about   *widget.Label // the block under the pointer
	body    *fyne.Container
	columns *fyne.Container
	drives  *fyne.Container
	header  *fyne.Container // everything above the results
	search  *searchEntry
	kind    *widget.Select
	atLeast *widget.Select
	matches *widget.Label
	status  *widget.Label

	trash, erase, rescan *widget.Button

	selected string // path of the highlighted row
	found    []*scan.Node
	listing  bool // search results are showing
	mapping  bool // the map, not the tree, is behind them
	quiet    bool // the search controls are being reset
	query    string
	mapAt    string    // path of the folder the map shows
	opened   bool      // the top folder has been expanded once
	spaces   time.Time // when drive space was last read

	counted     *scan.Node // folder the legend adds up
	countedSize int64
}

func newView(s *session, win fyne.Window) *view {
	v := &view{s: s, win: win, status: widget.NewLabel(""), matches: widget.NewLabel(""),
		crumbs: widget.NewLabel(""), about: widget.NewLabel("")}
	v.status.Truncation, v.matches.Truncation = fyne.TextTruncateEllipsis, fyne.TextTruncateEllipsis
	v.crumbs.Truncation, v.about.Truncation = fyne.TextTruncateEllipsis, fyne.TextTruncateEllipsis
	v.crumbs.TextStyle = fyne.TextStyle{Bold: true}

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
				label := n.Name
				if n.Parent != nil {
					label += "   —   " + n.Parent.Path()
				}
				o.(*row).show(n, label, share)
			}
		},
	}
	v.list.ExtendBaseWidget(v.list)
	v.list.OnSelected = func(i widget.ListItemID) {
		if i < len(v.found) {
			v.selected = v.found[i].Path()
		}
	}

	v.blocks = newMapView(v)
	v.legend = container.NewHBox()
	up := widget.NewButtonWithIcon("Up", theme.MoveUpIcon(), v.zoomOut)
	v.mapPane = container.NewBorder(
		container.NewBorder(nil, nil, up, nil, v.crumbs),
		container.NewVBox(v.about, container.NewHScroll(v.legend)), nil, nil, v.blocks)
	v.body = container.NewStack(v.tree)

	v.search = &searchEntry{escape: v.back, down: func() {
		if v.listing && len(v.found) > 0 {
			win.Canvas().Focus(v.list)
			v.list.Select(0)
		}
	}}
	v.search.ExtendBaseWidget(v.search)
	v.search.SetPlaceHolder("Search:  holiday .mp4  >1gb")
	v.search.OnChanged = func(string) { v.apply(typingPause) }
	v.search.OnSubmitted = func(string) { v.apply(0) }
	help := widget.NewButtonWithIcon("", theme.HelpIcon(), func() {
		text := widget.NewLabelWithStyle(scan.SearchHelp, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
		dialog.ShowCustom("Searching", "Close", text, win)
	})
	v.kind = widget.NewSelect(typeChoices, nil)
	v.atLeast = widget.NewSelect(sizeChoices, nil)
	v.kind.SetSelectedIndex(0)
	v.atLeast.SetSelectedIndex(0)
	v.kind.OnChanged = func(string) { v.apply(0) }
	v.atLeast.OnChanged = func(string) { v.apply(0) }

	v.rescan = widget.NewButtonWithIcon("Rescan", theme.ViewRefreshIcon(), s.refresh)
	treeButton := widget.NewButtonWithIcon("Tree", theme.FolderIcon(), v.showTree)
	mapButton := widget.NewButtonWithIcon("Map", theme.GridIcon(), v.showMap)
	largest := widget.NewButtonWithIcon("Largest files", theme.ListIcon(), func() {
		v.reset()
		v.showList("")
	})
	v.trash = widget.NewButtonWithIcon("Move to "+remove.BinName, theme.DeleteIcon(), func() { v.askDelete(false) })
	v.erase = widget.NewButtonWithIcon("Delete for good", theme.CancelIcon(), func() { v.askDelete(true) })
	v.erase.Importance = widget.DangerImportance
	sorting := widget.NewSelect([]string{"Size", "Name", "Items", "Newest"}, nil)
	sorting.SetSelectedIndex(int(scan.BySize))
	sorting.OnChanged = func(string) { s.sortBy(scan.SortKey(sorting.SelectedIndex())) }

	bar := container.NewBorder(nil, nil,
		container.NewHBox(treeButton, mapButton, largest, v.rescan),
		container.NewHBox(v.trash, v.erase),
		container.NewBorder(nil, nil, nil, help, v.search))
	filters := container.NewBorder(nil, nil,
		container.NewHBox(v.kind, v.atLeast, widget.NewLabel("Tree order"), sorting), nil, v.matches)
	tint := canvas.NewHorizontalGradient(color.NRGBA{R: 0x7c, G: 0x3a, B: 0xed, A: 0x50},
		color.NRGBA{R: 0x06, G: 0xb6, B: 0xd4, A: 0x50})
	top := container.NewStack(tint, container.NewPadded(container.NewVBox(bar, filters)))

	v.columns = container.NewBorder(nil, nil, widget.NewLabelWithStyle("Name", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		rowColumns(heading("Share"), heading("Size"), heading("Items")))
	v.drives = container.NewGridWithColumns(1)

	v.header = container.NewVBox(top, v.drives, v.columns, widget.NewSeparator())
	win.SetContent(container.NewBorder(v.header, v.status, nil, nil, v.body))
	v.shortcuts()
	s.changed = v.update
	s.searched = v.results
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
		v.back()
	case fyne.KeyBackspace:
		if !v.mapping || v.listing {
			return false
		}
		v.zoomOut()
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
	if time.Since(v.spaces) > 2*time.Second {
		v.spaces = time.Now()
		v.showDrives()
	}
	if s.root == nil {
		return
	}
	switch {
	case v.listing:
		s.search(v.query, 0)
		v.list.Refresh()
	case v.mapping:
		v.drawMap()
	default:
		v.tree.Refresh()
		if !v.opened {
			v.opened = true
			if top := s.children(""); len(top) == 1 {
				v.tree.OpenBranch(top[0])
			}
		}
	}
}

// showDrives draws how full each drive is.
func (v *view) showDrives() {
	var cells []fyne.CanvasObject
	for _, d := range scan.Drives(false) {
		if d.Total == 0 {
			continue
		}
		used := float64(d.Total-d.Free) / float64(d.Total)
		c := rgb(0x22c55e)
		if used > 0.9 {
			c = rgb(0xef4444)
		} else if used > 0.7 {
			c = rgb(0xf59e0b)
		}
		label := widget.NewLabel(fmt.Sprintf("%s   %s free of %s", d.Root, ui.Size(int64(d.Free)), ui.Size(int64(d.Total))))
		label.Truncation = fyne.TextTruncateEllipsis
		track := canvas.NewRectangle(color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0x40})
		fill := canvas.NewRectangle(c)
		track.CornerRadius, fill.CornerRadius = 4, 4
		bar := container.New(&share{part: float32(used)}, track, fill)
		cells = append(cells, container.NewPadded(container.NewVBox(label, bar)))
	}
	v.drives.Layout = layout.NewGridLayout(max(1, min(4, len(cells))))
	v.drives.Objects = cells
	v.drives.Refresh()
	v.relayout()
}

// relayout makes room when something above the results changes height.
func (v *view) relayout() {
	v.header.Refresh()
	if c := v.win.Content(); c != nil {
		c.Refresh()
	}
}

// tick keeps the progress line moving during a scan.
func (v *view) tick() {
	if v.s.scanning {
		v.status.SetText(v.s.summary())
	}
}

// apply searches for what the box and the filters say now, or leaves the
// results when they are all empty.
func (v *view) apply(pause time.Duration) {
	if v.quiet {
		return
	}
	q := v.search.Text
	if v.kind.SelectedIndex() > 0 {
		q += " type:" + v.kind.Selected
	}
	if v.atLeast.SelectedIndex() > 0 {
		q += " " + strings.ReplaceAll(v.atLeast.Selected, " ", "")
	}
	if strings.TrimSpace(q) == "" {
		if v.listing {
			v.back()
		}
		return
	}
	v.startList(q, pause)
}

// reset empties the search box and the filters without searching.
func (v *view) reset() {
	v.quiet = true
	v.search.SetText("")
	v.kind.SetSelectedIndex(0)
	v.atLeast.SetSelectedIndex(0)
	v.quiet = false
}

func (v *view) showList(query string) { v.startList(query, 0) }

func (v *view) startList(query string, pause time.Duration) {
	if v.s.root == nil {
		return
	}
	v.query, v.selected = query, ""
	v.list.UnselectAll()
	if !v.listing {
		v.listing, v.found = true, nil
		v.body.Objects = []fyne.CanvasObject{v.list}
		v.body.Refresh()
	}
	v.matches.SetText("Searching…")
	v.s.search(query, pause)
}

// results shows what the search found.
func (v *view) results() {
	if !v.listing {
		return
	}
	res := v.s.result
	v.found = res.Nodes
	v.list.Refresh()
	v.list.ScrollToTop()
	text := fmt.Sprintf("%s matches, %s", ui.Count(int64(res.Count)), ui.Size(res.Size))
	if res.Count == 0 {
		text = "Nothing matches"
	} else if res.Count == 1 {
		text = "1 match, " + ui.Size(res.Size)
	} else if res.Count > len(res.Nodes) {
		text += fmt.Sprintf(" · the %d biggest are listed", len(res.Nodes))
	}
	if res.Close {
		text = "No exact match, showing near spellings · " + text
	}
	v.matches.SetText(text)
}

// back leaves the search results for the tree or the map.
func (v *view) back() {
	if !v.listing {
		v.reset()
		return
	}
	v.listing, v.selected = false, ""
	v.s.stopSearch()
	v.reset()
	v.matches.SetText("")
	v.list.UnselectAll()
	if v.mapping {
		v.body.Objects = []fyne.CanvasObject{v.mapPane}
	} else {
		v.tree.UnselectAll()
		v.body.Objects = []fyne.CanvasObject{v.tree}
	}
	v.body.Refresh()
	v.update()
}

func (v *view) showTree() {
	v.mapping = false
	v.columns.Show()
	v.relayout()
	if v.listing {
		v.back()
		return
	}
	v.body.Objects = []fyne.CanvasObject{v.tree}
	v.body.Refresh()
	v.update()
}

// showMap opens the map on the selected folder, or where it was left.
func (v *view) showMap() {
	if v.s.root == nil {
		return
	}
	if n := v.s.node(v.selected); n != nil && !v.mapping {
		if !n.IsDir() {
			n = n.Parent
		}
		v.mapAt = n.Path()
	}
	v.mapping = true
	v.columns.Hide()
	v.relayout()
	if v.listing {
		v.back()
		return
	}
	v.body.Objects = []fyne.CanvasObject{v.mapPane}
	v.body.Refresh()
	v.update()
}

// mapFolder is the folder the map shows: the one asked for, or the nearest one
// still there.
func (v *view) mapFolder() *scan.Node {
	for p := v.mapAt; p != ""; {
		if n := v.s.node(p); n != nil && n.IsDir() {
			return n
		}
		up := filepath.Dir(p)
		if up == p {
			break
		}
		p = up
	}
	return v.s.root
}

func (v *view) drawMap() {
	n := v.mapFolder()
	v.mapAt = n.Path()
	title := v.mapAt
	if title == "" {
		title = "All drives"
	}
	v.crumbs.SetText(fmt.Sprintf("%s   %s      click to select, double click to open", ui.Clean(title), ui.Size(n.Size)))
	v.blocks.show(n)
	if n == v.counted && n.Size == v.countedSize {
		return
	}
	v.counted, v.countedSize = n, n.Size
	sizes := scan.Breakdown(n)
	order := make([]scan.Category, 0, scan.Categories)
	for c := range scan.Categories {
		if sizes[c] > 0 {
			order = append(order, c)
		}
	}
	slices.SortFunc(order, func(a, b scan.Category) int { return cmp.Compare(sizes[b], sizes[a]) })
	v.legend.Objects = nil
	for _, c := range order {
		b := widget.NewButtonWithIcon(c.String()+"  "+ui.Size(sizes[c]), swatches[c], func() { v.kind.SetSelected(c.String()) })
		b.Importance = widget.LowImportance
		v.legend.Add(b)
	}
	v.legend.Refresh()
}

// describe says what a block on the map is.
func (v *view) describe(n *scan.Node) {
	v.about.SetText(fmt.Sprintf("%s   %s", ui.Size(n.Size), ui.Clean(n.Path())))
}

func (v *view) zoom(n *scan.Node) {
	if !n.IsDir() || len(n.Children) == 0 {
		return
	}
	v.mapAt, v.selected = n.Path(), ""
	v.drawMap()
}

func (v *view) zoomOut() {
	n := v.mapFolder()
	if n == nil || n.Parent == nil {
		return
	}
	v.selected = n.Path()
	v.mapAt = n.Parent.Path()
	v.drawMap()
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
	v.selected = path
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
	if v.listing || v.mapping {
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
	r := &row{view: v, check: widget.NewCheck("", nil), icon: widget.NewIcon(folderIcon),
		name: widget.NewLabel("template"), size: widget.NewLabel(""), count: widget.NewLabel("")}
	r.name.Truncation = fyne.TextTruncateEllipsis
	r.size.Alignment, r.count.Alignment = fyne.TextAlignTrailing, fyne.TextAlignTrailing
	r.fill = canvas.NewRectangle(color.Transparent)
	back := canvas.NewRectangle(color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0x30})
	r.fill.CornerRadius, back.CornerRadius = 4, 4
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
		r.fill.FillColor = heat(part)
		r.icon.SetResource(folderIcon)
		r.count.SetText(ui.Count(int64(n.Files) + int64(n.Dirs)))
	} else {
		kind := scan.CategoryOf(n.Name)
		r.fill.FillColor = categoryColors[kind]
		r.icon.SetResource(fileIcons[kind])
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
