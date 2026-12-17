package app

import (
	"image"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// noTheme runs the test with no theme on, where the host's colours are the
// ground. The theme state is touched only when a named theme is on, which is
// the one state its id restores faithfully.
func noTheme(t *testing.T) {
	t.Helper()
	if theme.Current() == nil {
		return
	}
	prev := theme.CurrentThemeID()
	if err := theme.Initialize(""); err != nil {
		t.Fatalf("turning the theme off: %v", err)
	}
	t.Cleanup(func() { _ = theme.Initialize(prev) })
	if theme.Current() != nil {
		t.Fatal("a theme is still on")
	}
}

// TestAcrylicDefaultsAreTheTerminalsNotAPanes covers a cell behind the
// overlay that names no colour while a pane paints its own ground: the cell
// may be the rail's or the desktop's, so it is read as the host's.
func TestAcrylicDefaultsAreTheTerminalsNotAPanes(t *testing.T) {
	noTheme(t)
	m := &OS{Settings: config.Global}
	m.host.fg, m.host.bg = rgb(200, 200, 200), rgb(0, 0, 0)
	if fg, bg, pal := m.acrylicGround(); !sameColor(fg, m.host.fg) || !sameColor(bg, m.host.bg) || pal != &m.host.ansi {
		t.Fatalf("acrylicGround = %v, %v, want the host's pair and palette", fg, bg)
	}
	canvas := acrylicCanvas()
	canvas.Lines[0][6].Style = uv.Style{}
	blendOver(t, m, canvas, nil)
	if got, want := canvas.Lines[0][6].Style.Bg, overlay.MixColors(m.host.bg, rgb(255, 255, 255), 0.8); !sameColor(got, want) {
		t.Errorf("ground over a default cell = %v, want the host's ground mixed in, %v", got, want)
	}
}

// blendOver draws a blank white overlay over cells 1 to 10 of the canvas at
// 80 percent, with put run on the canvas once the cells behind are saved and
// the overlay is drawn.
func blendOver(t *testing.T, m *OS, canvas *frameCanvas, put func()) {
	t.Helper()
	truecolor(t)
	m.Settings.OverlayOpacity = 80
	bounds := image.Rect(1, 0, 11, 1)
	m.acrylicSave(canvas, bounds)
	drawOver(canvas, 1, "          ")
	if put != nil {
		put()
	}
	m.acrylicBlend(canvas, bounds)
}

func TestAcrylicDoesNotRevealConcealedText(t *testing.T) {
	m := &OS{Settings: config.Global}
	canvas := acrylicCanvas()
	canvas.Lines[0][5].Style.Attrs |= uv.AttrConceal
	blendOver(t, m, canvas, nil)
	if got := canvas.Lines[0][5].Content; got != " " {
		t.Errorf("a concealed cell behind the overlay shows %q", got)
	}
	if got := canvas.Lines[0][6].Content; got != "g" {
		t.Errorf("the cell beside it shows %q, want the glyph behind it", got)
	}
}

func TestAcrylicReadsAReversedCellAsItIsSeen(t *testing.T) {
	m := &OS{Settings: config.Global}
	canvas := acrylicCanvas()
	canvas.Lines[0][5].Style.Attrs |= uv.AttrReverse
	blendOver(t, m, canvas, nil)
	white := rgb(255, 255, 255)
	got := canvas.Lines[0][5]
	if want := overlay.MixColors(rgb(255, 0, 0), white, 0.8); !sameColor(got.Style.Bg, want) {
		t.Errorf("ground over a reversed cell = %v, want its ink mixed in, %v", got.Style.Bg, want)
	}
	if want := overlay.MixColors(rgb(0, 0, 255), white, 0.8); !sameColor(got.Style.Fg, want) {
		t.Errorf("glyph through a reversed cell = %v, want its ground mixed in, %v", got.Style.Fg, want)
	}
}

func TestAcrylicReadsAReversedDefaultCellFromTheHost(t *testing.T) {
	noTheme(t)
	m := &OS{Settings: config.Global}
	m.host.fg, m.host.bg = rgb(10, 20, 30), rgb(240, 230, 220)
	canvas := acrylicCanvas()
	canvas.Lines[0][5].Style = uv.Style{Attrs: uv.AttrReverse}
	canvas.Lines[0][6].Style = uv.Style{}
	blendOver(t, m, canvas, nil)
	white := rgb(255, 255, 255)
	if got, want := canvas.Lines[0][5].Style.Bg, overlay.MixColors(m.host.fg, white, 0.8); !sameColor(got, want) {
		t.Errorf("ground over a reversed default cell = %v, want the host's ink mixed in, %v", got, want)
	}
	if got, want := canvas.Lines[0][6].Style.Bg, overlay.MixColors(m.host.bg, white, 0.8); !sameColor(got, want) {
		t.Errorf("ground over a default cell = %v, want the host's ground mixed in, %v", got, want)
	}
	if got, want := canvas.Lines[0][6].Style.Fg, overlay.MixColors(m.host.fg, white, 0.8); !sameColor(got, want) {
		t.Errorf("glyph through a default cell = %v, want the host's ink mixed in, %v", got, want)
	}
}

func TestAcrylicReadsASlotColourFromTheHostPalette(t *testing.T) {
	noTheme(t)
	m := &OS{Settings: config.Global}
	m.host.ansi[1] = rgb(200, 100, 50)
	canvas := acrylicCanvas()
	canvas.Lines[0][5].Style.Bg = ansi.BasicColor(1)
	canvas.Lines[0][6].Style.Bg = ansi.IndexedColor(1)
	canvas.Lines[0][7].Style.Bg = ansi.BasicColor(2)
	blendOver(t, m, canvas, nil)
	white := rgb(255, 255, 255)
	want := overlay.MixColors(rgb(200, 100, 50), white, 0.8)
	for _, x := range []int{5, 6} {
		if got := canvas.Lines[0][x].Style.Bg; !sameColor(got, want) {
			t.Errorf("cell %d ground = %v, want the host's slot 1 mixed in, %v", x, got, want)
		}
	}
	if got := canvas.Lines[0][7].Style.Bg; !sameColor(got, white) {
		t.Errorf("ground over a slot the host never answered for = %v, want the overlay's own, unmixed", got)
	}
}

func TestAcrylicLeavesTheCaretAlone(t *testing.T) {
	m := &OS{Settings: config.Global}
	canvas := acrylicCanvas()
	caret := uv.Cell{Content: " ", Width: 1, Style: uv.Style{Fg: rgb(1, 2, 3), Bg: rgb(255, 255, 255), Attrs: uv.AttrReverse}}
	blendOver(t, m, canvas, func() { canvas.Lines[0][5] = caret })
	if got := canvas.Lines[0][5]; !got.Equal(&caret) {
		t.Errorf("the caret cell changed: %+v", got)
	}
	for _, x := range []int{3, 4, 6, 7} {
		if got := canvas.Lines[0][x].Content; got != " " {
			t.Errorf("cell %d beside the caret shows %q", x, got)
		}
	}
}

func TestDraggingTheDropDownStartsFromItsCorner(t *testing.T) {
	m := acrylicFrameOS(t)
	m.Settings.GotoPosition = config.GotoPositionTopLeft
	m.GetCanvas(true)
	hit := gotoHit(t, m)

	m.startOverlayDrag(gotoLayerID, 3, 0)
	m.OverlayMouseMotion(hit.OriginX+3+1, hit.OriginY+2)
	m.OverlayDrag = overlayDragState{}
	m.GetCanvas(true)
	moved := gotoHit(t, m)
	if moved.OriginX != hit.OriginX+1 || moved.OriginY != hit.OriginY+2 {
		t.Errorf("dragged by 1,2 from %d,%d: the panel is at %d,%d", hit.OriginX, hit.OriginY, moved.OriginX, moved.OriginY)
	}
}
