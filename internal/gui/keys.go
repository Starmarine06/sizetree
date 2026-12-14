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
