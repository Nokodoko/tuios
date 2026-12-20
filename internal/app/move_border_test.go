package app

import "testing"

// TestMoveFocusedBorderGoesTheWayTheKeySays moves the divider between the
// master and the stack from each side of it. Left and right move it left and
// right whichever pane has the focus, which is what resize_pane_* does not
// do: that narrows or widens the focused pane, so the divider goes opposite
// ways from its two sides.
func TestMoveFocusedBorderGoesTheWayTheKeySays(t *testing.T) {
	for _, focus := range []int{0, 1} {
		for dir, want := range map[string]int{"right": 5, "left": -5} {
			m := modeOS(t, LayoutModeMasterStack, false, 0, 3, 160, 40)
			m.FocusedWindow = focus
			before := m.Windows[0].Width

			if !m.MoveFocusedBorder(dir, 5) {
				t.Fatalf("focus %d, %s: nothing moved", focus, dir)
			}
			if got := m.Windows[0].Width - before; got != want {
				t.Errorf("focus %d, %s: the master pane changed by %d columns, want %d", focus, dir, got, want)
			}
		}
	}
}

// TestMoveFocusedBorderMovesTheStackDivider moves the row between two stacked
// panes down from the pane above it and from the pane below it.
func TestMoveFocusedBorderMovesTheStackDivider(t *testing.T) {
	for _, focus := range []int{1, 2} {
		m := modeOS(t, LayoutModeMasterStack, false, 0, 3, 160, 40)
		m.FocusedWindow = focus
		before := m.Windows[1].Height

		m.MoveFocusedBorder("down", 2)
		if got := m.Windows[1].Height - before; got != 2 {
			t.Errorf("focus %d: the upper stack pane changed by %d rows, want 2", focus, got)
		}
	}
}
