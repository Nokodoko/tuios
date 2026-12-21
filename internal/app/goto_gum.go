package app

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// The picker's look is the one the ics shell picker draws with gum, with a thin
// frame and an italic title in cyan, a "> " prompt and a ">" on the cursor
// row in the same cyan, the characters a filter matched in it too, and the
// text in gum's off-white. The places and the tickets share it.

var (
	// gumInk is the cyan of the frame, the title, the prompt, the cursor
	// row's mark and a match.
	gumInk color.Color = lipgloss.Color("#00FFFF")
	// gumText is the colour of a row's text and of what is typed.
	gumText color.Color = lipgloss.Color("#F8F8F2")
)

const (
	// gumPrompt opens the filter line and the ticket prompt, and gumMark
	// the cursor row.
	gumPrompt = "> "
	gumMark   = "> "
	// The filter line before anything is typed, by what the picker lists.
	gumPlacesPlaceholder  = "Search sessions..."
	gumTicketsPlaceholder = "Search tickets..."
	// The picker's leader and what the key after it lists, as a hint and as
	// the filter line says it once space is pressed.
	gumLeaderKeys   = "space t e m c y l g"
	gumLeaderWords  = "tickets events mail calendar youtube launcher go to"
	gumLeaderPrompt = "t tickets   e events   m mail   c calendar   y youtube   l launcher   g go to"
	// On a YouTube feed the leader's prompt names the YouTube feeds first.
	gumYouTubeLeaderPrompt = "y for you   s search   d download   g go to   t tickets   m mail"
)

// gumFramed says the picker draws the look's thin frame. Without it the
// panel has no edge of its own, as the panes have none with hidden borders.
const gumFramed = false

// gumLook is the picker's title and, with gumFramed, its frame.
func gumLook() *overlay.PanelLook { return &overlay.PanelLook{Ink: gumInk, Frame: gumFramed} }

// gumPalette is pal with the look's colours where the picker's rows and
// lines read them: the mark and a match in the cyan, the text in the
// off-white. The grounds and the muted inks stay the theme's.
func gumPalette(pal overlay.Palette) overlay.Palette {
	pal.Accent, pal.AccentBright = gumInk, gumInk
	pal.Fg, pal.FgDim = gumText, gumText
	return pal
}

// gumPromptCell is the prompt that opens a line the person writes on.
func gumPromptCell(bg color.Color) string {
	return overlay.Style(bg).Foreground(gumInk).Bold(true).Render(gumPrompt)
}

// gumFieldLine is a line being written, after the prompt, at most width
// cells with it.
func gumFieldLine(before, at, after string, width int, bg color.Color) string {
	return gumPromptCell(bg) + overlay.FieldLine(before, at, after, max(width-len(gumPrompt), 1), bg, gumText)
}

// gumSearchLine is the filter line of st in the look.
func gumSearchLine(st *listnav.State, width int, bg color.Color) string {
	before, at, after := st.Query.Parts()
	return gumFieldLine(before, at, after, width, bg)
}
