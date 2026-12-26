package main

import "github.com/nsgo-dev/nsgo/core"

// iconView draws a Lucide glyph size points square in the tint, which it
// follows; nothing for a nil svg.
func iconView(svg func() *core.SVG, size core.Points, tint func() core.Color) core.Node {
	i := core.Icon{Style: core.Style{Width: core.Pt(size), Height: core.Pt(size)},
		StyleFunc: func() core.Style { return core.Style{Color: tint()} }}
	if svg != nil {
		i.SVG = svg()
	}
	return i
}

// iconViewOf draws the glyph svg returns, which it follows.
func iconViewOf(svg func() *core.SVG, size core.Points, tint func() core.Color) core.Node {
	i := iconView(nil, size, tint).(core.Icon)
	i.SVGFunc = svg
	return i
}
