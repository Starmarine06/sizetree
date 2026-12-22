//go:build cgo

package gui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/Starmarine06/sizetree/internal/treemap"
)

// Set SIZETREE_SHOTS to a folder to keep pictures of the window.
func TestView(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Games", "world.pak"), 6<<20)
	write(t, filepath.Join(dir, "Games", "textures.pak"), 3<<20)
	write(t, filepath.Join(dir, "Videos", "clip.mp4"), 4<<20)
	write(t, filepath.Join(dir, "notes.txt"), 4096)

	a := test.NewApp()
	defer a.Quit()
	a.Settings().SetTheme(newTheme())
	win := test.NewWindow(nil)
	defer win.Close()
	win.Resize(fyne.NewSize(1100, 500))

	s, step := queued([]string{dir}, "", false)
	v := newView(s, win)
	s.start()
	step()
	win.Resize(fyne.NewSize(1100, 500))

	top := s.children("")[0]
	if !v.tree.IsBranchOpen(top) {
		t.Fatal("top folder not open")
	}
	games := s.children(top)[0]
	v.tree.OpenBranch(games)
	v.tree.Select(games)
	if v.selected != games {
		t.Fatal("selection not tracked")
	}
	shoot := func(name string) {
		out := os.Getenv("SIZETREE_SHOTS")
		if out == "" {
			return
		}
		f, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, win.Canvas().Capture())
	}
	shoot("tree")

	v.askDelete(true)
	if !s.held || win.Canvas().Overlays().Top() == nil {
		t.Fatal("no confirmation shown")
	}
	shoot("confirm")
	win.Canvas().Overlays().Remove(win.Canvas().Overlays().Top())
	s.release()

	// Keys must work while the tree has the keyboard, as after a click.
	overlay := func() fyne.CanvasObject { return win.Canvas().Overlays().Top() }
	dismiss := func() {
		win.Canvas().Overlays().Remove(overlay())
		s.release()
	}
	win.Canvas().Focus(v.tree)
	if win.Canvas().Focused() != fyne.Focusable(v.tree) {
		t.Fatal("tree did not take focus")
	}
	v.selected = games
	win.Canvas().Focused().TypedKey(&fyne.KeyEvent{Name: fyne.KeyDelete})
	if overlay() == nil {
		t.Fatal("Delete key did nothing")
	}
	dismiss()
	v.cut(&fyne.ShortcutCut{Secondary: true})
	if overlay() == nil {
		t.Fatal("Shift+Delete did nothing")
	}
	dismiss()
	v.cut(&fyne.ShortcutCut{})
	if overlay() != nil {
		t.Fatal("Ctrl+X asked to delete")
	}

	v.showList("")
	step()
	if len(v.found) != 4 || v.found[0].Name != "world.pak" {
		t.Fatal("largest files wrong", len(v.found))
	}
	shoot("largest")
	v.jump(v.found[0].Path())
	if v.listing || v.selected != v.found[0].Path() {
		t.Fatal("did not jump to the file")
	}

	// Typing searches without Enter, and emptying the box goes back.
	v.search.SetText("pak textur")
	step()
	if !v.listing || len(v.found) != 1 || v.found[0].Name != "textures.pak" {
		t.Fatal("typed search wrong", len(v.found))
	}
	shoot("search")
	v.search.SetText("")
	if v.listing {
		t.Fatal("empty box kept the results")
	}
	v.kind.SetSelected("video")
	step()
	if len(v.found) != 1 || v.found[0].Name != "clip.mp4" {
		t.Fatal("type filter wrong", len(v.found))
	}

	v.showMap()
	v.selected = ""
	v.mapAt = top
	v.drawMap()
	win.Resize(fyne.NewSize(1100, 500))
	if v.listing || len(v.blocks.cells) < 6 || len(v.legend.Objects) != 3 {
		t.Fatal("map wrong", len(v.blocks.cells), len(v.legend.Objects))
	}
	shoot("map")
	var pak treemap.Cell
	for _, c := range v.blocks.cells {
		if c.Node.Name == "world.pak" {
			pak = c
		}
	}
	middle := fyne.NewPos(pak.X+pak.W/2, pak.Y+pak.H/2)
	v.blocks.Tapped(&fyne.PointEvent{Position: middle})
	if filepath.Base(v.selected) != "world.pak" {
		t.Fatal("click selected", v.selected)
	}
	v.blocks.DoubleTapped(&fyne.PointEvent{Position: middle})
	if v.mapAt != games {
		t.Fatal("did not open the folder", v.mapAt)
	}
	v.key(&fyne.KeyEvent{Name: fyne.KeyBackspace})
	if v.mapAt != top {
		t.Fatal("did not go up", v.mapAt)
	}
}
