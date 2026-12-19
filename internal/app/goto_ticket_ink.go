package app

import (
	"image/color"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// The tickets' colours. They are the theme's: with a tuios theme its six
// ANSI colours, and with none the terminal's own six, named by slot so the
// terminal paints them in whatever theme it wears. Nothing here names a
// colour of its own.
//
// Each part of a ticket has one. A ticket's state, how urgent it is and what
// kind of work it is are coloured by what they say; each section of the
// preview has its own colour for its heading and its text; and in the
// description, which is the long one and stays in the text colour, the words
// that name something (another ticket, a file, a link, a literal in
// backticks, a host or an org in capitals, a number) are picked out as a
// highlighter picks out tokens.

// ticketInks is the colours the tickets are drawn in.
type ticketInks struct {
	red, green, yellow, blue, magenta, cyan color.Color
	// text is a ticket's own words and quiet what recedes.
	text, quiet color.Color
}

// ticketColors is the tickets' colours under the theme in force.
func ticketColors(pal overlay.Palette) ticketInks {
	k := ticketInks{
		red: ansi.Red, green: ansi.Green, yellow: ansi.Yellow,
		blue: ansi.Blue, magenta: ansi.Magenta, cyan: ansi.Cyan,
		text: pal.Fg, quiet: pal.FgMute,
	}
	if _, _, _, p, ok := theme.EmulatorColors(); ok {
		k.red, k.green, k.yellow, k.blue, k.magenta, k.cyan = p[1], p[2], p[3], p[4], p[5], p[6]
	}
	return k
}

// status, priority and kind are the colour of a ticket's state, of how
// urgent it is, and of its kind.
func (k ticketInks) status(s string) color.Color {
	switch s {
	case "new":
		return k.green
	case "in_progress":
		return k.cyan
	case "blocked":
		return k.yellow
	case "done":
		return k.quiet
	}
	return k.magenta
}

func (k ticketInks) priority(p string) color.Color {
	switch p {
	case "critical":
		return k.red
	case "high":
		return k.yellow
	case "medium":
		return k.blue
	}
	return k.quiet
}

func (k ticketInks) kind(s string) color.Color {
	switch s {
	case "decision", "ask":
		return k.magenta
	case "risk":
		return k.red
	case "validate":
		return k.green
	case "run":
		return k.cyan
	}
	return k.blue
}

// speaker is the colour of who said a line of a ticket's room.
func (k ticketInks) speaker(who string) color.Color {
	switch who {
	case "system":
		return k.quiet
	case "user", "human":
		return k.cyan
	}
	return k.green
}

var (
	// A ticket's key, MIG-026: capitals, a dash, digits.
	inkKeyWord = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,7}-\d+$`)
	// A name in capitals, TSOMALL or POC_TO_PRODUCTION or FNS1801: four or
	// more of capitals, digits and underscores, starting with a capital.
	inkNameWord = regexp.MustCompile(`^[A-Z][A-Z0-9_]{3,}$`)
	// A number, with the marks a count, a version or a percent carries.
	inkNumberWord = regexp.MustCompile(`^\d[\d.,:%]*$`)
	// A file by its ending, FINDINGS.md.
	inkFileWord = regexp.MustCompile(`^[\w.-]*[a-z][\w.-]*\.[A-Za-z]{1,5}$|^[\w.-]+\.(?:md|go|toml|json|yaml|yml|sh|tf|py|lua|txt)$`)
	// A list item's mark at the start of a line.
	inkBulletWord = regexp.MustCompile(`^(?:[-*+]|\d{1,2}[.)])$`)
)

// inkTrim is the punctuation a word is read without. It stays in the text's
// own colour around the word.
const inkTrim = "()[]{}<>,.;:!?'\""

// word is the colour of a word of a ticket's text, and whether it is
// underlined: nil for a word that names nothing. first says the word opens
// its line.
func (k ticketInks) word(word string, first bool) (c color.Color, underline bool) {
	switch {
	case first && inkBulletWord.MatchString(word):
		return k.magenta, false
	case strings.HasPrefix(word, "http://") || strings.HasPrefix(word, "https://"):
		return k.blue, true
	case inkKeyWord.MatchString(word):
		return k.cyan, false
	case inkNameWord.MatchString(word):
		return k.yellow, false
	case inkNumberWord.MatchString(word):
		return k.magenta, false
	case strings.Contains(word, "/") && len(word) > 2, inkFileWord.MatchString(word):
		return k.blue, false
	}
	return nil, false
}

// line draws a line of a ticket's text on bg: base for its words, and the
// words that name something in their colours. Text between backticks is a
// literal, drawn with its backticks. A short line that ends in a colon heads
// what follows it, and is bold.
func (k ticketInks) line(line string, base, bg color.Color) string {
	plain := overlay.Style(bg).Foreground(base)
	if t := strings.TrimSpace(line); strings.HasSuffix(t, ":") && len(t) < 60 && !strings.Contains(t, "`") {
		plain = plain.Bold(true)
	}
	var b strings.Builder
	first := true
	for i, part := range strings.Split(line, "`") {
		if i%2 == 1 {
			b.WriteString(overlay.Style(bg).Foreground(k.green).Render("`" + part + "`"))
			first = false
			continue
		}
		for _, tok := range inkTokens(part) {
			core := strings.Trim(tok, inkTrim)
			if strings.TrimSpace(tok) == "" || core == "" {
				b.WriteString(plain.Render(tok))
				continue
			}
			c, underline := k.word(core, first)
			first = false
			if c == nil {
				b.WriteString(plain.Render(tok))
				continue
			}
			at := strings.Index(tok, core)
			if at > 0 {
				b.WriteString(plain.Render(tok[:at]))
			}
			b.WriteString(overlay.Style(bg).Foreground(c).Underline(underline).Render(core))
			if rest := tok[at+len(core):]; rest != "" {
				b.WriteString(plain.Render(rest))
			}
		}
	}
	return b.String()
}

// inkTokens cuts s into its words and the runs of space between them, in
// order, so that joined they are s again.
func inkTokens(s string) []string {
	var out []string
	start := 0
	for i := 1; i < len(s); i++ {
		if (s[i] == ' ') != (s[i-1] == ' ') {
			out = append(out, s[start:i])
			start = i
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
