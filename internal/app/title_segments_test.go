package app

import (
	"image/color"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

func TestTruncateTitleSegmentsKeepsTheSecondSegment(t *testing.T) {
	long := "a_long_session_title  gpt-5"
	tests := []struct {
		name string
		max  int
		want string
	}{
		{long, 20, overlay.Truncate("a_long_session_title", 13) + "  gpt-5"},
		{long, 8, overlay.Truncate(long, 8)},
		{"a_long_session_title", 10, overlay.Truncate("a_long_session_title", 10)},
	}
	for _, tc := range tests {
		got := truncateTitleSegments(tc.name, tc.max)
		if got != tc.want {
			t.Errorf("truncateTitleSegments(%q, %d) = %q, want %q", tc.name, tc.max, got, tc.want)
		}
		if w := ansi.StringWidth(got); w > tc.max {
			t.Errorf("truncateTitleSegments(%q, %d) is %d cells wide", tc.name, tc.max, w)
		}
	}
}

func TestCollapseTitleGaps(t *testing.T) {
	tests := []struct{ in, want string }{
		{"notes", "notes"},
		{"one two", "one two"},
		{"notes   gpt-5", "notes  gpt-5"},
		{"notes" + strings.Repeat(" ", 40) + "gpt-5", "notes  gpt-5"},
		{"  notes  ", "notes"},
		{"a  b  c", "a  b c"},
	}
	for _, tc := range tests {
		if got := collapseTitleGaps(tc.in); got != tc.want {
			t.Errorf("collapseTitleGaps(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSplitTitleSegments(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"notes", []string{"notes"}},
		{"one two", []string{"one two"}},
		{"notes  gpt-5", []string{"notes", "gpt-5"}},
		{"a  b  c", []string{"a", "b c"}},
		{"", nil},
	}
	for _, tc := range tests {
		if got := splitTitleSegments(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("splitTitleSegments(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func segmentTestSettings() *config.Settings {
	s := config.DefaultSettings()
	s.WindowButtonPosition = config.WindowButtonPositionLeft
	s.WindowTitleAlign = ""
	return &s
}

func TestSegmentedTitleBadgeOneSegmentIsTheStockBadge(t *testing.T) {
	s := segmentTestSettings()
	ink := color.RGBA{R: 200, G: 200, B: 200, A: 255}
	got := segmentedTitleBadge("notes", "", ink, ink, 80, 0, 9, s)
	if want := windowTitleBadge("notes", "", ink, s); got != want {
		t.Fatalf("a name with no gap must draw as the stock badge:\n got %q\nwant %q", got, want)
	}
}

func TestSegmentedTitleBadgeCentresTheFirstPillAndEndsOnTheSecond(t *testing.T) {
	s := segmentTestSettings()
	ink := color.RGBA{R: 200, G: 200, B: 200, A: 255}
	const width, pillWidth = 80, 9

	badge := segmentedTitleBadge("notes  gpt-5", "", ink, ink, width, 0, pillWidth, s)

	first := lipgloss.Width(windowTitleBadge("notes", "", ink, s))
	second := lipgloss.Width(windowTitleBadge("gpt-5", "", ink, s))
	start := width - lipgloss.Width(badge)
	if want := (width - first) / 2; start != want {
		t.Errorf("first pill starts at column %d, want it centred at %d", start, want)
	}
	plain := ansi.Strip(badge)
	if !strings.HasPrefix(plain, ansi.Strip(windowTitleBadge("notes", "", ink, s))) ||
		!strings.HasSuffix(plain, ansi.Strip(windowTitleBadge("gpt-5", "", ink, s))) {
		t.Errorf("badge must hold the title and end on the model pill, got %q", plain)
	}
	// The fill is exactly the difference: the first pill is centred and the
	// second ends at the bar's right edge, so start+first+gap+second == width.
	if gap := lipgloss.Width(badge) - first - second; gap != width-start-first-second {
		t.Errorf("the two pills are divided by %d cells, want the %d that centre the first and end the second", gap, width-start-first-second)
	}
}

// A TML pane draws its owner tag after the badge, so the badge's own budget is
// the bar less the controls and the tag. The centring is left to the one-cell
// gap: sizing the fill to centre against the whole bar would end the second
// pill short of the tag.
func TestSegmentedTitleBadgeWithAnOwnerTag(t *testing.T) {
	s := segmentTestSettings()
	ink := color.RGBA{R: 200, G: 200, B: 200, A: 255}
	const width, pillWidth = 80, 9
	ownerW := lipgloss.Width(" from claude ") // 13 cells, as tmlOwnerTag draws it

	first := lipgloss.Width(windowTitleBadge("notes", "", ink, s))
	second := lipgloss.Width(windowTitleBadge("gpt-5", "", ink, s))

	badge := segmentedTitleBadge("notes  gpt-5", "", ink, ink, width, ownerW, pillWidth, s)
	if want := first + 1 + second; lipgloss.Width(badge) != want {
		t.Errorf("badge is %d cells, want the two pills divided by one cell: %d", lipgloss.Width(badge), want)
	}
	if gap := lipgloss.Width(badge) - first - second; gap != 1 {
		t.Errorf("the pills are divided by %d cells, want the one-cell gap", gap)
	}
	// The caller lays the badge out in the whole bar, so the badge plus the
	// tag it draws after must fit it.
	if got := lipgloss.Width(badge) + ownerW; got > width {
		t.Errorf("badge and owner tag fill %d cells, want no more than the bar's %d", got, width)
	}
}

func TestSegmentedTitleBadgeNarrowBars(t *testing.T) {
	s := segmentTestSettings()
	ink := color.RGBA{R: 200, G: 200, B: 200, A: 255}
	first := lipgloss.Width(windowTitleBadge("notes", "", ink, s))
	second := lipgloss.Width(windowTitleBadge("gpt-5", "", ink, s))
	const pillWidth = 9

	tight := pillWidth + first + 1 + second
	if got := lipgloss.Width(segmentedTitleBadge("notes  gpt-5", "", ink, ink, tight, 0, pillWidth, s)); got != first+1+second {
		t.Errorf("a bar with room for both pills and no more must divide them by one cell, badge width %d", got)
	}
	if got := segmentedTitleBadge("notes  gpt-5", "", ink, ink, tight-1, 0, pillWidth, s); got != windowTitleBadge("notes", "", ink, s) {
		t.Errorf("a bar too narrow for both pills must keep the first alone, got %q", ansi.Strip(got))
	}
}

func TestSegmentedTitleBadgeControlsOnTheRightUseOneCell(t *testing.T) {
	s := segmentTestSettings()
	s.WindowButtonPosition = config.WindowButtonPositionRight
	ink := color.RGBA{R: 200, G: 200, B: 200, A: 255}
	first := lipgloss.Width(windowTitleBadge("notes", "", ink, s))
	second := lipgloss.Width(windowTitleBadge("gpt-5", "", ink, s))
	if got := lipgloss.Width(segmentedTitleBadge("notes  gpt-5", "", ink, ink, 80, 0, 9, s)); got != first+1+second {
		t.Errorf("badge width = %d, want %d", got, first+1+second)
	}
}
