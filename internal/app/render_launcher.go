package app

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/pkg/applist"
	"github.com/charmbracelet/x/ansi"
)

// Launcher layout constants. These are the preferred sizes; a narrower or
// shorter screen gets a launcher fitted to it (see overlay_fit.go).
const (
	launcherInnerWidth = 64
	launcherMaxVisible = 12

	// launcherDetailWidth is the narrowest inner width that still shows a row's
	// right-hand detail. Below it the detail is dropped so the name keeps the
	// room, which is the same trade the palette makes with its category tag.
	launcherDetailWidth = 46
)

// launcherHints is the launcher footer, shared by the renderer and the sizing
// helper so both measure the same panel.
//
// Run and type sit side by side because they are one choice made per launch.
// Naming both in the footer is the only place the second one can be
// discovered, and it is the reason it does not need to be a setting.
var launcherHints = []overlay.Hint{
	{Key: hintListMove, Label: "move"},
	{Key: overlay.EnterGlyph, Label: "run"},
	{Key: "⇥", Label: "type it out"},
	{Key: "esc", Label: "close"},
}

// launcherLayout returns the launcher's fitted inner width and visible row
// count. The keyboard navigation uses the same numbers as the renderer so the
// selection cannot scroll out of the rows actually drawn.
func (m *OS) launcherLayout() (width, rows int, hints []overlay.Hint) {
	return m.listOverlayLayout(m.launcherOverlay(nil))
}

// launcherOverlay is the launcher as the shared list overlay draws it, in
// the picker's look and proportions: the programs at the left, on a screen
// wide enough the program under the cursor at the right, and the filter
// line under both. filtered is the rows to draw, nil for the layout alone.
func (m *OS) launcherOverlay(filtered []LauncherItem) listOverlay {
	width, preview := m.listSplit(launcherInnerWidth)
	rows := launcherMaxVisible
	if preview > 0 {
		rows = m.listSplitRows()
	}
	iconW := m.launcherIconWidth()
	empty := m.launcherEmptyLine()
	return listOverlay{
		Title:        "Run a program",
		Width:        width,
		MaxVisible:   rows,
		Search:       true,
		SearchLine:   func(w int) string { return m.launcherSearchLine(w, len(filtered)) },
		PromptBelow:  preview > 0,
		Preview:      func(w, n int) []string { return m.launcherPreview(filtered, w, n) },
		PreviewWidth: preview,
		Count:        len(filtered),
		Selected:     m.launcherList.Cursor,
		Scroll:       &m.launcherList.Scroll,
		EmptyMsg:     empty,
		// Before the scan has run past the loading delay the list is blank.
		Pending: empty == "",
		Look:    gumLook(),
		Hints:   launcherHints,
		RenderRow: func(i int, selected bool, rowBg color.Color, pal overlay.Palette, w int) string {
			return launcherRowCells(filtered[i], selected, rowBg, gumPalette(pal), w, iconW)
		},
	}
}

// launcherSearchLine is the filter line: the prompt, the query with its
// caret, and at the right how many programs match of how many there are.
func (m *OS) launcherSearchLine(width, shown int) string {
	pal := m.overlayUI()
	bg := pal.Surface
	count := overlay.Style(bg).Foreground(pal.FgMute).Render(fmt.Sprintf("%d/%d", shown, len(m.launcherItems())))
	room := width - lipgloss.Width(count) - 1
	if room < len(gumPrompt)+2 {
		return ansi.Truncate(gumSearchLine(&m.launcherList, width, bg), max(width, 0), "")
	}
	line := gumSearchLine(&m.launcherList, room, bg)
	if m.launcherList.Query.String() == "" {
		hint := overlay.Truncate("Search programs...", room-len(gumPrompt))
		line = gumPromptCell(bg)
		if len(hint) > 0 {
			line += overlay.Cursor(hint[:1], bg, pal.FgMute) +
				overlay.Style(bg).Foreground(pal.FgMute).Italic(true).Render(hint[1:])
		}
	}
	return overlay.Fill(line, width-lipgloss.Width(count), bg) + count
}

// launcherPreview is the program under the cursor: the name it goes by,
// what it says of itself, and what enter runs and where it was found.
func (m *OS) launcherPreview(filtered []LauncherItem, width, rows int) []string {
	at := m.launcherList.Cursor
	if rows < 1 || width < 8 || at < 0 || at >= len(filtered) {
		return nil
	}
	pal := gumPalette(m.overlayUI())
	ink := ticketColors(pal)
	e := filtered[at].Entry
	p := newFeedPen(pal.Surface, width)
	p.wrapped(ink, e.Label(), pal.Fg, true)
	if e.Detail != "" {
		p.wrapped(ink, e.Detail, ink.green, false)
	}
	p.blank()
	p.fact(ink, "name  ", e.Name, ink.magenta)
	p.fact(ink, "runs  ", e.Path, ink.blue)
	p.fact(ink, "found ", e.Dir, ink.cyan)
	source := e.Source
	if source == "" {
		source = applist.SourcePath
	}
	p.fact(ink, "source", source, ink.yellow)
	p.blank()
	p.put(p.span(overlay.EnterGlyph+" runs it in a new pane.  tab types its name into this one.", ink.quiet, false))
	return p.out(rows)
}

// launcherIconWidth is the cells each row gives up to its icon, zero when the
// host cannot draw one. It is asked once per render rather than per row so a
// capability probe cannot change answer halfway down a list and misalign it.
func (m *OS) launcherIconWidth() int {
	if !m.launcherGraphicsReady() {
		return 0
	}
	return launcherIconCols
}

// renderLauncher draws the launcher on the shared panel grammar: a search
// input, a scrolling list of matching programs, and a highlight bar on the
// selection.
//
// It also records where each row's icon goes, in panel-relative cells. The
// picture itself cannot be part of the string, since it is an escape sequence
// the host draws over the cells rather than text in them, so the row leaves the
// cells blank and flushLauncherIcons fills them in after the frame.
func (m *OS) renderLauncher() (string, overlay.Geometry, []overlayRowHit) {
	items := m.launcherItems()
	filtered := FilterLauncherItems(items, m.launcherList.Query.String(), m.launchHistory)

	cfg := m.launcherOverlay(filtered)
	m.launcherList.Fit(len(filtered), cfg.MaxVisible)
	content, geo, rows := m.renderListOverlay(cfg)

	m.launcherIconCells = m.launcherIconCells[:0]
	if m.launcherIconWidth() > 0 {
		for _, row := range rows {
			m.launcherIconCells = append(m.launcherIconCells, launcherIconPlacement{
				Name: filtered[row.Idx].Entry.Icon,
				// The marker is two cells wide and the icon sits right after it.
				X: geo.BodyX + 2,
				Y: row.Rect.Y0,
			})
		}
	}
	return content, geo, rows
}

// LauncherVisibleIcons is the icon name of every row currently drawn, for the
// command that decodes them. Only the drawn rows: a list of several thousand
// programs would otherwise decode hundreds of pictures nobody is looking at.
func (m *OS) LauncherVisibleIcons() []string {
	if !m.launcherGraphicsReady() {
		return nil
	}
	filtered := m.filteredLauncherItems()
	_, visible, _ := m.launcherLayout()
	start := scrollWindow(m.launcherList.Scroll, m.launcherList.Cursor, len(filtered), visible)
	end := min(start+visible, len(filtered))
	out := make([]string, 0, max(end-start, 0))
	for i := start; i < end; i++ {
		if icon := filtered[i].Entry.Icon; icon != "" {
			out = append(out, icon)
		}
	}
	return out
}

// launcherEmptyLine says why the list is empty, which is two different things.
// Before the first scan lands there is nothing to match against yet, and saying
// "no program matches" then is simply wrong.
//
// The scan is a loading state, so it is only said once the scan has run past
// the loading delay; before that the list is blank.
func (m *OS) launcherEmptyLine() string {
	if len(m.LauncherItems) == 0 {
		if !overlay.ShowLoading(m.LauncherOpenedAt, time.Now()) {
			return ""
		}
		return "Scanning for programs" + overlay.Ellipsis()
	}
	return "No program matches"
}

// launcherRow renders one program row: an icon's worth of reserved blanks, the
// name, and a right-hand detail, with a full-width highlight bar when selected.
func launcherRow(item LauncherItem, selected bool, pal overlay.Palette, width, iconW int) string {
	st := overlay.RowState{Cursor: selected, Focused: true}
	return pal.Row(launcherRowCells(item, selected, pal.Ground(st, pal.Surface), pal, width, iconW), width, st, pal.Surface)
}

// launcherRowCells is launcherRow's content on bg, the row's own ground, for
// a host that fills the row and draws the highlight bar itself.
func launcherRowCells(item LauncherItem, selected bool, bg color.Color, pal overlay.Palette, width, iconW int) string {
	nameColor := pal.FgDim
	if selected {
		nameColor = pal.Fg
	}

	detail := ""
	detailW := 0
	if width >= launcherDetailWidth {
		if d := launcherDetail(item.Entry); d != "" {
			d = overlay.Truncate(d, width/3)
			detail = overlay.Style(bg).Foreground(pal.FgDim).Render(d)
			detailW = lipgloss.Width(d)
		}
	}

	marker := gotoRowMarker(selected)
	// The icon's cells are blank in the text. A row whose program has no icon
	// still leaves them, so every name in the list starts at the same column.
	icon := overlay.Style(bg).Render(strings.Repeat(" ", iconW))

	name := overlay.Truncate(item.Entry.Label(), max(width-2-iconW-detailW-1, 1))
	left := overlay.Style(bg).Foreground(theme.Readable(pal.Accent, bg)).Bold(true).Render(marker) +
		icon + launcherRowName(name, item.Match, bg, nameColor, selected, pal)

	gap := max(width-lipgloss.Width(left)-detailW, 1)
	return left + overlay.Style(bg).Render(strings.Repeat(" ", gap)) + detail
}

// launcherDetail is a row's right-hand meta slot: what the entry says about
// itself if it says anything, and otherwise the directory it was found in,
// which is the only thing that tells a shadowed name apart from the one that
// won.
func launcherDetail(e applist.Entry) string {
	if e.Detail != "" {
		return e.Detail
	}
	return e.Dir
}

// launcherRowName renders a name with the characters the query matched in the
// accent. It is the palette's own name renderer with no agent-state glyph to
// splice in, kept shared so the two lists highlight a match identically.
func launcherRowName(name string, match []int, bg, nameColor color.Color, selected bool, pal overlay.Palette) string {
	return paletteRowName(name, "", false, 0, match, bg, nameColor, selected, pal)
}
