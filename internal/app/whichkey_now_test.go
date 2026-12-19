package app

import (
	"testing"
	"time"
)

// TestShowWhichKeyNeedsNoWait: prefix_whichkey leaves the leader armed, with
// no sub-menu, and puts the which-key time past the delay, so the frame after
// it draws the menu and the next key is still the key after the leader.
func TestShowWhichKeyNeedsNoWait(t *testing.T) {
	m := newNarrowOS(t, 160, 48)
	m.ArmLeader()
	if time.Since(m.LastPrefixTime) > m.Settings.WhichKeyDelay() {
		t.Fatal("the menu is due the moment the leader is armed, so the test would tell nothing")
	}
	m.OpenSubMenu(SubMenuWorkspace)
	m.ShowWhichKey()
	if s := m.MenuState(); !s.Prefix || s.Sub != SubMenuNone || s.Menu != "" {
		t.Fatalf("after ShowWhichKey the menus are %+v, want the leader alone", s)
	}
	if time.Since(m.LastPrefixTime) <= m.Settings.WhichKeyDelay() {
		t.Error("the which-key menu still waits")
	}
}
