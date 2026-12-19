package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// TestGotoLabelTellsTheSessionFromThePane: a pane's row names its session
// and its own title in two colours, the theme's, even when the pane is
// titled as its session is, and a session's row has its name in the
// session's colour alone.
func TestGotoLabelTellsTheSessionFromThePane(t *testing.T) {
	noTheme(t)
	pal := overlay.Palette{Fg: rgb(1, 1, 1), FgDim: rgb(2, 2, 2), FgMute: rgb(3, 3, 3)}
	bg := rgb(0, 0, 0)
	base := overlay.Style(bg).Foreground(pal.FgDim)
	ink := ticketColors(pal)
	session := overlay.Style(bg).Foreground(ink.magenta)
	title := overlay.Style(bg).Foreground(ink.green)
	if session.Render("x") == title.Render("x") {
		t.Fatal("the two colours are one, so the test would tell nothing")
	}

	draw := func(r gotoRow) string {
		label := printableTitle(gotoRowLabel(r))
		got := gotoLabelParts(label, "", base, gotoLabelStyles(r, label, base, pal, bg, false))
		if ansi.Strip(got) != label {
			t.Fatalf("the label reads %q, want %q", ansi.Strip(got), label)
		}
		return got
	}
	for _, r := range []gotoRow{
		{kind: gotoPane, sessionLabel: "icarus_adapter", wsLabel: "1", title: "node_cve_updates"},
		{kind: gotoPane, sessionLabel: "icarus_adapter", wsLabel: "1", title: "icarus_adapter"},
		{kind: gotoAgent, sessionLabel: "icarus_adapter", wsLabel: "2", title: "nvim_error", harness: "claude-code"},
	} {
		got := draw(r)
		if !strings.Contains(got, session.Render(r.sessionLabel)) {
			t.Errorf("%s: the session's name is not in the session's colour: %q", r.title, got)
		}
		if !strings.HasSuffix(got, title.Render(r.title)) {
			t.Errorf("%s: the pane's title is not in the pane's colour: %q", r.title, got)
		}
		if !strings.Contains(got, base.Render(" › ")+overlay.Style(bg).Foreground(ink.blue).Render(r.wsLabel)+base.Render(" › ")) {
			t.Errorf("%s: the workspace is not in its own colour between the marks: %q", r.title, got)
		}
	}
	if got := draw(gotoRow{kind: gotoSession, sessionLabel: "icarus_adapter"}); got != session.Render("icarus_adapter") {
		t.Errorf("a session's row is not its name in the session's colour: %q", got)
	}
}
