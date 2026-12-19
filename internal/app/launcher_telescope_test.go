package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/pkg/applist"
)

// TestLauncherIsATelescopePicker: the launcher is drawn as go-to is, the
// programs at the left, the program under the cursor at the right and the
// filter under both, in the same look, and go-to's leader reaches it.
func TestLauncherIsATelescopePicker(t *testing.T) {
	m := gotoSplitOS(t, 220, 60)
	m.OpenGotoPicker()
	pressKey(t, m, "space")
	if cmd, took := m.ListPickerKey("l", tea.KeyPressMsg{Code: 'l', Text: "l"}); !took || cmd == nil {
		t.Fatal("space l did not start the launcher's scan")
	}
	if m.gotoPicker.open || !m.ShowLauncher {
		t.Fatalf("space l did not swap go-to for the launcher: goto=%v launcher=%v", m.gotoPicker.open, m.ShowLauncher)
	}
	m.LauncherItems = []LauncherItem{
		{Entry: applist.Entry{Name: "ffmpeg", Path: "/usr/bin/ffmpeg", Dir: "/usr/bin"}},
		{Entry: applist.Entry{Name: "firefox", Path: "/usr/bin/firefox", Dir: "/usr/bin", Display: "Firefox", Detail: "Web Browser"}},
	}

	content, geo, hits := m.renderLauncher()
	lines := plainLines(content)
	text := strings.Join(lines, "\n")
	for i, l := range strings.Split(content, "\n") {
		if w := lipgloss.Width(l); w != geo.Width {
			t.Errorf("line %d is %d cells, the panel is %d", i, w, geo.Width)
		}
	}
	row, prompt := lineWith(lines, "> ffmpeg"), lineWith(lines, "> Search programs...")
	if row < 0 || prompt < row || dividerAt(lines[row]) < 0 {
		t.Fatalf("the launcher is not a list beside a preview over its filter line (row %d, filter %d):\n%s", row, prompt, text)
	}
	for _, want := range []string{"Run a program", "runs    /usr/bin/ffmpeg", "found   /usr/bin", "2/2"} {
		if !strings.Contains(text, want) {
			t.Errorf("the launcher does not show %q:\n%s", want, text)
		}
	}
	if len(hits) != 2 || hits[0].Rect.Y0 != geo.BodyY {
		t.Errorf("the rows' hit boxes are %+v, want two from the body's first line %d", hits, geo.BodyY)
	}
	if want := 220 * listSplitWide / 100; geo.Width > want {
		t.Errorf("the launcher is %d cells wide, over %d of the screen's 220", geo.Width, want)
	}
	if !acrylicLayer(launcherLayerID) {
		t.Error("the launcher is not drawn as glass")
	}

	m.launcherList.Cursor = 1
	if content, _, _ = m.renderLauncher(); !strings.Contains(ansiEscape.ReplaceAllString(content, ""), "Web Browser") {
		t.Error("the preview does not follow the cursor to the second program")
	}
}
