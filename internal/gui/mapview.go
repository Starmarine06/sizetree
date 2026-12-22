//go:build cgo

package gui

import (
	"image"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"

	"github.com/Starmarine06/sizetree/internal/scan"
	"github.com/Starmarine06/sizetree/internal/treemap"
	"github.com/Starmarine06/sizetree/internal/ui"
)

const maxLabels = 400

// mapView draws one folder as blocks sized by the space they take.
type mapView struct {
	widget.BaseWidget
	view   *view
	folder *scan.Node
	cells  []treemap.Cell

	raster  *canvas.Raster
	labels  *fyne.Container
	outline *canvas.Rectangle // round the selected block
}

var (
	_ fyne.DoubleTappable    = (*mapView)(nil)
	_ fyne.SecondaryTappable = (*mapView)(nil)
	_ fyne.Focusable         = (*mapView)(nil)
	_ desktop.Hoverable      = (*mapView)(nil)
)

func newMapView(v *view) *mapView {
	m := &mapView{view: v, labels: &fyne.Container{}, outline: canvas.NewRectangle(color.Transparent)}
	m.outline.StrokeColor, m.outline.StrokeWidth = color.White, 3
	m.outline.Hide()
	m.raster = canvas.NewRaster(m.paint)
	m.ExtendBaseWidget(m)
	return m
}

func (m *mapView) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(&fyne.Container{Objects: []fyne.CanvasObject{m.raster, m.labels, m.outline}})
}

func (m *mapView) MinSize() fyne.Size { return fyne.NewSize(200, 150) }

func (m *mapView) Resize(size fyne.Size) {
	m.BaseWidget.Resize(size)
	m.raster.Resize(size)
	m.labels.Resize(size)
	m.redraw()
}

// show draws folder. It must be called again whenever the tree changes.
func (m *mapView) show(folder *scan.Node) {
	m.folder = folder
	m.redraw()
}

func (m *mapView) redraw() {
	size := m.Size()
	m.cells = nil
	if m.folder != nil {
		m.cells = treemap.Layout(m.folder, treemap.Rect{W: size.Width, H: size.Height})
	}
	m.labels.Objects = m.labels.Objects[:0]
	for _, c := range m.cells {
		if len(m.labels.Objects) >= maxLabels {
			break
		}
		if c.W < 56 || c.H < treemap.Header {
			continue
		}
		name := c.Node.Name
		if c.Framed || c.H < 34 {
			m.label(name+"  "+ui.Size(c.Node.Size), c.X+4, c.Y+1, c.W-8, true)
			continue
		}
		m.label(name, c.X+4, c.Y+2, c.W-8, true)
		m.label(ui.Size(c.Node.Size), c.X+4, c.Y+17, c.W-8, false)
	}
	m.mark()
	m.raster.Refresh()
	m.labels.Refresh()
}

func (m *mapView) label(text string, x, y, width float32, bold bool) {
	style := fyne.TextStyle{Bold: bold}
	text = fit(ui.Clean(text), width, 11, style)
	if text == "" {
		return
	}
	t := canvas.NewText(text, color.White)
	t.TextSize, t.TextStyle = 11, style
	t.Move(fyne.NewPos(x, y))
	t.Resize(t.MinSize())
	m.labels.Objects = append(m.labels.Objects, t)
}

// fit shortens text to width.
func fit(text string, width, size float32, style fyne.TextStyle) string {
	wide := func(s string) float32 { return fyne.MeasureText(s, size, style).Width }
	// No glyph is narrower than this, so longer names can be cut at once.
	runes := []rune(text)
	if most := int(width/2) + 1; len(runes) > most {
		runes = runes[:most]
	} else if wide(text) <= width {
		return text
	}
	for len(runes) > 1 {
		runes = runes[:len(runes)-1]
		if s := string(runes) + "…"; wide(s) <= width {
			return s
		}
	}
	return ""
}

// paint fills the blocks, shaded from a light top left to a dark bottom right.
func (m *mapView) paint(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	size := m.Size()
	if size.Width <= 0 || size.Height <= 0 {
		return img
	}
	sx, sy := float32(w)/size.Width, float32(h)/size.Height
	for _, c := range m.cells {
		base := cellColor(c)
		r := image.Rect(int(c.X*sx), int(c.Y*sy), int((c.X+c.W)*sx), int((c.Y+c.H)*sy))
		// A dark line separates neighbours.
		if r.Dx() > 3 && r.Dy() > 3 {
			r.Max.X, r.Max.Y = r.Max.X-1, r.Max.Y-1
		}
		r = r.Intersect(img.Rect)
		if r.Empty() {
			continue
		}
		span := float32(r.Dx() + r.Dy())
		for y := r.Min.Y; y < r.Max.Y; y++ {
			p := img.Pix[img.PixOffset(r.Min.X, y):]
			for x := range r.Dx() {
				shade := float32(1)
				if !c.Framed {
					shade = 1.18 - 0.5*float32(x+y-r.Min.Y)/span
				}
				p[4*x] = uint8(min(255, float32(base.R)*shade))
				p[4*x+1] = uint8(min(255, float32(base.G)*shade))
				p[4*x+2] = uint8(min(255, float32(base.B)*shade))
				p[4*x+3] = 0xff
			}
		}
	}
	return img
}

// cellColor colors files by what they are and folders by where they are.
func cellColor(c treemap.Cell) color.NRGBA {
	if !c.Node.IsDir() {
		k := categoryColors[scan.CategoryOf(c.Node.Name)]
		return darker(k, 0.85)
	}
	k := branchColors[c.Branch%len(branchColors)]
	if c.Framed {
		return darker(k, max(0.35, 0.75-0.1*float32(c.Depth)))
	}
	return k
}

func darker(c color.NRGBA, by float32) color.NRGBA {
	return color.NRGBA{R: uint8(float32(c.R) * by), G: uint8(float32(c.G) * by), B: uint8(float32(c.B) * by), A: 0xff}
}

// at is the deepest block holding the point.
func (m *mapView) at(p fyne.Position) (treemap.Cell, bool) {
	for i := len(m.cells) - 1; i >= 0; i-- {
		if m.cells[i].Contains(p.X, p.Y) {
			return m.cells[i], true
		}
	}
	return treemap.Cell{}, false
}

// mark outlines the selected item, if it is on the map.
func (m *mapView) mark() {
	m.outline.Hide()
	for _, c := range m.cells {
		if m.view.selected != "" && c.Node.Path() == m.view.selected {
			m.outline.Move(fyne.NewPos(c.X, c.Y))
			m.outline.Resize(fyne.NewSize(c.W, c.H))
			m.outline.Show()
			break
		}
	}
	m.outline.Refresh()
}

func (m *mapView) choose(p fyne.Position) (treemap.Cell, bool) {
	if c := fyne.CurrentApp().Driver().CanvasForObject(m); c != nil {
		c.Focus(m)
	}
	cell, ok := m.at(p)
	m.view.selected = ""
	if ok {
		m.view.selected = cell.Node.Path()
		m.view.describe(cell.Node)
	}
	m.mark()
	return cell, ok
}

func (m *mapView) Tapped(e *fyne.PointEvent) { m.choose(e.Position) }

// DoubleTapped opens the folder under the pointer, one level at a time.
func (m *mapView) DoubleTapped(e *fyne.PointEvent) {
	cell, ok := m.at(e.Position)
	if !ok {
		return
	}
	n := cell.Node
	for n.Parent != nil && n.Parent != m.folder {
		n = n.Parent
	}
	m.view.zoom(n)
}

func (m *mapView) TappedSecondary(e *fyne.PointEvent) {
	if cell, ok := m.choose(e.Position); ok {
		m.view.menu(cell.Node.Path(), e.AbsolutePosition)
	}
}

func (m *mapView) MouseIn(e *desktop.MouseEvent) { m.MouseMoved(e) }

func (m *mapView) MouseMoved(e *desktop.MouseEvent) {
	if cell, ok := m.at(e.Position); ok {
		m.view.describe(cell.Node)
	}
}

func (m *mapView) MouseOut() {
	if n := m.view.s.node(m.view.selected); n != nil {
		m.view.describe(n)
	}
}

func (m *mapView) FocusGained()   {}
func (m *mapView) FocusLost()     {}
func (m *mapView) TypedRune(rune) {}

func (m *mapView) TypedKey(e *fyne.KeyEvent) { m.view.key(e) }
