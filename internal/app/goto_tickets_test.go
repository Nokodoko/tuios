package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

const ticketsJSON = `[
 {"ticket_id":"tkt_1","key":"ICAR-1","title":"Low thing","status":"new","priority":"low","project_id":"icarus"},
 {"ticket_id":"tkt_2","key":"ICAR-2","title":"Urgent thing","description":"First line.\nSecond \u001b[31mline\u001b[0m.","status":"new","priority":"critical","project_id":"icarus","done_when":"It is fixed"},
 {"ticket_id":"tkt_3","key":"ICAR-3","title":"Finished thing","status":"done","priority":"high","project_id":"icarus"}
]`

type icarusCalls struct {
	seen []string
	body map[string]string
	fail bool
}

func (c *icarusCalls) call(method, path string, body any) ([]byte, error) {
	c.seen = append(c.seen, method+" "+path)
	if c.fail {
		return nil, errors.New("down")
	}
	switch {
	case method == "GET" && path == "/tickets":
		return []byte(ticketsJSON), nil
	case method == "GET" && feedReplies[path] != nil:
		return feedReplies[path](), nil
	case method == "GET":
		return []byte(`{"messages":[{"from":"system","text":"filed by user"},{"from":"lead","text":"on it"}]}`), nil
	}
	raw, _ := json.Marshal(body)
	_ = json.Unmarshal(raw, &c.body)
	return []byte(`{}`), nil
}

func pressKey(t *testing.T, m *OS, key string) {
	t.Helper()
	msg := tea.KeyPressMsg{}
	switch key {
	case "space":
		msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	default:
		r := []rune(key)[0]
		msg = tea.KeyPressMsg{Code: r, Text: key}
	}
	if msg.String() != key {
		t.Fatalf("the press for %q reads %q", key, msg.String())
	}
	cmd, took := m.ListPickerKey(key, msg)
	if !took {
		t.Fatalf("the picker did not take %q", key)
	}
	runTicketCmd(m, cmd)
}

// runTicketCmd runs a command and what the frame after it asks for, as
// Update does after every message.
func runTicketCmd(m *OS, cmd tea.Cmd) {
	for range 8 {
		if cmd != nil {
			if msg := cmd(); msg != nil {
				if feed, ok := msg.(GotoFeedMsg); ok {
					m.applyGotoFeed(feed)
				} else {
					m.applyGotoTicketMsg(msg)
				}
			}
		}
		if !m.gotoPicker.open {
			return
		}
		m.renderGotoPicker()
		if cmd = m.GotoPreviewWanted(); cmd == nil {
			return
		}
	}
}

func TestGotoLeaderListsTheTicketsAndThePromptPostsToTheRoom(t *testing.T) {
	m := gotoSplitOS(t, 220, 60)
	calls := &icarusCalls{}
	m.SetIcarusCaller(calls.call)
	m.OpenGotoPicker()
	if content, _, _ := m.renderGotoPicker(); !strings.Contains(ansiEscape.ReplaceAllString(content, ""), "space t e m c l g") {
		t.Error("go-to does not say how to reach the tickets")
	}

	pressKey(t, m, "space")
	if !m.gotoPicker.leader || m.GotoPickerQuery() != "" {
		t.Fatalf("space on an empty filter is not the leader: leader=%v query=%q", m.gotoPicker.leader, m.GotoPickerQuery())
	}
	pressKey(t, m, "t")
	if !m.GotoTicketsOpen() {
		t.Fatal("space t did not list the tickets")
	}
	content, _, _ := m.renderGotoPicker()
	lines := plainLines(content)
	urgent, low := lineWith(lines, "ICAR-2"), lineWith(lines, "ICAR-1")
	if urgent < 0 || low < 0 || urgent > low {
		t.Fatalf("the urgent ticket (line %d) is not listed over the low one (line %d):\n%s", urgent, low, strings.Join(lines, "\n"))
	}
	if lineWith(lines, "ICAR-3") >= 0 {
		t.Error("a finished ticket is listed with nothing typed")
	}
	text := strings.Join(lines, "\n")
	for _, want := range []string{"Tickets", "Second line.", "Done when", "It is fixed", "lead: on it", "ask the agent"} {
		if !strings.Contains(text, want) {
			t.Errorf("the tickets do not show %q:\n%s", want, text)
		}
	}
	if want := "GET /rooms/tkt:tkt_2/messages?limit=30"; len(calls.seen) != 2 || calls.seen[1] != want {
		t.Errorf("calls = %v, want the list and then %q", calls.seen, want)
	}

	pressKey(t, m, "enter")
	if !m.gotoPicker.tk.prompting || !m.gotoPicker.open {
		t.Fatal("enter on a ticket did not put the keyboard on the prompt")
	}
	for _, r := range "hi" {
		pressKey(t, m, string(r))
	}
	if m.GotoPickerQuery() != "" || m.gotoPicker.tk.prompt.String() != "hi" {
		t.Fatalf("typing went to the filter %q, not the prompt %q", m.GotoPickerQuery(), m.gotoPicker.tk.prompt.String())
	}
	pressKey(t, m, "enter")
	if calls.body["text"] != "hi" || !slicesContains(calls.seen, "POST /rooms/tkt:tkt_2/messages") {
		t.Errorf("the line was not posted to the ticket's room: %v %v", calls.seen, calls.body)
	}
	if got := m.gotoPicker.tk.prompt.String(); got != "" {
		t.Errorf("the prompt still holds %q after the send", got)
	}
	pressKey(t, m, "esc")
	if m.gotoPicker.tk.prompting || !m.gotoPicker.open {
		t.Fatal("esc on the prompt did not give the keyboard back to the list")
	}

	for _, r := range "finished" {
		pressKey(t, m, string(r))
	}
	content, _, _ = m.renderGotoPicker()
	if lineWith(plainLines(content), "ICAR-3") < 0 {
		t.Error("a filter does not find the finished ticket")
	}

	m.SetGotoPickerQuery("")
	pressKey(t, m, "space")
	pressKey(t, m, "g")
	if m.GotoTicketsOpen() || !m.gotoPicker.open {
		t.Fatal("space g did not go back to the places")
	}
}

func TestGotoTicketsSayWhyTheyCouldNotBeRead(t *testing.T) {
	m := gotoSplitOS(t, 220, 60)
	calls := &icarusCalls{fail: true}
	m.SetIcarusCaller(calls.call)
	m.OpenGotoPicker()
	pressKey(t, m, "space")
	pressKey(t, m, "t")
	content, _, _ := m.renderGotoPicker()
	if text := ansiEscape.ReplaceAllString(content, ""); !strings.Contains(text, "Could not read the tickets: down") {
		t.Errorf("the failed read is not shown:\n%s", text)
	}
	pressKey(t, m, "enter")
	if m.gotoPicker.tk.prompting {
		t.Error("enter with no ticket opened the prompt")
	}
}

func slicesContains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
