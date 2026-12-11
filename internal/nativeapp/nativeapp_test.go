//go:build windows

package nativeapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mariyaholic/kirameki/internal/engines"
	"github.com/mariyaholic/kirameki/internal/mpv"
	"github.com/mariyaholic/kirameki/internal/omoi"
	"github.com/mariyaholic/kirameki/internal/platform"
	"github.com/mariyaholic/kirameki/internal/presence"
	"github.com/mariyaholic/kirameki/internal/ui"
	"github.com/mariyaholic/kirameki/internal/ui/themes"
	"github.com/mariyaholic/kirameki/internal/yt"
)

type fakeStage struct {
	hwnd uintptr
	mu   sync.Mutex
	rect [4]float64
	dead bool
}

func (f *fakeStage) Handle() uintptr { return f.hwnd }
func (f *fakeStage) Place(x, y, w, h float64) {
	f.mu.Lock()
	f.rect = [4]float64{x, y, w, h}
	f.mu.Unlock()
}
func (f *fakeStage) Destroy() {
	f.mu.Lock()
	f.dead = true
	f.mu.Unlock()
}
func (f *fakeStage) last() ([4]float64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rect, f.dead
}

func makeFakeEngines(t *testing.T) *engines.Engines {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"mpv.exe", "yt-dlp.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fake"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return engines.New(dir)
}

func newTestStore(t *testing.T, dir string) *yt.SessionStore {
	t.Helper()
	store, err := yt.NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestControllerFeedsPlaybackPingsWatchtimeSidecarAndForward(t *testing.T) {
	home := t.TempDir()
	eng := makeFakeEngines(t)
	store := newTestStore(t, home)
	if err := store.Save(yt.Session{
		AccountName: "Uika",
		Cookies:     []yt.Cookie{{Name: "SAPISID", Value: "fixture", Domain: ".youtube.com", Path: "/"}},
	}); err != nil {
		t.Skipf("DPAPI unavailable in this environment: %v", err)
	}

	var homeCalls, historyCalls, nextCalls, playerCalls, playbackCalls, watchtimeCalls, rotateCalls atomic.Int32
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/browse":
			var body struct {
				BrowseID string `json:"browseId"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.BrowseID == "FEhistory" {
				historyCalls.Add(1)
				_, _ = w.Write([]byte(`{
					"header":{"pageHeaderRenderer":{"pageTitle":"History"}},
					"contents":{"richGridRenderer":{"contents":[
						{"richItemRenderer":{"content":{"videoRenderer":{
							"videoId":"dQw4w9WgXcQ",
							"title":{"simpleText":"Account History Video"},
							"ownerText":{"runs":[{"text":"History Channel"}]},
							"watchedAt":1700000100
						}}}}
					]}}
				}`))
				return
			}
			homeCalls.Add(1)
			_, _ = w.Write([]byte(`{
				"header":{"pageHeaderRenderer":{"pageTitle":"Home"}},
				"contents":{"richGridRenderer":{"contents":[
					{"richItemRenderer":{"content":{"videoRenderer":{
						"videoId":"aqz-KE-bpKQ",
						"title":{"simpleText":"Big Buck Bunny"},
						"ownerText":{"runs":[{"text":"Blender"}]},
						"lengthText":{"simpleText":"9:56"}
					}}}}
				]}}
			}`))
		case "/youtubei/v1/next":
			nextCalls.Add(1)
			_, _ = w.Write([]byte(`{"contents":{"twoColumnWatchNextResults":{
				"results":{"results":{"contents":[
					{"videoPrimaryInfoRenderer":{"title":{"simpleText":"Big Buck Bunny"}}},
					{"videoSecondaryInfoRenderer":{"owner":{"videoOwnerRenderer":{"title":{"simpleText":"Blender"}}}}}
				]}},
				"secondaryResults":{"secondaryResults":{"results":[
					{"compactVideoRenderer":{"videoId":"dQw4w9WgXcQ","title":{"simpleText":"Related"}}}
				]}}
			}}}`))
		case "/youtubei/v1/player":
			playerCalls.Add(1)
			_, _ = w.Write([]byte(`{"playbackTracking":{
				"videostatsPlaybackUrl":{"baseUrl":"` + srvURL + `/api/playback"},
				"videostatsWatchtimeUrl":{"baseUrl":"` + srvURL + `/api/watchtime"}
			}}`))
		case "/api/playback":
			playbackCalls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case "/api/watchtime":
			watchtimeCalls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case "/RotateCookies":
			rotateCalls.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "rotated", Domain: ".google.com", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	// Write a tiny fake omoi.exe script? On Windows we cannot run a non-PE script,
	// so verify yt.MergeHistory integration via LoadSection(NavHistory) with account history.
	stage := &fakeStage{hwnd: 0x1234}
	var playArgs []string
	var playMu sync.Mutex
	var quitCalls atomic.Int32
	var paused atomic.Bool
	var pos atomic.Value
	pos.Store(float64(42.0))
	var activeNow atomic.Bool

	var savedTheme atomic.Value
	tm := ui.NewThemeManager(nil)
	themes.RegisterAll(tm)

	player := mpv.Player{
		MPV:   eng.MPV(),
		YTDLP: eng.YTDLP(),
		Exec: func(_ string, args []string) (func() error, error) {
			playMu.Lock()
			playArgs = append([]string(nil), args...)
			playMu.Unlock()
			activeNow.Store(true)
			return func() error { return nil }, nil
		},
		Attach: func(string) bool { return false },
	}

	err := Run(Options{
		Home:        home,
		Engines:     eng,
		Player:      player,
		Store:       store,
		YouTube:     &yt.Client{BaseURL: srv.URL, Store: store, HTTPClient: srv.Client()},
		Thumbs:      &yt.ThumbCache{},
		Themes:      tm,
		Theme:       "ava-aurora",
		RotateURL:   srv.URL + "/RotateCookies",
		RotateEvery: 20 * time.Millisecond,
		SaveTheme: func(id string) error {
			savedTheme.Store(id)
			return nil
		},
		NewStage:  func(uintptr) (StageHost, error) { return stage, nil },
		Poll:      15 * time.Millisecond,
		Heartbeat: 30 * time.Millisecond,
		Read: func() (mpv.State, bool) {
			if !activeNow.Load() {
				return mpv.State{}, false
			}
			return mpv.State{
				Path:     "https://www.youtube.com/watch?v=aqz-KE-bpKQ",
				Title:    "Big Buck Bunny",
				Position: pos.Load().(float64),
				Duration: 596,
				Paused:   paused.Load(),
			}, true
		},
		Quit: func() {
			activeNow.Store(false)
			quitCalls.Add(1)
		},
		Pause: func(p bool) error {
			paused.Store(p)
			return nil
		},
		Seek: func(p float64) error {
			pos.Store(p)
			return nil
		},
		RunWindow: func(c *Controller) error {
			c.ensureStage(1)
			c.placeStage(ui.Rect{X: 16, Y: 64, W: 640, H: 360})

			if err := tm.Switch("ember-hifi", nil); err != nil {
				return err
			}
			_ = c.opt.SaveTheme(tm.ActiveID())

			// Wait for initial Home feed and background cookie rotation.
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				if len(c.StateSnapshot().Items) > 0 && rotateCalls.Load() > 0 {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			if homeCalls.Load() == 0 || len(c.StateSnapshot().Items) != 1 {
				t.Fatalf("home feed not loaded: calls=%d items=%d", homeCalls.Load(), len(c.StateSnapshot().Items))
			}
			if rotateCalls.Load() == 0 {
				t.Fatal("background RotateCookies did not run")
			}

			// Test NavHistory load + yt.MergeHistory path.
			if err := c.LoadSection(t.Context(), ui.NavHistory); err != nil {
				t.Fatalf("LoadSection(NavHistory): %v", err)
			}
			if historyCalls.Load() == 0 || len(c.StateSnapshot().Items) != 1 || c.StateSnapshot().Items[0].ID != "dQw4w9WgXcQ" {
				t.Fatalf("history feed unexpected: %+v", c.StateSnapshot().Items)
			}

			// Exercise second-instance forwarding via window.json.
			if err := Forward(player, true, "https://www.youtube.com/watch?v=aqz-KE-bpKQ", home); err != nil {
				return err
			}

			// Wait for Next, PlayerPings/ReportPlayback, monitor PlaybackState, and now-playing.json.
			deadline = time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				snap := c.StateSnapshot()
				_, statErr := os.Stat(filepath.Join(home, "now-playing.json"))
				if playbackCalls.Load() > 0 && nextCalls.Load() > 0 && len(snap.UpNext) == 1 && statErr == nil && snap.Playback.DurationSec > 0 {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			if playbackCalls.Load() == 0 || playerCalls.Load() == 0 || nextCalls.Load() == 0 {
				t.Fatalf("pings/next missing: player=%d playback=%d next=%d", playerCalls.Load(), playbackCalls.Load(), nextCalls.Load())
			}

			// The writer replaces the file by rename while playback goes on,
			// and Windows refuses reads during the replace: a reader retries,
			// as docs/now-playing.md tells Yozora to.
			var data []byte
			var err error
			for range 50 {
				if data, err = os.ReadFile(filepath.Join(home, "now-playing.json")); err == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err != nil {
				t.Fatalf("now-playing.json missing: %v", err)
			}
			var act presence.Activity
			if err := json.Unmarshal(data, &act); err != nil || act.Schema != presence.Schema || act.ID != "aqz-KE-bpKQ" {
				t.Fatalf("unexpected sidecar: err=%v act=%+v", err, act)
			}

			c.TogglePause()
			c.SeekFraction(0.5)
			c.SetVolume(65)
			snap := c.StateSnapshot()
			if snap.Playback.Playing || snap.Playback.VolumePct != 65 || snap.Playback.PositionSec < 290 {
				t.Fatalf("playback controls failed: %+v", snap.Playback)
			}

			c.Stop()
			if watchtimeCalls.Load() == 0 {
				t.Fatal("ReportWatchtime was not sent on Stop")
			}
			if _, err := os.Stat(filepath.Join(home, "now-playing.json")); !os.IsNotExist(err) {
				t.Fatalf("expected now-playing.json removed after Stop, got %v", err)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	rect, dead := stage.last()
	if !dead || rect != [4]float64{16, 64, 640, 360} {
		t.Fatalf("stage host state: rect=%v dead=%t", rect, dead)
	}
	if savedTheme.Load() != "ember-hifi" {
		t.Fatalf("saved theme = %v", savedTheme.Load())
	}
	playMu.Lock()
	args := playArgs
	playMu.Unlock()
	if len(args) == 0 {
		t.Fatal("mpv Play was not invoked")
	}
	if _, err := os.Stat(filepath.Join(home, windowName)); !os.IsNotExist(err) {
		t.Fatalf("window.json still exists after exit: %v", err)
	}
	if quitCalls.Load() == 0 {
		t.Fatal("Quit was not called")
	}
}

func TestControllerGenerationHandoffAndSignInOut(t *testing.T) {
	home := t.TempDir()
	eng := makeFakeEngines(t)
	store := newTestStore(t, home)

	var playCount, attachCount atomic.Int32
	player := mpv.Player{
		MPV:   eng.MPV(),
		YTDLP: eng.YTDLP(),
		Exec: func(string, []string) (func() error, error) {
			playCount.Add(1)
			return func() error { return nil }, nil
		},
		Attach: func(string) bool {
			return attachCount.Add(1) >= 2
		},
	}

	var signInCalls, signOutCalls atomic.Int32
	c, err := New(Options{
		Home:    home,
		Engines: eng,
		Player:  player,
		Store:   store,
		YouTube: &yt.Client{BaseURL: "http://127.0.0.1:1", Store: store},
		NewStage: func(uintptr) (StageHost, error) {
			return &fakeStage{hwnd: 0x99}, nil
		},
		SignIn: func(_ context.Context, st *yt.SessionStore, _ string) (bool, error) {
			signInCalls.Add(1)
			err := st.Save(yt.Session{
				AccountName: "Ava",
				Cookies:     []yt.Cookie{{Name: "SAPISID", Value: "signed-in", Domain: ".youtube.com", Path: "/"}},
			})
			return err == nil, err
		},
		SignOut: func(st *yt.SessionStore, dir string) error {
			signOutCalls.Add(1)
			return st.SignOut()
		},
		Quit: func() {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.ensureStage(1)

	t1, _ := platform.Normalize("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	t2, _ := platform.Normalize("https://www.youtube.com/watch?v=dQw4w9WgXcQ")

	// First start launches mpv and records lastStart.
	if err := c.Start(t1); err != nil {
		t.Fatal(err)
	}
	// Duplicate immediate click for t1 is coalesced.
	if err := c.Start(t1); err != nil {
		t.Fatal(err)
	}
	// Second distinct video within lastStart window waits for Handoff instead of spawning a second mpv.
	if err := c.Start(t2); err != nil {
		t.Fatal(err)
	}
	if playCount.Load() != 1 || attachCount.Load() < 2 {
		t.Fatalf("expected 1 launch and handoff attach: play=%d attach=%d", playCount.Load(), attachCount.Load())
	}

	c.TriggerSignIn()
	if signInCalls.Load() != 1 || !c.StateSnapshot().SignedIn {
		if !store.HasAuth() {
			t.Log("DPAPI unavailable, skipping signed-in assertion")
		} else {
			t.Fatalf("signInCalls=%d state=%+v", signInCalls.Load(), c.StateSnapshot())
		}
	}
	c.TriggerSignOut()
	if signOutCalls.Load() != 1 || c.StateSnapshot().SignedIn {
		t.Fatalf("signOutCalls=%d state=%+v", signOutCalls.Load(), c.StateSnapshot())
	}

	// Closed controller refuses further launches.
	c.Close()
	if err := c.Start(t1); err == nil {
		t.Fatal("expected closed controller to reject Start")
	}

	// Verify Omoi merge helper directly.
	merged := yt.MergeHistory(nil, []omoi.Item{{Platform: "twitch", ID: "v123", Title: "Stream", Watched: 100}})
	if len(merged) != 1 || merged[0].URL != "https://www.twitch.tv/videos/123" {
		t.Fatalf("unexpected merged history: %+v", merged)
	}
}

func TestControllerNaturalEOFReturnsToBrowseAndFlushesWatchtime(t *testing.T) {
	home := t.TempDir()
	eng := makeFakeEngines(t)
	store := newTestStore(t, home)

	var srvURL string
	var watchtimeCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/browse":
			_, _ = w.Write([]byte(`{"contents":{"richGridRenderer":{"contents":[]}}}`))
		case "/youtubei/v1/next":
			_, _ = w.Write([]byte(`{"contents":{"twoColumnWatchNextResults":{"results":{"results":{"contents":[]}},"secondaryResults":{"secondaryResults":{"results":[]}}}}}`))
		case "/youtubei/v1/player":
			_, _ = w.Write([]byte(`{"playbackTracking":{"videostatsPlaybackUrl":{"baseUrl":"` + srvURL + `/api/playback"},"videostatsWatchtimeUrl":{"baseUrl":"` + srvURL + `/api/watchtime"}}}`))
		case "/api/playback":
			w.WriteHeader(http.StatusNoContent)
		case "/api/watchtime":
			watchtimeCalls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	var mpvActive atomic.Bool
	player := mpv.Player{
		MPV:   eng.MPV(),
		YTDLP: eng.YTDLP(),
		Exec: func(string, []string) (func() error, error) {
			mpvActive.Store(true)
			return func() error { return nil }, nil
		},
		Attach: func(string) bool { return false },
	}

	err := Run(Options{
		Home:    home,
		Engines: eng,
		Player:  player,
		Store:   store,
		YouTube: &yt.Client{BaseURL: srv.URL, Store: store, HTTPClient: srv.Client()},
		Poll:    15 * time.Millisecond,
		Read: func() (mpv.State, bool) {
			if !mpvActive.Load() {
				return mpv.State{}, false
			}
			return mpv.State{
				Path:     "https://www.youtube.com/watch?v=aqz-KE-bpKQ",
				Title:    "Big Buck Bunny",
				Position: 120,
				Duration: 596,
			}, true
		},
		Quit: func() { mpvActive.Store(false) },
		RunWindow: func(c *Controller) error {
			c.ensureStage(1)
			target, _ := platform.Normalize("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
			if err := c.Start(target); err != nil {
				return err
			}
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				c.mu.Lock()
				hasPings := c.activePings != nil
				playing := c.playing
				c.mu.Unlock()
				if hasPings && playing {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			// Simulate natural mpv EOF without calling Stop().
			mpvActive.Store(false)
			deadline = time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				snap := c.StateSnapshot()
				if snap.View == ui.ViewBrowse && snap.Playback.Active == nil && !snap.Playback.Playing && watchtimeCalls.Load() > 0 {
					return nil
				}
				time.Sleep(15 * time.Millisecond)
			}
			t.Fatalf("natural EOF did not return to Browse/flush watchtime: state=%+v watchtime=%d", c.StateSnapshot(), watchtimeCalls.Load())
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestControllerSignOutCancelsInFlightSignIn(t *testing.T) {
	home := t.TempDir()
	eng := makeFakeEngines(t)
	store := newTestStore(t, home)

	started := make(chan struct{})
	canceled := make(chan struct{})
	var eventsMu sync.Mutex
	var events []string

	c, err := New(Options{
		Home:    home,
		Engines: eng,
		Store:   store,
		YouTube: &yt.Client{BaseURL: "http://127.0.0.1:1", Store: store},
		SignIn: func(ctx context.Context, _ *yt.SessionStore, _ string) (bool, error) {
			eventsMu.Lock()
			events = append(events, "signin:start")
			eventsMu.Unlock()
			close(started)
			<-ctx.Done()
			eventsMu.Lock()
			events = append(events, "signin:canceled")
			eventsMu.Unlock()
			close(canceled)
			return false, ctx.Err()
		},
		SignOut: func(st *yt.SessionStore, _ string) error {
			eventsMu.Lock()
			events = append(events, "signout")
			eventsMu.Unlock()
			return st.SignOut()
		},
		Quit: func() {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	go c.TriggerSignIn()
	<-started
	c.TriggerSignOut()
	<-canceled

	eventsMu.Lock()
	defer eventsMu.Unlock()
	if len(events) != 3 || events[0] != "signin:start" || events[1] != "signin:canceled" || events[2] != "signout" {
		t.Fatalf("unexpected serialization order: %v", events)
	}
}

func TestControllerNavInWatchStopsPlaybackAndDiscardsStaleFeed(t *testing.T) {
	home := t.TempDir()
	eng := makeFakeEngines(t)
	store := newTestStore(t, home)

	releaseSlowHistory := make(chan struct{})
	historyInFlight := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/browse":
			var body struct {
				BrowseID string `json:"browseId"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.BrowseID == "FEhistory" {
				close(historyInFlight)
				<-releaseSlowHistory
				_, _ = w.Write([]byte(`{"contents":{"richGridRenderer":{"contents":[{"richItemRenderer":{"content":{"videoRenderer":{"videoId":"stale000001","title":{"simpleText":"Stale History"}}}}}]}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"contents":{"richGridRenderer":{"contents":[{"richItemRenderer":{"content":{"videoRenderer":{"videoId":"fresh000002","title":{"simpleText":"Fresh Subs"}}}}}]}}}`))
		case "/youtubei/v1/search":
			_, _ = w.Write([]byte(`{"contents":{"sectionListRenderer":{"contents":[{"itemSectionRenderer":{"contents":[{"videoRenderer":{"videoId":"search00003","title":{"simpleText":"Search Result"}}}]}}]}}}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	var quitCalls atomic.Int32
	c, err := New(Options{
		Home:    home,
		Engines: eng,
		Player: mpv.Player{
			MPV:    eng.MPV(),
			YTDLP:  eng.YTDLP(),
			Exec:   func(string, []string) (func() error, error) { return func() error { return nil }, nil },
			Attach: func(string) bool { return false },
		},
		Store:   store,
		YouTube: &yt.Client{BaseURL: srv.URL, Store: store, HTTPClient: srv.Client()},
		NewStage: func(uintptr) (StageHost, error) {
			return &fakeStage{hwnd: 0x55}, nil
		},
		Quit: func() { quitCalls.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.ensureStage(1)

	target, _ := platform.Normalize("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	if err := c.Start(target); err != nil {
		t.Fatal(err)
	}
	if c.StateSnapshot().View != ui.ViewWatch {
		t.Fatalf("expected ViewWatch, got %v", c.StateSnapshot().View)
	}

	// Start slow History navigation while in Watch (stops playback), then supersede with fast Subscriptions.
	// Store auth cookie in-memory via Save? Use NavOmoi/NavSubscriptions or set store cookie if DPAPI works;
	// here trigger NavSubscriptions via LoadSection after slow Search/Subscriptions or NavHistory:
	// Note LoadSection(NavHistory) only calls yt.History when store.HasAuth(); let's test Navigate(NavSubscriptions)
	// after starting a slow Search, OR test both Nav and Search during Watch!
	if err := c.Navigate(t.Context(), ui.NavSubscriptions); err != nil {
		t.Fatal(err)
	}
	if quitCalls.Load() != 0 || c.StateSnapshot().View != ui.ViewBrowse || c.StateSnapshot().Playback.Active == nil || len(c.StateSnapshot().Items) != 1 || c.StateSnapshot().Items[0].ID != "fresh000002" {
		t.Fatalf("NavSubscriptions during Watch failed: quit=%d state=%+v", quitCalls.Load(), c.StateSnapshot())
	}

	// Return to Watch and verify non-URL Search switches to Browse while keeping playback alive.
	c.ReturnToWatch()
	if err := c.Search(t.Context(), "ambient synth"); err != nil {
		t.Fatal(err)
	}
	if quitCalls.Load() != 0 || c.StateSnapshot().View != ui.ViewBrowse || c.StateSnapshot().Playback.Active == nil || len(c.StateSnapshot().Items) != 1 || c.StateSnapshot().Items[0].ID != "search00003" {
		t.Fatalf("Search during Watch failed: quit=%d state=%+v", quitCalls.Load(), c.StateSnapshot())
	}

	// Verify feedGen discards stale slow LoadSection results.
	if err := store.Save(yt.Session{Cookies: []yt.Cookie{{Name: "SAPISID", Value: "x", Domain: ".youtube.com", Path: "/"}}}); err == nil {
		slowDone := make(chan error, 1)
		go func() {
			slowDone <- c.LoadSection(t.Context(), ui.NavHistory)
		}()
		<-historyInFlight
		if err := c.LoadSection(t.Context(), ui.NavSubscriptions); err != nil {
			t.Fatal(err)
		}
		close(releaseSlowHistory)
		if err := <-slowDone; err != nil {
			t.Fatal(err)
		}
		snap := c.StateSnapshot()
		if snap.Section != ui.NavSubscriptions || len(snap.Items) != 1 || snap.Items[0].ID != "fresh000002" {
			t.Fatalf("stale feed overwrote newer section: %+v", snap)
		}
	} else {
		close(releaseSlowHistory)
	}
}

func TestControllerRepairAbortsAfterStopAndFailedPlayClearsTransition(t *testing.T) {
	home := t.TempDir()
	eng := makeFakeEngines(t)
	store := newTestStore(t, home)

	var playCalls, quitCalls atomic.Int32
	repairEntered := make(chan struct{})
	repairRelease := make(chan struct{})

	c, err := New(Options{
		Home:    home,
		Engines: eng,
		Player: mpv.Player{
			MPV:   eng.MPV(),
			YTDLP: eng.YTDLP(),
			Exec: func(string, []string) (func() error, error) {
				n := playCalls.Add(1)
				if n == 1 {
					return func() error { return errors.New("initial fail") }, nil
				}
				return func() error { return nil }, nil
			},
			Attach: func(string) bool { return false },
		},
		Store: store,
		NewStage: func(uintptr) (StageHost, error) {
			return &fakeStage{hwnd: 0x77}, nil
		},
		Quit: func() { quitCalls.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.ensureStage(1)
	c.updatePlayer = func(time.Duration) error {
		close(repairEntered)
		<-repairRelease
		return nil
	}

	// Simulate UI setting Transition before Play fails on invalid URL.
	c.postState(func(s *ui.State) {
		s.Transition = &ui.StageTransition{From: ui.Rect{W: 10, H: 10}}
	})
	if err := c.Play(ui.MediaCard{URL: "https://example.invalid/not-supported"}); err == nil {
		t.Fatal("expected unsupported URL to fail")
	}
	if c.StateSnapshot().Transition != nil {
		t.Fatal("failed Play left StageTransition set")
	}

	// Invoke repair directly at gen, Stop during updatePlayer, then let repair finish:
	// repair must NOT set c.embedded=true after Stop invalidated gen.
	target, _ := platform.Normalize("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	c.mu.Lock()
	gen := c.gen
	c.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.repair(target, []string{"--wid=1"}, gen)(errors.New("retry"))
	}()
	<-repairEntered
	c.Stop()
	close(repairRelease)
	<-done

	c.mu.Lock()
	emb := c.embedded
	c.mu.Unlock()
	if emb {
		t.Fatal("repair set embedded=true after Stop invalidated generation")
	}
}

func TestControllerRapidTwoClickSpawnsSinglePlayer(t *testing.T) {
	home := t.TempDir()
	eng := makeFakeEngines(t)
	store := newTestStore(t, home)

	var playCount, attachCount atomic.Int32
	var pipeReady atomic.Bool
	firstEntered := make(chan struct{})

	player := mpv.Player{
		MPV:   eng.MPV(),
		YTDLP: eng.YTDLP(),
		Exec: func(string, []string) (func() error, error) {
			if playCount.Add(1) == 1 {
				close(firstEntered)
				// Simulate mpv startup delay before its IPC pipe becomes ready.
				time.Sleep(120 * time.Millisecond)
				pipeReady.Store(true)
			}
			return func() error { return nil }, nil
		},
		Attach: func(string) bool {
			attachCount.Add(1)
			return pipeReady.Load()
		},
	}

	c, err := New(Options{
		Home:    home,
		Engines: eng,
		Player:  player,
		Store:   store,
		YouTube: &yt.Client{BaseURL: "http://127.0.0.1:1", Store: store},
		NewStage: func(uintptr) (StageHost, error) {
			return &fakeStage{hwnd: 0x88}, nil
		},
		Quit: func() {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.ensureStage(1)

	t1, _ := platform.Normalize("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	t2, _ := platform.Normalize("https://www.youtube.com/watch?v=dQw4w9WgXcQ")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := c.Start(t1); err != nil {
			t.Error(err)
		}
	}()
	<-firstEntered
	time.Sleep(50 * time.Millisecond)
	go func() {
		defer wg.Done()
		if err := c.Start(t2); err != nil {
			t.Error(err)
		}
	}()
	wg.Wait()

	if playCount.Load() != 1 {
		t.Fatalf("expected exactly 1 mpv launch for rapid two-click, got %d", playCount.Load())
	}
	if attachCount.Load() < 1 {
		t.Fatalf("expected second click to hand off via Attach, got %d", attachCount.Load())
	}
}

func TestControllerSeekFlushesAndResetsWatchtime(t *testing.T) {
	home := t.TempDir()
	eng := makeFakeEngines(t)
	store := newTestStore(t, home)

	type seg struct{ st, et string }
	var segMu sync.Mutex
	var segs []seg
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/next":
			_, _ = w.Write([]byte(`{"contents":{"twoColumnWatchNextResults":{}}}`))
		case "/youtubei/v1/player":
			_, _ = w.Write([]byte(`{"playbackTracking":{"videostatsPlaybackUrl":{"baseUrl":"` + srvURL + `/api/playback"},"videostatsWatchtimeUrl":{"baseUrl":"` + srvURL + `/api/watchtime"}}}`))
		case "/api/playback":
			w.WriteHeader(http.StatusNoContent)
		case "/api/watchtime":
			q := r.URL.Query()
			segMu.Lock()
			segs = append(segs, seg{st: q.Get("st"), et: q.Get("et")})
			segMu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	c, err := New(Options{
		Home:    home,
		Engines: eng,
		Player: mpv.Player{
			MPV:    eng.MPV(),
			YTDLP:  eng.YTDLP(),
			Exec:   func(string, []string) (func() error, error) { return func() error { return nil }, nil },
			Attach: func(string) bool { return false },
		},
		Store:   store,
		YouTube: &yt.Client{BaseURL: srv.URL, Store: store, HTTPClient: srv.Client()},
		NewStage: func(uintptr) (StageHost, error) {
			return &fakeStage{hwnd: 0x91}, nil
		},
		Seek: func(float64) error { return nil },
		Quit: func() {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.ensureStage(1)

	target, _ := platform.Normalize("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	if err := c.Start(target); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		ready := c.activePings != nil
		c.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Simulate playback to 40s out of 600s, then seek to 50% (300s).
	c.mu.Lock()
	c.st = mpv.State{Position: 40, Duration: 600}
	c.mu.Unlock()
	c.SeekFraction(0.5)

	c.mu.Lock()
	startAfterSeek := c.watchStartSec
	c.st.Position = 320
	c.mu.Unlock()
	if startAfterSeek != 300 {
		t.Fatalf("watchStartSec after seek = %v, want 300", startAfterSeek)
	}
	c.Stop()

	segMu.Lock()
	defer segMu.Unlock()
	if len(segs) != 2 || segs[0].st != "0" || segs[0].et != "40" || segs[1].st != "300" || segs[1].et != "320" {
		t.Fatalf("watchtime segments = %+v, want [{0 40} {300 320}]", segs)
	}
}

func TestSyncPlaybackUIMapsLiveTelemetry(t *testing.T) {
	c, err := New(Options{
		Home:    t.TempDir(),
		Engines: makeFakeEngines(t),
		Omoi:    filepath.Join(t.TempDir(), "omoi.tsv"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	c.syncPlaybackUI(mpv.State{
		Path:       "https://www.youtube.com/watch?v=f5P2K7q9mLx",
		Title:      "Black Holes",
		Position:   45,
		Duration:   600,
		Paused:     false,
		Width:      1920,
		Height:     1080,
		FPS:        59.97,
		VideoCodec: "H.264 / AVC / MPEG-4 AVC",
		AudioCodec: "Opus",
		Bitrate:    4200000,
		CacheSec:   12.4,
		Drops:      1,
		AVSync:     0.0024,
		Hwdec:      "d3d11va",
		Speed:      1.0,
	}, true, c.gen)

	snap := c.StateSnapshot()
	if snap.Playback.Active == nil {
		t.Fatal("expected Playback.Active to be populated")
	}
	a := snap.Playback.Active
	if a.Res != "1920x1080" || a.FPS != "60 fps" || a.VCodec != "h264" || a.ACodec != "opus" {
		t.Fatalf("unexpected video/audio mapping: %+v", a)
	}
	if a.Bitrate != "4.2 Mbps" || a.Cache != "12.4s" || a.Drops != "1" || a.AVSync != "2.4 ms" || a.Color != "d3d11va" || a.Speed != "1.0x" {
		t.Fatalf("unexpected live telemetry mapping: %+v", a)
	}
	staleGen := c.gen
	c.Stop()
	c.syncPlaybackUI(mpv.State{Title: "Stale", Position: 5, Duration: 10}, true, staleGen)
	if after := c.StateSnapshot(); after.Playback.Active != nil {
		t.Fatalf("stale syncPlaybackUI resurrected Playback.Active after Stop: %+v", after.Playback.Active)
	}
}

func TestNavigateAndBackKeepPlaybackAlive(t *testing.T) {
	var quitCalled atomic.Bool
	c, err := New(Options{
		Home:    t.TempDir(),
		Engines: makeFakeEngines(t),
		Omoi:    filepath.Join(t.TempDir(), "omoi.tsv"),
		Player: mpv.Player{
			MPV: "mpv.exe",
			Attach: func(string) bool {
				return true
			},
		},
		Quit: func() {
			quitCalled.Store(true)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	items := []ui.MediaCard{{ID: "f5P2K7q9mLx", Platform: "youtube", Title: "Search Hit", URL: "https://www.youtube.com/watch?v=f5P2K7q9mLx"}}
	c.postState(func(s *ui.State) {
		s.Section = ui.NavSearch
		s.Items = items
	})
	if err := c.Play(items[0]); err != nil {
		t.Fatal(err)
	}
	snap := c.StateSnapshot()
	if snap.View != ui.ViewWatch || snap.ReturnSection != ui.NavSearch || snap.Playback.Active == nil {
		t.Fatalf("unexpected Watch state after Play from NavSearch: %+v", snap)
	}

	c.Back()
	snap = c.StateSnapshot()
	if quitCalled.Load() {
		t.Fatal("Back() should not quit mpv")
	}
	if snap.View != ui.ViewBrowse || snap.Section != ui.NavSearch || len(snap.Items) != 1 || snap.Playback.Active == nil {
		t.Fatalf("Back() did not preserve NavSearch items and active playback: %+v", snap)
	}

	c.ReturnToWatch()
	snap = c.StateSnapshot()
	if snap.View != ui.ViewWatch || snap.Playback.Active == nil {
		t.Fatalf("ReturnToWatch() failed: %+v", snap)
	}

	_ = c.Navigate(context.Background(), ui.NavOmoi)
	snap = c.StateSnapshot()
	if quitCalled.Load() {
		t.Fatal("Navigate() should keep mpv running in background")
	}
	if snap.View != ui.ViewBrowse || snap.Section != ui.NavOmoi || snap.Playback.Active == nil {
		t.Fatalf("Navigate() did not switch to Browse while keeping playback: %+v", snap)
	}

	c.Stop()
	snap = c.StateSnapshot()
	if !quitCalled.Load() || snap.Playback.Active != nil {
		t.Fatalf("Stop() should quit mpv and clear Playback.Active: quit=%v active=%v", quitCalled.Load(), snap.Playback.Active)
	}
}

func TestVolumeAndDebugModePersistence(t *testing.T) {
	savedVol := 35
	var (
		mu          sync.Mutex
		spawnArgs   []string
		handoffVols []int
		persisted   []int
		debugSaved  []bool
		handoffOK   bool
	)
	c, err := New(Options{
		Home:      t.TempDir(),
		Engines:   makeFakeEngines(t),
		Omoi:      filepath.Join(t.TempDir(), "omoi.tsv"),
		VolumePct: &savedVol,
		DebugMode: true,
		Player: mpv.Player{
			MPV: "mpv.exe",
			Attach: func(string) bool {
				mu.Lock()
				defer mu.Unlock()
				return handoffOK
			},
			Exec: func(_ string, args []string) (func() error, error) {
				mu.Lock()
				spawnArgs = append([]string(nil), args...)
				mu.Unlock()
				return func() error { return nil }, nil
			},
		},
		Volume: func(pct int) error {
			mu.Lock()
			handoffVols = append(handoffVols, pct)
			mu.Unlock()
			return nil
		},
		SaveVolume: func(pct int) error {
			mu.Lock()
			persisted = append(persisted, pct)
			mu.Unlock()
			return nil
		},
		SaveDebugMode: func(on bool) error {
			mu.Lock()
			debugSaved = append(debugSaved, on)
			mu.Unlock()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	snap := c.StateSnapshot()
	if snap.Playback.VolumePct != 35 || snap.Playback.Muted || !snap.DebugMode {
		t.Fatalf("initial volume/debug state mismatch: %+v", snap)
	}
	if err := c.Play(ui.MediaCard{ID: "f5P2K7q9mLx", Platform: "youtube", URL: "https://www.youtube.com/watch?v=f5P2K7q9mLx"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotSpawn := append([]string(nil), spawnArgs...)
	mu.Unlock()
	if !slices.Contains(gotSpawn, "--volume=35") {
		t.Fatalf("spawn args = %v, want --volume=35", gotSpawn)
	}

	c.SetVolume(62)
	mu.Lock()
	handoffOK = true
	mu.Unlock()
	if err := c.Play(ui.MediaCard{ID: "aqz-KE-bpKQ", Platform: "youtube", URL: "https://www.youtube.com/watch?v=aqz-KE-bpKQ"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotVols := append([]int(nil), handoffVols...)
	mu.Unlock()
	if len(gotVols) == 0 || gotVols[len(gotVols)-1] != 62 {
		t.Fatalf("handoff did not re-apply current volume 62: %v", gotVols)
	}

	c.callbacks().OnToggleDebug(false)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(debugSaved)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.Close()
	mu.Lock()
	gotPersisted := append([]int(nil), persisted...)
	gotDebug := append([]bool(nil), debugSaved...)
	mu.Unlock()
	if len(gotPersisted) == 0 || gotPersisted[len(gotPersisted)-1] != 62 {
		t.Fatalf("SaveVolume did not persist 62: %v", gotPersisted)
	}
	if len(gotDebug) != 1 || gotDebug[0] {
		t.Fatalf("SaveDebugMode = %v, want [false]", gotDebug)
	}
}
