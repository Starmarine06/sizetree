//go:build cgo

package gui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
)

// Available reports whether this build has the window.
const Available = true

// Run opens the window and returns when it is closed.
func Run(roots []string, cacheFile string, showSaved bool) error {
	a := app.NewWithID("io.github.sizetree")
	a.Settings().SetTheme(newTheme())
	win := a.NewWindow("sizetree")
	win.Resize(fyne.NewSize(1200, 760))

	s := newSession(roots, cacheFile, showSaved)
	s.post = fyne.Do
	v := newView(s, win)
	win.SetCloseIntercept(func() {
		s.close()
		win.Close()
	})

	a.Lifecycle().SetOnStarted(func() {
		s.start()
		go func() {
			for range time.Tick(200 * time.Millisecond) {
				fyne.Do(v.tick)
			}
		}()
	})
	win.ShowAndRun()
	return nil
}
