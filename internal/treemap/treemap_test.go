package treemap

import (
	"math"
	"testing"

	"github.com/Starmarine06/sizetree/internal/scan"
)

func node(size int64, kids ...*scan.Node) *scan.Node {
	n := &scan.Node{Name: "n", Size: size}
	if len(kids) > 0 {
		n.Flags = scan.Dir
		for _, c := range kids {
			c.Parent = n
			n.Size += c.Size
		}
		n.Children = kids
	}
	return n
}

func TestLayout(t *testing.T) {
	root := node(0, node(600), node(0, node(200), node(100)), node(100), node(0))
	area := Rect{0, 0, 400, 300}
	cells := Layout(root, area)
	var top float64
	for i, a := range cells {
		if a.X < -0.01 || a.Y < -0.01 || a.X+a.W > 400.01 || a.Y+a.H > 300.01 {
			t.Fatal("outside", a.Rect)
		}
		if a.Depth == 0 {
			share := float64(a.W*a.H) / (400 * 300)
			if math.Abs(share-float64(a.Node.Size)/float64(root.Size)) > 0.001 {
				t.Fatal("wrong share", a.Node.Size, share)
			}
			top += share
		}
		for _, b := range cells[i+1:] {
			if a.Depth != b.Depth {
				continue
			}
			w := min(a.X+a.W, b.X+b.W) - max(a.X, b.X)
			h := min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
			if w > 0.01 && h > 0.01 {
				t.Fatal("overlap", a.Rect, b.Rect)
			}
		}
	}
	if math.Abs(top-1) > 0.001 || len(cells) != 5 { // the empty file has no block
		t.Fatal(top, len(cells))
	}
}
