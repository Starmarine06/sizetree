//go:build cgo

package gui

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"

	"github.com/Starmarine06/sizetree/internal/scan"
)

func rgb(hex uint32) color.NRGBA {
	return color.NRGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: 0xff}
}

var categoryColors = [scan.Categories]color.NRGBA{
	scan.Other:    rgb(0x94a3b8),
	scan.Video:    rgb(0xf43f5e),
	scan.Image:    rgb(0xf59e0b),
	scan.Audio:    rgb(0x22c55e),
	scan.Archive:  rgb(0xa855f7),
	scan.Game:     rgb(0x06b6d4),
	scan.Document: rgb(0x3b82f6),
	scan.Code:     rgb(0x84cc16),
	scan.Program:  rgb(0xec4899),
}

var folderColor = rgb(0xfbbf24)

// branchColors tell the top folders of the map apart.
var branchColors = []color.NRGBA{
	rgb(0x6366f1), rgb(0x0d9488), rgb(0xdb2777), rgb(0xd97706),
	rgb(0x2563eb), rgb(0x7c3aed), rgb(0x059669), rgb(0xdc2626),
}

// heat goes from green through amber to red as part goes from 0 to 1.
func heat(part float64) color.NRGBA {
	switch {
	case part < 0.25:
		return rgb(0x22c55e)
	case part < 0.5:
		return rgb(0xeab308)
	case part < 0.75:
		return rgb(0xf97316)
	}
	return rgb(0xef4444)
}

func svg(name, body string, c color.NRGBA) fyne.Resource {
	hex := fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	return fyne.NewStaticResource(name+hex[1:]+".svg", []byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="`+hex+`" d="`+body+`"/></svg>`))
}

var (
	folderIcon = svg("folder", "M10 4H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-8z", folderColor)
	fileIcons  = icons("file", "M6 2a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8l-6-6zm7 7V3.5L18.5 9z")
	swatches   = icons("swatch", "M5 4h14a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1z")
)

func icons(name, body string) (out [scan.Categories]fyne.Resource) {
	for i, c := range categoryColors {
		out[i] = svg(name, body, c)
	}
	return out
}

// colorful is the standard theme with a livelier accent.
type colorful struct{ fyne.Theme }

func newTheme() fyne.Theme { return colorful{theme.DefaultTheme()} }

func (c colorful) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return rgb(0x7c3aed)
	case theme.ColorNameForegroundOnPrimary:
		return color.White
	case theme.ColorNameSelection:
		return color.NRGBA{R: 0x7c, G: 0x3a, B: 0xed, A: 0x55}
	case theme.ColorNameFocus:
		return color.NRGBA{R: 0x06, G: 0xb6, B: 0xd4, A: 0x66}
	}
	return c.Theme.Color(n, v)
}
