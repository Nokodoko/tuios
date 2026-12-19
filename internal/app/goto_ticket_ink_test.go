package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// TestTicketColorsAreTheThemes: with no tuios theme the tickets name the
// terminal's own colour slots, so the terminal paints them in its theme, and
// a line keeps every character while the words that name something are
// picked out.
func TestTicketColorsAreTheThemes(t *testing.T) {
	noTheme(t)
	ink := ticketColors(overlay.Palette{Fg: rgb(1, 2, 3), FgMute: rgb(4, 5, 6)})
	for name, pair := range map[string][2]any{
		"red": {ink.red, ansi.Red}, "green": {ink.green, ansi.Green}, "yellow": {ink.yellow, ansi.Yellow},
		"blue": {ink.blue, ansi.Blue}, "magenta": {ink.magenta, ansi.Magenta}, "cyan": {ink.cyan, ansi.Cyan},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s is %v with no theme, want the terminal's slot %v", name, pair[0], pair[1])
		}
	}
	if ink.status("new") == ink.status("blocked") || ink.priority("critical") == ink.priority("high") || ink.kind("decision") == ink.kind("build") {
		t.Error("two states, two priorities or two kinds share a colour")
	}

	const text = "- see MIG-026 on TSOMALL (ticket 00016113) in `go test ./x` and fns/FINDINGS.md, plain words."
	if got := inkTokens(text); strings.Join(got, "") != text {
		t.Fatalf("the tokens do not join back to the line: %q", got)
	}
	drawn := ink.line(text, rgb(9, 9, 9), rgb(0, 0, 0))
	if got := ansi.Strip(drawn); got != text {
		t.Fatalf("the drawn line reads %q, want %q", got, text)
	}
	for word, want := range map[string]bool{
		"-": true, "MIG-026": true, "TSOMALL": true, "00016113": true, "fns/FINDINGS.md": true,
		"see": false, "plain": false, "words": false,
	} {
		c, _ := ink.word(word, word == "-")
		if (c != nil) != want {
			t.Errorf("word %q coloured=%v, want %v", word, c != nil, want)
		}
	}
	if c, _ := ink.word("-", false); c != nil {
		t.Error("a dash inside a line is drawn as a list mark")
	}
}
