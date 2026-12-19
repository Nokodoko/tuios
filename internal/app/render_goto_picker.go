package app

import (
	"image/color"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

const (
	// gotoPickerWidth is the picker's preferred inner width, at the centre
	// and as the corner drop-down alike: its rows need the room.
	gotoPickerWidth = 80
	// gotoPlaceholder is what the filter line says before anything is typed.
	gotoPlaceholder = "Filter..."
	// gotoTagWidth is the kind tag's column: the longest tag and two spaces.
	gotoTagWidth = len("workspace") + 2
	// gotoMinRows is room for the empty message and its hint.
	gotoMinRows = 3
)

// renderGotoPicker renders the go-to picker on the shared list overlay.
func (m *OS) renderGotoPicker() (string, overlay.Geometry, []overlayRowHit) {
	g := &m.gotoPicker
	if g.source == gotoTickets {
		return m.renderGotoTickets()
	}
	rows := m.gotoFiltered()
	visible := m.gotoVisible()
	g.tallest = visible
	g.list.Fit(len(rows), visible)
	query := g.list.Query.String()
	empty := "Nowhere to go"
	if g.parseErr != "" {
		empty = g.parseErr
	} else if name, ok := gotoNewSessionName(query); ok {
		empty = "No session '" + name + "': enter makes it"
	} else if strings.TrimSpace(query) != "" {
		empty = "No place matches '" + query + "'"
	}
	width, preview := m.gotoLayout()
	return m.renderListOverlay(listOverlay{
		Title:        "Go to",
		Width:        width,
		MaxVisible:   visible,
		Search:       true,
		SearchLine:   m.gotoSearchLine,
		PromptBelow:  preview > 0,
		Preview:      m.gotoPreviewLines,
		PreviewWidth: preview,
		Count:        len(rows),
		Selected:     g.list.Cursor,
		Scroll:       &g.list.Scroll,
		EmptyMsg:     empty,
		Hints: []overlay.Hint{
			{Key: overlay.EnterGlyph, Label: "go"},
			{Key: "@ # !", Label: "filter"},
			{Key: "ctrl+r", Label: "rename"},
			{Key: "ctrl+d", Label: "delete"},
			{Key: "space t", Label: "tickets"},
			{Key: "esc", Label: "close"},
		},
		DetailFor: func(width int) []string {
			if g.killing.node.ID == "" {
				return nil
			}
			pal := m.overlayUI()
			ask := "Delete session " + printableTitle(gotoRowLabel(g.killing)) + "? y yes, n no"
			return []string{overlay.Style(pal.Surface).Foreground(pal.Warning).Render(overlay.Truncate(ask, width))}
		},
		RenderRow: func(i int, selected bool, rowBg color.Color, pal overlay.Palette, width int) string {
			return m.gotoPickerRow(rows[i], selected, rowBg, pal, width)
		},
	})
}

// gotoSearchLine is the filter line: the sigil, the query with its caret, and
// at the right how many places match of how many there are. An empty query
// shows the caret on a muted placeholder.
func (m *OS) gotoSearchLine(width int) string {
	g := &m.gotoPicker
	pal := m.overlayUI()
	bg := pal.Surface
	count := overlay.Style(bg).Foreground(pal.FgMute).Render(strconv.Itoa(m.gotoCount()) + "/" + strconv.Itoa(m.gotoTotal()))
	room := width - lipgloss.Width(count) - 1
	if room < lipgloss.Width(overlay.Sigil())+2 {
		// The shared line draws its sigil and a caret whatever the room.
		return ansi.Truncate(gotoPicker().searchLine(m, width), max(width, 0), "")
	}
	line := gotoPicker().searchLine(m, room)
	if g.list.Query.String() == "" {
		sigil := overlay.Style(bg).Foreground(theme.Readable(pal.AccentBright, bg)).Bold(true).Render(overlay.Sigil())
		words := gotoPlaceholder
		if g.leader {
			// Space was pressed: the line says what the next key picks.
			words = "t tickets   g go to"
		}
		hint := overlay.Truncate(words, room-lipgloss.Width(overlay.Sigil()))
		first, size := utf8.DecodeRuneInString(hint)
		line = sigil
		if size > 0 {
			line += overlay.Cursor(string(first), bg, pal.FgMute) +
				overlay.Style(bg).Foreground(pal.FgMute).Italic(true).Render(hint[size:])
		}
	}
	return overlay.Fill(line, width-lipgloss.Width(count), bg) + count
}

// gotoRowMarker is the two-cell marker a go-to row opens with: a bullet on
// the cursor row.
func gotoRowMarker(selected bool) string {
	switch {
	case !selected:
		return "  "
	case overlay.UseASCII():
		return "> "
	}
	return "• "
}

// gotoLabel draws a row's label with the characters the fuzzy words matched
// in match and the rest in base. A row the words matched only outside its
// label, in a folder or a message, is drawn in base.
func gotoLabel(label, words string, base, match lipgloss.Style) string {
	if words == "" {
		return base.Render(label)
	}
	res, ok := fuzzy.Find(words, label)
	if !ok || len(res.Positions) == 0 {
		return base.Render(label)
	}
	var b strings.Builder
	at := 0
	for i := 0; i < len(res.Positions); {
		start := res.Positions[i]
		if start < at || start >= len(label) {
			break
		}
		end := start
		for i < len(res.Positions) && res.Positions[i] == end {
			_, size := utf8.DecodeRuneInString(label[end:])
			end += size
			i++
		}
		if start > at {
			b.WriteString(base.Render(label[at:start]))
		}
		b.WriteString(match.Render(label[start:end]))
		at = end
	}
	if at < len(label) {
		b.WriteString(base.Render(label[at:]))
	}
	return b.String()
}

// gotoVisible is how many rows the go-to list shows: as many as match, up to
// listOverlayRows, and never fewer than it has shown since it opened (see
// gotoPickerState.tallest). A small session gets a small picker.
func (m *OS) gotoVisible() int {
	if _, preview := m.gotoLayout(); preview > 0 {
		return m.listSplitRows()
	}
	n := max(m.gotoCount(), m.gotoPicker.tallest, gotoMinRows)
	return min(n, listOverlayRows)
}

// gotoPickerRow draws one place: its kind, where it is, and what it is doing.
func (m *OS) gotoPickerRow(r gotoRow, selected bool, rowBg color.Color, pal overlay.Palette, width int) string {
	tag := gotoKindNames[r.kind][0]
	tagColor := pal.FgMute
	if r.needsYou() {
		tagColor = pal.Warning
	}
	labelColor := pal.FgDim
	if selected {
		labelColor = pal.Fg
	}
	base := overlay.Style(rowBg).Foreground(labelColor).Bold(selected)
	match := overlay.Style(rowBg).Foreground(theme.Readable(pal.AccentBright, rowBg)).Bold(true)
	left := overlay.Style(rowBg).Foreground(tagColor).Render(tag+strings.Repeat(" ", gotoTagWidth-len(tag))) +
		gotoLabel(printableTitle(gotoRowLabel(r)), m.gotoPicker.words, base, match)
	if r.kind == gotoSession && r.space != "" {
		left += overlay.Style(rowBg).Foreground(pal.FgMute).Render(" [space: " + printableTitle(r.space) + "]")
	}
	// A session's return note follows its label in muted ink, as on the rail.
	// The row gives way from its end, so the note is what is cut first.
	if r.kind == gotoSession && r.node.Note != "" {
		left += overlay.Style(rowBg).Foreground(pal.FgMute).Render("  " + printableTitle(r.node.Note))
	}

	var right string
	switch r.kind {
	case gotoAgent:
		words := agentRowStateWords(sidebarAgentEntry{State: r.state, AgentKind: r.agentKind})
		if r.message != "" {
			words += ": " + printableTitle(r.message)
		}
		right = overlay.Style(rowBg).Foreground(pal.FgMute).Render(overlay.Truncate(words, max(width/3, 8)))
		if glyph, glyphColor := agentMark(r.state, r.doneSeen, r.subagents, pal); glyph != "" {
			right += overlay.Style(rowBg).Foreground(glyphColor).Bold(r.needsYou()).Render(" " + glyph)
		}
	case gotoSession, gotoWorkspace:
		right = overlay.Style(rowBg).Foreground(pal.FgMute).Render(plural.Count(r.panes, "pane"))
	case gotoPane:
		return m.gotoPaneRow(r, selected, left, rowBg, pal, width)
	}
	right += overlay.Style(rowBg).Render("  ") + gotoCurrentCell(r, rowBg, pal)
	return listRowSpans(width, gotoRowMarker(selected), left, right, rowBg, pal)
}

// gotoCurrentWord marks the place the client is on. It is the last column of
// every row, and every row keeps its room, so the facts before it end in one
// column whichever row the client is on.
const gotoCurrentWord = "current"

// gotoCurrentCell is a row's last column: "current" on the place the client
// is on, blanks of the same width on every other row.
func gotoCurrentCell(r gotoRow, rowBg color.Color, pal overlay.Palette) string {
	if r.current {
		return overlay.Style(rowBg).Foreground(pal.Success).Render(gotoCurrentWord)
	}
	return overlay.Style(rowBg).Render(strings.Repeat(" ", len(gotoCurrentWord)))
}

// gotoDirMin is the fewest cells a pane's folder is drawn in. With less room
// the folder is left out, before the label gives way.
const gotoDirMin = 10

// gotoPaneRow ends a pane's row with its folder, dim, and then "current" when
// the client is on it. The folder takes the room the label leaves, cut in the
// middle so its start and its last folder both stay, and it goes first when
// the row is narrow.
func (m *OS) gotoPaneRow(r gotoRow, selected bool, left string, rowBg color.Color, pal overlay.Palette, width int) string {
	marker := gotoRowMarker(selected)
	current := gotoCurrentCell(r, rowBg, pal)
	right := current
	if r.dir != "" {
		// Two-cell gaps: label to folder, and folder to "current".
		room := width - lipgloss.Width(marker) - lipgloss.Width(left) - 2 - len(gotoCurrentWord) - 2
		if room >= gotoDirMin {
			right = overlay.Style(rowBg).Foreground(pal.FgMute).Render(shortenMiddle(printableTitle(r.dir), room)) +
				overlay.Style(rowBg).Render("  ") + current
		}
	}
	return listRowSpans(width, marker, left, right, rowBg, pal)
}

// gotoRowLabel is where a row's place is, as a path from its session:
// "payments", "payments › 2 · api-tests", "payments › 1 › nvim", and for an
// agent its harness first, "claude · payments › 1 › api".
func gotoRowLabel(r gotoRow) string {
	where := r.sessionLabel
	if r.host != "" {
		where += " @ " + r.host
	}
	switch r.kind {
	case gotoWorkspace:
		where += " › " + gotoWsWords(r)
	case gotoPane:
		where += " › " + r.wsLabel + " › " + r.title
	case gotoAgent:
		if r.wsLabel != "" {
			where += " › " + r.wsLabel
		}
		where += " › " + r.title
		if h := gotoHarnessWord(r.harness); h != "" {
			where = h + " · " + where
		}
	}
	return where
}

// gotoWsWords is a workspace as its row names it: the number, and the name
// after it when it has one.
func gotoWsWords(r gotoRow) string {
	n := r.wsLabel
	if num := strconv.Itoa(r.ws); n != num {
		return num + " · " + n
	}
	return n
}

// gotoHarnessWord is a harness id as a word: claude-code is claude.
func gotoHarnessWord(h string) string {
	word, _, _ := strings.Cut(h, "-")
	return word
}
