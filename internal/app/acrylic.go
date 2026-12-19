package app

import (
	"image"
	"image/color"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"tuios.dev/vt"
)

// Acrylic is an overlay that lets the screen behind it show through. A
// terminal cell has one background and one glyph, so there is no alpha to
// set: the pass keeps the cells the overlay is about to cover, and once the
// overlay is drawn carries each of its backgrounds toward the one that was
// there. A cell the overlay left blank also takes the glyph that was there, in
// an ink mixed the same way, which is what makes the panel read as glass and
// not as a flat panel of a slightly different colour. The glass is clear:
// the panel's own ground is not mixed in, the terminal's background is. Only
// a blank cell with blanks around it takes a glyph: one from behind in the
// space between two of the overlay's own words reads as part of them.
//
// appearance.overlay_opacity is how much the overlay covers. At 100, the
// default, the pass does not run and the frame is the one it always was.

// whichKeyLayerID and gotoLayerID are the layers that take the acrylic
// ground: the which-key popup and go-to, which share one look.
const (
	whichKeyLayerID = "whichkey"
	gotoLayerID     = "goto"
	launcherLayerID = "launcher"
)

// acrylicLayer reports whether a layer is drawn as acrylic.
func acrylicLayer(id string) bool {
	return id == whichKeyLayerID || id == gotoLayerID || id == launcherLayerID
}

// acrylicPass is the cells one overlay covered and the mixes made for it. The
// mixes are kept across frames: a panel over a pane repeats a handful of
// colour pairs, and each OKLab mix costs a few cube roots.
type acrylicPass struct {
	under []uv.Cell
	rect  image.Rectangle
	saved bool
	// ink marks the cells of the row being blended the overlay drew in.
	ink []bool

	mixes        map[acrylicMix]color.Color
	mixesOpacity int
	mixesTheme   uint64
}

// acrylicMix names one blend: the colour behind and the overlay's own.
type acrylicMix struct {
	under, over uint32
}

// acrylicMixCap bounds the kept mixes. A pane of truecolor output under the
// overlay can name a new pair on every cell of every frame.
const acrylicMixCap = 4096

// acrylicClear is how many cells on each side of a blank overlay cell have to
// be blank too before the glyph behind it is shown.
const acrylicClear = 2

// acrylicOpacity is the fraction an acrylic overlay covers, and whether the
// pass runs at all. It does not run at 16 colours, where a mix has no colour
// to land on.
func (m *OS) acrylicOpacity() (float64, bool) {
	o := m.Settings.OverlayOpacity
	if o <= 0 || o >= config.OverlayOpacityMax || theme.Depth() == overlay.Depth16 {
		return 1, false
	}
	return float64(max(o, config.OverlayOpacityMin)) / 100, true
}

// acrylicSave keeps the cells in bounds, before the overlay is drawn over
// them.
func (m *OS) acrylicSave(canvas *frameCanvas, bounds image.Rectangle) {
	a := &m.acrylic
	a.saved = false
	r := bounds.Intersect(canvas.Bounds())
	if r.Empty() {
		return
	}
	a.rect = r
	a.under = a.under[:0]
	for y := r.Min.Y; y < r.Max.Y; y++ {
		line := canvas.Lines[y]
		for x := r.Min.X; x < r.Max.X; x++ {
			if x < len(line) {
				a.under = append(a.under, line[x])
			} else {
				a.under = append(a.under, uv.Cell{})
			}
		}
	}
	a.saved = true
}

// acrylicBlend carries the overlay just drawn in bounds toward the cells
// acrylicSave kept. It is a no-op without a save for the same rectangle.
func (m *OS) acrylicBlend(canvas *frameCanvas, bounds image.Rectangle) {
	a := &m.acrylic
	opacity, on := m.acrylicOpacity()
	r := bounds.Intersect(canvas.Bounds())
	if !on || !a.saved || r != a.rect {
		a.saved = false
		return
	}
	a.saved = false
	if gen := theme.Generation(); a.mixes == nil || a.mixesOpacity != m.Settings.OverlayOpacity || a.mixesTheme != gen {
		a.mixes = make(map[acrylicMix]color.Color)
		a.mixesOpacity, a.mixesTheme = m.Settings.OverlayOpacity, gen
	}
	groundFg, groundBg, pal := m.acrylicGround()
	// The glass is clear: a cell on the panel's own ground is carried
	// toward the terminal's background and not toward the panel's, so the
	// panel has no tint of its own and what is behind it is only dimmed. A
	// cursor row, a rule and a button keep their grounds. With no
	// background known for the terminal, the panel keeps its tint.
	panel := m.overlayUI().Surface
	glass := !isNilColor(groundBg) && !isNilColor(panel)
	w := r.Dx()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		line := canvas.Lines[y]
		end := min(r.Max.X, len(line))
		a.ink = a.ink[:0]
		for x := r.Min.X; x < end; x++ {
			a.ink = append(a.ink, !acrylicBlank(&line[x]))
		}
		for x := r.Min.X; x < end; x++ {
			over := &line[x]
			// A cell in reverse keeps its colours: its stored background is
			// the ink it is seen in, and the caret is drawn that way.
			if isNilColor(over.Style.Bg) || over.Content == "" || vt.IsKittyPlaceholder(over.Content) ||
				over.Style.Attrs&uv.AttrReverse != 0 {
				continue
			}
			under := &a.under[(y-r.Min.Y)*w+(x-r.Min.X)]
			surface := over.Style.Bg
			if glass && sameColor(surface, panel) {
				surface = groundBg
			}
			underFg, underBg := hostInk(under.Style.Fg, groundFg, pal), hostInk(under.Style.Bg, groundBg, pal)
			if under.Style.Attrs&uv.AttrReverse != 0 {
				underFg, underBg = underBg, underFg
			}
			if !isNilColor(underBg) {
				over.Style.Bg = a.mix(underBg, surface, opacity)
			}
			if isNilColor(underFg) || !a.clearAt(x-r.Min.X) || !acrylicShowsThrough(under) {
				continue
			}
			over.Content = under.Content
			over.Style.Fg = a.mix(underFg, surface, opacity)
			over.Style.Attrs = 0
		}
	}
}

// acrylicBlank reports whether the overlay left a cell blank and unmarked: a
// space with no underline and not in reverse, which is how a caret is drawn.
func acrylicBlank(over *uv.Cell) bool {
	return over.Content == " " && over.Width == 1 && over.Style.Underline == 0 && over.Style.Attrs&uv.AttrReverse == 0
}

// clearAt reports whether the cell i columns into the row is blank with
// acrylicClear blanks on each side of it, as far as the row goes.
func (a *acrylicPass) clearAt(i int) bool {
	for n := max(i-acrylicClear, 0); n <= min(i+acrylicClear, len(a.ink)-1); n++ {
		if a.ink[n] {
			return false
		}
	}
	return true
}

// acrylicShowsThrough reports whether the glyph that was under a blank cell
// can be drawn through it: it is one plain cell wide and was itself shown. A
// wide glyph is left out, since the overlay may have covered only half of it,
// and a concealed one because the pass draws what it takes with no
// attributes, which would reveal it.
func acrylicShowsThrough(under *uv.Cell) bool {
	return under.Width == 1 && under.Content != "" && under.Content != " " &&
		under.Style.Attrs&uv.AttrConceal == 0 && !vt.IsKittyPlaceholder(under.Content)
}

// acrylicGround is how the terminal paints a cell behind the overlay that
// names no colour, and with no theme the host's sixteen for one that names a
// slot (see hostInk). It is the terminal's own pair and not a pane's painted
// ground: the cells behind an overlay are the rail's and the desktop's as
// much as a pane's, and a pane's fill is already on its cells by now.
//
// A colour the host never answered for is nil, and the cell over it keeps the
// overlay's own colour: a guess at it would mix in a colour nothing on the
// screen has.
func (m *OS) acrylicGround() (fg, bg color.Color, pal *[16]color.Color) {
	if theme.Current() != nil {
		fg, bg = dimGround()
		return fg, bg, nil
	}
	return m.host.fg, m.host.bg, &m.host.ansi
}

// mix is the colour behind carried toward the overlay's own by opacity.
func (a *acrylicPass) mix(under, over color.Color, opacity float64) color.Color {
	key := acrylicMix{under: packColor8(under), over: packColor8(over)}
	if c, ok := a.mixes[key]; ok {
		return c
	}
	if len(a.mixes) >= acrylicMixCap {
		clear(a.mixes)
	}
	c := overlay.MixColors(under, over, opacity)
	a.mixes[key] = c
	return c
}
