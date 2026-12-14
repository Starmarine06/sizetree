//go:build !cgo

package gui

import "errors"

// Available reports whether this build has the window.
const Available = false

// Run fails in builds made without a C compiler.
func Run([]string, string, bool) error {
	return errors.New("this build has no window, build with CGO_ENABLED=1")
}
