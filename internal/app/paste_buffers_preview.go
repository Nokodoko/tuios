package app

import (
	"encoding/base64"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// The buffer chooser's preview: on a screen wide enough the chooser is the
// list at the left and the text of the buffer under the cursor at the right,
// from its start (listSplit). A row shows the start of one line; the preview
// shows what a paste would type.
//
// A buffer's text is read after a frame showed the buffer with nothing read
// and never in one (bufferPreviewState.want), once for each buffer while the
// chooser is open: from the daemon with show-buffer, or from the client's
// own store.

// bufferPreviewLines is the most lines of a buffer the preview keeps.
const bufferPreviewLines = 200

// bufferRef is a buffer as a row listed it.
type bufferRef struct {
	name    string
	version uint64
}

// bufferText is a buffer's text as it was read.
type bufferText struct {
	lines   []string
	err     string
	loading bool
}

// bufferPreviewState is what the chooser has read since it opened.
type bufferPreviewState struct {
	texts map[bufferRef]bufferText
	// want is the buffer a frame showed with nothing read, when wanted.
	want   bufferRef
	wanted bool
}

// PasteBufferPreviewMsg carries one buffer's text for the chooser's preview.
type PasteBufferPreviewMsg struct {
	Gen     uint64
	Name    string
	Version uint64
	Lines   []string
	Err     error
}

// bufferChooserLayout is the chooser's preferred inner width, of it the
// preview's, and its rows.
func (m *OS) bufferChooserLayout() (width, preview, rows int) {
	width, preview = m.listSplit(bufferChooserWidth)
	if preview > 0 {
		return width, preview, m.listSplitRows()
	}
	return width, 0, bufferChooserRows
}

// bufferPreview draws the preview of the buffer under the cursor: its name
// and size, a blank line, and the first lines of its text that fit.
func (m *OS) bufferPreview(width, rows int) []string {
	b := &m.buffers
	pal := m.overlayUI()
	bg := pal.Surface
	if rows < 1 || width < 4 || b.list.Cursor < 0 || b.list.Cursor >= len(b.items) {
		return nil
	}
	room := width - 2
	line := func(s string, st func(string) string) string {
		return overlay.Style(bg).Render(" ") + st(ansi.Truncate(s, room, ""))
	}
	mute := func(s string) string { return overlay.Style(bg).Foreground(pal.FgMute).Italic(true).Render(s) }
	dim := func(s string) string { return overlay.Style(bg).Foreground(pal.FgDim).Render(s) }
	head := func(s string) string { return overlay.Style(bg).Foreground(pal.Fg).Bold(true).Render(s) }

	it := b.items[b.list.Cursor]
	title := printableTitle(it.Name) + " · " + byteSize(it.Bytes)
	if it.Pane != "" {
		title += " · from pane " + paneTagTitle(it.Pane)
	}
	out := []string{line(title, head), ""}
	ref := bufferRef{it.Name, it.Version}
	text, ok := b.pv.texts[ref]
	switch {
	case !ok:
		b.pv.want, b.pv.wanted = ref, true
		return out
	case text.loading:
		return out
	case text.err != "":
		return append(out, line("No preview: "+text.err, mute))
	case len(text.lines) == 0:
		return append(out, line("No text", mute))
	}
	body := text.lines
	if keep := max(rows-len(out), 0); len(body) > keep {
		body = body[:keep]
	}
	for _, l := range body {
		out = append(out, line(l, dim))
	}
	return out
}

// BufferPreviewWanted reads the buffer a frame of the chooser showed with
// nothing read, nil when there is none or the client's own store answered.
// Update asks it after every message.
func (m *OS) BufferPreviewWanted() tea.Cmd {
	b := &m.buffers
	if !b.pv.wanted {
		return nil
	}
	b.pv.wanted = false
	ref := b.pv.want
	if _, ok := b.pv.texts[ref]; ok || !b.open {
		return nil
	}
	if b.pv.texts == nil {
		b.pv.texts = map[bufferRef]bufferText{}
	}
	b.pv.texts[ref] = bufferText{loading: true}
	msg := PasteBufferPreviewMsg{Gen: b.gen, Name: ref.name, Version: ref.version}
	if !m.buffersInDaemon() {
		got, err := m.localBuffers().Get(ref.name, ref.version, nil)
		msg.Lines, msg.Err = bufferTextLines(got.Data), err
		m.handlePasteBufferPreview(msg)
		return nil
	}
	call := m.bufferCall()
	params := map[string]any{"name": ref.name, "version": ref.version, "encoding": "base64"}
	return func() tea.Msg {
		raw, err := call("show-buffer", params)
		if err != nil {
			msg.Err = err
			return msg
		}
		var res struct {
			Data    string `json:"data"`
			DataB64 string `json:"data_b64"`
		}
		if err := jsonx.Unmarshal(raw, &res); err != nil {
			msg.Err = err
			return msg
		}
		data := res.Data
		if res.DataB64 != "" {
			if raw, err := base64.StdEncoding.DecodeString(res.DataB64); err == nil {
				data = string(raw)
			}
		}
		msg.Lines = bufferTextLines(data)
		return msg
	}
}

// bufferTextLines is a buffer's text as the lines the preview draws: the
// first bufferPreviewLines, with no control characters and no blanks at a
// line's end.
func bufferTextLines(data string) []string {
	if data == "" {
		return nil
	}
	lines := strings.SplitN(data, "\n", bufferPreviewLines+1)
	if len(lines) > bufferPreviewLines {
		lines = lines[:bufferPreviewLines]
	}
	for i, l := range lines {
		lines[i] = strings.TrimRight(printableRunes(strings.ReplaceAll(ansi.Strip(l), "\t", "    ")), " ")
	}
	return lines
}

// handlePasteBufferPreview keeps a buffer's text for the chooser that asked
// for it. A reply to a chooser since closed is dropped.
func (m *OS) handlePasteBufferPreview(msg PasteBufferPreviewMsg) {
	b := &m.buffers
	ref := bufferRef{msg.Name, msg.Version}
	if !b.open || msg.Gen != b.gen || !b.pv.texts[ref].loading {
		return
	}
	text := bufferText{lines: msg.Lines}
	switch {
	case msg.Err != nil && isChangedErr(msg.Err):
		text.err = "the buffer changed after the list showed it"
	case msg.Err != nil:
		text.err = msg.Err.Error()
	}
	b.pv.texts[ref] = text
}
