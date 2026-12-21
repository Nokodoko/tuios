package app

import (
	"encoding/json"
	"errors"
	"image/color"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// The YouTube feeds of the picker. The youtube_picker action opens the
// picker on the For You feed, and after the picker's leader, space, y lists
// For You again, s the search and d the download list.
//
//   - For You is the account's home page, as YouTube recommends it.
//   - Search reads YouTube for what is typed once enter is pressed: the query
//     is the search, not a filter of the rows.
//   - Download lists the videos of the last of the two read, and enter saves
//     the one under the cursor instead of playing it.
//
// Enter on a video of For You or a search streams it in mpv, in a popup over
// the panes whose title is the video's, and ctrl+d on any video saves it
// while the picker stays. The preview is the video's thumbnail over its
// title, its facts and its description. On a host that draws kitty Unicode
// placeholders the thumbnail is the picture itself, through the reply
// previews' pipeline (thread_image_placeholder.go); elsewhere it is drawn in
// text by the helper.
//
// tuios knows nothing of YouTube itself. It runs youtubeHelper from PATH,
// which reads the feeds and the videos with yt-dlp, draws a thumbnail with
// chafa and plays with mpv; scripts/tuios-youtube is one, and says how it
// is called.

const (
	gotoYouTube gotoSource = iota + gotoCalendar + 1
	gotoYouTubeSearch
	gotoYouTubeDownload
)

const (
	// youtubeHelper is the program the YouTube feeds run.
	youtubeHelper = "tuios-youtube"
	// How many videos a For You read and a search list.
	youtubeForYouCount = 40
	youtubeSearchCount = 30
	// The player popup's size, as shares of the pane region: room for
	// mpv's status line, the video being in a window of its own.
	youtubePlayWidth  = "70%"
	youtubePlayHeight = "25%"
)

// youtubeHelperPath finds youtubeHelper, and youtubeRun runs it and returns
// what it printed. Tests replace both.
var (
	youtubeHelperPath = func() (string, error) { return exec.LookPath(youtubeHelper) }
	youtubeRun        = func(path string, args ...string) ([]byte, error) {
		return exec.Command(path, args...).Output()
	}
	youtubeFetch = fetchThumbnail
)

// fetchThumbnail reads a thumbnail's bytes, at most composer.MaxImageBytes.
func fetchThumbnail(url string) ([]byte, error) {
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("the thumbnail answered " + resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, composer.MaxImageBytes+1))
}

// errNoYouTubeHelper is the read of a feed with no helper to run.
var errNoYouTubeHelper = errors.New("no " + youtubeHelper + " on PATH; docs/KEYBINDINGS.md says what it is")

// ytVideo is a video as yt-dlp lists it in a feed or a search.
type ytVideo struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Channel     string  `json:"channel"`
	Uploader    string  `json:"uploader"`
	URL         string  `json:"url"`
	Description string  `json:"description"`
	LiveStatus  string  `json:"live_status"`
	Duration    float64 `json:"duration"`
	ViewCount   int64   `json:"view_count"`
	Thumbnails  []struct {
		URL   string `json:"url"`
		Width int    `json:"width"`
	} `json:"thumbnails"`
}

// watchURL is the video's page.
func (v ytVideo) watchURL() string {
	if strings.HasPrefix(v.URL, "http") {
		return v.URL
	}
	return "https://www.youtube.com/watch?v=" + v.ID
}

// thumbURLs are the video's thumbnails to try, best first: 16:9 at 1280,
// 16:9 at 320, and 4:3 with bars, which every video has. They are YouTube's
// plain URLs, not the ones a listing names: those carry a query that makes
// YouTube answer WebP under a .jpg name, which the picture path cannot
// decode. The plain ones answer JPEG.
func (v ytVideo) thumbURLs() []string {
	base := "https://i.ytimg.com/vi/" + v.ID + "/"
	return []string{base + "hq720.jpg", base + "mqdefault.jpg", base + "hqdefault.jpg"}
}

// readThumbnail is the first of urls that reads as a picture the picture
// path can decode.
func readThumbnail(urls []string) (*composer.Image, error) {
	err := errors.New("no thumbnail")
	for _, url := range urls {
		data, ferr := youtubeFetch(url)
		if ferr != nil {
			err = ferr
			continue
		}
		img, ierr := composer.NewImage(data)
		switch {
		case ierr != nil:
			err = ierr
		case img.Format != "jpeg" && img.Format != "png":
			err = errors.New("the thumbnail is " + img.Format)
		default:
			return img, nil
		}
	}
	return nil, err
}

// channel is who the video is by, "" when the listing does not say.
func (v ytVideo) channel() string {
	if v.Channel != "" {
		return v.Channel
	}
	return v.Uploader
}

// length is the video's running time as a clock says it, LIVE for a stream.
func (v ytVideo) length() string {
	if v.LiveStatus == "is_live" {
		return "LIVE"
	}
	if v.Duration <= 0 {
		return ""
	}
	d := int(v.Duration)
	h, mm, s := d/3600, d/60%60, d%60
	if h > 0 {
		return strconv.Itoa(h) + ":" + twoDigits(mm) + ":" + twoDigits(s)
	}
	return strconv.Itoa(mm) + ":" + twoDigits(s)
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// ytDetail is what a video's own page adds to its listing.
type ytDetail struct {
	loading     bool
	err         string
	description string
	channel     string
	uploaded    string
	views       int64
	likes       int64
}

// ytThumb is a thumbnail drawn in text at a size.
type ytThumb struct {
	cols, rows int
	loading    bool
	failed     bool
	lines      []string
}

// ytPicture is a thumbnail as a picture for the host to draw, and the
// placeholder rows that name it at the box the preview last drew it in.
type ytPicture struct {
	loading, failed bool
	img             *composer.Image
	key             previewKey
	lines           []string
}

// youtubeState is what the YouTube feeds have read: the last listing, and
// each video's details, thumbnail and picture by its id.
type youtubeState struct {
	last    []ytVideo
	details map[string]*ytDetail
	thumbs  map[string]*ytThumb
	pics    map[string]*ytPicture
}

// YouTubeDetailMsg is a video's details as its page gave them.
type YouTubeDetailMsg struct {
	ID     string
	Detail ytDetail
}

// YouTubeThumbMsg is a video's thumbnail drawn at a size.
type YouTubeThumbMsg struct {
	ID         string
	Cols, Rows int
	Lines      []string
	Err        error
}

// YouTubeImageMsg is a thumbnail read as a picture.
type YouTubeImageMsg struct {
	ID  string
	Img *composer.Image
	Err error
}

// YouTubeDownloadedMsg is a download that ended.
type YouTubeDownloadedMsg struct {
	Title, Path string
	Err         error
}

// OpenYouTubePicker is the youtube_picker action: the picker, on For You.
func (m *OS) OpenYouTubePicker() {
	m.OpenGotoPicker()
	m.gotoSwitch(gotoYouTube)
}

// youtubeSource reports whether source is one of the YouTube feeds.
func youtubeSource(source gotoSource) bool {
	return source == gotoYouTube || source == gotoYouTubeSearch || source == gotoYouTubeDownload
}

// youtubeFeedSpec is how a YouTube feed is called and read.
func youtubeFeedSpec(source gotoSource) feedSpec {
	spec := feedSpec{
		enter:   "play in mpv",
		titleOf: func(m *OS) string { return youtubeTitle(m, source) },
		wanted:  (*OS).youtubeWanted,
		hints:   []overlay.Hint{{Key: "ctrl+d", Label: "download"}},
	}
	switch source {
	case gotoYouTube:
		spec.placeholder, spec.none, spec.noneOpen = "Filter For You...", "Nothing recommended", "Nothing recommended"
		spec.reader = func(m *OS) func(time.Time) ([]feedItem, error) {
			st := &m.gotoPicker.yt
			return func(time.Time) ([]feedItem, error) {
				videos, err := readYouTube("foryou", strconv.Itoa(youtubeForYouCount))
				return youtubeItems(st, videos, false), err
			}
		}
	case gotoYouTubeSearch:
		spec.search = true
		spec.placeholder, spec.none, spec.noneOpen = "Search YouTube...", "Type a search, then enter", "Type a search, then enter"
		spec.reader = func(m *OS) func(time.Time) ([]feedItem, error) {
			st, query := &m.gotoPicker.yt, m.gotoPicker.feed.searched
			return func(time.Time) ([]feedItem, error) {
				if query == "" {
					return nil, nil
				}
				videos, err := readYouTube("search", strconv.Itoa(youtubeSearchCount), query)
				return youtubeItems(st, videos, false), err
			}
		}
	case gotoYouTubeDownload:
		spec.enter, spec.hints = "download", nil
		spec.placeholder, spec.none, spec.noneOpen = "Filter downloads...", "Nothing to download", "Nothing to download"
		spec.reader = func(m *OS) func(time.Time) ([]feedItem, error) {
			st, last := &m.gotoPicker.yt, append([]ytVideo(nil), m.gotoPicker.yt.last...)
			return func(time.Time) ([]feedItem, error) {
				if len(last) > 0 {
					return youtubeItems(st, last, true), nil
				}
				videos, err := readYouTube("foryou", strconv.Itoa(youtubeForYouCount))
				return youtubeItems(st, videos, true), err
			}
		}
	}
	return spec
}

// youtubeTitle is the picker's title on a YouTube feed: the feed, and what
// a search was for.
func youtubeTitle(m *OS, source gotoSource) string {
	switch source {
	case gotoYouTubeSearch:
		if q := m.gotoPicker.feed.searched; q != "" {
			return "YouTube · Search · " + q
		}
		return "YouTube · Search"
	case gotoYouTubeDownload:
		return "YouTube · Download"
	}
	return "YouTube · For You"
}

// readYouTube runs the helper for a listing and reads its JSON lines.
func readYouTube(args ...string) ([]ytVideo, error) {
	helper, err := youtubeHelperPath()
	if err != nil {
		return nil, errNoYouTubeHelper
	}
	out, err := youtubeRun(helper, args...)
	var videos []ytVideo
	for line := range strings.SplitSeq(string(out), "\n") {
		var v ytVideo
		if strings.TrimSpace(line) == "" || json.Unmarshal([]byte(line), &v) != nil || v.ID == "" {
			continue
		}
		videos = append(videos, v)
	}
	if len(videos) == 0 && err != nil {
		return nil, errors.New("YouTube could not be read: " + helperError(err))
	}
	return videos, nil
}

// helperError is what a run of the helper that failed said.
func helperError(err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if lines := strings.Split(strings.TrimSpace(string(exit.Stderr)), "\n"); lines[len(lines)-1] != "" {
			return ticketPlain(lines[len(lines)-1])
		}
	}
	return err.Error()
}

// noteYouTubeList keeps a For You or a search listing for the download list.
func (m *OS) noteYouTubeList(source gotoSource, items []feedItem) {
	if source != gotoYouTube && source != gotoYouTubeSearch {
		return
	}
	st := &m.gotoPicker.yt
	st.last = st.last[:0]
	for _, it := range items {
		if it.video != nil {
			st.last = append(st.last, *it.video)
		}
	}
}

// youtubeItems is the rows of videos. On the download list enter saves a
// video; elsewhere it plays it.
func youtubeItems(st *youtubeState, videos []ytVideo, download bool) []feedItem {
	items := make([]feedItem, 0, len(videos))
	for i := range videos {
		v := &videos[i]
		open := func(m *OS) (tea.Cmd, bool) { return m.playYouTube(*v) }
		if download {
			open = func(m *OS) (tea.Cmd, bool) {
				cmd := m.downloadYouTube(*v)
				return cmd, cmd != nil
			}
		}
		items = append(items, feedItem{
			search: v.Title + " " + v.channel(),
			video:  v,
			open:   open,
			row: func(ink ticketInks, pal overlay.Palette, selected bool, rowBg color.Color, width int) string {
				channel := v.channel()
				if d := st.details[v.ID]; channel == "" && d != nil {
					channel = d.channel
				}
				lead, c := v.length(), ink.cyan
				if lead == "LIVE" {
					c = ink.red
				}
				return feedRow(lead, c, 10, v.Title, channel, sourceInk(ink, channel), selected, rowBg, pal, width)
			},
			preview: func(ink ticketInks, pal overlay.Palette, bg color.Color, width, rows int) []string {
				return youtubePreview(st, *v, ink, pal, bg, width, rows)
			},
		})
	}
	return items
}

// youtubePreview draws a video: its thumbnail, its title, its facts and its
// description.
func youtubePreview(st *youtubeState, v ytVideo, ink ticketInks, pal overlay.Palette, bg color.Color, width, rows int) []string {
	p := newFeedPen(bg, width)
	pic := st.pics[v.ID]
	switch t := st.thumbs[v.ID]; {
	case pic != nil && len(pic.lines) > 0:
		for _, l := range pic.lines {
			p.lines = append(p.lines, overlay.Style(bg).Render(" ")+l)
		}
	case pic != nil && pic.failed:
		p.put(p.span("No thumbnail", ink.quiet, false))
	case pic != nil:
		p.put(p.span("Reading the thumbnail...", ink.quiet, false))
	case t != nil && len(t.lines) > 0:
		for _, l := range t.lines {
			p.lines = append(p.lines, overlay.Style(bg).Render(" ")+navScreenLine(l, p.room))
		}
	case t != nil && t.failed:
		p.put(p.span("No thumbnail", ink.quiet, false))
	default:
		p.put(p.span("Drawing the thumbnail...", ink.quiet, false))
	}
	p.blank()
	p.wrapped(ink, v.Title, pal.Fg, true)
	p.blank()
	d := st.details[v.ID]
	channel := v.channel()
	if channel == "" && d != nil {
		channel = d.channel
	}
	p.fact(ink, "channel ", channel, sourceInk(ink, channel))
	p.fact(ink, "length  ", v.length(), ink.cyan)
	views := v.ViewCount
	if d != nil && d.views > 0 {
		views = d.views
	}
	if views > 0 {
		p.fact(ink, "views   ", shortCount(views), ink.green)
	}
	if d != nil {
		p.fact(ink, "uploaded", d.uploaded, ink.magenta)
		if d.likes > 0 {
			p.fact(ink, "likes   ", shortCount(d.likes), ink.yellow)
		}
	}
	p.blank()
	description := v.Description
	switch {
	case d != nil && d.description != "":
		description = d.description
	case d != nil && d.err != "":
		p.put(p.span("The description could not be read: "+d.err, ink.red, false))
	case d == nil || d.loading:
		p.put(p.span("Reading the description...", ink.quiet, false))
	}
	for _, para := range strings.Split(description, "\n") {
		if strings.TrimSpace(para) == "" {
			p.blank()
			continue
		}
		for _, l := range wrapPlain(ticketPlain(para), p.room) {
			p.put(p.span(l, pal.FgDim, false))
		}
	}
	return p.out(rows)
}

// shortCount is a count as YouTube says it: 950, 12K, 3.4M.
func shortCount(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return strconv.FormatFloat(float64(n)/1e9, 'f', 1, 64) + "B"
	case n >= 1_000_000:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	case n >= 10_000:
		return strconv.FormatInt(n/1000, 10) + "K"
	case n >= 1000:
		return strconv.FormatFloat(float64(n)/1e3, 'f', 1, 64) + "K"
	}
	return strconv.FormatInt(n, 10)
}

// youtubeThumbSize is the thumbnail's size in cells for a preview width
// cells wide: the width less the padding, at 16:9 with cells twice as tall
// as wide, and at most two fifths of the rows.
func (m *OS) youtubeThumbSize(width int) (cols, rows int) {
	cols = max(width-3, 8)
	rows = max(min(cols*9/32, m.gotoVisible()*2/5), 3)
	return cols, rows
}

// youtubeWanted reads what the preview of the video under the cursor lacks:
// its details, and its thumbnail at the preview's size.
func (m *OS) youtubeWanted() tea.Cmd {
	g := &m.gotoPicker
	rows := m.gotoFeedRows()
	if g.list.Cursor < 0 || g.list.Cursor >= len(rows) {
		return nil
	}
	v := g.feed.items[rows[g.list.Cursor]].video
	_, preview := m.gotoLayout()
	if v == nil || preview == 0 {
		return nil
	}
	helper, err := youtubeHelperPath()
	if err != nil {
		return nil
	}
	st := &g.yt
	if st.details == nil {
		st.details, st.thumbs, st.pics = map[string]*ytDetail{}, map[string]*ytThumb{}, map[string]*ytPicture{}
	}
	var cmds []tea.Cmd
	if st.details[v.ID] == nil {
		st.details[v.ID] = &ytDetail{loading: true}
		id, url := v.ID, v.watchURL()
		cmds = append(cmds, func() tea.Msg {
			out, err := youtubeRun(helper, "info", url)
			return YouTubeDetailMsg{ID: id, Detail: parseYouTubeDetail(out, err)}
		})
	}
	cols, height := m.youtubeThumbSize(preview)
	if m.threadPlaceholders() {
		return tea.Batch(append(cmds, m.youtubePictureWanted(st, v, cols, height))...)
	}
	if t := st.thumbs[v.ID]; t == nil || (!t.loading && !t.failed && (t.cols != cols || t.rows != height)) {
		st.thumbs[v.ID] = &ytThumb{cols: cols, rows: height, loading: true}
		if t != nil {
			st.thumbs[v.ID].lines = t.lines
		}
		id, url := v.ID, v.thumbURLs()[1]
		cmds = append(cmds, func() tea.Msg {
			out, err := youtubeRun(helper, "thumb", url, strconv.Itoa(cols), strconv.Itoa(height))
			var lines []string
			for l := range strings.SplitSeq(strings.TrimRight(string(out), "\n"), "\n") {
				lines = append(lines, l)
			}
			return YouTubeThumbMsg{ID: id, Cols: cols, Rows: height, Lines: lines, Err: err}
		})
	}
	return tea.Batch(cmds...)
}

// youtubePictureWanted reads v's thumbnail as a picture, fits it to a box
// of at most cols by rows cells, and has the picture prepared for that box.
// The placeholder rows are made here, so the preview that draws them and
// youtubePlacements that sends their picture agree on its key.
func (m *OS) youtubePictureWanted(st *youtubeState, v *ytVideo, cols, rows int) tea.Cmd {
	pic := st.pics[v.ID]
	if pic == nil {
		st.pics[v.ID] = &ytPicture{loading: true}
		id, urls := v.ID, v.thumbURLs()
		return func() tea.Msg {
			img, err := readThumbnail(urls)
			return YouTubeImageMsg{ID: id, Img: img, Err: err}
		}
	}
	if pic.img == nil {
		return nil
	}
	p := m.replyPreviewer()
	c, r := ckFitBox(pic.img, cols, rows, p.CellAspect(), 1)
	k := pixelsKey(pic.img, c, r)
	if pic.key != k || pic.lines == nil {
		pic.key, pic.lines = k, m.placeholderLines(pic.img, c, r)
	}
	p.mu.Lock()
	asked := p.asked[k]
	p.asked[k] = true
	p.mu.Unlock()
	if asked {
		return nil
	}
	cw, ch := m.hostCellSize()
	if cw <= 0 || ch <= 0 {
		cw, ch = 8, 16
	}
	img, ground := pic.img, gumPalette(m.overlayUI()).Surface
	return func() tea.Msg {
		return replyPreviewMsg{pics: map[previewKey]*previewPicture{k: preparePicture(img, k, cw, ch, ground)}}
	}
}

// youtubePlacements adds the picture of the thumbnail the YouTube preview
// drew as placeholder cells, for the host to be sent it and its virtual
// placement. A picture no frame draws any more is freed there.
func (m *OS) youtubePlacements(want []previewPlacement) []previewPlacement {
	g := &m.gotoPicker
	if !g.open || !youtubeSource(g.source) || !m.threadPlaceholders() {
		return want
	}
	v := m.youtubeVideoAt()
	if v == nil {
		return want
	}
	pic := g.yt.pics[v.ID]
	if pic == nil || pic.lines == nil {
		return want
	}
	return append(want, previewPlacement{key: pic.key, cols: pic.key.cols, rows: pic.key.rows, virtual: true})
}

// parseYouTubeDetail reads a video's page as the helper printed it.
func parseYouTubeDetail(out []byte, err error) ytDetail {
	var page struct {
		Description string `json:"description"`
		Channel     string `json:"channel"`
		UploadDate  string `json:"upload_date"`
		ViewCount   int64  `json:"view_count"`
		LikeCount   int64  `json:"like_count"`
	}
	if jerr := json.Unmarshal(out, &page); jerr != nil {
		if err == nil {
			err = jerr
		}
		return ytDetail{err: helperError(err)}
	}
	uploaded := page.UploadDate
	if t, perr := time.Parse("20060102", page.UploadDate); perr == nil {
		uploaded = t.Format("Jan 2 2006")
	}
	return ytDetail{
		description: page.Description, channel: page.Channel,
		uploaded: uploaded, views: page.ViewCount, likes: page.LikeCount,
	}
}

// applyYouTubeMsg takes a read the YouTube feeds asked for.
func (m *OS) applyYouTubeMsg(msg tea.Msg) {
	st := &m.gotoPicker.yt
	switch msg := msg.(type) {
	case YouTubeDetailMsg:
		if st.details == nil {
			return
		}
		d := msg.Detail
		st.details[msg.ID] = &d
	case YouTubeImageMsg:
		pic := st.pics[msg.ID]
		if pic == nil {
			return
		}
		pic.loading = false
		if msg.Err != nil || msg.Img == nil {
			pic.failed = true
			break
		}
		pic.img = msg.Img
	case YouTubeThumbMsg:
		t := st.thumbs[msg.ID]
		if t == nil || t.cols != msg.Cols || t.rows != msg.Rows {
			return
		}
		t.loading = false
		if msg.Err != nil || len(msg.Lines) == 0 {
			t.failed = t.lines == nil
			return
		}
		t.lines = msg.Lines
	case YouTubeDownloadedMsg:
		if msg.Err != nil {
			m.ShowNotification("Download failed: "+msg.Title+": "+helperError(msg.Err), "error", m.Settings.NotificationDuration*2)
			return
		}
		m.ShowNotification("Downloaded "+msg.Title+" to "+msg.Path, "success", m.Settings.NotificationDuration*2)
	}
	m.MarkAllDirty()
}

// youtubeVideoAt is the video under the cursor.
func (m *OS) youtubeVideoAt() *ytVideo {
	g := &m.gotoPicker
	rows := m.gotoFeedRows()
	if g.list.Cursor < 0 || g.list.Cursor >= len(rows) {
		return nil
	}
	return g.feed.items[rows[g.list.Cursor]].video
}

// youtubeHelperOrSay finds the helper, or says there is none.
func (m *OS) youtubeHelperOrSay() (string, bool) {
	helper, err := youtubeHelperPath()
	if err != nil {
		m.ShowNotification("No YouTube helper: put a program named "+youtubeHelper+" on PATH. docs/KEYBINDINGS.md says what it is given",
			"warning", m.Settings.NotificationDuration*2)
		return "", false
	}
	return helper, true
}

// playYouTube streams v in mpv, in a popup titled with the video's title.
func (m *OS) playYouTube(v ytVideo) (tea.Cmd, bool) {
	helper, ok := m.youtubeHelperOrSay()
	if !ok {
		return nil, false
	}
	argv := []string{helper, "play", v.watchURL(), v.Title}
	title := ticketPlain(v.Title)
	if m.IsDaemonSession && m.DaemonClient != nil {
		req := commandPopupRequest{
			Session: m.SessionName, Title: title, Command: argv,
			Width: youtubePlayWidth, Height: youtubePlayHeight, Workspace: m.CurrentWorkspace,
			Host: m.AttachedHost, Build: m.DaemonClient.ClientVersion(),
		}
		return func() tea.Msg { return CommandRanMsg{Label: title, Err: commandPopupOpener(req)} }, true
	}
	if w := m.newLocalPopup("", title, youtubePlayWidth, youtubePlayHeight, argv); w != nil {
		m.FocusWindow(len(m.Windows) - 1)
		m.EnterTerminalMode()
		m.MarkAllDirty()
	}
	return nil, true
}

// downloadYouTube saves v with the helper, off the update loop, and says
// where it went when it is done.
func (m *OS) downloadYouTube(v ytVideo) tea.Cmd {
	helper, ok := m.youtubeHelperOrSay()
	if !ok {
		return nil
	}
	title := ticketPlain(v.Title)
	m.ShowNotification("Downloading "+title, "info", m.Settings.NotificationDuration)
	url := v.watchURL()
	return func() tea.Msg {
		out, err := youtubeRun(helper, "download", url)
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return YouTubeDownloadedMsg{Title: title, Path: lines[len(lines)-1], Err: err}
	}
}

// youtubeKey is a key the YouTube feeds take before the list does: ctrl+d
// saves the video under the cursor, and the picker stays.
func (m *OS) youtubeKey(key string) (tea.Cmd, bool) {
	if key != "ctrl+d" {
		return nil, false
	}
	if v := m.youtubeVideoAt(); v != nil {
		return m.downloadYouTube(*v), true
	}
	return nil, true
}
