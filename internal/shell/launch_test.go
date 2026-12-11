//go:build windows

package shell

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mariyaholic/kirameki/internal/engines"
	"github.com/mariyaholic/kirameki/internal/mpv"
	"github.com/mariyaholic/kirameki/internal/platform"
	"github.com/mariyaholic/kirameki/internal/presence"
)

// recorder stands in for mpv: it captures the exact argv of every launch and
// can hold a launch open so a concurrent click can be tested.
type recorder struct {
	mu     sync.Mutex
	argv   [][]string
	gate   chan struct{}
	attach func(string) bool
}

func (r *recorder) exec(exe string, args []string) (func() error, error) {
	r.mu.Lock()
	r.argv = append(r.argv, append([]string{exe}, args...))
	gate := r.gate
	r.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return func() error { return nil }, nil
}

func (r *recorder) launches() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.argv)
}

func (r *recorder) last() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.argv) == 0 {
		return ""
	}
	return strings.Join(r.argv[len(r.argv)-1], " ")
}

// appWithFakes builds an App whose engines exist and whose player is a stub.
func appWithFakes(t *testing.T, rec *recorder) (*App, string) {
	t.Helper()
	bin := t.TempDir()
	home := t.TempDir()
	for _, name := range []string{"mpv.exe", "yt-dlp.exe"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	attach := rec.attach
	if attach == nil {
		attach = func(string) bool { return false }
	}
	app := New(Options{
		Home:    home,
		Engines: engines.New(bin),
		Player: mpv.Player{
			MPV:    filepath.Join(bin, "mpv.exe"),
			YTDLP:  filepath.Join(bin, "yt-dlp.exe"),
			Exec:   rec.exec,
			Attach: attach,
		},
		Search: func(string) ([]Result, error) { return nil, nil },
		// A test must never attach to a real player that happens to be running.
		Read: func() (mpv.State, bool) { return mpv.State{}, false },
	})
	return app, home
}

func mustTarget(t *testing.T, raw string) platform.Target {
	t.Helper()
	got, err := platform.Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// fakeOptions is the recorder setup as plain options, for tests that build the
// app through Run rather than New.
func fakeOptions(t *testing.T, rec *recorder) Options {
	t.Helper()
	app, _ := appWithFakes(t, rec)
	return app.opt
}

func TestInterceptedClickLaunchesOnceWithH264Ladder(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)

	// The exact string the page script passes for a watch link.
	url, err := app.HandleLink("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://www.youtube.com/watch?v=aqz-KE-bpKQ" {
		t.Fatalf("canonical url changed: %s", url)
	}
	if rec.launches() != 1 {
		t.Fatalf("want exactly one launch, got %d", rec.launches())
	}
	argv := rec.last()
	if !strings.Contains(argv, "--ytdl-format=bv*[height<=?1080][vcodec^=avc1]") {
		t.Fatalf("H.264 ladder missing from argv: %s", argv)
	}
	if strings.Index(argv, "avc1") > strings.Index(argv, "av01") {
		t.Fatalf("AV1 tried before H.264: %s", argv)
	}
	if !strings.Contains(argv, " -- https://www.youtube.com/watch?v=aqz-KE-bpKQ") {
		t.Fatalf("url not last, behind --: %s", argv)
	}
	if !strings.Contains(argv, "ytdl_hook-ytdl_path=") {
		t.Fatalf("yt-dlp path missing: %s", argv)
	}
}

func TestRepeatClickWhileLaunchingCoalesces(t *testing.T) {
	rec := &recorder{gate: make(chan struct{})}
	app, _ := appWithFakes(t, rec)

	done := make(chan error, 1)
	go func() { done <- app.Start(mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")) }()

	deadline := time.Now().Add(2 * time.Second)
	for rec.launches() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if rec.launches() != 1 {
		t.Fatalf("first launch did not start: %d", rec.launches())
	}
	// Same link, while the first launch is still in flight and the short
	// double-click window has already expired: only the in-flight guard can
	// stop a second player here.
	time.Sleep(1600 * time.Millisecond)
	target := mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	second := make(chan error, 1)
	go func() { second <- app.Start(target) }()
	select {
	case err := <-second:
		if err != nil {
			t.Fatalf("coalesced call returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("second click started a second player instead of coalescing (%d launches)", rec.launches())
	}
	if rec.launches() != 1 {
		t.Fatalf("a click in flight started a second player: %d launches", rec.launches())
	}
	close(rec.gate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestSecondClickAfterLaunchIsIgnored(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	target := mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	if err := app.Start(target); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(target); err != nil {
		t.Fatal(err)
	}
	if rec.launches() != 1 {
		t.Fatalf("a double click started two players: %d", rec.launches())
	}
}

func TestPasteBoxAndShelfUseTheSameLaunchPath(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()

	post := func(body string) {
		req, _ := http.NewRequest("POST", srv.URL+"/api/play", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Kirameki-Token", app.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("play got %d for %s", resp.StatusCode, body)
		}
	}

	// Paste box: a short link typed by hand.
	post(`{"url":"https://youtu.be/aqz-KE-bpKQ"}`)
	if rec.launches() != 1 {
		t.Fatalf("paste box did not launch: %d", rec.launches())
	}
	if !strings.Contains(rec.last(), "https://www.youtube.com/watch?v=aqz-KE-bpKQ") {
		t.Fatalf("paste box was not canonicalised: %s", rec.last())
	}

	// Continue shelf: the URL the card handler builds from a history row.
	post(`{"url":"https://www.youtube.com/watch?v=dQw4w9WgXcQ"}`)
	if rec.launches() != 2 {
		t.Fatalf("shelf did not launch a second video: %d", rec.launches())
	}
	if !strings.Contains(rec.last(), "https://www.youtube.com/watch?v=dQw4w9WgXcQ") {
		t.Fatalf("shelf link did not reach the player: %s", rec.last())
	}
	if !strings.Contains(rec.last(), "--ytdl-format=") {
		t.Fatalf("shelf launch lost the ladder: %s", rec.last())
	}
}

func TestNowPlayingSidecarTracksState(t *testing.T) {
	rec := &recorder{}
	app, home := appWithFakes(t, rec)
	if _, err := app.HandleLink("https://www.youtube.com/watch?v=aqz-KE-bpKQ"); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(home, "now-playing.json")
	read := func() presence.Activity {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("sidecar not readable: %v", err)
		}
		var got presence.Activity
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	st := mpv.State{Title: "Big Buck Bunny", Position: 30, Duration: 600}
	if act, _ := app.syncNow(st, true); act == nil {
		t.Fatal("syncNow returned no card while playing")
	}
	got := read()
	if got.Platform != "YouTube" || got.ID != "aqz-KE-bpKQ" ||
		got.URL != "https://www.youtube.com/watch?v=aqz-KE-bpKQ" {
		t.Fatalf("sidecar identity wrong: %+v", got)
	}
	if got.Title != "Big Buck Bunny" || got.Position != 30 || got.Duration != 600 || got.Paused {
		t.Fatalf("sidecar state wrong: %+v", got)
	}
	if got.Start <= 0 {
		t.Fatalf("sidecar start time missing: %+v", got)
	}
	first := got.Start

	// Seeking changes the position, not the start of the watch.
	if act, _ := app.syncNow(mpv.State{Title: "Big Buck Bunny", Position: 120, Duration: 600}, true); act.Start != first {
		t.Fatalf("start moved on seek: %d then %d", first, act.Start)
	}
	if got := read(); got.Position != 120 {
		t.Fatalf("sidecar did not update position: %+v", got)
	}

	// Pausing is reflected, and clearing removes the file.
	app.syncNow(mpv.State{Title: "Big Buck Bunny", Position: 120, Paused: true}, true)
	if got := read(); !got.Paused {
		t.Fatalf("sidecar did not record the pause: %+v", got)
	}
	app.syncNow(mpv.State{}, false)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("sidecar survived the end of playback")
	}
}

func TestHandoffSkipsLaunchWhenAPlayerIsOpen(t *testing.T) {
	rec := &recorder{}
	var handed string
	rec.attach = func(u string) bool { handed = u; return true }
	app, _ := appWithFakes(t, rec)
	if err := app.Start(mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")); err != nil {
		t.Fatal(err)
	}
	if handed != "https://www.youtube.com/watch?v=aqz-KE-bpKQ" {
		t.Fatalf("handoff did not carry the canonical url: %q", handed)
	}
	if rec.launches() != 0 {
		t.Fatalf("a second player was started while one was open: %d", rec.launches())
	}
}

func TestUnknownLinkNeverReachesThePlayer(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	if _, err := app.HandleLink("https://example.com/watch?v=aqz-KE-bpKQ"); err == nil {
		t.Fatal("unknown link accepted")
	}
	if rec.launches() != 0 {
		t.Fatal("unknown link reached the player")
	}
}

// Without the WebView2 runtime the window cannot open, and the link must still
// reach mpv with the monitor following it.
func TestHeadlessFallbackPlaysWithoutWebView(t *testing.T) {
	rec := &recorder{}
	opt := fakeOptions(t, rec)
	opt.Pending = "https://youtu.be/aqz-KE-bpKQ"
	opt.Poll = 20 * time.Millisecond
	opt.Grace = 120 * time.Millisecond
	var window *App
	opt.Open = func(a *App) error {
		window = a
		return ErrNoWebView
	}

	if err := Run(opt); err != nil {
		t.Fatalf("headless run failed: %v", err)
	}
	if window == nil {
		t.Fatal("the window path was not tried first")
	}
	if rec.launches() != 1 {
		t.Fatalf("want one launch without a window, got %d", rec.launches())
	}
	argv := rec.last()
	if !strings.Contains(argv, "--ytdl-format=bv*[height<=?1080][vcodec^=avc1]") {
		t.Fatalf("headless launch lost the ladder: %s", argv)
	}
	if !strings.Contains(argv, " -- https://www.youtube.com/watch?v=aqz-KE-bpKQ") {
		t.Fatalf("headless launch lost the canonical url: %s", argv)
	}
	if !window.monitored {
		t.Fatal("the monitor did not run without a window")
	}
}

// A windowless run with no link has nothing to do, so the missing runtime is
// still reported instead of exiting silently.
func TestHeadlessWithoutLinkReportsMissingWebView(t *testing.T) {
	rec := &recorder{}
	opt := fakeOptions(t, rec)
	opt.Open = func(*App) error { return ErrNoWebView }

	err := Run(opt)
	if !errors.Is(err, ErrNoWebView) {
		t.Fatalf("want ErrNoWebView, got %v", err)
	}
	if rec.launches() != 0 {
		t.Fatal("a launch happened with no link")
	}
}

// An install with no Discord application id must write the sidecar and never
// touch the RPC connection. With an id the client is attempted once.
func TestNoAppIDLeavesDiscordUntouched(t *testing.T) {
	rec := &recorder{}
	app, home := appWithFakes(t, rec)
	dials := 0
	app.opt.Dial = func(string) (*presence.Client, error) {
		dials++
		return nil, errors.New("Discord is not running")
	}
	app.cur, app.hasCur = mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ"), true

	path := filepath.Join(home, "now-playing.json")
	read := func() presence.Activity {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("sidecar not readable: %v", err)
		}
		var got presence.Activity
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	sink := presenceSink{}
	app.report(&sink, true, mpv.State{Title: "Big Buck Bunny", Position: 5, Duration: 60})
	if dials != 0 {
		t.Fatalf("an unconfigured install dialled Discord %d times", dials)
	}
	if sink.client != nil {
		t.Fatal("an unconfigured install opened a client")
	}
	if got := read(); got.Title != "Big Buck Bunny" || got.ID != "aqz-KE-bpKQ" {
		t.Fatalf("sidecar missing without an app id: %+v", got)
	}

	sink = presenceSink{appID: "1234567890"}
	app.report(&sink, true, mpv.State{Title: "Second Video", Position: 1, Duration: 60})
	if dials != 1 {
		t.Fatalf("a configured install dialled %d times, want 1", dials)
	}
	if sink.client != nil {
		t.Fatal("a failed dial left a client behind")
	}
	if got := read(); got.Title != "Second Video" {
		t.Fatalf("sidecar stopped updating with an app id: %+v", got)
	}
}

func readSidecar(t *testing.T, home string) (presence.Activity, bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "now-playing.json"))
	if os.IsNotExist(err) {
		return presence.Activity{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	var got presence.Activity
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return got, true
}

// A second launch or a playlist advance changes the video inside mpv without
// passing through Start. The sidecar must name what mpv plays, never the last
// link Kirameki handed over.
func TestIdentityFollowsMpvPath(t *testing.T) {
	rec := &recorder{}
	app, home := appWithFakes(t, rec)
	if _, err := app.HandleLink("https://www.youtube.com/watch?v=aqz-KE-bpKQ"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.syncNow(mpv.State{Path: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Title: "Other video"}, true); err != nil {
		t.Fatal(err)
	}
	got, _ := readSidecar(t, home)
	if got.ID != "dQw4w9WgXcQ" || got.URL != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Fatalf("sidecar kept the old link: %+v", got)
	}

	// A file mpv opened by itself gets no site identity at all.
	if _, err := app.syncNow(mpv.State{Path: `C:\Videos\local.mkv`, Title: "local.mkv"}, true); err != nil {
		t.Fatal(err)
	}
	got, _ = readSidecar(t, home)
	if got.ID != "" || got.URL != "" || got.Platform != "Kirameki" {
		t.Fatalf("a local file borrowed a site identity: %+v", got)
	}
}

// The page passes the title and channel it already shows, so the card has a
// channel and no address stands in for a title while mpv is still loading.
func TestPlayHintsFillChannelAndTitle(t *testing.T) {
	rec := &recorder{}
	app, home := appWithFakes(t, rec)
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	req, _ := http.NewRequest("POST", srv.URL+"/api/play",
		strings.NewReader(`{"url":"https://youtu.be/aqz-KE-bpKQ","title":"Big Buck Bunny","channel":"Blender"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Kirameki-Token", app.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	url := "https://www.youtube.com/watch?v=aqz-KE-bpKQ"
	if _, err := app.syncNow(mpv.State{Path: url, Title: "watch?v=aqz-KE-bpKQ"}, true); err != nil {
		t.Fatal(err)
	}
	got, _ := readSidecar(t, home)
	if got.Channel != "Blender" || got.Title != "Big Buck Bunny" {
		t.Fatalf("hints not applied: %+v", got)
	}
}

// A paused video changes nothing mpv reports, so only the heartbeat keeps
// updated_at fresh enough for a reader to tell it from a file left behind.
func TestPausedVideoKeepsHeartbeat(t *testing.T) {
	rec := &recorder{}
	opt := fakeOptions(t, rec)
	opt.Poll = 10 * time.Millisecond
	opt.Heartbeat = 40 * time.Millisecond
	opt.Read = func() (mpv.State, bool) {
		return mpv.State{Path: "https://www.youtube.com/watch?v=aqz-KE-bpKQ", Title: "Big Buck Bunny", Position: 42, Paused: true}, true
	}
	app := New(opt)
	path := filepath.Join(opt.Home, "now-playing.json")
	stamps := map[time.Time]bool{}
	polls := 0
	app.monitor(func(bool) bool {
		if fi, err := os.Stat(path); err == nil {
			stamps[fi.ModTime()] = true
		}
		polls++
		return polls >= 30
	})
	if len(stamps) < 3 {
		t.Fatalf("a paused video was written %d times in %d polls; the heartbeat is missing", len(stamps), polls)
	}
}

// A standalone mpv (windowless run, or a second launch with no window) outlives
// the window. After the window closes the monitor keeps following the player and
// removes now-playing.json when it stops. Embedded players are ended by the
// close instead; TestWindowCloseEndsEmbeddedPlayback covers that path.
func TestWindowCloseFollowsPlayerUntilItStops(t *testing.T) {
	rec := &recorder{}
	opt := fakeOptions(t, rec)
	opt.Poll = 5 * time.Millisecond
	polls := 0
	opt.Read = func() (mpv.State, bool) {
		polls++
		if polls <= 8 {
			return mpv.State{Path: "https://www.youtube.com/watch?v=aqz-KE-bpKQ", Title: "Big Buck Bunny", Position: float64(polls)}, true
		}
		return mpv.State{}, false
	}
	app := New(opt)
	windowOpenFor := 3
	var sawFileAfterClose bool
	app.follow(func() bool {
		if _, ok := readSidecar(t, opt.Home); ok && polls > windowOpenFor {
			sawFileAfterClose = true
		}
		return polls <= windowOpenFor
	}, func() bool { return false }, 0)

	if polls != 9 {
		t.Fatalf("monitor stopped after %d polls; want it to follow the player to its end (9)", polls)
	}
	if !sawFileAfterClose {
		t.Fatal("the sidecar was not kept while mpv played on after the window closed")
	}
	if _, ok := readSidecar(t, opt.Home); ok {
		t.Fatal("now-playing.json survived the player after the window closed")
	}
}

// When another Kirameki opens a window, a process still following a player
// steps aside and leaves the sidecar to the new one.
func TestFollowStepsAsideForAnotherInstance(t *testing.T) {
	rec := &recorder{}
	opt := fakeOptions(t, rec)
	opt.Poll = 5 * time.Millisecond
	polls := 0
	opt.Read = func() (mpv.State, bool) {
		polls++
		return mpv.State{Path: "https://www.youtube.com/watch?v=aqz-KE-bpKQ", Title: "Big Buck Bunny"}, true
	}
	app := New(opt)
	app.follow(func() bool { return false }, func() bool { return polls >= 2 }, time.Hour)
	if polls != 2 {
		t.Fatalf("monitor did not step aside: %d polls", polls)
	}
	if _, ok := readSidecar(t, opt.Home); !ok {
		t.Fatal("stepping aside removed the new instance's sidecar")
	}
}

// A second launch while the window is open and no player runs used to drop
// the link. It now starts mpv itself with the same ladder.
func TestSecondInstanceStartsPlayerWhenNoneIsOpen(t *testing.T) {
	rec := &recorder{}
	opt := fakeOptions(t, rec)
	url := "https://www.youtube.com/watch?v=aqz-KE-bpKQ"

	if err := Forward(opt.Player, true, url, ""); err != nil {
		t.Fatal(err)
	}
	if rec.launches() != 1 || !strings.Contains(rec.last(), "--ytdl-format=bv*[height<=?1080][vcodec^=avc1]") {
		t.Fatalf("no player started, or without the ladder: %d %s", rec.launches(), rec.last())
	}

	handed := ""
	opt.Player.Attach = func(u string) bool { handed = u; return true }
	if err := Forward(opt.Player, true, url, ""); err != nil || handed != url || rec.launches() != 1 {
		t.Fatalf("an open player was not reused: err=%v handed=%q launches=%d", err, handed, rec.launches())
	}

	opt.Player.Attach = func(string) bool { return false }
	if err := Forward(opt.Player, false, url, ""); err == nil || rec.launches() != 1 {
		t.Fatalf("a launch before setup finished did not report it: err=%v launches=%d", err, rec.launches())
	}
}

// A second video clicked while the first launch is still starting waits for
// that player's pipe and replaces the video there, instead of starting a
// second player that would draw a second surface into the stage.
func TestSecondClickWhileLaunchingHandsOff(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	app.opt.Stage = func() uintptr { return 9 }
	calls := 0
	handed := ""
	app.opt.Player.Attach = func(u string) bool {
		calls++
		if calls >= 3 {
			handed = u
			return true
		}
		return false
	}

	first := mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	second := mustTarget(t, "https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	if err := app.Start(first); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(second); err != nil {
		t.Fatal(err)
	}
	if rec.launches() != 1 {
		t.Fatalf("a second player started while the first was launching: %d", rec.launches())
	}
	if handed != second.URL {
		t.Fatalf("the waiting handoff carried %q, want %q", handed, second.URL)
	}
}

func blockRepairUpdate(t *testing.T, app *App, target platform.Target) func() {
	t.Helper()
	updating, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	app.updatePlayer = func(time.Duration) error {
		close(updating)
		<-resume
		return nil
	}
	app.mu.Lock()
	gen := app.gen
	app.mu.Unlock()
	repair := app.repair(target, app.stageArgs(), gen)
	go func() {
		defer close(done)
		repair(mpv.ErrPlayback)
	}()
	release := sync.OnceFunc(func() { close(resume) })
	t.Cleanup(release)
	select {
	case <-updating:
	case <-time.After(2 * time.Second):
		t.Fatal("repair did not start the update")
	}
	return func() {
		release()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("repair did not finish after the update")
		}
	}
}

func TestRepairAbortsWhenNewVideoStarts(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	first := mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	second := mustTarget(t, "https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	if err := app.Start(first); err != nil {
		t.Fatal(err)
	}
	finishRepair := blockRepairUpdate(t, app, first)
	if err := app.Start(second); err != nil {
		t.Fatal(err)
	}
	finishRepair()
	if rec.launches() != 2 || !strings.HasSuffix(rec.last(), " -- "+second.URL) {
		t.Fatalf("got %d launches, last launch %q, want two with %s last", rec.launches(), rec.last(), second.URL)
	}
}

func TestRepairAbortsAfterStopOrClose(t *testing.T) {
	for _, name := range []string{"stop", "leave", "close"} {
		t.Run(name, func(t *testing.T) {
			rec := &recorder{}
			app, _ := appWithFakes(t, rec)
			app.opt.Stage = func() uintptr { return 9 }
			app.opt.Quit = func() {}
			target := mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")
			if err := app.Start(target); err != nil {
				t.Fatal(err)
			}
			finishRepair := blockRepairUpdate(t, app, target)
			switch name {
			case "stop":
				req := httptest.NewRequest(http.MethodPost, "/api/stop?t="+app.token, strings.NewReader("{}"))
				req.Header.Set("Content-Type", "application/json")
				resp := httptest.NewRecorder()
				app.Handler().ServeHTTP(resp, req)
				if resp.Code != http.StatusOK {
					t.Fatalf("stop returned %d", resp.Code)
				}
			case "leave":
				app.endEmbedded()
			case "close":
				app.mu.Lock()
				app.closed = true
				app.mu.Unlock()
			}
			finishRepair()
			if rec.launches() != 1 {
				t.Fatalf("repair launched after %s, got %d launches", name, rec.launches())
			}
		})
	}
}

// The page owns the stage rectangle; the shell hands mpv the child window so
// the video draws inside Kirameki instead of opening a second window.
func TestLaunchEmbedsWhenStageExists(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	app.opt.Stage = func() uintptr { return 77 }

	if err := app.Start(mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")); err != nil {
		t.Fatal(err)
	}
	argv := rec.last()
	for _, want := range []string{"--wid=77", "--force-window=no", "--osc=no"} {
		if !strings.Contains(argv, want) {
			t.Fatalf("embedded launch is missing %s: %s", want, argv)
		}
	}
	if !strings.Contains(argv, " -- https://www.youtube.com/watch?v=aqz-KE-bpKQ") {
		t.Fatalf("embedded launch lost the URL: %s", argv)
	}
	if !app.embedded {
		t.Fatal("the launch did not record that the video is embedded")
	}
}

// A run with no stage keeps the standalone player and its window.
func TestLaunchStaysStandaloneWithoutStage(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	watchCalls := 0
	app.watch = func() { watchCalls++ }

	if err := app.Start(mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.last(), "--wid=") {
		t.Fatalf("a run with no stage asked mpv to embed: %s", rec.last())
	}
	if app.embedded {
		t.Fatal("a standalone launch was marked embedded")
	}
	if watchCalls != 0 {
		t.Fatalf("standalone launch opened the watch view %d times", watchCalls)
	}
}

func TestClosedWindowRejectsPlayAndForwardFallsBack(t *testing.T) {
	rec := &recorder{}
	app, home := appWithFakes(t, rec)
	target := mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
	app.closed = true
	app.inflight = target.URL
	if err := app.Start(target); err == nil || err.Error() != "window closed" {
		t.Fatalf("Start on a closed window returned %v", err)
	}
	resp := shellRequest(app, http.MethodPost, "/api/play", `{"url":"`+target.URL+`"}`)
	if resp.Code != http.StatusBadGateway {
		t.Fatalf("/api/play returned %d: %s", resp.Code, resp.Body)
	}
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	if err := writeWindowFile(home, strings.TrimPrefix(srv.URL, "http://"), app.token); err != nil {
		t.Fatal(err)
	}
	if err := Forward(app.opt.Player, true, target.URL, home); err != nil {
		t.Fatal(err)
	}
	if rec.launches() != 1 || !strings.HasSuffix(rec.last(), " -- "+target.URL) {
		t.Fatalf("Forward fallback launched %d times, last args %q", rec.launches(), rec.last())
	}
}

func TestStartRetriesImmediatelyAfterPlayError(t *testing.T) {
	app, _ := appWithFakes(t, &recorder{})
	launchErr := errors.New("launch failed")
	var launches int
	app.opt.Player.Exec = func(string, []string) (func() error, error) {
		launches++
		if launches == 1 {
			return nil, launchErr
		}
		return func() error { return nil }, nil
	}
	target := mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
	if err := app.Start(target); !errors.Is(err, launchErr) {
		t.Fatalf("Start returned %v, want %v", err, launchErr)
	}
	if err := app.Start(target); err != nil || launches != 2 {
		t.Fatalf("immediate retry returned %v after %d launches", err, launches)
	}
}

func TestStartAfterPlaybackEnds(t *testing.T) {
	for _, action := range []string{"stop", "leave"} {
		t.Run(action, func(t *testing.T) {
			rec := &recorder{}
			app, _ := appWithFakes(t, rec)
			app.opt.Stage = func() uintptr { return 9 }
			app.opt.Quit = func() {}
			target := mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
			if err := app.Start(target); err != nil {
				t.Fatal(err)
			}
			if action == "stop" {
				shellRequest(app, http.MethodPost, "/api/stop", `{}`)
			} else {
				app.endEmbedded()
			}
			if app.lastURL != "" || !app.lastHand.IsZero() || !app.lastStart.IsZero() {
				t.Error("ending playback left launch timestamps or a dedup URL")
			}
			if err := app.Start(target); err != nil || rec.launches() != 2 {
				t.Fatalf("immediate restart returned %v after %d launches", err, rec.launches())
			}
		})
	}
}

func awaitTestValue[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for playback test")
		var zero T
		return zero
	}
}

func launchGate(t *testing.T) (<-chan struct{}, func()) {
	t.Helper()
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release)
	return gate, release
}

func startAsync(app *App, target platform.Target) <-chan error {
	done := make(chan error, 1)
	go func() { done <- app.Start(target) }()
	return done
}

func TestEarlierStartCannotClearLaterInflightForSameURL(t *testing.T) {
	app, _ := appWithFakes(t, &recorder{})
	a := mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
	b := mustTarget(t, "https://youtu.be/dQw4w9WgXcQ")
	firstGate, releaseFirst := launchGate(t)
	lastGate, releaseLast := launchGate(t)
	entered := make(chan string, 3)
	var launches int
	app.opt.Player.Exec = func(_ string, args []string) (func() error, error) {
		launches++
		attempt := launches
		entered <- args[len(args)-1]
		switch attempt {
		case 1:
			<-firstGate
		case 3:
			<-lastGate
		}
		return func() error { return nil }, nil
	}
	first := startAsync(app, a)
	if got := awaitTestValue(t, entered); got != a.URL {
		t.Fatalf("first launch URL = %s", got)
	}
	if err := app.Start(b); err != nil {
		t.Fatal(err)
	}
	if got := awaitTestValue(t, entered); got != b.URL {
		t.Fatalf("second launch URL = %s", got)
	}
	last := startAsync(app, a)
	if got := awaitTestValue(t, entered); got != a.URL {
		t.Fatalf("third launch URL = %s", got)
	}
	releaseFirst()
	if err := awaitTestValue(t, first); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	inflight := app.inflight
	app.mu.Unlock()
	if inflight != a.URL {
		t.Errorf("third launch lost its in-flight URL: %q", inflight)
	}
	releaseLast()
	if err := awaitTestValue(t, last); err != nil {
		t.Fatal(err)
	}
	if app.inflight != "" {
		t.Errorf("finished launch left in-flight URL %q", app.inflight)
	}
}

func TestSupersededEmbeddedStartRecordsLaunchForWaitingHandoff(t *testing.T) {
	app, _ := appWithFakes(t, &recorder{})
	a := mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
	b := mustTarget(t, "https://youtu.be/dQw4w9WgXcQ")
	app.opt.Stage = func() uintptr { return 9 }
	execGate, releaseExec := launchGate(t)
	attachGate, releaseAttach := launchGate(t)
	executing, attaching := make(chan struct{}, 2), make(chan struct{}, 1)
	app.opt.Player.Exec = func(string, []string) (func() error, error) {
		executing <- struct{}{}
		<-execGate
		return func() error { return nil }, nil
	}
	var attempts, watchCalls int
	app.watch = func() { watchCalls++ }
	app.opt.Player.Attach = func(u string) bool {
		if u != b.URL {
			return false
		}
		attempts++
		if attempts == 1 {
			attaching <- struct{}{}
			<-attachGate
			return false
		}
		return true
	}
	first := startAsync(app, a)
	awaitTestValue(t, executing)
	second := startAsync(app, b)
	awaitTestValue(t, attaching)
	releaseExec()
	if err := awaitTestValue(t, first); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	lastStart, embedded := app.lastStart, app.embedded
	app.mu.Unlock()
	if lastStart.IsZero() || !embedded {
		t.Errorf("superseded launch recorded lastStart=%v, embedded=%v", lastStart, embedded)
	}
	releaseAttach()
	if err := awaitTestValue(t, second); err != nil {
		t.Fatal(err)
	}
	if len(executing) != 0 || attempts != 2 || app.cur != b || watchCalls != 1 {
		t.Fatalf("handoff left %d additional launches, %d attempts, current=%+v, watch calls=%d",
			len(executing), attempts, app.cur, watchCalls)
	}
}

func TestHandoffSoonAbortsWhenLaunchIsInvalidated(t *testing.T) {
	for _, reason := range []string{"generation", "close"} {
		t.Run(reason, func(t *testing.T) {
			app, _ := appWithFakes(t, &recorder{})
			app.lastStart = time.Now()
			entered := make(chan struct{}, 1)
			gate, release := launchGate(t)
			attempts := 0
			app.opt.Player.Attach = func(string) bool {
				attempts++
				if attempts == 1 {
					entered <- struct{}{}
					<-gate
				}
				return attempts > 1
			}
			done := make(chan bool, 1)
			go func() { done <- app.handoffSoon("video", 0) }()
			awaitTestValue(t, entered)
			app.mu.Lock()
			if reason == "close" {
				app.closed = true
			} else {
				app.gen++
			}
			app.mu.Unlock()
			release()
			if awaitTestValue(t, done) || attempts != 1 {
				t.Fatalf("handoff continued after %s, attempts=%d", reason, attempts)
			}
		})
	}
}

func TestHandoffTimeoutFallsBackToPlay(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	app.opt.Stage = func() uintptr { return 9 }
	app.lastStart = time.Now()
	attempts := 0
	app.opt.Player.Attach = func(string) bool { attempts++; return false }
	target := mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
	if err := awaitTestValue(t, startAsync(app, target)); err != nil {
		t.Fatal(err)
	}
	if attempts < 2 || rec.launches() != 1 || !strings.HasSuffix(rec.last(), " -- "+target.URL) {
		t.Fatalf("after %d handoffs, got %d launches, last args %q", attempts, rec.launches(), rec.last())
	}
}

func TestEmbeddedStartOrRepairQuitsWhenWindowClosesDuringExec(t *testing.T) {
	for _, kind := range []string{"start", "repair"} {
		t.Run(kind, func(t *testing.T) {
			app, _ := appWithFakes(t, &recorder{})
			app.opt.Stage = func() uintptr { return 9 }
			app.updatePlayer = func(time.Duration) error { return nil }
			quits := 0
			app.opt.Quit = func() { quits++ }
			entered := make(chan struct{})
			gate, release := launchGate(t)
			app.opt.Player.Exec = func(string, []string) (func() error, error) {
				close(entered)
				<-gate
				return func() error { return nil }, nil
			}
			target := mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
			done := make(chan struct{})
			go func() {
				defer close(done)
				if kind == "start" {
					_ = app.Start(target)
				} else {
					app.repair(target, app.stageArgs(), 0)(mpv.ErrPlayback)
				}
			}()
			awaitTestValue(t, entered)
			closed := make(chan struct{})
			go func() {
				app.mu.Lock()
				app.closed = true
				app.mu.Unlock()
				app.endEmbedded()
				close(closed)
			}()
			awaitTestValue(t, closed)
			release()
			awaitTestValue(t, done)
			if quits != 1 || app.embedded {
				t.Fatalf("late %s left embedded=%v after %d quits", kind, app.embedded, quits)
			}
		})
	}
}

func TestHeadlessRepairOutlivesGraceAndRetriesAtMostOnce(t *testing.T) {
	exitTwo := exec.Command("cmd.exe", "/d", "/c", "exit", "2").Run()
	var exitErr *exec.ExitError
	if !errors.As(exitTwo, &exitErr) || exitErr.ExitCode() != 2 {
		t.Fatalf("need an mpv exit-2 result, got %v", exitTwo)
	}
	for _, tc := range []struct {
		name   string
		update error
		plays  int
	}{
		{"updated", nil, 2},
		{"update failed", errors.New("update failed"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := appWithFakes(t, &recorder{})
			target := mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
			app.pending = target.URL
			app.opt.Stage = func() uintptr { return 9 }
			app.opt.Poll, app.opt.Grace = 10*time.Millisecond, 30*time.Millisecond
			gate, release := launchGate(t)
			readGate, releaseRead := launchGate(t)
			reading := make(chan struct{})
			readStarted := sync.OnceFunc(func() { close(reading) })
			updating := make(chan time.Duration, 2)
			polls := make(chan struct{}, 10)
			app.opt.Read = func() (mpv.State, bool) {
				readStarted()
				<-readGate
				select {
				case polls <- struct{}{}:
				default:
				}
				return mpv.State{}, false
			}
			app.updatePlayer = func(timeout time.Duration) error {
				updating <- timeout
				<-gate
				return tc.update
			}
			launches := make(chan string, 3)
			waits := make(chan struct{}, 3)
			app.opt.Player.Exec = func(_ string, args []string) (func() error, error) {
				launches <- strings.Join(args, " ")
				return func() error { waits <- struct{}{}; return exitTwo }, nil
			}
			done := make(chan error, 1)
			go func() { done <- app.RunHeadless() }()
			if timeout := awaitTestValue(t, updating); timeout != 90*time.Second {
				t.Errorf("update timeout = %v", timeout)
			}
			awaitTestValue(t, reading)
			app.mu.Lock()
			firstStart := app.lastStart
			app.mu.Unlock()
			releaseRead()
			for range 6 {
				select {
				case <-polls:
				case err := <-done:
					t.Fatalf("headless follow ended during update: %v", err)
				case <-time.After(5 * time.Second):
					t.Fatal("headless follow stopped polling during update")
				}
			}
			release()
			if err := awaitTestValue(t, done); err != nil {
				t.Fatal(err)
			}
			if len(launches) != tc.plays || len(waits) != 1 || len(updating) != 0 {
				t.Fatalf("launches=%d, exits observed=%d, additional updates=%d", len(launches), len(waits), len(updating))
			}
			for range tc.plays {
				if args := <-launches; !strings.Contains(args, "--wid=9") || !strings.HasSuffix(args, " -- "+target.URL) {
					t.Errorf("launch lost its URL or stage: %q", args)
				}
			}
			app.mu.Lock()
			lastStart, embedded := app.lastStart, app.embedded
			app.mu.Unlock()
			if !embedded || lastStart.After(firstStart) != (tc.update == nil) {
				t.Errorf("repair recorded lastStart=%v, firstStart=%v, embedded=%v", lastStart, firstStart, embedded)
			}
		})
	}
}

// Closing the window ends an embedded video. The drawing surface is gone, so
// the player must not keep playing with no picture.
func TestWindowCloseEndsEmbeddedPlayback(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	quits := 0
	app.opt.Quit = func() { quits++ }
	app.opt.Stage = func() uintptr { return 9 }

	if err := app.Start(mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")); err != nil {
		t.Fatal(err)
	}
	app.endEmbedded()
	if quits != 1 || app.embedded {
		t.Fatalf("embedded close quit %d times, embedded=%v", quits, app.embedded)
	}
	app.endEmbedded()
	if quits != 1 {
		t.Fatalf("a second close reached the player again: %d", quits)
	}
}

// A standalone player outlives the window, so closing it must leave mpv alone.
func TestWindowCloseLeavesStandalonePlayer(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	quits := 0
	app.opt.Quit = func() { quits++ }

	if err := app.Start(mustTarget(t, "https://www.youtube.com/watch?v=aqz-KE-bpKQ")); err != nil {
		t.Fatal(err)
	}
	app.endEmbedded()
	if quits != 0 {
		t.Fatalf("closing the window quit a standalone player %d times", quits)
	}
}

// A second launch posts its link to the running window so the video lands in
// the embedded stage. Only when no window answers does it start mpv itself.
func TestSecondInstanceForwardsToRunningWindow(t *testing.T) {
	rec := &recorder{}
	opt := fakeOptions(t, rec)
	home := t.TempDir()
	url := "https://www.youtube.com/watch?v=aqz-KE-bpKQ"
	var got string
	var token string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token = r.Header.Get("X-Kirameki-Token")
		var req struct {
			URL string `json:"url"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		got = req.URL
		_, _ = w.Write([]byte(`{"playing":"` + req.URL + `"}`))
	}))
	defer srv.Close()
	if err := writeWindowFile(home, strings.TrimPrefix(srv.URL, "http://"), "tok"); err != nil {
		t.Fatal(err)
	}

	if err := Forward(opt.Player, true, url, home); err != nil {
		t.Fatal(err)
	}
	if got != url || token != "tok" {
		t.Fatalf("the window received %q with token %q", got, token)
	}
	if rec.launches() != 0 {
		t.Fatalf("a second player started although the window answered: %d", rec.launches())
	}
}

// The window record carries the API address and the session token; a refused
// post is an error, not a silent success.
func TestWindowPost(t *testing.T) {
	home := t.TempDir()
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuse {
			http.Error(w, "no", http.StatusBadGateway)
			return
		}
		if r.URL.Path != "/api/play" || r.Method != http.MethodPost {
			http.Error(w, "wrong route", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"playing":"x"}`))
	}))
	defer srv.Close()
	if err := writeWindowFile(home, strings.TrimPrefix(srv.URL, "http://"), "tok"); err != nil {
		t.Fatal(err)
	}
	if err := postToWindow(home, "https://youtu.be/aqz-KE-bpKQ"); err != nil {
		t.Fatal(err)
	}
	refuse = true
	if err := postToWindow(home, "https://youtu.be/aqz-KE-bpKQ"); err == nil {
		t.Fatal("a refused link was reported as delivered")
	}
	if err := postToWindow(t.TempDir(), "https://youtu.be/aqz-KE-bpKQ"); err == nil {
		t.Fatal("a missing window record was reported as delivered")
	}
}

// Without WebView2 there is no setup banner. A first run asks once, installs
// the engines, then plays; a refusal plays nothing and installs nothing.
func TestHeadlessInstallsMissingEnginesAfterConsent(t *testing.T) {
	for _, consent := range []bool{true, false} {
		rec := &recorder{}
		bin := t.TempDir() // no mpv.exe or yt-dlp.exe yet
		installs := 0
		opt := Options{
			Home:    t.TempDir(),
			Engines: engines.New(bin),
			Player: mpv.Player{
				MPV: filepath.Join(bin, "mpv.exe"), YTDLP: filepath.Join(bin, "yt-dlp.exe"),
				Exec: rec.exec, Attach: func(string) bool { return false },
			},
			Search:  func(string) ([]Result, error) { return nil, nil },
			Pending: "https://youtu.be/aqz-KE-bpKQ",
			Open:    func(*App) error { return ErrNoWebView },
			Read:    func() (mpv.State, bool) { return mpv.State{}, false },
			Poll:    time.Millisecond,
			Grace:   time.Millisecond,
			Ask:     func(string) bool { return consent },
			Install: func(context.Context) error {
				installs++
				for _, name := range []string{"mpv.exe", "yt-dlp.exe"} {
					if err := os.WriteFile(filepath.Join(bin, name), []byte("x"), 0o755); err != nil {
						return err
					}
				}
				return nil
			},
		}
		if err := Run(opt); err != nil {
			t.Fatalf("consent=%v: %v", consent, err)
		}
		want := 0
		if consent {
			want = 1
		}
		if installs != want || rec.launches() != want {
			t.Fatalf("consent=%v: %d installs and %d launches, want %d of each", consent, installs, rec.launches(), want)
		}
	}
}

// Discord starting after the video began, or refusing a card, must be retried
// while the card stays the same, with a growing wait between attempts.
func TestDiscordRetriesWithoutCardChange(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	dials := 0
	app.opt.Dial = func(string) (*presence.Client, error) {
		dials++
		return nil, errors.New("Discord is not running")
	}
	st := mpv.State{Path: "https://www.youtube.com/watch?v=aqz-KE-bpKQ", Title: "Big Buck Bunny", Position: 5}
	sink := presenceSink{appID: "1234567890"}

	app.report(&sink, true, st)
	if dials != 1 || sink.wait != 30*time.Second {
		t.Fatalf("first attempt: %d dials, wait %v", dials, sink.wait)
	}
	app.report(&sink, true, st)
	if dials != 1 {
		t.Fatal("dialled again before the wait was over")
	}
	sink.retryAt = time.Now().Add(-time.Second)
	app.report(&sink, true, st)
	if dials != 2 {
		t.Fatalf("the same card was never retried: %d dials", dials)
	}
	if sink.wait != time.Minute {
		t.Fatalf("wait did not double: %v", sink.wait)
	}
	for i := 0; i < 10; i++ {
		sink.retryAt = time.Time{}
		app.report(&sink, true, st)
	}
	if sink.wait != 5*time.Minute {
		t.Fatalf("wait not capped at five minutes: %v", sink.wait)
	}
}

// The page and the presence card share one player read per poll: serving the
// page's state requests reads nothing from mpv.
func TestMonitorReadsOncePerPoll(t *testing.T) {
	rec := &recorder{}
	opt := fakeOptions(t, rec)
	opt.Poll = time.Millisecond
	reads := 0
	opt.Read = func() (mpv.State, bool) {
		reads++
		return mpv.State{Path: "https://www.youtube.com/watch?v=aqz-KE-bpKQ", Title: "Big Buck Bunny"}, true
	}
	app := New(opt)
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	polls := 0
	app.monitor(func(bool) bool {
		polls++
		req, _ := http.NewRequest("GET", srv.URL+"/api/state", nil)
		req.Header.Set("X-Kirameki-Token", app.token)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
		return polls >= 20
	})
	if reads != polls {
		t.Fatalf("%d player reads for %d polls with %d page requests", reads, polls, polls)
	}
}

// TestWebView2ManualOnly records the part that cannot run without a real
// WebView2 session: go-webview2 exposes no NavigationStarting hook, so the
// typed-watch-URL step-back and the visual chrome are checked by hand.
func TestWebView2ManualOnly(t *testing.T) {
	t.Skip("manual check: run the eight steps under \"Manual, one desktop run\" in docs/architecture.md")
}
