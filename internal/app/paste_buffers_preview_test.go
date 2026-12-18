package app

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/pastebuf"
)

func TestBufferChooserPreviewsTheBufferUnderTheCursor(t *testing.T) {
	m := newNarrowOS(t, 200, 60)
	if _, err := m.localBuffers().Add("first line\n\tsecond \x1b[31mline\x1b[0m\nthird", pastebuf.Owner{}); err != nil {
		t.Fatal(err)
	}
	m.OpenBufferChooser()

	content, geo, _ := m.renderBufferChooser()
	if want := 200 * listSplitWide / 100; geo.Width != want {
		t.Errorf("the chooser is %d cells wide, want %d of a screen of 200", geo.Width, want)
	}
	if geo.Height < 60*listSplitTall/100-2 || geo.Height > 60*listSplitTall/100 {
		t.Errorf("the chooser is %d rows tall, want about %d of a screen of 60", geo.Height, 60*listSplitTall/100)
	}
	if strings.Contains(ansiEscape.ReplaceAllString(content, ""), "second line") {
		t.Fatal("the text was read in the frame")
	}
	if cmd := m.BufferPreviewWanted(); cmd != nil {
		t.Fatal("the client's own store was read off the update loop")
	}
	content, _, _ = m.renderBufferChooser()
	lines := plainLines(content)
	at := lineWith(lines, "    second line")
	if at < 0 || !strings.Contains(lines[at][:strings.Index(lines[at], "second line")], listDivider()) {
		t.Fatalf("the buffer's text is not in the preview:\n%s", strings.Join(lines, "\n"))
	}
	for i, l := range strings.Split(content, "\n") {
		if w := lipgloss.Width(l); w != geo.Width {
			t.Errorf("line %d is %d cells, the panel is %d", i, w, geo.Width)
		}
	}

	narrow := newNarrowOS(t, 100, 40)
	if _, err := narrow.localBuffers().Add("text", pastebuf.Owner{}); err != nil {
		t.Fatal(err)
	}
	narrow.OpenBufferChooser()
	narrow.renderBufferChooser()
	if narrow.buffers.pv.wanted {
		t.Error("a narrow chooser asked for a preview")
	}
}
