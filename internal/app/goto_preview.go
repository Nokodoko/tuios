package app

import (
	"strings"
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
// A pane's screen is read from the daemon with capture-pane, after a frame
// showed the pane with nothing read and never in one (gotoPreviewState.want),
// once for each pane while the picker is open. Nothing runs on a timer: the
// picker opened again reads again.

const (
	// gotoSplitWidth is the picker's preferred inner width with a preview,
	// and gotoSplitMin the narrowest fitted width that has one.
	gotoSplitWidth = 170
	gotoSplitMin   = 110
	// gotoSplitListShare is the percent of the width the list keeps, and
	// gotoSplitListMin the least it keeps.
	gotoSplitListShare = 45
	gotoSplitListMin   = 56
	// gotoSplitRows is how many rows the list and the preview have.
	gotoSplitRows = 24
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
	w := m.panelWidth(gotoSplitWidth)
	if w < gotoSplitMin {
		return gotoPickerWidth, 0
	}
	list := max(w*gotoSplitListShare/100, gotoSplitListMin)
	return w, w - list - 1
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
	pal := m.overlayUI()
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
	dim := func(s string) string { return overlay.Style(bg).Foreground(pal.FgDim).Render(s) }
	head := func(s string) string { return overlay.Style(bg).Foreground(pal.Fg).Bold(true).Render(s) }

	pane, title, why := gotoPreviewPane(list[g.list.Cursor])
	if why != "" {
		return []string{line(why, mute)}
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
		out = append(out, line(l, dim))
	}
	return out
}

// GotoPreviewWanted reads the pane a frame of the picker showed with nothing
// read, nil when there is none. Update asks it after every message.
func (m *OS) GotoPreviewWanted() tea.Cmd {
	g := &m.gotoPicker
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
	params := map[string]any{"session": pane.session, "window": pane.window, "trim": true}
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
		msg.Lines = gotoScreenLines(res.Content)
		return msg
	}
}

// gotoScreenLines is a captured screen as the lines the preview draws: no
// escape sequences, no control characters, no blanks at a line's end and no
// blank lines at the screen's.
func gotoScreenLines(content string) []string {
	lines := strings.Split(ansi.Strip(content), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(printableRunes(strings.ReplaceAll(l, "\t", "    ")), " ")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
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
