package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// TestAcrylicGlassIsClear: a cell on the panel's own ground is carried
// toward the terminal's background, so the panel adds no tint of its own. A
// cell on another ground, such as the cursor row's, keeps it.
func TestAcrylicGlassIsClear(t *testing.T) {
	noTheme(t)
	m := &OS{Settings: config.Global}
	m.host.fg, m.host.bg = rgb(200, 200, 200), rgb(10, 10, 10)
	panel := m.overlayUI().Surface
	if isNilColor(panel) || sameColor(panel, m.host.bg) {
		t.Fatalf("the panel's ground %v does not tell the test anything", panel)
	}
	canvas := acrylicCanvas()
	blendOver(t, m, canvas, func() {
		for x := 1; x < 6; x++ {
			canvas.Lines[0][x].Style.Bg = panel
		}
	})
	line := canvas.Lines[0]
	clear := overlay.MixColors(rgb(0, 0, 255), m.host.bg, 0.8)
	for x := 1; x < 6; x++ {
		if !sameColor(line[x].Style.Bg, clear) {
			t.Errorf("cell %d on the panel's ground = %v, want the mix with the terminal's %v", x, line[x].Style.Bg, clear)
		}
	}
	if got, want := line[3].Style.Fg, overlay.MixColors(rgb(255, 0, 0), m.host.bg, 0.8); line[3].Content != "d" || !sameColor(got, want) {
		t.Errorf("the glyph behind the glass is %q in %v, want d in %v", line[3].Content, got, want)
	}
	other := overlay.MixColors(rgb(0, 0, 255), rgb(255, 255, 255), 0.8)
	if !sameColor(line[8].Style.Bg, other) {
		t.Errorf("a cell on another ground = %v, want its own mix %v", line[8].Style.Bg, other)
	}
}
