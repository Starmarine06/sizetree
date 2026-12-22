//go:build cgo

package gui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// The tree and list take keyboard focus when clicked, so they have to pass the
// window's own keys on.

type keyTree struct {
	widget.Tree
	key func(*fyne.KeyEvent) bool
}

func (t *keyTree) TypedKey(e *fyne.KeyEvent) {
	if !t.key(e) {
		t.Tree.TypedKey(e)
	}
}

type keyList struct {
	widget.List
	key func(*fyne.KeyEvent) bool
}

func (l *keyList) TypedKey(e *fyne.KeyEvent) {
	if !l.key(e) {
		l.List.TypedKey(e)
	}
}

// searchEntry is the search box. Escape empties it and Down goes to the results.
type searchEntry struct {
	widget.Entry
	escape, down func()
}

func (s *searchEntry) TypedKey(e *fyne.KeyEvent) {
	switch e.Name {
	case fyne.KeyEscape:
		s.escape()
	case fyne.KeyDown:
		s.down()
	default:
		s.Entry.TypedKey(e)
	}
}
