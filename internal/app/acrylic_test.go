package app

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// truecolor runs the test at 24-bit colour, where the acrylic pass runs.
func truecolor(t *testing.T) {
	t.Helper()
	prev := theme.ColorProfile()
	theme.SetColorProfile(colorprofile.TrueColor)
	t.Cleanup(func() { theme.SetColorProfile(prev) })
}

func rgb(r, g, b uint8) color.Color { return color.RGBA{R: r, G: g, B: b, A: 0xff} }

// acrylicCanvas is a 12 by 1 canvas of red-on-blue "abcdefghijkl".
func acrylicCanvas() *frameCanvas {
	canvas := &frameCanvas{Buffer: *uv.NewBuffer(12, 1)}
	for x, r := range "abcdefghijkl" {
		canvas.Lines[0][x] = uv.Cell{Content: string(r), Width: 1, Style: uv.Style{Fg: rgb(255, 0, 0), Bg: rgb(0, 0, 255)}}
	}
	return canvas
}

// drawOver writes an overlay row of text on white over the canvas from x.
func drawOver(canvas *frameCanvas, x int, text string) {
	for i, r := range text {
		canvas.Lines[0][x+i] = uv.Cell{Content: string(r), Width: 1, Style: uv.Style{Fg: rgb(0, 0, 0), Bg: rgb(255, 255, 255)}}
	}
}

func TestAcrylicBlendMixesGroundAndShowsGlyphsThroughBlanks(t *testing.T) {
	truecolor(t)
	m := &OS{Settings: config.Global}
	m.Settings.OverlayOpacity = 80
	canvas := acrylicCanvas()
	bounds := image.Rect(1, 0, 11, 1)

	m.acrylicSave(canvas, bounds)
	drawOver(canvas, 1, "X        Y")
	m.acrylicBlend(canvas, bounds)

	line := canvas.Lines[0]
	if got := line[0]; got.Content != "a" || !sameColor(got.Style.Bg, rgb(0, 0, 255)) {
		t.Fatalf("cell outside the overlay changed: %+v", got)
	}
	wantBg := overlay.MixColors(rgb(0, 0, 255), rgb(255, 255, 255), 0.8)
	for x := 1; x < 11; x++ {
		if !sameColor(line[x].Style.Bg, wantBg) {
			t.Errorf("cell %d ground = %v, want the 80%% mix %v", x, line[x].Style.Bg, wantBg)
		}
	}
	if line[1].Content != "X" || line[10].Content != "Y" {
		t.Errorf("overlay text was replaced: %q %q", line[1].Content, line[10].Content)
	}
	if !sameColor(line[1].Style.Fg, rgb(0, 0, 0)) {
		t.Errorf("overlay ink changed: %v", line[1].Style.Fg)
	}
	wantInk := overlay.MixColors(rgb(255, 0, 0), rgb(255, 255, 255), 0.8)
	for x, want := range map[int]string{4: "e", 5: "f", 6: "g", 7: "h"} {
		if line[x].Content != want {
			t.Errorf("blank cell %d shows %q, want the glyph behind it %q", x, line[x].Content, want)
		}
		if !sameColor(line[x].Style.Fg, wantInk) {
			t.Errorf("glyph shown through cell %d is %v, want %v", x, line[x].Style.Fg, wantInk)
		}
	}
	for _, x := range []int{2, 3, 8, 9} {
		if line[x].Content != " " {
			t.Errorf("blank cell %d beside the overlay's text shows %q", x, line[x].Content)
		}
	}
}

func TestAcrylicBlendIsOffWhenOpaqueOrAtSixteenColours(t *testing.T) {
	for _, c := range []struct {
		name    string
		opacity int
		profile colorprofile.Profile
	}{
		{"opaque", config.OverlayOpacityMax, colorprofile.TrueColor},
		{"unset", 0, colorprofile.TrueColor},
		{"sixteen colours", 80, colorprofile.ANSI},
	} {
		t.Run(c.name, func(t *testing.T) {
			prev := theme.ColorProfile()
			theme.SetColorProfile(c.profile)
			t.Cleanup(func() { theme.SetColorProfile(prev) })
			m := &OS{Settings: config.Global}
			m.Settings.OverlayOpacity = c.opacity
			if _, on := m.acrylicOpacity(); on {
				t.Fatal("acrylicOpacity reports the pass on")
			}
			canvas := acrylicCanvas()
			bounds := image.Rect(1, 0, 11, 1)
			m.acrylicSave(canvas, bounds)
			drawOver(canvas, 1, "X        Y")
			m.acrylicBlend(canvas, bounds)
			if got := canvas.Lines[0][5]; got.Content != " " || !sameColor(got.Style.Bg, rgb(255, 255, 255)) {
				t.Fatalf("overlay cell changed with the pass off: %+v", got)
			}
		})
	}
}

func TestAcrylicBlendSkipsWideGlyphsAndStaleSaves(t *testing.T) {
	truecolor(t)
	m := &OS{Settings: config.Global}
	m.Settings.OverlayOpacity = 80

	canvas := acrylicCanvas()
	canvas.Lines[0][5] = uv.Cell{Content: "世", Width: 2, Style: uv.Style{Fg: rgb(255, 0, 0), Bg: rgb(0, 0, 255)}}
	canvas.Lines[0][6] = uv.Cell{Style: uv.Style{Bg: rgb(0, 0, 255)}}
	bounds := image.Rect(1, 0, 11, 1)
	m.acrylicSave(canvas, bounds)
	drawOver(canvas, 1, "X        Y")
	m.acrylicBlend(canvas, bounds)
	if got := canvas.Lines[0][5].Content + canvas.Lines[0][6].Content; got != "  " {
		t.Errorf("a wide glyph was shown through: %q", got)
	}

	canvas = acrylicCanvas()
	m.acrylicSave(canvas, image.Rect(0, 0, 2, 1))
	drawOver(canvas, 1, "X        Y")
	m.acrylicBlend(canvas, bounds)
	if got := canvas.Lines[0][5]; !sameColor(got.Style.Bg, rgb(255, 255, 255)) {
		t.Errorf("a save for another rectangle was blended: %+v", got)
	}
}

// acrylicFrameOS is a client with a pane's worth of screen, go-to open and
// the which-key popup up.
func acrylicFrameOS(t *testing.T) *OS {
	t.Helper()
	m := newNarrowOS(t, 160, 48)
	m.OpenGotoPicker()
	return m
}

func gotoHit(t *testing.T, m *OS) overlayPanelHit {
	t.Helper()
	for _, h := range m.OverlayHits {
		if h.Kind == gotoLayerID {
			return h
		}
	}
	t.Fatal("go-to was not placed on the frame")
	return overlayPanelHit{}
}

func TestGotoDropsDownInTheTopLeftBesideTheSidebar(t *testing.T) {
	m := acrylicFrameOS(t)
	m.GetCanvas(true)
	centred := gotoHit(t, m)
	if want := (m.GetRenderWidth() - centred.Geo.Width) / 2; centred.OriginX != want {
		t.Fatalf("centred go-to at column %d, want %d", centred.OriginX, want)
	}

	m.Settings.GotoPosition = config.GotoPositionTopLeft
	m.GetCanvas(true)
	hit := gotoHit(t, m)
	r := m.viewReserve()
	if hit.OriginX != r.Left || hit.OriginY != r.Top {
		t.Errorf("drop-down at %d,%d, want the pane area's corner %d,%d", hit.OriginX, hit.OriginY, r.Left, r.Top)
	}
	if hit.Geo.Width != centred.Geo.Width || hit.Geo.Height != centred.Geo.Height {
		t.Errorf("drop-down is %dx%d, want the centred panel's %dx%d", hit.Geo.Width, hit.Geo.Height, centred.Geo.Width, centred.Geo.Height)
	}
	if m.scrimsBehind(gotoLayerID) {
		t.Error("the screen is dimmed behind the drop-down")
	}
	if !m.scrimsBehind("palette") {
		t.Error("the palette lost its scrim")
	}
}

// TestGotoFrameKeepsItsTextUnderAcrylic draws go-to over the welcome box
// opaque and at 80 percent. Every character the opaque panel drew is still in
// its cell; only cells it left blank may show what is behind them.
func TestGotoFrameKeepsItsTextUnderAcrylic(t *testing.T) {
	truecolor(t)
	m := acrylicFrameOS(t)
	plain := ansi.Strip(lipgloss.Sprint(m.GetCanvas(true).Render()))
	styledPlain := lipgloss.Sprint(m.GetCanvas(true).Render())

	m.Settings.OverlayOpacity = 80
	glass := lipgloss.Sprint(m.GetCanvas(true).Render())
	if !strings.Contains(ansi.Strip(glass), "Go to") {
		t.Fatal("go-to's title is gone under acrylic")
	}
	hit := gotoHit(t, m)
	rows := strings.Split(ansi.Strip(glass), "\n")
	was := strings.Split(plain, "\n")
	shown := false
	for y := hit.OriginY; y < hit.OriginY+hit.Geo.Height && y < len(rows) && y < len(was); y++ {
		before, after := []rune(was[y]), []rune(rows[y])
		for x := hit.OriginX; x < hit.OriginX+hit.Geo.Width && x < len(before) && x < len(after); x++ {
			switch {
			case before[x] == after[x]:
			case before[x] == ' ':
				shown = true
			default:
				t.Fatalf("row %d column %d: the panel drew %q and the frame shows %q", y, x, before[x], after[x])
			}
		}
	}
	if !shown {
		t.Error("nothing behind the panel shows through its blank cells")
	}
	if glass == styledPlain {
		t.Error("the frame is byte for byte the opaque one: the pass did not run")
	}
}

func TestGotoLabelPicksOutMatchedCharacters(t *testing.T) {
	base := lipgloss.NewStyle()
	match := lipgloss.NewStyle().Bold(true)
	for _, c := range []struct{ label, words string }{
		{"monty-work", "mw"},
		{"monty-work", ""},
		{"monty-work", "zzz"},
		{"héllo wörld", "hw"},
		{"scratch", "scratch"},
	} {
		got := gotoLabel(c.label, c.words, base, match)
		if ansi.Strip(got) != c.label {
			t.Errorf("gotoLabel(%q, %q) reads %q", c.label, c.words, ansi.Strip(got))
		}
	}
	if got := gotoLabel("monty-work", "mw", base, match); got == base.Render("monty-work") {
		t.Error("a matched label was drawn with no character picked out")
	}
	if got := gotoLabel("monty-work", "zzz", base, match); got != base.Render("monty-work") {
		t.Errorf("an unmatched label was restyled: %q", got)
	}
}

func TestGotoSearchLineCountsAndFits(t *testing.T) {
	m := acrylicFrameOS(t)
	for _, width := range []int{1, 2, 3, 4, 12, 40, 64} {
		line := m.gotoSearchLine(width)
		if w := lipgloss.Width(line); w > width {
			t.Errorf("search line at width %d is %d cells", width, w)
		}
	}
	m.gotoPicker.list.Query.Set("")
	line := ansi.Strip(m.gotoSearchLine(64))
	if !strings.Contains(line, "ilter...") {
		t.Errorf("empty filter line has no placeholder: %q", line)
	}
	if !strings.HasSuffix(strings.TrimRight(line, " "), "/"+itoa(len(m.gotoPicker.rows))) {
		t.Errorf("filter line does not end in the count: %q", line)
	}
}
