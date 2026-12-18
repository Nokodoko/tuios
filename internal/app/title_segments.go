package app

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// titleSegmentGap is the run of spaces that divides a window name into the
// parts the title bar draws as separate pills. A program that names its window
// "notes   gpt-5" gets one pill for each side of the gap.
const titleSegmentGap = "  "

// collapseTitleGaps shortens every run of two or more spaces in name to
// titleSegmentGap, so a name a program padded to its own width is measured and
// truncated by its text and not by its padding.
func collapseTitleGaps(name string) string {
	if !strings.Contains(name, titleSegmentGap) {
		return name
	}
	return strings.Join(splitTitleSegments(name), titleSegmentGap)
}

// splitTitleSegments returns the parts of name that titleSegmentGap divides,
// without the empty ones. A name with more than two parts keeps the first as
// it is and joins the rest with one space, since the bar has two places.
func splitTitleSegments(name string) []string {
	var parts []string
	for part := range strings.SplitSeq(name, titleSegmentGap) {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) > 2 {
		parts = []string{parts[0], strings.Join(parts[1:], " ")}
	}
	return parts
}

// segmentedTitleBadge draws a window name as one pill per segment and returns
// them as the single badge layoutBorderRow places: the first pill, a run of
// border fill, the second pill.
//
// width is the bar's inner width less anything the caller draws after the
// badge, and pillWidth the room the window controls take. With the controls on the left the badge ends at the bar's right edge,
// so the fill is sized to centre the first pill in the bar and leave the
// second at the right end. Where that does not fit, or the badge sits
// elsewhere, one cell of fill divides the two. A bar too narrow for both
// pills keeps the first alone.
func segmentedTitleBadge(windowName, agentState string, ink, border color.Color, width, pillWidth int, s *config.Settings) string {
	segments := splitTitleSegments(windowName)
	if len(segments) < 2 {
		return windowTitleBadge(windowName, agentState, ink, s)
	}
	first := windowTitleBadge(segments[0], agentState, ink, s)
	second := windowTitleBadge(segments[1], "", ink, s)
	firstW, secondW := lipgloss.Width(first), lipgloss.Width(second)
	room := width - pillWidth
	if firstW+1+secondW > room {
		return first
	}
	gap := 1
	pillLeft := pillWidth > 0 && s.WindowButtonPosition == config.WindowButtonPositionLeft
	autoAlign := s.WindowTitleAlign == "" || s.WindowTitleAlign == "auto"
	if pillLeft && autoAlign {
		start := (width - firstW) / 2
		if centred := width - secondW - start - firstW; start > pillWidth && centred >= 1 {
			gap = centred
		}
	}
	fill, _, _ := borderRowGlyphs(true, s)
	return first + lipgloss.NewStyle().Foreground(border).Render(strings.Repeat(fill, gap)) + second
}
