package app

import (
	"errors"
	"image/color"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

// The picker's feeds: what the icarus web UI shows in its calendar column,
// as sources of the picker. After the picker's leader, space, e lists the
// events, m the mail and c the calendar.
//
// Each is read from the icarus serve the tickets are read from, with the
// calls the web UI makes (GET /calendar/events, /calendar/mail and
// /calendar/todos), off the update loop after a frame asked for it. A feed is
// read to look at: enter does nothing on a row, and ctrl+r reads it again.
//
//   - Events are the appointments, the next first. With nothing typed the
//     ones before today are left out; a filter finds them too.
//   - Mail is the combined inbox as the serve triaged it, newest first, the
//     junk left out until a filter asks.
//   - The calendar is the days from today, six weeks of them. A day's preview
//     is its month with the day marked, what is on that day, and the open
//     todos.

const (
	gotoEvents gotoSource = iota + gotoTickets + 1
	gotoMail
	gotoCalendar
)

// calendarDays is how many days the calendar lists, from today.
const calendarDays = 42

// feedItem is one row of a feed and what its preview shows.
type feedItem struct {
	// search is what the words of a query are matched against.
	search string
	// aside says the row is left out while nothing is typed: an event that
	// is over, a mail the serve called junk.
	aside   bool
	row     func(ink ticketInks, pal overlay.Palette, selected bool, rowBg color.Color, width int) string
	preview func(ink ticketInks, pal overlay.Palette, bg color.Color, width, rows int) []string
	// open is what enter does on the row, nil for a row that is only read.
	// It reports whether it did something, for the picker to close on.
	open func(m *OS) (tea.Cmd, bool)
	// video is the YouTube video the row is, nil on the other feeds.
	video *ytVideo
}

// gotoFeedState is a feed while the picker lists it.
type gotoFeedState struct {
	// gen numbers the listings, so a reply to one since left is dropped.
	gen      uint64
	items    []feedItem
	loaded   bool
	loading  bool
	err      string
	wantList bool
	// filtered is the rows the query keeps, as indexes into items, built
	// for filteredFor.
	filtered    []int
	filteredFor string
	built       bool
	// searched is the query a searching feed's items were read for.
	searched string
}

// GotoFeedMsg is a feed as the serve gave it.
type GotoFeedMsg struct {
	Gen    uint64
	Source gotoSource
	Items  []feedItem
	Err    error
}

// feedSpec is what a feed is called and how it is read.
type feedSpec struct {
	title, placeholder, none, noneOpen string
	// enter is what the footer says enter does on a row, "" when the feed's
	// rows are only read.
	enter string
	read  func(call icarusCall, now time.Time) ([]feedItem, error)
	// reader, when set, is read's place for a feed that is not the serve's:
	// on the update loop it takes what the read needs, and the function it
	// returns runs off it.
	reader func(m *OS) func(now time.Time) ([]feedItem, error)
	// search says the query is not a filter but what enter reads the feed
	// for, as a search engine's box is.
	search bool
	// titleOf, when set, is the title as it stands now.
	titleOf func(m *OS) string
	// wanted, when set, is a read a frame of the feed asked for beyond the
	// listing, such as a preview's.
	wanted func(m *OS) tea.Cmd
	// hints are the feed's own keys, for the footer.
	hints []overlay.Hint
}

// feedSpecOf is the feed a source names, and whether it names one. It is a
// function and not a table: a feed's reader reaches, through what enter does
// on a row, the code that asks which feed is open, and Go refuses that cycle
// in a package-level initializer.
func feedSpecOf(source gotoSource) (feedSpec, bool) {
	spec, ok := map[gotoSource]feedSpec{
		gotoEvents: {
			title: "Events", placeholder: "Search events...",
			none: "No events", noneOpen: "Nothing ahead. Type to search the events before today",
			read: readEvents,
		},
		gotoMail: {
			title: "Mail", placeholder: "Search mail...",
			none: "No mail", noneOpen: "Nothing kept. Type to search the junk too",
			enter: "open in the mail client",
			read:  readMail,
		},
		gotoCalendar: {
			title: "Calendar", placeholder: "Search days...",
			none: "No days", noneOpen: "No days",
			read: readCalendar,
		},
		gotoYouTube:         youtubeFeedSpec(gotoYouTube),
		gotoYouTubeSearch:   youtubeFeedSpec(gotoYouTubeSearch),
		gotoYouTubeDownload: youtubeFeedSpec(gotoYouTubeDownload),
	}[source]
	return spec, ok
}

// gotoFeedOpen reports whether the picker lists a feed.
func (m *OS) gotoFeedOpen() bool {
	_, ok := feedSpecOf(m.gotoPicker.source)
	return ok
}

// gotoFeedRows is the rows of the feed the query keeps, in the order they
// are listed, as indexes into the items read.
func (m *OS) gotoFeedRows() []int {
	g := &m.gotoPicker
	f := &g.feed
	query := strings.TrimSpace(g.list.Query.String())
	if spec, _ := feedSpecOf(g.source); spec.search {
		query = ""
	}
	if f.built && f.filteredFor == query {
		return f.filtered
	}
	type scored struct {
		at, score int
	}
	var kept []scored
	for i, it := range f.items {
		if query == "" {
			if !it.aside {
				kept = append(kept, scored{at: i})
			}
			continue
		}
		if s, ok := fuzzy.Score(query, it.search); ok {
			kept = append(kept, scored{at: i, score: s})
		}
	}
	slices.SortStableFunc(kept, func(a, b scored) int { return b.score - a.score })
	f.filtered = make([]int, len(kept))
	for i, k := range kept {
		f.filtered[i] = k.at
	}
	f.filteredFor, f.built = query, true
	return f.filtered
}

// gotoFeedWanted is the read a frame of a feed asked for, nil when it asked
// for none.
func (m *OS) gotoFeedWanted() tea.Cmd {
	g := &m.gotoPicker
	f := &g.feed
	spec, ok := feedSpecOf(g.source)
	if !g.open || !ok {
		return nil
	}
	var more tea.Cmd
	if spec.wanted != nil {
		more = spec.wanted(m)
	}
	if !f.wantList || f.loading {
		return more
	}
	f.wantList, f.loading = false, true
	gen, source := f.gen, g.source
	read := func(now time.Time) ([]feedItem, error) { return nil, nil }
	if spec.reader != nil {
		read = spec.reader(m)
	} else {
		call := m.icarusCaller()
		read = func(now time.Time) ([]feedItem, error) { return spec.read(call, now) }
	}
	list := func() tea.Msg {
		items, err := read(time.Now())
		return GotoFeedMsg{Gen: gen, Source: source, Items: items, Err: err}
	}
	return tea.Batch(list, more)
}

// applyGotoFeed takes a feed for the listing that asked for it. A reply to a
// listing since left is dropped.
func (m *OS) applyGotoFeed(msg GotoFeedMsg) {
	g := &m.gotoPicker
	f := &g.feed
	if !g.open || g.source != msg.Source || msg.Gen != f.gen {
		return
	}
	f.loading, f.loaded, f.built, f.err = false, true, false, ""
	if msg.Err != nil {
		f.err = msg.Err.Error()
		return
	}
	f.items = msg.Items
	m.noteYouTubeList(msg.Source, msg.Items)
	g.list.Refiltered(0)
}

// renderGotoFeed renders the feed on the shared list overlay.
func (m *OS) renderGotoFeed() (string, overlay.Geometry, []overlayRowHit) {
	g := &m.gotoPicker
	f := &g.feed
	spec, _ := feedSpecOf(g.source)
	rows := m.gotoFeedRows()
	visible := m.gotoVisible()
	g.tallest = visible
	g.list.Fit(len(rows), visible)
	empty := spec.none
	switch {
	case f.err != "":
		empty = "Could not read it: " + f.err
	case spec.search && strings.TrimSpace(g.list.Query.String()) != f.searched:
		empty = "enter searches for '" + strings.TrimSpace(g.list.Query.String()) + "'"
	case spec.search && f.searched != "":
		empty = "Nothing found for '" + f.searched + "'"
	case spec.search:
		empty = spec.none
	case strings.TrimSpace(g.list.Query.String()) != "":
		empty = "Nothing matches '" + g.list.Query.String() + "'"
	case len(f.items) > 0:
		empty = spec.noneOpen
	}
	title := spec.title
	if spec.titleOf != nil {
		title = spec.titleOf(m)
	}
	width, preview := m.gotoLayout()
	return m.renderListOverlay(listOverlay{
		Title:        title,
		Width:        width,
		MaxVisible:   visible,
		Search:       true,
		SearchLine:   m.gotoSearchLine,
		PromptBelow:  preview > 0,
		Preview:      m.gotoFeedPreview,
		PreviewWidth: preview,
		Count:        len(rows),
		Selected:     g.list.Cursor,
		Scroll:       &g.list.Scroll,
		EmptyMsg:     empty,
		Look:         gumLook(),
		Pending:      !f.loaded,
		Hints:        feedHints(spec),
		RenderRow: func(i int, selected bool, rowBg color.Color, pal overlay.Palette, width int) string {
			pal = gumPalette(pal)
			return f.items[rows[i]].row(ticketColors(pal), pal, selected, rowBg, width)
		},
	})
}

// feedHints is a feed's footer: what enter does when it does something, the
// refresh, the leader and the way out.
func feedHints(spec feedSpec) []overlay.Hint {
	hints := append(slices.Clone(spec.hints),
		overlay.Hint{Key: "ctrl+r", Label: "refresh"},
		overlay.Hint{Key: gumLeaderKeys, Label: gumLeaderWords},
		overlay.Hint{Key: "esc", Label: "close"},
	)
	if spec.enter != "" {
		hints = append([]overlay.Hint{{Key: overlay.EnterGlyph, Label: spec.enter}}, hints...)
	}
	return hints
}

// gotoFeedAccept is enter on a row of a feed: the row's own action, when it
// has one, and then the picker closes.
func (m *OS) gotoFeedAccept() {
	g := &m.gotoPicker
	if spec, _ := feedSpecOf(g.source); spec.search {
		// A query not yet searched for is searched for; enter on the rows
		// of the one that was is the row's own action.
		if query := strings.TrimSpace(g.list.Query.String()); query != "" && query != g.feed.searched {
			f := &g.feed
			f.searched, f.wantList, f.loaded = query, true, false
			f.gen++
			f.loading = false
			return
		}
	}
	list := m.gotoFeedRows()
	if g.list.Cursor < 0 || g.list.Cursor >= len(list) {
		return
	}
	open := g.feed.items[list[g.list.Cursor]].open
	if open == nil {
		return
	}
	cmd, did := open(m)
	if !did {
		return
	}
	m.CloseGotoPicker()
	// The picker's accept hands this on. See gotoPicker.
	m.sidebarPendingCmd = cmd
}

// gotoFeedPreview draws the preview of the row under the cursor.
func (m *OS) gotoFeedPreview(width, rows int) []string {
	g := &m.gotoPicker
	list := m.gotoFeedRows()
	if rows < 1 || width < 8 || g.list.Cursor < 0 || g.list.Cursor >= len(list) {
		return nil
	}
	pal := gumPalette(m.overlayUI())
	return g.feed.items[list[g.list.Cursor]].preview(ticketColors(pal), pal, pal.Surface, width, rows)
}

// feedPen draws the lines of a feed's preview on bg, each at most width
// cells after a cell of padding.
type feedPen struct {
	bg    color.Color
	room  int
	lines []string
}

func newFeedPen(bg color.Color, width int) *feedPen {
	return &feedPen{bg: bg, room: max(width-2, 1)}
}

// span is s in c, and put a line of spans.
func (p *feedPen) span(s string, c color.Color, bold bool) string {
	return overlay.Style(p.bg).Foreground(c).Bold(bold).Render(s)
}

func (p *feedPen) put(spans ...string) {
	p.lines = append(p.lines, overlay.Style(p.bg).Render(" ")+ansi.Truncate(strings.Join(spans, ""), p.room, ""))
}

func (p *feedPen) blank() { p.lines = append(p.lines, "") }

// wrapped is s on as many lines as it needs, in c, the words that name
// something picked out as a ticket's are.
func (p *feedPen) wrapped(ink ticketInks, s string, c color.Color, bold bool) {
	for _, l := range wrapPlain(ticketPlain(s), p.room) {
		if bold {
			p.put(p.span(l, c, true))
			continue
		}
		p.put(ink.line(l, c, p.bg))
	}
}

// fact is a muted label and its value in c, when there is one.
func (p *feedPen) fact(ink ticketInks, label, value string, c color.Color) {
	if value = ticketPlain(value); value != "" {
		p.put(p.span(label+"  ", ink.quiet, false), p.span(value, c, false))
	}
}

// out is the lines, at most rows of them.
func (p *feedPen) out(rows int) []string {
	if len(p.lines) > rows {
		return p.lines[:rows]
	}
	return p.lines
}

// feedRow is a row of a feed: a fixed lead column, the text, and a trailing
// column, on rowBg.
func feedRow(lead string, leadColor color.Color, leadWidth int, text string, trail string, trailColor color.Color, selected bool, rowBg color.Color, pal overlay.Palette, width int) string {
	textColor := pal.FgDim
	if selected {
		textColor = pal.Fg
	}
	lead = overlay.Truncate(lead, leadWidth-1)
	left := overlay.Style(rowBg).Foreground(leadColor).Render(lead+strings.Repeat(" ", max(leadWidth-ansi.StringWidth(lead), 1))) +
		overlay.Style(rowBg).Foreground(textColor).Bold(selected).Render(ticketPlain(text))
	right := overlay.Style(rowBg).Foreground(trailColor).Render(ticketPlain(trail))
	return listRowSpans(width, gotoRowMarker(selected), left, right, rowBg, pal)
}

// icarusEvent is an appointment as the serve lists it.
type icarusEvent struct {
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	AllDay bool      `json:"allDay"`
	Source string    `json:"source"`
	Text   string    `json:"text"`
}

// span is when the event is, as a row and a preview say it.
func (e icarusEvent) hours() string {
	if e.AllDay {
		return "all day"
	}
	if e.End.IsZero() || !e.End.After(e.Start) {
		return e.Start.Format("15:04")
	}
	return e.Start.Format("15:04") + "-" + e.End.Format("15:04")
}

// readIcarusEvents reads the appointments, the earliest first.
func readIcarusEvents(call icarusCall) ([]icarusEvent, error) {
	raw, err := call(http.MethodGet, "/calendar/events", nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Events []icarusEvent `json:"events"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, errors.New("the icarus serve's events could not be read")
	}
	slices.SortStableFunc(res.Events, func(a, b icarusEvent) int { return a.Start.Compare(b.Start) })
	return res.Events, nil
}

// sameDay reports whether a and b are on one day of a's calendar.
func sameDay(a, b time.Time) bool {
	b = b.In(a.Location())
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// dayStart is the first moment of t's day.
func dayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// sourceInk is the colour of the calendar or the account something is from.
func sourceInk(ink ticketInks, name string) color.Color {
	palette := []color.Color{ink.blue, ink.magenta, ink.green, ink.yellow, ink.cyan}
	sum := 0
	for _, r := range name {
		sum += int(r)
	}
	return palette[sum%len(palette)]
}

// agendaLines draws what is on day, a line an event: its hours, its text and
// its calendar. mark is the event the preview is of, drawn bold.
func agendaLines(p *feedPen, ink ticketInks, pal overlay.Palette, events []icarusEvent, day time.Time, mark *icarusEvent) int {
	n := 0
	for i := range events {
		e := &events[i]
		if !sameDay(day, e.Start) {
			continue
		}
		n++
		bold := mark != nil && e.Start.Equal(mark.Start) && e.Text == mark.Text
		p.put(p.span(e.hours()+strings.Repeat(" ", max(13-len(e.hours()), 1)), ink.cyan, bold),
			p.span(ticketPlain(e.Text), pal.Fg, bold),
			p.span("  "+ticketPlain(e.Source), sourceInk(ink, e.Source), false))
	}
	return n
}

// readEvents is the events feed: the appointments, the next first, and the
// ones before today aside.
func readEvents(call icarusCall, now time.Time) ([]feedItem, error) {
	events, err := readIcarusEvents(call)
	if err != nil {
		return nil, err
	}
	today := dayStart(now)
	items := make([]feedItem, 0, len(events))
	for i := range events {
		e := events[i]
		when := e.Start.Format("Mon Jan 02")
		items = append(items, feedItem{
			search: when + " " + e.Start.Format("2006-01-02") + " " + e.Text + " " + e.Source,
			aside:  e.Start.Before(today),
			row: func(ink ticketInks, pal overlay.Palette, selected bool, rowBg color.Color, width int) string {
				lead := when + "  " + e.hours()
				c := ink.cyan
				if sameDay(now, e.Start) {
					c = ink.green
				}
				return feedRow(lead, c, 26, e.Text, e.Source, sourceInk(ink, e.Source), selected, rowBg, pal, width)
			},
			preview: func(ink ticketInks, pal overlay.Palette, bg color.Color, width, rows int) []string {
				p := newFeedPen(bg, width)
				p.wrapped(ink, e.Text, pal.Fg, true)
				p.blank()
				p.fact(ink, "when    ", e.Start.Format("Monday, January 2 2006"), ink.green)
				p.fact(ink, "hours   ", e.hours(), ink.cyan)
				if !e.AllDay && e.End.After(e.Start) {
					p.fact(ink, "length  ", e.End.Sub(e.Start).Round(time.Minute).String(), ink.magenta)
				}
				p.fact(ink, "calendar", e.Source, sourceInk(ink, e.Source))
				p.blank()
				p.put(p.span("That day", ink.yellow, true))
				agendaLines(p, ink, pal, events, e.Start, &e)
				return p.out(rows)
			},
		})
	}
	return items, nil
}

// icarusMail is a message as the serve's combined inbox lists it.
type icarusMail struct {
	Account string `json:"account"`
	// MessageID is the message's Message-ID header, "" from a serve that
	// does not carry it yet.
	MessageID string    `json:"message_id"`
	Label     string    `json:"label"`
	Kind      string    `json:"kind"`
	From      string    `json:"from"`
	Subject   string    `json:"subject"`
	Unread    bool      `json:"unread"`
	Date      time.Time `json:"date"`
	Triage    struct {
		Class  string `json:"class"`
		Reason string `json:"reason"`
	} `json:"triage"`
}

// mailSender is who a message is from without the address, and the address.
func mailSender(from string) (name, address string) {
	from = ticketPlain(from)
	if at := strings.LastIndex(from, "<"); at >= 0 && strings.HasSuffix(from, ">") {
		name, address = strings.Trim(strings.TrimSpace(from[:at]), `"`), from[at+1:len(from)-1]
		if name == "" {
			name = address
		}
		return name, address
	}
	return from, ""
}

// readMail is the mail feed: the combined inbox, the newest first, and what
// the serve called junk aside.
func readMail(call icarusCall, now time.Time) ([]feedItem, error) {
	raw, err := call(http.MethodGet, "/calendar/mail", nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Messages []icarusMail `json:"messages"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, errors.New("the icarus serve's mail could not be read")
	}
	slices.SortStableFunc(res.Messages, func(a, b icarusMail) int { return b.Date.Compare(a.Date) })
	items := make([]feedItem, 0, len(res.Messages))
	for _, msg := range res.Messages {
		name, address := mailSender(msg.From)
		at := msg.Date.In(now.Location())
		stamp := at.Format("Jan 02 15:04")
		if sameDay(now, at) {
			stamp = at.Format("15:04")
		}
		items = append(items, feedItem{
			search: name + " " + address + " " + msg.Subject + " " + msg.Label + " " + msg.Kind + " " + msg.Triage.Class,
			aside:  msg.Triage.Class == "junk",
			open:   func(m *OS) (tea.Cmd, bool) { return m.openMail(msg, address) },
			row: func(ink ticketInks, pal overlay.Palette, selected bool, rowBg color.Color, width int) string {
				lead, c := "  "+name, ink.quiet
				if msg.Unread {
					lead, c = "* "+name, ink.green
				}
				return feedRow(lead, c, 24, msg.Subject, msg.Label+"  "+stamp, sourceInk(ink, msg.Label), selected, rowBg, pal, width)
			},
			preview: func(ink ticketInks, pal overlay.Palette, bg color.Color, width, rows int) []string {
				p := newFeedPen(bg, width)
				p.wrapped(ink, msg.Subject, pal.Fg, true)
				p.blank()
				p.fact(ink, "from   ", name, ink.green)
				p.fact(ink, "address", address, ink.blue)
				p.fact(ink, "account", msg.Label+" ("+msg.Kind+")", sourceInk(ink, msg.Label))
				p.fact(ink, "date   ", at.Format("Monday, January 2 2006 15:04"), ink.cyan)
				state, c := "read", ink.quiet
				if msg.Unread {
					state, c = "unread", ink.green
				}
				p.fact(ink, "state  ", state, c)
				kept := ink.green
				if msg.Triage.Class == "junk" {
					kept = ink.red
				}
				p.fact(ink, "triage ", msg.Triage.Class+" (by "+msg.Triage.Reason+")", kept)
				p.blank()
				p.put(p.span("The inbox lists a message's envelope. Its text is read in the mail client.", ink.quiet, false))
				return p.out(rows)
			},
		})
	}
	return items, nil
}

// icarusTodo is a todo as the serve lists it.
type icarusTodo struct {
	Priority  int    `json:"priority"`
	Completed bool   `json:"completed"`
	Text      string `json:"text"`
}

// readCalendar is the calendar feed: the days from today, each with what is
// on it, and the open todos under every day.
func readCalendar(call icarusCall, now time.Time) ([]feedItem, error) {
	events, err := readIcarusEvents(call)
	if err != nil {
		return nil, err
	}
	var todos []icarusTodo
	// The todos are a second call, and a calendar without them is still one.
	if raw, err := call(http.MethodGet, "/calendar/todos", nil); err == nil {
		var res struct {
			Todos []icarusTodo `json:"todos"`
		}
		if jsonx.Unmarshal(raw, &res) == nil {
			todos = slices.DeleteFunc(res.Todos, func(t icarusTodo) bool { return t.Completed })
			// Priority 0 is none, and sorts after 9.
			rank := func(t icarusTodo) int { return (t.Priority + 9) % 10 }
			slices.SortStableFunc(todos, func(a, b icarusTodo) int { return rank(a) - rank(b) })
		}
	}
	today := dayStart(now)
	busy := map[string]int{}
	for _, e := range events {
		busy[e.Start.In(now.Location()).Format("2006-01-02")]++
	}
	items := make([]feedItem, 0, calendarDays)
	for i := range calendarDays {
		day := today.AddDate(0, 0, i)
		n := busy[day.Format("2006-01-02")]
		search := day.Format("Monday January 2 2006-01-02")
		for _, e := range events {
			if sameDay(day, e.Start) {
				search += " " + e.Text
			}
		}
		items = append(items, feedItem{
			search: search,
			row: func(ink ticketInks, pal overlay.Palette, selected bool, rowBg color.Color, width int) string {
				c, trail, tc := ink.quiet, "", ink.quiet
				switch {
				case i == 0:
					c = ink.green
				case day.Weekday() == time.Saturday || day.Weekday() == time.Sunday:
					c = ink.magenta
				default:
					c = ink.cyan
				}
				text := "free"
				if n > 0 {
					text, trail, tc = strconv.Itoa(n)+" "+pluralWord(n, "event", "events"), "", ink.yellow
					for _, e := range events {
						if sameDay(day, e.Start) {
							text = e.hours() + "  " + e.Text
							break
						}
					}
					if n > 1 {
						trail = "+" + strconv.Itoa(n-1) + " more"
					}
				}
				return feedRow(day.Format("Mon Jan 02"), c, 13, text, trail, tc, selected, rowBg, pal, width)
			},
			preview: func(ink ticketInks, pal overlay.Palette, bg color.Color, width, rows int) []string {
				p := newFeedPen(bg, width)
				monthGrid(p, ink, pal, day, now, busy)
				p.blank()
				p.put(p.span(day.Format("Monday, January 2"), ink.green, true))
				if agendaLines(p, ink, pal, events, day, nil) == 0 {
					p.put(p.span("Nothing on this day", ink.quiet, false))
				}
				if len(todos) > 0 {
					p.blank()
					p.put(p.span("Todos", ink.yellow, true), p.span("  "+strconv.Itoa(len(todos))+" open", ink.quiet, false))
					for _, t := range todos {
						mark := "  "
						if t.Priority > 0 {
							mark = strconv.Itoa(t.Priority) + " "
						}
						p.put(p.span(mark, ink.magenta, true), ink.line(ticketPlain(t.Text), pal.FgDim, bg))
					}
				}
				return p.out(rows)
			},
		})
	}
	return items, nil
}

// pluralWord is one for 1 and many otherwise.
func pluralWord(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// monthGrid draws the month day is in, a week a line from Monday: day in
// reverse, today underlined, and the days with something on them in colour.
func monthGrid(p *feedPen, ink ticketInks, pal overlay.Palette, day, now time.Time, busy map[string]int) {
	p.put(p.span(day.Format("January 2006"), ink.cyan, true))
	p.put(p.span("Mo Tu We Th Fr ", ink.quiet, false), p.span("Sa Su", ink.magenta, false))
	first := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, day.Location())
	// Monday is column 0.
	lead := (int(first.Weekday()) + 6) % 7
	var line []string
	for range lead {
		line = append(line, p.span("   ", pal.Fg, false))
	}
	for d := first; d.Month() == day.Month(); d = d.AddDate(0, 0, 1) {
		cell := overlay.Style(p.bg).Foreground(pal.FgDim)
		switch {
		case busy[d.Format("2006-01-02")] > 0:
			cell = overlay.Style(p.bg).Foreground(ink.yellow).Bold(true)
		case d.Weekday() == time.Saturday || d.Weekday() == time.Sunday:
			cell = overlay.Style(p.bg).Foreground(ink.quiet)
		}
		if sameDay(now, d) {
			cell = cell.Underline(true)
		}
		if sameDay(day, d) {
			cell = cell.Reverse(true)
		}
		num := strconv.Itoa(d.Day())
		if len(num) < 2 {
			num = " " + num
		}
		line = append(line, cell.Render(num)+p.span(" ", pal.Fg, false))
		if len(line) == 7 {
			p.put(line...)
			line = nil
		}
	}
	if len(line) > 0 {
		p.put(line...)
	}
}
