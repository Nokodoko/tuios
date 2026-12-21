package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
)

// The go-to picker's preview: at the screen centre, on a screen wide enough,
// the picker is the list at the left, the screen of the place under the
// cursor at the right, and the filter line under both. The preview of an
// agent or a pane is that pane, of a workspace its focused pane or its first,
// and of a session the same of the session.
//
// A pane's last lines are read from the daemon with a styled capture-pane and
// shown in the pane's own colours, after a frame
// showed the pane with nothing read and never in one (gotoPreviewState.want),
// once for each pane while the picker is open. Nothing runs on a timer: the
// picker opened again reads again.

const (
	// A picker with a preview has telescope.nvim's proportions, which are
	// its defaults for the horizontal layout: listSplitWide percent of the
	// screen's columns and listSplitTall percent of its rows.
	listSplitWide = 80
	listSplitTall = 90
	// listSplitFrame is the columns of a panel that are not its inner
	// width, and listSplitChrome the rows that are not the list's.
	listSplitFrame  = 4
	listSplitChrome = 10
	// listSplitMin is the narrowest fitted inner width that has a preview,
	// and listSplitListMin the least of it the list keeps.
	listSplitMin     = 92
	listSplitListMin = 40
	// listSplitMinRows is the fewest rows the list and the preview ask for.
	listSplitMinRows = 10
	// gotoPreviewKeep is the most of a pane's last lines the preview reads.
	gotoPreviewKeep = 200
	// gotoPreviewTimeout bounds the capture-pane call.
	gotoPreviewTimeout = 5 * time.Second
)

// gotoPaneRef is a pane of a session on the attached machine.
type gotoPaneRef struct {
	session, window string
}

// gotoShot is a pane's screen as it was read.
type gotoShot struct {
	lines   []string
	err     string
	loading bool
}

// gotoPreviewState is what the picker has read since it opened.
type gotoPreviewState struct {
	shots map[gotoPaneRef]gotoShot
	// want is the pane a frame showed with nothing read, when wanted.
	want   gotoPaneRef
	wanted bool
}

// GotoPreviewMsg is a capture-pane reply.
type GotoPreviewMsg struct {
	Session, Window string
	Lines           []string
	Err             error
}

// gotoLayout is the picker's preferred inner width where it opens, and of it
// the preview's, 0 when the picker is the list alone: as a drop-down, and on
// a screen too narrow for both.
func (m *OS) gotoLayout() (width, preview int) {
	if m.gotoDropsDown() {
		return gotoPickerWidth, 0
	}
	return m.listSplit(gotoPickerWidth)
}

// listSplit is the preferred inner width of a picker that previews the row
// under its cursor, and of it the preview's. On a screen too narrow for both
// it is alone, the picker's width as a list, and 0.
func (m *OS) listSplit(alone int) (width, preview int) {
	rw := m.GetRenderWidth()
	w := m.panelWidth(rw*listSplitWide/100 - listSplitFrame)
	if w < listSplitMin {
		return alone, 0
	}
	// The preview's width by the picker's, as telescope gives it.
	switch {
	case w < 150:
		preview = w * 40 / 100
	case w < 200:
		preview = 80
	default:
		preview = 120
	}
	return w, min(preview, w-1-listSplitListMin)
}

// listSplitRows is how many rows the list and the preview of such a picker
// ask for. The renderer fits them to the screen.
func (m *OS) listSplitRows() int {
	return max(m.GetRenderHeight()*listSplitTall/100-listSplitChrome, listSplitMinRows)
}

// gotoPreviewPane is the pane a row's preview shows and the words over it.
// With no pane to show, why says so.
func gotoPreviewPane(r gotoRow) (p gotoPaneRef, title, why string) {
	if r.host != "" {
		return p, "", "No preview of a session on " + r.host
	}
	switch r.kind {
	case gotoAgent, gotoPane:
		return gotoPaneRef{r.session, r.window}, gotoRowLabel(r), ""
	}
	var first, current *sessiontree.Node
	for i := range r.node.Children {
		w := &r.node.Children[i]
		if r.kind == gotoWorkspace && w.Workspace != r.ws {
			continue
		}
		if first == nil {
			first = w
		}
		if current == nil && w.IsCurrent {
			current = w
		}
	}
	if current != nil {
		first = current
	}
	if first == nil {
		return p, "", "No panes here"
	}
	title = gotoRowLabel(r) + " › " + first.Title
	return gotoPaneRef{r.session, first.ID}, title, ""
}

// gotoPreviewLines draws the preview of the row under the cursor: the place's
// name, a blank line, and the last rows of its pane's screen that fit.
func (m *OS) gotoPreviewLines(width, rows int) []string {
	g := &m.gotoPicker
	pal := gumPalette(m.overlayUI())
	bg := pal.Surface
	list := m.gotoFiltered()
	if rows < 1 || width < 4 || g.list.Cursor < 0 || g.list.Cursor >= len(list) {
		return nil
	}
	room := width - 2
	line := func(s string, st func(string) string) string {
		return overlay.Style(bg).Render(" ") + st(ansi.Truncate(s, room, ""))
	}
	mute := func(s string) string { return overlay.Style(bg).Foreground(pal.FgMute).Italic(true).Render(s) }
	head := func(s string) string { return overlay.Style(bg).Foreground(pal.Fg).Bold(true).Render(s) }

	pane, title, why := gotoPreviewPane(list[g.list.Cursor])
	if why != "" {
		return []string{line(why, mute)}
	}
	// A pane of the attached session is drawn by this client, so its screen
	// is read live from its emulator on every frame, as the navigator reads
	// it: the preview follows what the pane prints while the picker is open.
	// A pane anywhere else is the screen read once with capture-pane.
	if pane.session == m.sidebarCurrentSessionID() && list[g.list.Cursor].host == "" {
		heading := line(printableTitle(title), head)
		tag := overlay.Style(bg).Foreground(pal.Success).Render("  live")
		if ansi.StringWidth(heading)+ansi.StringWidth(tag) <= width {
			heading += tag
		}
		if body, ok := m.liveScreen(pane.window, room, rows-2); ok {
			out := []string{heading, ""}
			for _, l := range body {
				out = append(out, overlay.Style(bg).Render(" ")+l)
			}
			return out
		}
	}
	out := []string{line(printableTitle(title), head), ""}
	shot, ok := g.pv.shots[pane]
	switch {
	case !ok:
		g.pv.want, g.pv.wanted = pane, true
		return out
	case shot.loading:
		return out
	case shot.err != "":
		return append(out, line("No preview: "+shot.err, mute))
	case len(shot.lines) == 0:
		return append(out, line("An empty screen", mute))
	}
	body := shot.lines
	if keep := rows - len(out); len(body) > keep {
		body = body[len(body)-max(keep, 0):]
	}
	for _, l := range body {
		out = append(out, overlay.Style(bg).Render(" ")+navScreenLine(l, room))
	}
	return out
}

// GotoPreviewWanted reads the pane a frame of the picker showed with nothing
// read, nil when there is none. Update asks it after every message.
func (m *OS) GotoPreviewWanted() tea.Cmd {
	g := &m.gotoPicker
	if g.source == gotoTickets {
		return m.gotoTicketsWanted()
	}
	if m.gotoFeedOpen() {
		return m.gotoFeedWanted()
	}
	if !g.pv.wanted {
		return nil
	}
	g.pv.wanted = false
	pane := g.pv.want
	if _, ok := g.pv.shots[pane]; ok || !g.open {
		return nil
	}
	if g.pv.shots == nil {
		g.pv.shots = map[gotoPaneRef]gotoShot{}
	}
	g.pv.shots[pane] = gotoShot{loading: true}
	call := m.inboxCaller()
	params := map[string]any{
		"session": pane.session, "window": pane.window,
		"source": "recent", "lines": gotoPreviewKeep, "styled": true,
	}
	ink := navThemeInk()
	return func() tea.Msg {
		msg := GotoPreviewMsg{Session: pane.session, Window: pane.window}
		raw, err := call("capture-pane", params, gotoPreviewTimeout)
		if err != nil {
			msg.Err = err
			return msg
		}
		var res struct {
			Content string `json:"content"`
		}
		if err := jsonx.Unmarshal(raw, &res); err != nil {
			msg.Err = err
			return msg
		}
		// The capture is parsed into cells and drawn again from them, as
		// the navigator's is (navParser): its colours reach the preview and
		// nothing else of it does.
		parser := newNavParser(ink)
		defer parser.Close()
		_, msg.Lines = parser.parse(res.Content, gotoPreviewKeep)
		return msg
	}
}

// applyGotoPreview keeps a pane's screen for the picker that asked for it. A
// reply to a picker since closed is dropped.
func (m *OS) applyGotoPreview(msg GotoPreviewMsg) {
	g := &m.gotoPicker
	pane := gotoPaneRef{msg.Session, msg.Window}
	if !g.open || !g.pv.shots[pane].loading {
		return
	}
	shot := gotoShot{lines: msg.Lines}
	if msg.Err != nil {
		shot.err = msg.Err.Error()
	}
	g.pv.shots[pane] = shot
}
