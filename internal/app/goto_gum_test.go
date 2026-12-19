package app

import (
	"strings"
	"testing"
)

// TestPickerWearsTheGumLook: the places and the tickets are both drawn as the
// ics picker is, with an italic title in the look's cyan, a "> " prompt over
// a "Search ..." placeholder, ">" on the cursor row, and a thin cyan frame
// when gumFramed asks for one and no frame at all when it does not.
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
		last := len(lines) - 1
		switch {
		case !gumFramed:
			for i, l := range lines {
				if i == 0 || i == last {
					if strings.TrimSpace(l) != "" {
						t.Errorf("%s: the unframed panel's edge row %d is not blank: %q", name, i, l)
					}
				} else if strings.HasPrefix(l, "│") || strings.HasSuffix(l, "│") {
					t.Errorf("%s: row %d of the unframed panel has a frame: %q", name, i, l)
				}
			}
		case !strings.HasPrefix(lines[0], "╭─") || !strings.HasSuffix(lines[0], "─╮") || !strings.Contains(raw[0], cyan):
			t.Errorf("%s: the top edge is not a thin cyan frame: %q", name, raw[0])
		case !strings.HasPrefix(lines[last], "╰─") || !strings.HasSuffix(lines[last], "─╯"):
			t.Errorf("%s: the bottom edge is not a thin frame: %q", name, lines[last])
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
			if gumFramed && i > 0 && i < last && (!strings.HasPrefix(l, "│") || !strings.HasSuffix(l, "│")) {
				t.Errorf("%s: row %d is outside the frame: %q", name, i, l)
			}
		}
	}
	check("places", "Go to", "Search sessions...", "session")
	pressKey(t, m, "space")
	pressKey(t, m, "t")
	check("tickets", "Tickets", "Search tickets...", "ICAR-2")
}
