package app

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestEnterOnAMailOpensItInTheMailClient: enter on a row of the mail feed
// asks for a popup that runs the opener with the row's account, its
// Message-ID without the angle brackets, the sender's address and the
// subject, and the picker closes. With no opener on PATH the picker stays and
// a notice says what is missing.
func TestEnterOnAMailOpensItInTheMailClient(t *testing.T) {
	var popups []commandPopupRequest
	prevOpen, prevPath := commandPopupOpener, mailOpenerPath
	commandPopupOpener = func(r commandPopupRequest) error { popups = append(popups, r); return nil }
	t.Cleanup(func() { commandPopupOpener, mailOpenerPath = prevOpen, prevPath })

	mailOpenerPath = func() (string, error) { return "", errors.New("not found") }
	m, _ := openFeed(t, "m")
	if text, _ := feedScreen(t, m); !strings.Contains(text, "open in the mail client") {
		t.Errorf("the mail feed does not say what enter does:\n%s", text)
	}
	pressKey(t, m, "enter")
	if !m.gotoPicker.open || len(popups) != 0 {
		t.Fatalf("with no opener the picker closed or a popup opened: open=%v popups=%d", m.gotoPicker.open, len(popups))
	}
	if n := lastNotice(m); !strings.Contains(n.Message, mailOpener) {
		t.Errorf("the notice does not name the missing program: %q", n.Message)
	}

	mailOpenerPath = func() (string, error) { return "/opt/bin/" + mailOpener, nil }
	pressKey(t, m, "enter")
	if m.gotoPicker.open {
		t.Error("the picker stayed open over the mail client")
	}
	if len(popups) != 1 {
		t.Fatalf("%d popups were asked for, want 1", len(popups))
	}
	want := []string{"/opt/bin/" + mailOpener, "a", "abc.1@x.example", "ada@example.com", "Quarterly numbers"}
	if got := popups[0]; !slices.Equal(got.Command, want) || got.Session != m.SessionName || got.Width != mailPopupWidth {
		t.Errorf("the popup is %+v, want the command %q in this session", got, want)
	}

	// A serve that does not carry the Message-ID yet leaves that argument
	// empty, for the opener to find the message by the other two.
	argv := mailOpenArgv("x", icarusMail{Account: "cmj", Subject: "Hi"}, "a@b.c")
	if !slices.Equal(argv, []string{"x", "cmj", "", "a@b.c", "Hi"}) {
		t.Errorf("with no Message-ID the command is %q", argv)
	}
}

// TestEnterOnAnEventStillDoesNothing: the feeds that are only read keep enter
// inert, and say nothing of it in their footer.
func TestEnterOnAnEventStillDoesNothing(t *testing.T) {
	m, _ := openFeed(t, "e")
	if text, _ := feedScreen(t, m); strings.Contains(text, "open in the mail client") {
		t.Error("the events' footer names the mail client")
	}
	pressKey(t, m, "enter")
	if !m.gotoPicker.open || m.gotoPicker.source != gotoEvents {
		t.Error("enter on an event did something")
	}
}
