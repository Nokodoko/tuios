package app

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/kitty"
)

// fakeYouTube stands in for the helper: what it was run with, and what each
// subcommand prints.
type fakeYouTube struct {
	mu   sync.Mutex
	runs [][]string
}

const (
	ytForYouLines = `{"id":"aaa","title":"Rec one","duration":125,"url":"https://www.youtube.com/watch?v=aaa","thumbnails":[{"url":"https://i.ytimg.com/vi/aaa/a.jpg","width":360}]}
{"id":"bbb","title":"Rec two live","live_status":"is_live","channel":"Lofi"}
`
	ytSearchLines = `{"id":"ccc","title":"Found cats","channel":"Cat TV","duration":3725,"view_count":1234567}
`
	ytInfo = `{"description":"First line of the description\n\nSecond paragraph","channel":"Rec Channel","upload_date":"20261219","view_count":22233,"like_count":268}`
)

func (f *fakeYouTube) run(path string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.runs = append(f.runs, args)
	f.mu.Unlock()
	switch args[0] {
	case "foryou":
		return []byte(ytForYouLines), nil
	case "search":
		return []byte(ytSearchLines), nil
	case "info":
		return []byte(ytInfo), nil
	case "thumb":
		return []byte("THUMB-ROW-1\nTHUMB-ROW-2\n"), nil
	case "download":
		return []byte("/videos/Rec one [aaa].mp4\n"), nil
	}
	return nil, errors.New("unknown")
}

func (f *fakeYouTube) ran(sub string) [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out [][]string
	for _, r := range f.runs {
		if r[0] == sub {
			out = append(out, r)
		}
	}
	return out
}

// runYouTubeCmd runs what the picker asked for, as the update loop would,
// until a frame asks for nothing more.
func runYouTubeCmd(m *OS, cmd tea.Cmd) {
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			for _, sub := range msg {
				run(sub)
			}
		case GotoFeedMsg:
			m.applyGotoFeed(msg)
		case YouTubeDetailMsg, YouTubeThumbMsg, YouTubeImageMsg, YouTubeDownloadedMsg:
			m.applyYouTubeMsg(msg)
		case replyPreviewMsg:
			m.applyReplyPreview(msg)
		}
	}
	for range 8 {
		run(cmd)
		if !m.gotoPicker.open {
			return
		}
		m.renderGotoPicker()
		if cmd = m.GotoPreviewWanted(); cmd == nil {
			return
		}
	}
}

func youtubeKeyPress(t *testing.T, m *OS, key string) {
	t.Helper()
	msg := tea.KeyPressMsg{}
	switch key {
	case "space":
		msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "ctrl+d":
		msg = tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	default:
		r := []rune(key)[0]
		msg = tea.KeyPressMsg{Code: r, Text: key}
	}
	cmd, took := m.ListPickerKey(key, msg)
	if !took {
		t.Fatalf("the picker did not take %q", key)
	}
	runYouTubeCmd(m, cmd)
}

func openYouTube(t *testing.T) (*OS, *fakeYouTube) {
	t.Helper()
	fake := &fakeYouTube{}
	prevPath, prevRun, prevPopup := youtubeHelperPath, youtubeRun, commandPopupOpener
	youtubeHelperPath = func() (string, error) { return "/opt/bin/" + youtubeHelper, nil }
	youtubeRun = fake.run
	t.Cleanup(func() { youtubeHelperPath, youtubeRun, commandPopupOpener = prevPath, prevRun, prevPopup })
	m := gotoSplitOS(t, 220, 60)
	m.OpenYouTubePicker()
	runYouTubeCmd(m, nil)
	return m, fake
}

// TestYouTubePickerListsForYouWithAPreview: the action opens the picker on
// For You, titled so, and the video under the cursor is previewed with its
// thumbnail, its facts and the description its page gives.
func TestYouTubePickerListsForYouWithAPreview(t *testing.T) {
	m, fake := openYouTube(t)
	if m.gotoPicker.source != gotoYouTube || len(fake.ran("foryou")) != 1 {
		t.Fatalf("the action did not read For You: source=%v runs=%v", m.gotoPicker.source, fake.runs)
	}
	text, lines := feedScreen(t, m)
	for _, want := range []string{"YouTube · For You", "Rec one", "2:05", "Rec two live", "LIVE", "Lofi",
		"THUMB-ROW-1", "Rec Channel", "First line of the description", "Second paragraph", "Dec 19 2026", "22K"} {
		if lineWith(lines, want) < 0 {
			t.Errorf("the For You picker does not show %q:\n%s", want, text)
		}
	}
	if th := fake.ran("thumb"); len(th) != 1 || th[0][1] != "https://i.ytimg.com/vi/aaa/mqdefault.jpg" {
		t.Errorf("the thumbnail was drawn from %v", th)
	}
	if info := fake.ran("info"); len(info) != 1 || info[0][1] != "https://www.youtube.com/watch?v=aaa" {
		t.Errorf("the details were read from %v", info)
	}
}

// TestYouTubeThumbnailIsAKittyPictureOnAPlaceholderHost: on a kitty host
// that draws Unicode placeholders, the thumbnail is the picture itself, read
// from its JPEG URL and drawn as placeholder cells, and the frame sends the
// host the picture and its virtual placement; chafa is not run.
func TestYouTubeThumbnailIsAKittyPictureOnAPlaceholderHost(t *testing.T) {
	caps := &HostCapabilities{KittyGraphics: true, KittyPlaceholders: true, TerminalName: "kitty", CellWidth: 10, CellHeight: 20}
	withClientCaps(t, caps)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 320, 180)), nil); err != nil {
		t.Fatal(err)
	}
	var fetched []string
	prevFetch := youtubeFetch
	youtubeFetch = func(url string) ([]byte, error) { fetched = append(fetched, url); return jpg.Bytes(), nil }
	t.Cleanup(func() { youtubeFetch = prevFetch })

	fake := &fakeYouTube{}
	prevPath, prevRun := youtubeHelperPath, youtubeRun
	youtubeHelperPath = func() (string, error) { return "/opt/bin/" + youtubeHelper, nil }
	youtubeRun = fake.run
	t.Cleanup(func() { youtubeHelperPath, youtubeRun = prevPath, prevRun })
	m := gotoSplitOS(t, 220, 60)
	m.Caps = caps
	m.KittyPassthrough = NewKittyPassthroughWithOptions(KittyPassthroughOptions{Output: &bytes.Buffer{}})
	m.PostRenderWriter = NewPostRenderWriter(&bytes.Buffer{})
	if !m.threadPlaceholders() {
		t.Fatal("the test host does not draw placeholders")
	}
	m.OpenYouTubePicker()
	runYouTubeCmd(m, nil)

	if len(fetched) != 1 || fetched[0] != "https://i.ytimg.com/vi/aaa/hq720.jpg" {
		t.Fatalf("the picture was read from %v", fetched)
	}
	if len(fake.ran("thumb")) != 0 {
		t.Error("chafa drew the thumbnail on a placeholder host")
	}
	feedScreen(t, m)
	content, _, _ := m.renderGotoPicker()
	if !strings.ContainsRune(content, kitty.Placeholder) {
		t.Fatal("the preview has no placeholder cells")
	}
	m.flushReplyPreviewForFrame()
	p := m.replyPreview
	p.mu.Lock()
	held := p.placeholdersHeld()
	p.mu.Unlock()
	if !held {
		t.Error("the frame did not send the host the picture")
	}

	m.CloseGotoPicker()
	m.flushReplyPreviewForFrame()
	p.mu.Lock()
	held = p.placeholdersHeld()
	p.mu.Unlock()
	if held {
		t.Error("the picture stayed on the host after the picker closed")
	}
}

// TestYouTubeThumbnailFallsBackToADecodableJPEG: the plain thumbnail URLs
// are tried best first, and one that is missing or is not a JPEG or PNG (a
// WebP, which the picture path cannot decode) gives way to the next.
func TestYouTubeThumbnailFallsBackToADecodableJPEG(t *testing.T) {
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 480, 360)), nil); err != nil {
		t.Fatal(err)
	}
	var webp bytes.Buffer
	webp.WriteString("RIFF\x24\x00\x00\x00WEBPVP8 \x18\x00\x00\x00")
	webp.Write(make([]byte, 24))
	prev := youtubeFetch
	t.Cleanup(func() { youtubeFetch = prev })
	var asked []string
	youtubeFetch = func(url string) ([]byte, error) {
		asked = append(asked, url)
		switch {
		case strings.HasSuffix(url, "hq720.jpg"):
			return nil, errors.New("404")
		case strings.HasSuffix(url, "mqdefault.jpg"):
			return webp.Bytes(), nil
		}
		return jpg.Bytes(), nil
	}
	urls := ytVideo{ID: "x"}.thumbURLs()
	want := []string{"https://i.ytimg.com/vi/x/hq720.jpg", "https://i.ytimg.com/vi/x/mqdefault.jpg", "https://i.ytimg.com/vi/x/hqdefault.jpg"}
	if !slices.Equal(urls, want) {
		t.Fatalf("thumbURLs are %q", urls)
	}
	img, err := readThumbnail(urls)
	if err != nil || img.Format != "jpeg" || img.Width != 480 {
		t.Fatalf("read %+v, %v; want the 480 wide JPEG", img, err)
	}
	if !slices.Equal(asked, want) {
		t.Errorf("the URLs were tried as %q", asked)
	}
}

// TestYouTubeEnterPlaysInAPopupTitledWithTheVideo: enter streams the video
// through the helper's play, in a popup named after it, and the picker
// closes.
func TestYouTubeEnterPlaysInAPopupTitledWithTheVideo(t *testing.T) {
	m, _ := openYouTube(t)
	var popups []commandPopupRequest
	commandPopupOpener = func(r commandPopupRequest) error { popups = append(popups, r); return nil }
	pressed, took := m.ListPickerKey("enter", tea.KeyPressMsg{Code: tea.KeyEnter})
	if !took {
		t.Fatal("the picker did not take enter")
	}
	if m.gotoPicker.open {
		t.Error("the picker stayed open over the player")
	}
	if pressed == nil && m.sidebarPendingCmd != nil {
		pressed = m.sidebarPendingCmd
	}
	if pressed == nil {
		t.Fatal("enter asked for no popup")
	}
	pressed()
	want := []string{"/opt/bin/" + youtubeHelper, "play", "https://www.youtube.com/watch?v=aaa", "Rec one"}
	if len(popups) != 1 || !slices.Equal(popups[0].Command, want) || popups[0].Title != "Rec one" {
		t.Fatalf("the popups are %+v, want one running %q titled with the video", popups, want)
	}
}

// TestYouTubeSearchReadsOnEnterAndDownloadsWithCtrlD: on the search, typing
// is the query and enter searches for it; the title says what was searched;
// ctrl+d saves the row and the picker stays; space d lists the last search
// for download.
func TestYouTubeSearchReadsOnEnterAndDownloadsWithCtrlD(t *testing.T) {
	m, fake := openYouTube(t)
	youtubeKeyPress(t, m, "space")
	if _, lines := feedScreen(t, m); lineWith(lines, gumYouTubeLeaderPrompt) < 0 {
		t.Error("after space the YouTube picker does not name its feeds")
	}
	youtubeKeyPress(t, m, "s")
	if m.gotoPicker.source != gotoYouTubeSearch {
		t.Fatalf("space s did not open the search: %v", m.gotoPicker.source)
	}
	for _, k := range []string{"c", "a", "t", "s"} {
		youtubeKeyPress(t, m, k)
	}
	if len(fake.ran("search")) != 0 {
		t.Fatal("the search ran before enter")
	}
	if text, lines := feedScreen(t, m); lineWith(lines, "enter searches for 'cats'") < 0 {
		t.Errorf("the search does not say enter searches:\n%s", text)
	}
	youtubeKeyPress(t, m, "enter")
	if s := fake.ran("search"); len(s) != 1 || s[0][2] != "cats" {
		t.Fatalf("enter searched for %v", s)
	}
	text, lines := feedScreen(t, m)
	if lineWith(lines, "YouTube · Search · cats") < 0 || lineWith(lines, "Found cats") < 0 || lineWith(lines, "1:02:05") < 0 {
		t.Fatalf("the search's rows or title are missing:\n%s", text)
	}

	youtubeKeyPress(t, m, "ctrl+d")
	if d := fake.ran("download"); len(d) != 1 || d[0][1] != "https://www.youtube.com/watch?v=ccc" {
		t.Fatalf("ctrl+d downloaded %v", d)
	}
	if !m.gotoPicker.open {
		t.Error("ctrl+d closed the picker")
	}
	if n := lastNotice(m); !strings.Contains(n.Message, "Downloaded Found cats") {
		t.Errorf("the download's end is not told: %q", n.Message)
	}

	m.SetGotoPickerQuery("")
	youtubeKeyPress(t, m, "space")
	youtubeKeyPress(t, m, "d")
	text, lines = feedScreen(t, m)
	if m.gotoPicker.source != gotoYouTubeDownload || lineWith(lines, "Found cats") < 0 || lineWith(lines, "YouTube · Download") < 0 {
		t.Fatalf("space d does not list the last search for download:\n%s", text)
	}
	youtubeKeyPress(t, m, "enter")
	runYouTubeCmd(m, m.sidebarPendingCmd)
	if len(fake.ran("download")) != 2 || m.gotoPicker.open {
		t.Errorf("enter on the download list did not download and close: runs=%v open=%v", fake.ran("download"), m.gotoPicker.open)
	}
}
