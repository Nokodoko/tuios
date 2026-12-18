package app

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// titleSegmentGap is the run of spaces that divides a window name into the
// parts the title bar draws as separate pills. A program that names its window
// "notes   gpt-5" gets one pill for each side of the gap.
//
// Both halves of the feature share it and must keep agreeing: collapseTitleGaps
// writes the run a name is cut on, splitTitleSegments reads it back.
const titleSegmentGap = "  "

// collapseTitleGaps shortens every run of two or more spaces in name to
// titleSegmentGap, so a name a program padded to its own width is measured and
// truncated by its text and not by its padding. It writes the run
// splitTitleSegments reads back, so a collapsed name splits the same way.
func collapseTitleGaps(name string) string {
	if !strings.Contains(name, titleSegmentGap) {
		return name
	}
	return strings.Join(splitTitleSegments(name), titleSegmentGap)
}

// splitTitleSegments returns the parts of name that titleSegmentGap divides,
// without the empty ones. A name with more than two parts keeps the first as
// it is and joins the rest with one space, since the bar has two places.
//
// The run it reads is the one collapseTitleGaps writes; the two must not drift.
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

// truncateTitleSegments cuts name to maxWidth cells. A name in two segments
// gives up the tail of its first and keeps its second whole, so a long title
// never takes the short fact that follows it off the bar; where the second
// leaves the first no room, the name is cut from its end as any other.
func truncateTitleSegments(name string, maxWidth int) string {
	segments := splitTitleSegments(name)
	if len(segments) == 2 {
		room := maxWidth - ansi.StringWidth(titleSegmentGap) - ansi.StringWidth(segments[1])
		if room > ansi.StringWidth(overlay.Ellipsis()) {
			return overlay.Truncate(segments[0], room) + titleSegmentGap + segments[1]
		}
	}
	return overlay.Truncate(name, maxWidth)
}

// segmentedTitleBadge draws a window name as one pill per segment and returns
// them as the single badge layoutBorderRow places: the first pill, a run of
// border fill, the second pill.
//
// width is the bar's inner width, and tailWidth the room the caller draws
// after the badge (a TML pane's owner tag). pillWidth is the room the window
// controls take. With the controls on the left and nothing after the badge,
// the badge ends at the bar's right edge, so the fill is sized to centre the
// first pill in the bar and leave the second at the right end. Where that does
// not fit, or something else is drawn after the badge, one cell of fill divides
// the two. A bar too narrow for both pills keeps the first alone.
func segmentedTitleBadge(windowName, agentState string, ink, border color.Color, width, tailWidth, pillWidth int, s *config.Settings) string {
	segments := splitTitleSegments(windowName)
	if len(segments) < 2 {
		return windowTitleBadge(windowName, agentState, ink, s)
	}
	first := windowTitleBadge(segments[0], agentState, ink, s)
	second := windowTitleBadge(segments[1], "", ink, s)
	firstW, secondW := lipgloss.Width(first), lipgloss.Width(second)
	// room is the badge's own budget: the bar less the controls and whatever
	// the caller draws after the badge. The width bound below holds against it.
	room := width - tailWidth - pillWidth
	if firstW+1+secondW > room {
		return first
	}
	gap := 1
	// pillLeft also implies pillWidth > 0, since a bar with no controls has
	// nothing to leave room for; the guard is defensive, not load-bearing.
	pillLeft := pillWidth > 0 && s.WindowButtonPosition == config.WindowButtonPositionLeft
	autoAlign := s.WindowTitleAlign == "" || s.WindowTitleAlign == "auto"
	if pillLeft && autoAlign && tailWidth == 0 {
		// Centre the first pill in the bar and let the second end at the bar's
		// right edge: start+firstW+gap+secondW == width, so the fill is exactly
		// the difference. With anything drawn after the badge the second pill
		// would end short of that, and the centring is left to the one-cell gap.
		start := (width - firstW) / 2
		// The first pill must clear the controls by at least one cell of fill:
		// start is the offset into the bar, so start >= pillWidth+1 is the check.
		if centred := width - secondW - start - firstW; start >= pillWidth+1 && centred >= 1 {
			gap = centred
		}
	}
	fill, _, _ := borderRowGlyphs(true, s)
	return first + lipgloss.NewStyle().Foreground(border).Render(strings.Repeat(fill, gap)) + second
}
