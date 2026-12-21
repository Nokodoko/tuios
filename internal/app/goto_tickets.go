package app

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"image/color"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

// The picker's tickets: the icarus ticket queue as a second source of the
// picker go-to opens. Space is the picker's leader while nothing is typed:
// space t lists the tickets and space g the places again. The other keys
// after it list the feeds (goto_feeds.go).
//
// The list is the tickets of the icarus serve this machine's icarus client
// uses (tui.hosts in ~/.icarus/settings.json), read with GET /tickets. The
// open tickets are listed, the most urgent first; a filter searches the
// finished ones too. The preview is the ticket and the last messages of its
// room, and under it is a prompt: enter on a ticket puts the keyboard there,
// and enter again posts the line to the ticket's room, where the agent that
// holds the ticket reads it. esc gives the keyboard back to the list.
//
// Every call runs off the update loop, after a frame asked for it and never
// in one. Nothing runs on a timer: ctrl+r reads the tickets again.

// gotoSource is what the picker lists.
type gotoSource int

const (
	gotoPlaces gotoSource = iota
	gotoTickets
)

const (
	// icarusTimeout bounds one call to the icarus serve.
	icarusTimeout = 8 * time.Second
	// icarusMaxBody bounds the answer read from it.
	icarusMaxBody = 32 << 20
	// ticketRoomKeep is the most of a room's last messages the preview reads.
	ticketRoomKeep = 30
	// ticketKeyWidth is the column of a row's key.
	ticketKeyWidth = 10
)

// icarusTicket is a ticket as the serve lists it.
type icarusTicket struct {
	ID          string `json:"ticket_id"`
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Priority    string `json:"priority"`
	Kind        string `json:"kind"`
	Track       string `json:"track"`
	Project     string `json:"project_id"`
	AssignedTo  string `json:"assigned_to"`
	ClaimedBy   string `json:"claimed_by"`
	DoneWhen    string `json:"done_when"`
	UserImpact  string `json:"user_impact"`
	Summary     string `json:"summary"`
	Result      string `json:"result"`
	UpdatedAt   string `json:"updated_at"`
}

// icarusCall makes one call to the icarus serve: the method, the path under
// the serve's URL, and a body to send as JSON, nil for none.
type icarusCall func(method, path string, body any) ([]byte, error)

// ticketRoom is the last messages of a ticket's room as they were read.
type ticketRoom struct {
	lines   []string
	err     string
	loading bool
}

// gotoTicketsState is the picker's tickets while they are listed.
type gotoTicketsState struct {
	// gen numbers the listings, so a reply to one since left is dropped.
	gen     uint64
	items   []icarusTicket
	loaded  bool
	loading bool
	err     string
	// wantList asks for the tickets to be read after the frame.
	wantList bool
	// filtered is the tickets the query keeps, as indexes into items, built
	// for filteredFor.
	filtered    []int
	filteredFor string
	built       bool
	// rooms are the rooms read, by ticket id, and want the one a frame
	// showed with nothing read, when wanted.
	rooms  map[string]ticketRoom
	want   string
	wanted bool
	// prompting says the keyboard is on the prompt under the preview.
	prompting bool
	prompt    textedit.Line
	sending   bool
	// note is what the prompt line says of the last send.
	note string
}

// GotoTicketsMsg is the serve's list of tickets.
type GotoTicketsMsg struct {
	Gen     uint64
	Tickets []icarusTicket
	Err     error
}

// GotoTicketRoomMsg is the last messages of a ticket's room.
type GotoTicketRoomMsg struct {
	Gen   uint64
	ID    string
	Lines []string
	Err   error
}

// GotoTicketSentMsg says how a post to a ticket's room ended.
type GotoTicketSentMsg struct {
	Gen uint64
	ID  string
	Err error
}

// SetIcarusCaller replaces how the picker reaches the icarus serve. Tests
// use it; nil restores the default.
func (m *OS) SetIcarusCaller(call func(method, path string, body any) ([]byte, error)) {
	m.gotoPicker.icarus = call
}

// icarusCaller is how the picker reaches the icarus serve.
func (m *OS) icarusCaller() icarusCall {
	if m.gotoPicker.icarus != nil {
		return m.gotoPicker.icarus
	}
	return icarusHTTP
}

// icarusServeURL is the serve this machine's icarus client uses: the host
// named local in tui.hosts of ~/.icarus/settings.json, or else the first by
// name.
func icarusServeURL() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(home, ".icarus", "settings.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("icarus is not set up on this machine: " + path + " cannot be read")
	}
	var cfg struct {
		TUI struct {
			Hosts map[string]struct {
				URL string `json:"url"`
			} `json:"hosts"`
		} `json:"tui"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return "", errors.New(path + " is not valid JSON")
	}
	names := make([]string, 0, len(cfg.TUI.Hosts))
	for name := range cfg.TUI.Hosts {
		names = append(names, name)
	}
	slices.Sort(names)
	if _, ok := cfg.TUI.Hosts["local"]; ok {
		names = append([]string{"local"}, names...)
	}
	for _, name := range names {
		if u := strings.TrimRight(strings.TrimSpace(cfg.TUI.Hosts[name].URL), "/"); u != "" {
			return u, nil
		}
	}
	return "", errors.New(path + " names no icarus serve under tui.hosts")
}

// icarusHTTP is the icarusCall that goes over HTTP.
func icarusHTTP(method, path string, body any) ([]byte, error) {
	base, err := icarusServeURL()
	if err != nil {
		return nil, err
	}
	var send io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		send = bytes.NewReader(buf)
	}
	req, err := http.NewRequest(method, base+path, send)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Timeout: icarusTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("the icarus serve at " + base + " did not answer")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, icarusMaxBody))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, errors.New("the icarus serve answered " + resp.Status)
	}
	return raw, nil
}

// gotoSwitch makes the picker list source, with nothing typed.
func (m *OS) gotoSwitch(source gotoSource) {
	g := &m.gotoPicker
	g.source = source
	g.leader = false
	g.list.Reset()
	g.killing = gotoRow{}
	g.tk = gotoTicketsState{gen: g.tk.gen + 1, wantList: source == gotoTickets}
	_, feed := feedSpecOf(source)
	g.feed = gotoFeedState{gen: g.feed.gen + 1, wantList: feed}
}

// GotoTicketsOpen reports whether the picker is up and lists the tickets.
func (m *OS) GotoTicketsOpen() bool {
	return m.gotoPicker.open && m.gotoPicker.source == gotoTickets
}

// gotoCount is how many rows the query keeps of what the picker lists, and
// gotoTotal how many there are.
func (m *OS) gotoCount() int {
	switch {
	case m.gotoPicker.source == gotoTickets:
		return len(m.gotoTicketRows())
	case m.gotoFeedOpen():
		return len(m.gotoFeedRows())
	}
	return len(m.gotoFiltered())
}

func (m *OS) gotoTotal() int {
	switch {
	case m.gotoPicker.source == gotoTickets:
		return len(m.gotoPicker.tk.items)
	case m.gotoFeedOpen():
		return len(m.gotoPicker.feed.items)
	}
	return len(m.gotoPicker.rows)
}

// gotoRawKey reads the keys the picker takes before any other: the prompt's
// while the keyboard is on it, the leader and the key after it, and the
// tickets' own.
func (m *OS) gotoRawKey(key string, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	g := &m.gotoPicker
	tk := &g.tk
	if g.source == gotoTickets && tk.prompting {
		switch key {
		case "esc":
			tk.prompting = false
		case "enter":
			return m.gotoTicketSend(), true
		default:
			if changed, _ := tk.prompt.Edit(msg.String(), msg.Text, textedit.LineOpts{AllowClear: true}); changed {
				tk.note = ""
			}
		}
		return nil, true
	}
	if g.leader {
		g.leader = false
		switch key {
		case "t":
			m.gotoSwitch(gotoTickets)
		case "e":
			m.gotoSwitch(gotoEvents)
		case "m":
			m.gotoSwitch(gotoMail)
		case "c":
			m.gotoSwitch(gotoCalendar)
		case "l":
			// The launcher is an overlay of its own, in the same look.
			m.CloseGotoPicker()
			return m.OpenLauncher(), true
		case "g":
			m.gotoSwitch(gotoPlaces)
		case "y":
			m.gotoSwitch(gotoYouTube)
		case "s":
			m.gotoSwitch(gotoYouTubeSearch)
		case "d":
			m.gotoSwitch(gotoYouTubeDownload)
		}
		return nil, true
	}
	if (key == "space" || key == " ") && g.list.Query.String() == "" && g.killing.node.ID == "" {
		g.leader = true
		return nil, true
	}
	if m.gotoFeedOpen() {
		if youtubeSource(g.source) {
			if cmd, ok := m.youtubeKey(key); ok {
				return cmd, true
			}
		}
		// A feed is read to look at: its keys are the refresh, and the
		// places' row keys do nothing on it.
		switch key {
		case "ctrl+r":
			g.feed.wantList, g.feed.loaded = true, false
			return nil, true
		case "ctrl+d":
			return nil, true
		}
		return nil, false
	}
	if g.source != gotoTickets {
		return nil, false
	}
	switch key {
	case "ctrl+r":
		tk.wantList, tk.loaded, tk.rooms = true, false, nil
		return nil, true
	case "ctrl+d":
		return nil, true
	}
	return nil, false
}

// gotoTicketAccept is enter on a ticket: the keyboard goes to the prompt.
func (m *OS) gotoTicketAccept() {
	if _, ok := m.gotoTicketAt(); !ok {
		return
	}
	if _, preview := m.gotoLayout(); preview == 0 {
		m.ShowNotification("The prompt is under the preview, which this screen is too narrow for", "info", m.Settings.NotificationDuration)
		return
	}
	m.gotoPicker.tk.prompting = true
}

// gotoTicketAt is the ticket under the cursor.
func (m *OS) gotoTicketAt() (icarusTicket, bool) {
	g := &m.gotoPicker
	rows := m.gotoTicketRows()
	if g.list.Cursor < 0 || g.list.Cursor >= len(rows) {
		return icarusTicket{}, false
	}
	return g.tk.items[rows[g.list.Cursor]], true
}

// ticketStatusRank and ticketPriorityRank order the tickets no words rank:
// the open ones before the blocked and the finished, and the most urgent
// first.
func ticketStatusRank(s string) int {
	switch s {
	case "in_progress":
		return 0
	case "new":
		return 1
	case "blocked":
		return 2
	case "done":
		return 4
	}
	return 3
}

func ticketPriorityRank(p string) int {
	switch p {
	case "critical":
		return 0
	case "high":
		return 1
	case "medium":
		return 2
	case "low":
		return 3
	}
	return 4
}

// ticketSearchText is what the words of a query are matched against.
func ticketSearchText(t icarusTicket) string {
	return t.Key + " " + t.Title + " " + t.Project + " " + t.Status + " " + t.Priority + " " +
		t.Kind + " " + t.Track + " " + t.AssignedTo + " " + t.ClaimedBy
}

// gotoTicketRows is the tickets the query keeps, in the order they are
// listed, as indexes into the tickets read. With nothing typed the finished
// tickets are left out.
func (m *OS) gotoTicketRows() []int {
	g := &m.gotoPicker
	tk := &g.tk
	query := strings.TrimSpace(g.list.Query.String())
	if tk.built && tk.filteredFor == query {
		return tk.filtered
	}
	type scored struct {
		at, score int
	}
	var kept []scored
	for i, t := range tk.items {
		if query == "" {
			if t.Status == "done" {
				continue
			}
			kept = append(kept, scored{at: i})
			continue
		}
		s, ok := fuzzy.Score(query, ticketSearchText(t))
		if !ok {
			continue
		}
		kept = append(kept, scored{at: i, score: s})
	}
	slices.SortStableFunc(kept, func(a, b scored) int {
		if a.score != b.score {
			return b.score - a.score
		}
		ta, tb := tk.items[a.at], tk.items[b.at]
		if c := cmp.Compare(ticketStatusRank(ta.Status), ticketStatusRank(tb.Status)); c != 0 {
			return c
		}
		if c := cmp.Compare(ticketPriorityRank(ta.Priority), ticketPriorityRank(tb.Priority)); c != 0 {
			return c
		}
		return cmp.Compare(tb.UpdatedAt, ta.UpdatedAt)
	})
	tk.filtered = make([]int, len(kept))
	for i, k := range kept {
		tk.filtered[i] = k.at
	}
	tk.filteredFor, tk.built = query, true
	return tk.filtered
}

// gotoTicketsWanted is the call a frame of the tickets asked for: the list,
// or the room of the ticket under the cursor. nil when it asked for none.
func (m *OS) gotoTicketsWanted() tea.Cmd {
	g := &m.gotoPicker
	tk := &g.tk
	if !g.open {
		return nil
	}
	call, gen := m.icarusCaller(), tk.gen
	if tk.wantList && !tk.loading {
		tk.wantList, tk.loading = false, true
		return func() tea.Msg {
			raw, err := call(http.MethodGet, "/tickets", nil)
			if err != nil {
				return GotoTicketsMsg{Gen: gen, Err: err}
			}
			var list []icarusTicket
			if err := jsonx.Unmarshal(raw, &list); err != nil {
				return GotoTicketsMsg{Gen: gen, Err: errors.New("the icarus serve's ticket list could not be read")}
			}
			return GotoTicketsMsg{Gen: gen, Tickets: list}
		}
	}
	if !tk.wanted {
		return nil
	}
	tk.wanted = false
	id := tk.want
	if _, ok := tk.rooms[id]; ok || id == "" {
		return nil
	}
	if tk.rooms == nil {
		tk.rooms = map[string]ticketRoom{}
	}
	tk.rooms[id] = ticketRoom{loading: true}
	path := ticketRoomPath(id) + "?limit=" + strconv.Itoa(ticketRoomKeep)
	return func() tea.Msg {
		msg := GotoTicketRoomMsg{Gen: gen, ID: id}
		raw, err := call(http.MethodGet, path, nil)
		if err != nil {
			msg.Err = err
			return msg
		}
		var res struct {
			Messages []struct {
				From string `json:"from"`
				Text string `json:"text"`
			} `json:"messages"`
		}
		if err := jsonx.Unmarshal(raw, &res); err != nil {
			msg.Err = errors.New("the room could not be read")
			return msg
		}
		for _, r := range res.Messages {
			msg.Lines = append(msg.Lines, ticketPlain(r.From)+": "+ticketPlain(r.Text))
		}
		return msg
	}
}

// ticketRoomPath is the messages of a ticket's room on the serve.
func ticketRoomPath(id string) string {
	return "/rooms/" + url.PathEscape("tkt:"+id) + "/messages"
}

// ticketPlain is text from the serve as one line the picker can draw: no
// escape sequences, no control characters, each run of space one space.
func ticketPlain(s string) string {
	return strings.Join(strings.Fields(printableRunes(ansi.Strip(s))), " ")
}

// gotoTicketSend posts the prompt's line to the room of the ticket under the
// cursor.
func (m *OS) gotoTicketSend() tea.Cmd {
	tk := &m.gotoPicker.tk
	text := strings.TrimSpace(tk.prompt.String())
	t, ok := m.gotoTicketAt()
	if !ok || text == "" || tk.sending {
		return nil
	}
	tk.sending, tk.note = true, ""
	call, gen, id := m.icarusCaller(), tk.gen, t.ID
	return func() tea.Msg {
		_, err := call(http.MethodPost, ticketRoomPath(id), map[string]string{"text": text})
		return GotoTicketSentMsg{Gen: gen, ID: id, Err: err}
	}
}

// applyGotoTicketMsg takes a reply of the serve for the listing that asked
// for it. A reply to a listing since left is dropped.
func (m *OS) applyGotoTicketMsg(msg tea.Msg) {
	g := &m.gotoPicker
	tk := &g.tk
	if !m.GotoTicketsOpen() {
		return
	}
	switch msg := msg.(type) {
	case GotoTicketsMsg:
		if msg.Gen != tk.gen {
			return
		}
		tk.loading, tk.loaded, tk.built, tk.err = false, true, false, ""
		if msg.Err != nil {
			tk.err = msg.Err.Error()
			return
		}
		tk.items = msg.Tickets
		g.list.Refiltered(0)
	case GotoTicketRoomMsg:
		if msg.Gen != tk.gen || !tk.rooms[msg.ID].loading {
			return
		}
		room := ticketRoom{lines: msg.Lines}
		if msg.Err != nil {
			room.err = msg.Err.Error()
		}
		tk.rooms[msg.ID] = room
	case GotoTicketSentMsg:
		if msg.Gen != tk.gen {
			return
		}
		tk.sending = false
		if msg.Err != nil {
			tk.note = "Not sent: " + msg.Err.Error()
			return
		}
		tk.prompt.Set("")
		tk.note = "Sent to the ticket's room. ctrl+r reads the answer"
		// The room is read again, with the line just posted.
		delete(tk.rooms, msg.ID)
	}
}

// renderGotoTickets renders the tickets on the shared list overlay.
func (m *OS) renderGotoTickets() (string, overlay.Geometry, []overlayRowHit) {
	g := &m.gotoPicker
	tk := &g.tk
	rows := m.gotoTicketRows()
	visible := m.gotoVisible()
	g.tallest = visible
	g.list.Fit(len(rows), visible)
	empty := "No tickets"
	switch {
	case tk.err != "":
		empty = "Could not read the tickets: " + tk.err
	case strings.TrimSpace(g.list.Query.String()) != "":
		empty = "No ticket matches '" + g.list.Query.String() + "'"
	case len(tk.items) > 0:
		empty = "No open tickets. Type to search the finished ones"
	}
	width, preview := m.gotoLayout()
	return m.renderListOverlay(listOverlay{
		Title:        "Tickets",
		Width:        width,
		MaxVisible:   visible,
		Search:       true,
		SearchLine:   m.gotoSearchLine,
		PromptBelow:  preview > 0,
		Preview:      m.gotoTicketPreview,
		PreviewWidth: preview,
		Count:        len(rows),
		Selected:     g.list.Cursor,
		Scroll:       &g.list.Scroll,
		EmptyMsg:     empty,
		Look:         gumLook(),
		Pending:      !tk.loaded,
		Unfocused:    tk.prompting,
		Hints: []overlay.Hint{
			{Key: overlay.EnterGlyph, Label: "ask"},
			{Key: "ctrl+r", Label: "refresh"},
			{Key: gumLeaderKeys, Label: gumLeaderWords},
			{Key: "esc", Label: "close"},
		},
		RenderRow: func(i int, selected bool, rowBg color.Color, pal overlay.Palette, width int) string {
			return ticketRow(tk.items[rows[i]], selected, rowBg, gumPalette(pal), width)
		},
	})
}

// ticketRow draws one ticket: its key in its kind's colour, its title, and
// at the right how urgent it is, after its state when it is not new, each in
// the colour of what it says.
func ticketRow(t icarusTicket, selected bool, rowBg color.Color, pal overlay.Palette, width int) string {
	titleColor := pal.FgDim
	if selected {
		titleColor = pal.Fg
	}
	ink := ticketColors(pal)
	key := overlay.Truncate(ticketPlain(t.Key), ticketKeyWidth-1)
	left := overlay.Style(rowBg).Foreground(ink.kind(t.Kind)).Render(key+strings.Repeat(" ", max(ticketKeyWidth-lipgloss.Width(key), 1))) +
		overlay.Style(rowBg).Foreground(titleColor).Bold(selected).Render(ticketPlain(t.Title))
	stateColor := ink.status(t.Status)
	right := overlay.Style(rowBg).Foreground(ink.priority(t.Priority)).Bold(t.Priority == "critical").Render(ticketPlain(t.Priority))
	// A new ticket is the usual row, so only the other states are named:
	// the title keeps the room.
	if t.Status != "new" {
		right = overlay.Style(rowBg).Foreground(stateColor).Render(ticketPlain(t.Status)) +
			overlay.Style(rowBg).Render("  ") + right
	}
	return listRowSpans(width, gotoRowMarker(selected), left, right, rowBg, pal)
}

// gotoTicketPreview draws the ticket under the cursor: what it is, what it
// asks for, the last messages of its room, and on the last two rows the
// prompt.
func (m *OS) gotoTicketPreview(width, rows int) []string {
	tk := &m.gotoPicker.tk
	pal := gumPalette(m.overlayUI())
	bg := pal.Surface
	t, ok := m.gotoTicketAt()
	if !ok || rows < 3 || width < 8 {
		return nil
	}
	room := width - 2
	pad := overlay.Style(bg).Render(" ")
	put := func(s string, c color.Color, bold bool) string {
		return pad + overlay.Style(bg).Foreground(c).Bold(bold).Render(ansi.Truncate(s, room, ""))
	}
	ink := ticketColors(pal)
	span := func(s string, c color.Color, bold bool) string {
		return overlay.Style(bg).Foreground(c).Bold(bold).Render(s)
	}
	// joined is a line of coloured facts with a quiet dot between them.
	joined := func(parts []string) string {
		return pad + ansi.Truncate(strings.Join(parts, span(" · ", ink.quiet, false)), room, "")
	}
	var body []string
	// section is a part of the ticket under its heading, both in the
	// part's own colour c. The description has no heading and keeps the text
	// colour, with the words that name something picked out.
	section := func(label, s string, c color.Color) {
		if strings.TrimSpace(s) == "" {
			return
		}
		body = append(body, "")
		if label != "" {
			body = append(body, put(label, c, true))
		}
		for para := range strings.SplitSeq(s, "\n") {
			for _, l := range wrapPlain(ticketPlain(para), room) {
				body = append(body, pad+ink.line(l, c, bg))
			}
		}
	}
	var facts []string
	for _, f := range []struct {
		s    string
		c    color.Color
		bold bool
	}{
		{t.Key, ink.cyan, true}, {t.Kind, ink.kind(t.Kind), false},
		{t.Status, ink.status(t.Status), false}, {t.Priority, ink.priority(t.Priority), t.Priority == "critical"},
	} {
		if s := ticketPlain(f.s); s != "" {
			facts = append(facts, span(s, f.c, f.bold))
		}
	}
	body = append(body, joined(facts))
	for _, l := range wrapPlain(ticketPlain(t.Title), room) {
		body = append(body, put(l, pal.Fg, true))
	}
	var where []string
	for _, f := range []struct {
		label, v string
		c        color.Color
	}{
		{"project", t.Project, ink.blue}, {"track", t.Track, ink.magenta},
		{"assigned", t.AssignedTo, ink.green}, {"claimed", t.ClaimedBy, ink.cyan},
	} {
		if v := ticketPlain(f.v); v != "" {
			where = append(where, span(f.label+" ", ink.quiet, false)+span(v, f.c, false))
		}
	}
	if len(where) > 0 {
		body = append(body, joined(where))
	}
	section("", t.Description, pal.FgDim)
	section("Done when", t.DoneWhen, ink.green)
	section("What you see", t.UserImpact, ink.blue)
	section("Summary", t.Summary, ink.magenta)
	section("Result", t.Result, ink.yellow)

	var talk []string
	switch r, ok := tk.rooms[t.ID]; {
	case !ok:
		tk.want, tk.wanted = t.ID, true
	case r.err != "":
		talk = append(talk, put("The room could not be read: "+r.err, pal.FgMute, false))
	default:
		// Each message opens with who said it, in the speaker's colour.
		for _, l := range r.lines {
			who, _, said := strings.Cut(l, ": ")
			for i, w := range wrapPlain(l, room) {
				if i == 0 && said && strings.HasPrefix(w, who+":") {
					talk = append(talk, pad+span(who+":", ink.speaker(who), true)+ink.line(w[len(who)+1:], pal.FgDim, bg))
					continue
				}
				talk = append(talk, pad+ink.line(w, pal.FgDim, bg))
			}
		}
	}

	// The prompt keeps the last two rows. Of the rest the room keeps at most
	// a third, its newest lines, under a rule, and the ticket the others.
	space := rows - 2
	if keep := space / 3; len(talk) > keep {
		talk = talk[len(talk)-max(keep, 0):]
	}
	if len(talk) > 0 {
		space -= len(talk) + 1
	}
	if len(body) > space {
		body = body[:max(space, 0)]
	}
	out := body
	for len(out) < space {
		out = append(out, "")
	}
	if len(talk) > 0 {
		out = append(out, overlay.Rule(width, bg, pal))
		out = append(out, talk...)
	}
	return append(out, overlay.Rule(width, bg, pal), m.ticketPromptLine(width))
}

// ticketPromptLine is the prompt under the preview: the line being written
// while the keyboard is there, and otherwise what enter does, or how the last
// send ended.
func (m *OS) ticketPromptLine(width int) string {
	tk := &m.gotoPicker.tk
	pal := m.overlayUI()
	bg := pal.Surface
	quiet := func(s string) string {
		return overlay.Style(bg).Render(" ") +
			overlay.Style(bg).Foreground(pal.FgMute).Italic(true).Render(ansi.Truncate(s, max(width-2, 0), ""))
	}
	switch {
	case tk.sending:
		return quiet("Sending")
	case tk.prompting && (tk.note == "" || tk.prompt.String() != ""):
		before, at, after := tk.prompt.Parts()
		return gumFieldLine(before, at, after, width-1, bg)
	case tk.note != "":
		return quiet(tk.note)
	}
	return quiet(overlay.EnterGlyph + " ask the agent that holds this ticket")
}
