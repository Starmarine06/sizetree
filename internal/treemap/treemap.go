// Package treemap lays a size tree out as nested blocks, each as big as its
// share of the space.
package treemap

import "github.com/Starmarine06/sizetree/internal/scan"

// Rect is an area of the window.
type Rect struct{ X, Y, W, H float32 }

// Contains reports whether the point is inside.
func (r Rect) Contains(x, y float32) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

// Cell is one block of the map.
type Cell struct {
	Rect
	Node   *scan.Node
	Depth  int  // 0 for the folder's own children
	Branch int  // which of those children this is in
	Framed bool // a folder with its contents drawn inside, under a title strip
}

const (
	// Header is the height of a framed folder's title strip.
	Header = 16
	gap    = 2
	// Blocks smaller than this are not drawn.
	smallest = 12
)

// Layout places the contents of root in area. Cells come parents first, so
// painting them in order is right and the last one holding a point is the
// deepest.
func Layout(root *scan.Node, area Rect) []Cell {
	var cells []Cell
	fill(&cells, root, area, 0, 0)
	return cells
}

func fill(cells *[]Cell, folder *scan.Node, area Rect, depth, branch int) {
	if area.W < 3 || area.H < 3 || folder.Size <= 0 {
		return
	}
	kids := folder.Sorted(scan.BySize)
	scale := float64(area.W) * float64(area.H) / float64(folder.Size)
	// The tail too small to see keeps its space, as bare background.
	n := 0
	for n < len(kids) && float64(kids[n].Size)*scale >= smallest {
		n++
	}
	areas := make([]float64, n)
	for i := range areas {
		areas[i] = float64(kids[i].Size) * scale
	}
	for i, r := range squarify(areas, area) {
		b := branch
		if depth == 0 {
			b = i
		}
		k := kids[i]
		c := Cell{Rect: r, Node: k, Depth: depth, Branch: b}
		c.Framed = k.IsDir() && len(k.Children) > 0 && r.W >= 48 && r.H >= Header+20
		*cells = append(*cells, c)
		if c.Framed {
			inner := Rect{r.X + gap, r.Y + Header, r.W - 2*gap, r.H - Header - gap}
			fill(cells, k, inner, depth+1, b)
		}
	}
}

// squarify divides area into one rectangle per value, keeping them as close to
// square as it can. The values are areas, biggest first.
func squarify(areas []float64, area Rect) []Rect {
	out := make([]Rect, 0, len(areas))
	x, y, w, h := float64(area.X), float64(area.Y), float64(area.W), float64(area.H)
	for i := 0; i < len(areas); {
		side := min(w, h)
		if side <= 0 {
			break
		}
		// Grow the row while its worst shape keeps improving.
		sum, best, end := 0.0, 0.0, i
		for end < len(areas) {
			s := sum + areas[end]
			worst := max(side*side*areas[i]/(s*s), s*s/(side*side*areas[end]))
			if end > i && worst > best {
				break
			}
			sum, best, end = s, worst, end+1
		}
		thick := sum / side
		at := 0.0
		for ; i < end; i++ {
			long := areas[i] / thick
			if w >= h { // a column at the left
				out = append(out, Rect{float32(x), float32(y + at), float32(thick), float32(long)})
			} else { // a row at the top
				out = append(out, Rect{float32(x + at), float32(y), float32(long), float32(thick)})
			}
			at += long
		}
		if w >= h {
			x, w = x+thick, w-thick
		} else {
			y, h = y+thick, h-thick
		}
	}
	return out
}
