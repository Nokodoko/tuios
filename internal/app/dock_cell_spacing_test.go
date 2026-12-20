package app

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/pelletier/go-toml/v2"
)

// TestDockCellPadSetsTheColumnsAroundTheText holds a cell to its text, its
// caps and the pad [dock.cells] asks for, and nothing else.
func TestDockCellPadSetsTheColumnsAroundTheText(t *testing.T) {
	capped := config.DockCellStyle{Bg: "#1a1b2a", CapLeft: "(", CapRight: ")"}
	for pad, want := range map[int]int{0: 4, 1: 6, 2: 8} {
		if got := lipgloss.Width(renderDockCell("ab", capped, pad, overlay.Palette{})); got != want {
			t.Errorf("pad %d: cell is %d columns, want %d", pad, got, want)
		}
	}
	if got := lipgloss.Width(renderDockCell("ab", config.DockCellStyle{}, 1, overlay.Palette{})); got != 4 {
		t.Errorf("unstyled cell at the default pad is %d columns, want 4", got)
	}
}

// TestDockCellsSpacingReadsAndClamps covers the [dock.cells] table: unset pad
// is the one column every cell had before the table existed.
func TestDockCellsSpacingReadsAndClamps(t *testing.T) {
	var unset config.DockCellsConfig
	if unset.PadWidth() != 1 || unset.GapWidth() != 0 {
		t.Errorf("unset spacing is pad %d gap %d, want 1 and 0", unset.PadWidth(), unset.GapWidth())
	}
	var cfg config.UserConfig
	if err := toml.Unmarshal([]byte("[dock.cells]\npad = 0\ngap = 99\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Dock.Cells.PadWidth(); got != 0 {
		t.Errorf("pad = 0 read as %d", got)
	}
	if got := cfg.Dock.Cells.GapWidth(); got != config.DockCellSpacingMax {
		t.Errorf("gap = 99 held to %d, want %d", got, config.DockCellSpacingMax)
	}
}

// TestDockCellGapSeparatesNeighbouringCells counts the gap into the room a
// side asks for, once per pair.
func TestDockCellGapSeparatesNeighbouringCells(t *testing.T) {
	m := &OS{UserConfig: &config.UserConfig{}}
	m.UserConfig.Dock.Cells.Gap = 2
	if got := m.dockCellGap(); got != strings.Repeat(" ", 2) {
		t.Errorf("gap drawn as %q", got)
	}
}
