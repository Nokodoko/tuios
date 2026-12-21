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
	if m.gotoFeedOpen() {
		return m.renderGotoFeed()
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
		Look:         gumLook(),
		Hints: []overlay.Hint{
			{Key: overlay.EnterGlyph, Label: "go"},
			{Key: "@ # !", Label: "filter"},
			{Key: "ctrl+r", Label: "rename"},
			{Key: "ctrl+d", Label: "delete"},
			{Key: gumLeaderKeys, Label: gumLeaderWords},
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
			return m.gotoPickerRow(rows[i], selected, rowBg, gumPalette(pal), width)
		},
	})
}

// gotoSearchLine is the filter line: the prompt, the query with its caret,
// and at the right how many rows match of how many there are. An empty query
// shows the caret on a muted placeholder.
func (m *OS) gotoSearchLine(width int) string {
	g := &m.gotoPicker
	pal := m.overlayUI()
	bg := pal.Surface
	count := overlay.Style(bg).Foreground(pal.FgMute).Render(strconv.Itoa(m.gotoCount()) + "/" + strconv.Itoa(m.gotoTotal()))
	room := width - lipgloss.Width(count) - 1
	if room < len(gumPrompt)+2 {
		// The line draws its prompt and a caret whatever the room.
		return ansi.Truncate(gumSearchLine(&g.list, width, bg), max(width, 0), "")
	}
	line := gumSearchLine(&g.list, room, bg)
	if g.list.Query.String() == "" {
		words := gumPlacesPlaceholder
		switch {
		case g.leader && youtubeSource(g.source):
			words = gumYouTubeLeaderPrompt
		case g.leader:
			// Space was pressed: the line says what the next key picks.
			words = gumLeaderPrompt
		case g.source == gotoTickets:
			words = gumTicketsPlaceholder
		case m.gotoFeedOpen():
			spec, _ := feedSpecOf(g.source)
			words = spec.placeholder
		}
		hint := overlay.Truncate(words, room-len(gumPrompt))
		first, size := utf8.DecodeRuneInString(hint)
		line = gumPromptCell(bg)
		if size > 0 {
			line += overlay.Cursor(string(first), bg, pal.FgMute) +
				overlay.Style(bg).Foreground(pal.FgMute).Italic(true).Render(hint[size:])
		}
	}
	return overlay.Fill(line, width-lipgloss.Width(count), bg) + count
}

// gotoRowMarker is the two-cell marker a row of the picker opens with: the
// look's mark on the cursor row.
func gotoRowMarker(selected bool) string {
	if !selected {
		return "  "
	}
	return gumMark
}

// gotoLabel draws a row's label with the characters the fuzzy words matched
// in match and the rest in base. A row the words matched only outside its
// label, in a folder or a message, is drawn in base.
func gotoLabel(label, words string, base, match lipgloss.Style) string {
	return gotoLabelParts(label, words, match, []labelPart{{end: len(label), style: base}})
}

// labelPart is a run of a label drawn in one style: the bytes up to end.
type labelPart struct {
	end   int
	style lipgloss.Style
}

// gotoLabelParts is gotoLabel for a label whose parts have a style each: the
// parts in order, each to its end. A matched character is drawn in match
// whichever part it is in.
func gotoLabelParts(label, words string, match lipgloss.Style, parts []labelPart) string {
	matched := make([]bool, len(label))
	if words != "" {
		if res, ok := fuzzy.Find(words, label); ok {
			for _, at := range res.Positions {
				if at < 0 || at >= len(label) {
					continue
				}
				_, size := utf8.DecodeRuneInString(label[at:])
				for i := at; i < at+size && i < len(label); i++ {
					matched[i] = true
				}
			}
		}
	}
	var b strings.Builder
	at := 0
	for _, p := range parts {
		end := min(p.end, len(label))
		for at < end {
			run := at + 1
			for run < end && matched[run] == matched[at] {
				run++
			}
			if matched[at] {
				b.WriteString(match.Render(label[at:run]))
			} else {
				b.WriteString(p.style.Render(label[at:run]))
			}
			at = run
		}
	}
	return b.String()
}

// gotoLabelStyles is a row's label cut into its parts, so the name of the
// session, the workspace and the title of the pane read apart: each in one
// of the theme's colours, and what joins them (the harness, the machine,
// the marks between) in base. label is gotoRowLabel(r) made printable.
func gotoLabelStyles(r gotoRow, label string, base lipgloss.Style, pal overlay.Palette, rowBg color.Color, selected bool) []labelPart {
	ink := ticketColors(pal)
	session := overlay.Style(rowBg).Foreground(ink.magenta).Bold(selected)
	title := overlay.Style(rowBg).Foreground(ink.green).Bold(selected)
	workspace := overlay.Style(rowBg).Foreground(ink.blue).Bold(selected)
	name, pane := printableTitle(r.sessionLabel), ""
	if r.kind == gotoPane || r.kind == gotoAgent {
		pane = printableTitle(r.title)
	}
	// The title is the label's end. The session's name is searched for
	// before it, so a pane titled as its session is still two parts.
	cut := len(label)
	if pane != "" && strings.HasSuffix(label, pane) {
		cut = len(label) - len(pane)
	}
	var parts []labelPart
	from := 0
	if at := strings.Index(label[:cut], name); name != "" && at >= 0 {
		from = at + len(name)
		parts = append(parts, labelPart{at, base}, labelPart{from, session})
	}
	// The workspace follows the session's name after a mark: its number and
	// name on a workspace's own row, its label on a pane's.
	ws := ""
	switch r.kind {
	case gotoWorkspace:
		ws = printableTitle(gotoWsWords(r))
	case gotoPane, gotoAgent:
		ws = printableTitle(r.wsLabel)
	}
	const mark = " › "
	if at := strings.Index(label[from:cut], mark+ws); ws != "" && at >= 0 {
		start := from + at + len(mark)
		parts = append(parts, labelPart{start, base}, labelPart{start + len(ws), workspace})
	}
	parts = append(parts, labelPart{cut, base})
	if cut < len(label) {
		parts = append(parts, labelPart{len(label), title})
	}
	return parts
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
	label := printableTitle(gotoRowLabel(r))
	left := overlay.Style(rowBg).Foreground(tagColor).Render(tag+strings.Repeat(" ", gotoTagWidth-len(tag))) +
		gotoLabelParts(label, m.gotoPicker.words, match, gotoLabelStyles(r, label, base, pal, rowBg, selected))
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
