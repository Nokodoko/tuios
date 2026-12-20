package app

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
)

// feedReplies are the fake serve's answers to the feeds' calls. The events
// are placed around now, so the ones before today are over whenever the test
// runs.
var feedReplies = map[string]func() []byte{
	"/calendar/events": func() []byte {
		now := time.Now()
		at := func(days, hour int) string {
			d := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location()).AddDate(0, 0, days)
			return d.Format(time.RFC3339)
		}
		return []byte(`{"events":[
 {"start":"` + at(2, 13) + `","end":"` + at(2, 14) + `","allDay":false,"source":"work","text":"Planning session"},
 {"start":"` + at(-3, 9) + `","end":"` + at(-3, 10) + `","allDay":false,"source":"work","text":"Old review"},
 {"start":"` + at(0, 23) + `","end":"` + at(0, 23) + `","allDay":false,"source":"home","text":"Standup today"},
 {"start":"` + at(2, 9) + `","end":"` + at(2, 9) + `","allDay":true,"source":"home","text":"Holiday"}
]}`)
	},
	"/calendar/mail": func() []byte {
		return []byte(`{"messages":[
 {"account":"a","message_id":"<abc.1@x.example>","label":"work","kind":"work","from":"Ada Lovelace <ada@example.com>","subject":"Quarterly numbers","unread":true,"triage":{"class":"keep","reason":"laya"},"date":"2026-12-18T10:00:00Z"},
 {"account":"b","label":"home","kind":"personal","from":"spam@example.com","subject":"You won","unread":false,"triage":{"class":"junk","reason":"laya"},"date":"2026-12-19T10:00:00Z"}
]}`)
	},
	"/calendar/todos": func() []byte {
		return []byte(`{"todos":[
 {"id":1,"priority":0,"completed":false,"text":"Someday thing"},
 {"id":2,"priority":1,"completed":false,"text":"Urgent thing see MIG-026"},
 {"id":3,"priority":2,"completed":true,"text":"Finished thing"}
]}`)
	},
}

func feedScreen(t *testing.T, m *OS) (string, []string) {
	t.Helper()
	content, geo, _ := m.renderGotoPicker()
	lines := plainLines(content)
	for i, l := range strings.Split(content, "\n") {
		if w := lipgloss.Width(l); w != geo.Width {
			t.Errorf("line %d is %d cells, the panel is %d: %q", i, w, geo.Width, lines[i])
		}
	}
	return strings.Join(lines, "\n"), lines
}

func openFeed(t *testing.T, key string) (*OS, *icarusCalls) {
	t.Helper()
	m := gotoSplitOS(t, 220, 60)
	calls := &icarusCalls{}
	m.SetIcarusCaller(calls.call)
	m.OpenGotoPicker()
	pressKey(t, m, "space")
	if _, lines := feedScreen(t, m); lineWith(lines, gumLeaderPrompt) < 0 {
		t.Errorf("after space the filter line does not say what the next key lists")
	}
	pressKey(t, m, key)
	return m, calls
}

func TestLeaderEListsTheEventsAhead(t *testing.T) {
	m, calls := openFeed(t, "e")
	if m.gotoPicker.source != gotoEvents || !slicesContains(calls.seen, "GET /calendar/events") {
		t.Fatalf("space e did not read the events: source=%v calls=%v", m.gotoPicker.source, calls.seen)
	}
	text, lines := feedScreen(t, m)
	today, later := lineWith(lines, "> "+time.Now().Format("Mon Jan 02")), lineWith(lines, "Planning session")
	if today < 0 || later < 0 || today > later || !strings.Contains(lines[today], "Standup today") {
		t.Fatalf("today's event is not the first row, over the later one:\n%s", text)
	}
	if strings.Contains(text, "Old review") {
		t.Error("an event before today is listed with nothing typed")
	}
	for _, want := range []string{"Events", "Search events...", "calendar  home", "That day", "ctrl+r refresh"} {
		if !strings.Contains(text, want) {
			t.Errorf("the events do not show %q:\n%s", want, text)
		}
	}
	for _, r := range "old" {
		pressKey(t, m, string(r))
	}
	if text, _ := feedScreen(t, m); !strings.Contains(text, "Old review") {
		t.Errorf("a filter does not find the event before today:\n%s", text)
	}
	pressKey(t, m, "enter")
	if !m.gotoPicker.open || m.gotoPicker.source != gotoEvents {
		t.Error("enter on an event did something")
	}
}

func TestLeaderMListsTheMailKept(t *testing.T) {
	m, calls := openFeed(t, "m")
	if m.gotoPicker.source != gotoMail || !slicesContains(calls.seen, "GET /calendar/mail") {
		t.Fatalf("space m did not read the mail: calls=%v", calls.seen)
	}
	text, _ := feedScreen(t, m)
	for _, want := range []string{"Mail", "Search mail...", "* Ada Lovelace", "Quarterly numbers", "ada@example.com", "unread", "keep (by laya)"} {
		if !strings.Contains(text, want) {
			t.Errorf("the mail does not show %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "You won") {
		t.Error("junk is listed with nothing typed")
	}
	for _, r := range "won" {
		pressKey(t, m, string(r))
	}
	if text, _ := feedScreen(t, m); !strings.Contains(text, "You won") {
		t.Errorf("a filter does not find the junk:\n%s", text)
	}
}

func TestLeaderCListsTheDaysWithTheirAgendaAndTheTodos(t *testing.T) {
	m, calls := openFeed(t, "c")
	if m.gotoPicker.source != gotoCalendar || !slicesContains(calls.seen, "GET /calendar/todos") {
		t.Fatalf("space c did not read the calendar: calls=%v", calls.seen)
	}
	now := time.Now()
	text, lines := feedScreen(t, m)
	if at := lineWith(lines, "> "+now.Format("Mon Jan 02")); at < 0 || !strings.Contains(lines[at], "Standup today") {
		t.Fatalf("the first row is not today with what is on it:\n%s", text)
	}
	if at := lineWith(lines, now.AddDate(0, 0, 2).Format("Mon Jan 02")); at < 0 || !strings.Contains(lines[at], "+1 more") {
		t.Errorf("the day with two events does not say so:\n%s", text)
	}
	if m.gotoCount() != calendarDays {
		t.Errorf("the calendar lists %d days, want %d", m.gotoCount(), calendarDays)
	}
	for _, want := range []string{"Calendar", now.Format("January 2006"), "Mo Tu We Th Fr Sa Su", now.Format("Monday, January 2"), "Todos  2 open", "Urgent thing see MIG-026", "Someday thing"} {
		if !strings.Contains(text, want) {
			t.Errorf("the calendar does not show %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Finished thing") {
		t.Error("a finished todo is listed")
	}
	if urgent, someday := strings.Index(text, "Urgent thing"), strings.Index(text, "Someday thing"); urgent > someday {
		t.Error("the todo with no priority is over the urgent one")
	}

	pressKey(t, m, "space")
	pressKey(t, m, "g")
	if m.gotoFeedOpen() || m.gotoPicker.source != gotoPlaces {
		t.Fatal("space g did not go back to the places")
	}
}

func TestAFeedSaysWhyItCouldNotBeRead(t *testing.T) {
	m := gotoSplitOS(t, 220, 60)
	m.SetIcarusCaller((&icarusCalls{fail: true}).call)
	m.OpenGotoPicker()
	pressKey(t, m, "space")
	pressKey(t, m, "m")
	if text, _ := feedScreen(t, m); !strings.Contains(text, "Could not read it: down") {
		t.Errorf("the failed read is not shown:\n%s", text)
	}
}
