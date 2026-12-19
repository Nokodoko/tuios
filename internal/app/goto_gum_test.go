package app

import (
	"strings"
	"testing"
)

// TestPickerWearsTheGumLook: the places and the tickets are both drawn as the
// ics picker is, with a double frame and an italic title in the look's cyan,
// a "> " prompt over a "Search ..." placeholder, and ">" on the cursor row.
func TestPickerWearsTheGumLook(t *testing.T) {
	truecolor(t)
	m := gotoSplitOS(t, 220, 60)
	calls := &icarusCalls{}
	m.SetIcarusCaller(calls.call)
	m.OpenGotoPicker()

	cyan := "38;2;0;255;255"
	check := func(name, title, placeholder, row string) {
		t.Helper()
		content, _, _ := m.renderGotoPicker()
		raw := strings.Split(content, "\n")
		lines := plainLines(content)
		if !strings.HasPrefix(lines[0], "╔═") || !strings.HasSuffix(lines[0], "═╗") || !strings.Contains(raw[0], cyan) {
			t.Errorf("%s: the top edge is not a cyan double frame: %q", name, raw[0])
		}
		if last := len(lines) - 1; !strings.HasPrefix(lines[last], "╚═") || !strings.HasSuffix(lines[last], "═╝") {
			t.Errorf("%s: the bottom edge is not a double frame: %q", name, lines[last])
		}
		at := lineWith(lines, title)
		if at != 1 || !strings.Contains(raw[at], cyan) || !strings.Contains(raw[at], ";3") && !strings.Contains(raw[at], "[3") {
			t.Errorf("%s: the title is not italic cyan on the first row: %q", name, raw[min(max(at, 0), len(raw)-1)])
		}
		if at := lineWith(lines, "> "+placeholder); at < 0 || !strings.Contains(raw[at], cyan) {
			t.Errorf("%s: no cyan \"> \" prompt over %q:\n%s", name, placeholder, strings.Join(lines, "\n"))
		}
		if at := lineWith(lines, "> "+row); at < 0 || !strings.Contains(raw[at], cyan) {
			t.Errorf("%s: the cursor row is not marked \"> %s\" in cyan:\n%s", name, row, strings.Join(lines, "\n"))
		}
		for i, l := range lines {
			if !strings.HasPrefix(l, "║") && i > 0 && i < len(lines)-1 || !strings.HasSuffix(l, "║") && i > 0 && i < len(lines)-1 {
				t.Errorf("%s: row %d is outside the frame: %q", name, i, l)
			}
		}
	}
	check("places", "Go to", "Search sessions...", "session")
	pressKey(t, m, "space")
	pressKey(t, m, "t")
	check("tickets", "Tickets", "Search tickets...", "ICAR-2")
}
