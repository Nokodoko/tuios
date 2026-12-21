package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

// TestGotoPreviewsAPaneOfThisSessionLive: a pane of the attached session is
// previewed from its emulator on every frame, so what it prints after the
// picker opened is in the next frame's preview, marked live, with no
// capture-pane call. A pane with no emulator here is read with capture-pane,
// as before.
func TestGotoPreviewsAPaneOfThisSessionLive(t *testing.T) {
	m := gotoSplitOS(t, 220, 60)
	em := vt.NewEmulator(80, 24)
	if _, err := em.Write([]byte("first line\r\n")); err != nil {
		t.Fatal(err)
	}
	m.Windows[0].Terminal = em
	var calls []string
	m.SetInboxVerbCaller(func(verb string, _ map[string]any, _ time.Duration) (json.RawMessage, error) {
		calls = append(calls, verb)
		return json.RawMessage(`{"content":"captured screen\n"}`), nil
	}, nil)
	m.OpenGotoPickerWith("kind:pane one")

	content, _, _ := m.renderGotoPicker()
	text := strings.Join(plainLines(content), "\n")
	if !strings.Contains(text, "first line") || !strings.Contains(text, "live") {
		t.Fatalf("the pane's screen is not previewed live:\n%s", text)
	}
	if _, err := em.Write([]byte("printed later\r\n")); err != nil {
		t.Fatal(err)
	}
	content, _, _ = m.renderGotoPicker()
	if text := strings.Join(plainLines(content), "\n"); !strings.Contains(text, "printed later") {
		t.Errorf("a line printed after the picker opened is not in the next frame:\n%s", text)
	}
	if cmd := m.GotoPreviewWanted(); cmd != nil || len(calls) != 0 {
		t.Errorf("a live pane was read with capture-pane: calls=%v", calls)
	}

	// The second pane has no emulator on this client, so it is captured.
	m.SetGotoPickerQuery("kind:pane two")
	m.renderGotoPicker()
	cmd := m.GotoPreviewWanted()
	if cmd == nil {
		t.Fatal("a pane with no emulator here was not read with capture-pane")
	}
	m.applyGotoPreview(cmd().(GotoPreviewMsg))
	content, _, _ = m.renderGotoPicker()
	text = strings.Join(plainLines(content), "\n")
	if !strings.Contains(text, "captured screen") || strings.Contains(text, "  live") {
		t.Errorf("the captured pane is not previewed from its capture, unmarked:\n%s", text)
	}
}
