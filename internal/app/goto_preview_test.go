package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func gotoSplitOS(t *testing.T, w, h int) *OS {
	t.Helper()
	m := daemonRailOS(t, w, h)
	m.CurrentWorkspace = 1
	m.Windows = []*terminal.Window{
		{ID: "a", CustomName: "one", Width: 80, Height: 24, Workspace: 1},
		{ID: "b", CustomName: "two", Width: 80, Height: 24, Workspace: 2},
	}
	return m
}

func plainLines(content string) []string {
	return strings.Split(ansiEscape.ReplaceAllString(content, ""), "\n")
}

// dividerAt is the byte offset of the bar between the list and the preview
// on a row of a panel, -1 on a row with none. The panel's own frame, which is
// the same glyph at the row's two ends, is not it.
func dividerAt(line string) int {
	rest := strings.TrimPrefix(line, listDivider())
	at := strings.Index(strings.TrimSuffix(rest, listDivider()), listDivider())
	if at < 0 {
		return -1
	}
	return at + len(line) - len(rest)
}

func lineWith(lines []string, sub string) int {
	for i, l := range lines {
		if strings.Contains(l, sub) {
			return i
		}
	}
	return -1
}

func TestGotoSplitsIntoListPreviewAndPromptBelow(t *testing.T) {
	m := gotoSplitOS(t, 220, 60)
	var asked []map[string]any
	m.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "capture-pane" {
			t.Errorf("the preview called %q", verb)
		}
		asked = append(asked, params)
		return json.RawMessage(`{"content":"first line\n\u001b[31mred\u001b[0m prompt $ \n\n"}`), nil
	}, nil)
	m.OpenGotoPickerWith("kind:pane ")

	content, geo, hits := m.renderGotoPicker()
	lines := plainLines(content)
	row, prompt := lineWith(lines, "› one"), lineWith(lines, "kind:pane")
	if row < 0 || dividerAt(lines[row]) < 0 {
		t.Fatalf("no row with a preview beside it in:\n%s", strings.Join(lines, "\n"))
	}
	if prompt < row {
		t.Errorf("the filter line is on line %d, over the list on line %d", prompt, row)
	}
	for i, l := range strings.Split(content, "\n") {
		if w := lipgloss.Width(l); w != geo.Width {
			t.Errorf("line %d is %d cells, the panel is %d: %q", i, w, geo.Width, lines[i])
		}
	}
	bar := lipgloss.Width(lines[row][:dividerAt(lines[row])])
	for _, h := range hits {
		if h.Rect.X1 > bar {
			t.Errorf("row %d takes clicks to column %d, past the divider at %d", h.Idx, h.Rect.X1, bar)
		}
	}

	cmd := m.GotoPreviewWanted()
	if cmd == nil {
		t.Fatal("the frame asked for no screen")
	}
	if again := m.GotoPreviewWanted(); again != nil {
		t.Error("the screen was asked for twice")
	}
	m.applyGotoPreview(cmd().(GotoPreviewMsg))
	if len(asked) != 1 || asked[0]["window"] == "" {
		t.Fatalf("capture-pane was called with %v", asked)
	}
	content, _, _ = m.renderGotoPicker()
	lines = plainLines(content)
	shot := lineWith(lines, "red prompt $")
	if shot < 0 || lipgloss.Width(lines[shot][:strings.Index(lines[shot], "red prompt $")]) < bar {
		t.Errorf("the pane's screen is not in the preview:\n%s", strings.Join(lines, "\n"))
	}
	if asked[0]["styled"] != true {
		t.Errorf("the capture was not asked for styled: %v", asked[0])
	}
	raw := strings.Split(content, "\n")[shot]
	if red := strings.Index(raw, "red"); red < 0 || !strings.Contains(raw[:red], "31m") && !strings.Contains(raw[:red], "38;") {
		t.Errorf("the pane's red is not in the preview: %q", raw)
	}
	if m.GotoPreviewWanted() != nil {
		t.Error("a screen already read was asked for again")
	}

	m.CloseGotoPicker()
	if m.gotoPicker.pv.shots != nil {
		t.Error("the closed picker kept its screens")
	}
}

func TestGotoIsTheListAloneWhenNarrowOrADropDown(t *testing.T) {
	narrow := gotoSplitOS(t, 100, 40)
	drop := gotoSplitOS(t, 220, 60)
	drop.Settings.GotoPosition = config.GotoPositionTopLeft
	for name, m := range map[string]*OS{"narrow": narrow, "drop-down": drop} {
		m.OpenGotoPickerWith("kind:pane ")
		content, _, _ := m.renderGotoPicker()
		lines := plainLines(content)
		row, prompt := lineWith(lines, "› one"), lineWith(lines, "kind:pane")
		if row < 0 || prompt < 0 || prompt > row {
			t.Errorf("%s: filter line %d, first row %d, want the filter over the list", name, prompt, row)
		}
		if row >= 0 && dividerAt(lines[row]) >= 0 {
			t.Errorf("%s: the row has a preview beside it: %q", name, lines[row])
		}
		if m.GotoPreviewWanted() != nil {
			t.Errorf("%s: a screen was asked for with no preview", name)
		}
	}
}
