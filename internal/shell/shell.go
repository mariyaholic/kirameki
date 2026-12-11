//go:build windows

// Package shell is Kirameki's window: a local page served on loopback, shown
// in WebView2, and the watch-page interception that hands videos to mpv before
// YouTube can start a stream in the browser.
package shell

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	webview "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"

	"github.com/mariyaholic/kirameki/internal/engines"
	"github.com/mariyaholic/kirameki/internal/host"
	"github.com/mariyaholic/kirameki/internal/mpv"
	"github.com/mariyaholic/kirameki/internal/omoi"
	"github.com/mariyaholic/kirameki/internal/platform"
	"github.com/mariyaholic/kirameki/internal/presence"
	"github.com/mariyaholic/kirameki/internal/winsys"
)

//go:embed ui.html
var ui []byte

//go:embed watch.js
var watch string

// ErrNoWebView means the page cannot be shown on this machine. Playback does
// not depend on the window, so a link can still be handed to mpv.
var ErrNoWebView = errors.New("the WebView2 runtime is missing; install it from Microsoft")

// Options is everything the app needs from the rest of the program.
type Options struct {
	Home     string
	Engines  *engines.Engines
	Player   mpv.Player
	Omoi     string
	AppID    string // empty means Discord presence is off; the sidecar still runs
	Pending  string // a link to play once the player is installed
	Search   func(string) ([]Result, error)
	OnPlayed func(platform.Target)

	// Open shows the window. Tests replace it to run the rest without one.
	Open func(*App) error
	// Dial opens the Discord connection. Nil uses the real pipe.
	Dial func(string) (*presence.Client, error)
	// Poll is the monitor's interval, two seconds when zero.
	Poll time.Duration
	// Grace is how long the windowless monitor waits on an idle player, twenty
	// seconds when zero.
	Grace time.Duration
	// Heartbeat is the longest gap between two now-playing.json writes while
	// mpv is open, paused or not; five seconds when zero.
	Heartbeat time.Duration
	// Read returns the player's state. Nil reads mpv's control pipe.
	Read func() (mpv.State, bool)
	// Stage returns the child window mpv draws into, or 0 when the run has no
	// window. The window path sets it once the stage exists.
	Stage func() uintptr
	// Quit ends an embedded player. Nil dials mpv and sends quit.
	Quit func()
	// Ask puts a yes/no question to the user when there is no window. Nil
	// shows a message box.
	Ask func(question string) bool
	// Install downloads the missing engines. Nil uses Engines.Install.
	Install func(context.Context) error
}

// hint is what the page already knew about a link it asked to play.
type hint struct{ Title, Channel string }

// Result is one search hit.
type Result struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Channel  string `json:"channel"`
	Duration int    `json:"duration"`
	URL      string `json:"url"`
}

// App is the running shell.
type App struct {
	opt          Options
	token        string
	updatePlayer func(time.Duration) error

	mu        sync.Mutex
	closed    bool
	gen       uint64
	repairs   int
	install   bool
	progress  string
	pending   string
	lastHand  time.Time
	lastURL   string
	inflight  string
	cur       platform.Target
	hasCur    bool
	st        mpv.State
	playing   bool
	embedded  bool
	lastStart time.Time
	startKey  string
	startAt   int64
	monitored bool
	hints     map[string]hint
	watch     func() // asks the page to enter the watch view; nil headless
}

// New builds the app. Missing hooks fall back to the real engines.
func New(opt Options) *App {
	if opt.Search == nil {
		opt.Search = searchYTDLP(opt.Player.YTDLP)
	}
	if opt.Dial == nil {
		opt.Dial = presence.Dial
	}
	if opt.Ask == nil {
		opt.Ask = func(q string) bool { return winsys.Ask("Kirameki", q) }
	}
	if opt.Install == nil {
		opt.Install = opt.Engines.Install
	}
	if opt.Quit == nil {
		opt.Quit = func() {
			if c, err := mpv.Dial(); err == nil {
				_ = c.Set("quit")
				c.Close()
			}
		}
	}
	if opt.Open == nil {
		opt.Open = (*App).runWindow
	}
	return &App{opt: opt, token: winsys.Token(), pending: opt.Pending, updatePlayer: opt.Player.Update}
}

func (a *App) authorize(r *http.Request) bool {
	return r.URL.Query().Get("t") == a.token || r.Header.Get("X-Kirameki-Token") == a.token
}

// Handler is the loopback page and its small API.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", a.page)
	mux.HandleFunc("/api/state", a.guard(a.state))
	mux.HandleFunc("/api/search", a.guard(a.search))
	mux.HandleFunc("/api/play", a.guard(a.play))
	mux.HandleFunc("/api/install", a.guard(a.installEngines))
	mux.HandleFunc("/api/pause", a.guard(a.pause))
	mux.HandleFunc("/api/seek", a.guard(a.seek))
	mux.HandleFunc("/api/stop", a.guard(a.stop))
	return mux
}

func (a *App) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(bytes.ReplaceAll(ui, []byte("{{TOKEN}}"), []byte(a.token)))
}

func (a *App) guard(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.authorize(r) {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost && r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "json only", http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fn(w, r)
	}
}

type stateReply struct {
	Ready      bool        `json:"ready"`
	Installing bool        `json:"installing"`
	Progress   string      `json:"progress"`
	Pending    string      `json:"pending"`
	Now        *mpv.State  `json:"now"`
	Channel    string      `json:"channel"`
	History    []omoi.Item `json:"history"`
	Sites      []string    `json:"sites"`
}

func (a *App) state(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	rep := stateReply{
		Ready: a.opt.Engines.Ready(), Installing: a.install,
		Progress: a.progress, Pending: a.pending, Sites: platform.Sites,
	}
	playing, st := a.playing, a.st
	a.mu.Unlock()
	if playing {
		rep.Now = &st
		if t, ok := a.playingTarget(st); ok {
			a.mu.Lock()
			rep.Channel = a.hints[t.URL].Channel
			a.mu.Unlock()
		}
	}
	if items, err := omoi.Recent(a.opt.Omoi, 24); err == nil {
		rep.History = items
	}
	_ = json.NewEncoder(w).Encode(rep)
}

func (a *App) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		_ = json.NewEncoder(w).Encode([]Result{})
		return
	}
	results, err := a.opt.Search(q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	_ = json.NewEncoder(w).Encode(results)
}

func (a *App) play(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL     string `json:"url"`
		Title   string `json:"title"`
		Channel string `json:"channel"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	t, err := platform.Normalize(req.URL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	a.remember(t.URL, hint{Title: strings.TrimSpace(req.Title), Channel: strings.TrimSpace(req.Channel)})
	a.mu.Lock()
	if a.pending == t.URL {
		a.pending = ""
	}
	a.mu.Unlock()
	if err := a.Start(t); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"playing": t.URL})
}

// HandleLink is the single entry point for a link arriving from the page, the
// paste box, the shelf or the browser binding.
func (a *App) HandleLink(raw string) (string, error) {
	t, err := platform.Normalize(raw)
	if err != nil {
		return "", err
	}
	return t.URL, a.Start(t)
}

// Start hands a validated target to mpv. A click that lands while the same
// video is still launching is dropped, so one click cannot start two players.
func (a *App) Start(t platform.Target) error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return errors.New("window closed")
	}
	if t.URL == a.inflight || (t.URL == a.lastURL && time.Since(a.lastHand) < 1500*time.Millisecond) {
		a.mu.Unlock()
		return nil
	}
	if !a.opt.Engines.Ready() {
		a.pending = t.URL
		a.mu.Unlock()
		return errors.New("the player is not installed yet")
	}
	a.gen++
	gen := a.gen
	a.inflight = t.URL
	a.lastURL, a.lastHand = t.URL, time.Now()
	a.mu.Unlock()

	clearDedup := false
	defer func() {
		a.mu.Lock()
		if a.gen == gen {
			if a.inflight == t.URL {
				a.inflight = ""
			}
			if clearDedup {
				a.lastURL, a.lastHand = "", time.Time{}
			}
		}
		a.mu.Unlock()
	}()

	var extra []string
	started := false
	if !a.opt.Player.Handoff(t.URL) {
		extra = a.stageArgs()
		if len(extra) == 0 || !a.handoffSoon(t.URL, gen) {
			_ = a.opt.Player.WriteConfig()
			if !a.currentGeneration(gen) {
				clearDedup = true
				return nil
			}
			if err := a.opt.Player.Play(t.URL, a.repair(t, extra, gen), extra...); err != nil {
				clearDedup = true
				return err
			}
			started = true
		}
	}
	a.mu.Lock()
	if started {
		a.lastStart = time.Now()
		a.embedded = a.embedded || len(extra) > 0
		if a.closed && len(extra) > 0 {
			a.embedded = false
			a.mu.Unlock()
			a.opt.Quit()
			return nil
		}
	}
	if a.closed || a.gen != gen {
		a.mu.Unlock()
		return nil
	}
	a.cur, a.hasCur = t, true
	watch, embedded := a.watch, a.embedded
	a.mu.Unlock()
	if embedded && watch != nil {
		watch()
	}
	if a.opt.OnPlayed != nil {
		a.opt.OnPlayed(t)
	}
	return nil
}

// stageArgs asks mpv to draw into the Kirameki window when a stage exists.
// --osc=no keeps mpv's controller from covering the page's own controls; the
// keyboard bindings stay, for the video once it has focus.
func (a *App) stageArgs() []string {
	a.mu.Lock()
	stage := a.opt.Stage
	a.mu.Unlock()
	if stage == nil {
		return nil
	}
	if hwnd := stage(); hwnd != 0 {
		return []string{
			"--wid=" + strconv.FormatUint(uint64(hwnd), 10),
			"--force-window=no",
			"--osc=no",
		}
	}
	return nil
}

func (a *App) currentGeneration(gen uint64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.closed && a.gen == gen
}

// handoffSoon waits for the pipe of a launch that is still starting, so a
// second video clicked within a moment replaces the first instead of opening
// another player. It reports whether the waiting handoff succeeded.
func (a *App) handoffSoon(url string, gen uint64) bool {
	a.mu.Lock()
	wait := !a.closed && a.gen == gen && !a.lastStart.IsZero() && time.Since(a.lastStart) < 5*time.Second
	a.mu.Unlock()
	if !wait {
		return false
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		if !a.currentGeneration(gen) {
			return false
		}
		if a.opt.Player.Handoff(url) {
			return true
		}
	}
	return false
}

// repair retries once with a fresh yt-dlp, because YouTube changes are the
// usual cause of a video that will not open.
func (a *App) repair(t platform.Target, extra []string, gen uint64) func(error) {
	return func(err error) {
		if err == nil {
			return
		}
		a.mu.Lock()
		if a.closed || a.gen != gen {
			a.mu.Unlock()
			return
		}
		a.repairs++
		a.mu.Unlock()
		defer func() {
			a.mu.Lock()
			a.repairs--
			a.mu.Unlock()
		}()
		if a.updatePlayer(90*time.Second) != nil || !a.currentGeneration(gen) {
			return
		}
		if err := a.opt.Player.Play(t.URL, nil, extra...); err != nil {
			return
		}
		a.mu.Lock()
		if !a.closed {
			a.lastStart = time.Now()
			a.embedded = a.embedded || len(extra) > 0
			a.mu.Unlock()
			return
		}
		a.mu.Unlock()
		if len(extra) > 0 {
			a.opt.Quit()
		}
	}
}

func (a *App) pause(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On bool `json:"on"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req)
	c, err := mpv.Dial()
	if err != nil {
		http.Error(w, "no player", http.StatusConflict)
		return
	}
	defer c.Close()
	if err := c.Set("set_property", "pause", req.On); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]bool{"on": req.On})
}

func (a *App) seek(w http.ResponseWriter, r *http.Request) {
	var req struct {
		To float64 `json:"to"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil ||
		req.To < 0 || math.IsNaN(req.To) || math.IsInf(req.To, 0) {
		http.Error(w, "bad position", http.StatusBadRequest)
		return
	}
	c, err := mpv.Dial()
	if err != nil {
		http.Error(w, "no player", http.StatusConflict)
		return
	}
	defer c.Close()
	if err := c.Set("seek", req.To, "absolute"); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]float64{"to": req.To})
}

func (a *App) stop(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	a.embedded = false
	a.invalidateLaunchLocked()
	a.resetPlaybackLocked()
	a.mu.Unlock()
	a.opt.Quit()
	_ = presence.Sidecar(a.opt.Home, nil)
	_ = json.NewEncoder(w).Encode(map[string]bool{"stopped": true})
}

func (a *App) installEngines(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if a.install {
		a.mu.Unlock()
		http.Error(w, "already installing", http.StatusConflict)
		return
	}
	a.install = true
	a.mu.Unlock()
	go func() {
		a.opt.Engines.Progress = func(what string, done, total int64) {
			pct := 0
			if total > 0 {
				pct = int(done * 100 / total)
			}
			a.mu.Lock()
			a.progress = fmt.Sprintf("downloading %s, %d%%", what, pct)
			a.mu.Unlock()
		}
		// The request ends as soon as 202 is written, so the download owns its
		// own context rather than the handler's.
		err := a.opt.Install(context.Background())
		a.mu.Lock()
		a.install = false
		if err != nil {
			a.progress = err.Error()
		}
		pending := a.pending
		a.pending = ""
		a.mu.Unlock()
		if err == nil && pending != "" {
			if t, err := platform.Normalize(pending); err == nil {
				_ = a.Start(t)
			}
		}
	}()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]bool{"started": true})
}

// Run plays the pending link with the window when WebView2 is available, and
// without a window when it is not. The window is optional for playback.
// A windowless run with no link reports ErrNoWebView.
func Run(opt Options) error {
	a := New(opt)
	if err := a.opt.Open(a); !errors.Is(err, ErrNoWebView) {
		return err
	}
	return a.RunHeadless()
}

// RunHeadless plays the pending link with no window, then follows the player
// until it stops so the sidecar and the presence card track the whole watch.
func (a *App) RunHeadless() error {
	a.mu.Lock()
	link := a.pending
	a.pending = ""
	a.mu.Unlock()
	if link == "" {
		return ErrNoWebView
	}
	t, err := platform.Normalize(link)
	if err != nil {
		return err
	}
	// With no window there is no setup banner, so the first run asks here.
	if !a.opt.Engines.Ready() {
		if !a.opt.Ask(installQuestion) {
			return nil
		}
		if err := a.opt.Install(context.Background()); err != nil {
			return err
		}
	}
	if err := a.Start(t); err != nil {
		return err
	}
	grace := a.opt.Grace
	if grace <= 0 {
		grace = 20 * time.Second
	}
	a.follow(func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.repairs > 0
	}, func() bool { return false }, grace)
	return nil
}

const installQuestion = "Kirameki plays videos through two free programs, mpv and yt-dlp " +
	"(about 53 MB), downloaded once from their GitHub releases.\n\nDownload them now?"

// Forward is a second launch's path. It hands the link to the running
// Kirameki window first, so the video lands in the embedded stage. When no
// window answers it reuses an open mpv, or starts one with the same format
// ladder when none is open.
func Forward(p mpv.Player, ready bool, link, home string) error {
	if home != "" && postToWindow(home, link) == nil {
		return nil
	}
	if p.Handoff(link) {
		return nil
	}
	if !ready {
		return errors.New("Kirameki is still setting up its player. Finish the setup in the Kirameki window, then open the link again.")
	}
	_ = p.WriteConfig()
	return p.Play(link, nil)
}

// windowFile is how a second launch finds the running window's loopback API.
type windowFile struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

const windowName = "window.json"

// writeWindowFile records the running window for the next launch. It is
// removed when the window closes.
func writeWindowFile(home, addr, token string) error {
	data, _ := json.Marshal(windowFile{URL: "http://" + addr + "/api/play", Token: token})
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, windowName), data, 0o600)
}

// postToWindow hands a link to the running window, or reports why it cannot.
func postToWindow(home, link string) error {
	data, err := os.ReadFile(filepath.Join(home, windowName))
	if err != nil {
		return err
	}
	var wf windowFile
	if err := json.Unmarshal(data, &wf); err != nil || wf.URL == "" {
		return errors.New("the window record is unreadable")
	}
	body, _ := json.Marshal(map[string]string{"url": link})
	req, err := http.NewRequest(http.MethodPost, wf.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Kirameki-Token", wf.Token)
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the window refused the link: %s", resp.Status)
	}
	return nil
}

// endEmbedded ends the video that draws into this window. It runs when the
// page leaves or the window closes; standalone players are left alone.
func (a *App) endEmbedded() {
	a.mu.Lock()
	a.invalidateLaunchLocked()
	embedded := a.embedded
	a.embedded = false
	if embedded {
		a.resetPlaybackLocked()
	}
	a.mu.Unlock()
	if embedded {
		a.opt.Quit()
	}
}

func (a *App) invalidateLaunchLocked() {
	a.gen++
	a.inflight = ""
	a.lastURL, a.lastHand, a.lastStart = "", time.Time{}, time.Time{}
}

func (a *App) resetPlaybackLocked() {
	a.playing, a.st = false, mpv.State{}
	a.cur, a.hasCur = platform.Target{}, false
}

// follow runs the monitor until it should end. keep holds it open whatever the
// player does (the window is showing); gone ends it because another Kirameki
// has taken over; grace is how long an idle player is waited for, so a player
// that is still starting is not mistaken for one that has stopped.
func (a *App) follow(keep, gone func() bool, grace time.Duration) {
	poll := a.poll()
	limit := int(grace/poll) + 1
	idle := 0
	a.monitor(func(playing bool) bool {
		if keep() {
			idle = 0
			return false
		}
		if gone() {
			return true
		}
		if playing {
			idle = 0
			return false
		}
		idle++
		return idle >= limit
	})
}

func (a *App) poll() time.Duration {
	if a.opt.Poll > 0 {
		return a.opt.Poll
	}
	return 2 * time.Second
}

// runWindow serves the page, opens the window, and blocks until it closes.
// mpv draws into a child window of this window when a video plays; closing the
// window ends that video. A standalone player (windowless run, or a second
// launch when no window answered) still outlives the window, and the monitor
// keeps following it until it stops. The single-instance slot is released at
// that point, so a new launch opens a new window and this process steps aside.
func (a *App) runWindow() error {
	// The webview, the stage and the message loop must share one thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if _, err := webviewloader.GetInstalledVersion(); err != nil {
		return ErrNoWebView
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second}
	defer srv.Close()

	w := webview.NewWithOptions(webview.WebViewOptions{
		DataPath: filepath.Join(a.opt.Home, "webview"),
		WindowOptions: webview.WindowOptions{
			Title: "Kirameki", Width: 1120, Height: 780, Center: true,
		},
	})
	if w == nil {
		return ErrNoWebView
	}
	var stage *host.Window
	if s, err := host.New(uintptr(w.Window())); err == nil {
		stage = s
		a.mu.Lock()
		a.opt.Stage = stage.Handle
		a.watch = func() {
			w.Dispatch(func() { w.Eval("window.kiramekiWatch && window.kiramekiWatch()") })
		}
		a.mu.Unlock()
		_ = w.Bind("kiramekiStage", stage.Place)
		_ = w.Bind("kiramekiLeave", a.endEmbedded)
	}
	_ = w.Bind("kirameki", a.HandleLink)
	appURL := "http://" + ln.Addr().String() + "/"
	w.Init(strings.Replace(watch, "{{HOME}}", appURL, 1))

	go srv.Serve(ln)
	windowPath := filepath.Join(a.opt.Home, windowName)
	_ = writeWindowFile(a.opt.Home, ln.Addr().String(), a.token)
	w.Navigate(appURL)

	var closed atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.follow(func() bool { return !closed.Load() }, winsys.OtherInstance, 0)
	}()
	w.Run()
	_ = os.Remove(windowPath)
	a.mu.Lock()
	a.closed = true
	a.gen++
	a.mu.Unlock()
	a.endEmbedded()
	if stage != nil {
		stage.Destroy()
	}
	w.Destroy()
	winsys.ReleaseSingleInstance()
	closed.Store(true)
	<-done
	return nil
}

// presenceSink keeps the Discord connection and the last card across polls, so
// one connection serves the whole session.
type presenceSink struct {
	client   *presence.Client
	appID    string
	lastCard string // the card Discord last accepted
	retryAt  time.Time
	wait     time.Duration
}

// failed closes a broken connection and waits before the next attempt, 30 s
// at first and doubling to at most five minutes.
func (s *presenceSink) failed(now time.Time) {
	if s.client != nil {
		_ = s.client.Close()
		s.client = nil
	}
	s.wait = min(max(2*s.wait, 30*time.Second), 5*time.Minute)
	s.retryAt = now.Add(s.wait)
}

// reader returns the function the monitor polls. The real one keeps a single
// mpv connection open across polls and redials when mpv restarts.
func (a *App) reader() (read func() (mpv.State, bool), closeFn func()) {
	if a.opt.Read != nil {
		return a.opt.Read, func() {}
	}
	var c *mpv.Conn
	read = func() (mpv.State, bool) {
		if c == nil {
			c, _ = mpv.Dial()
		}
		if c == nil {
			return mpv.State{}, false
		}
		st, err := c.State()
		if err != nil {
			c.Close()
			c = nil
			return mpv.State{}, false
		}
		return st, true
	}
	return read, func() {
		if c != nil {
			c.Close()
		}
	}
}

// monitor reads the player once per poll, so the UI and the presence card share
// one read. now-playing.json is rewritten when the video, its pause state or
// its five-second position block changes, and at least once per heartbeat; a
// failed write is retried on the next poll. stop is asked after every poll and
// ends the loop when it returns true.
func (a *App) monitor(stop func(playing bool) bool) {
	a.mu.Lock()
	a.monitored = true
	a.mu.Unlock()
	sink := presenceSink{appID: a.opt.AppID}
	beat := a.opt.Heartbeat
	if beat <= 0 {
		beat = 5 * time.Second
	}
	read, closeFn := a.reader()
	defer closeFn()
	lastKey := ""
	for {
		st, ok := read()
		a.mu.Lock()
		a.st, a.playing = st, ok
		a.mu.Unlock()

		key := ""
		if ok {
			key = fmt.Sprintf("%s|%s|%v|%d|%d", st.Path, st.Title, st.Paused,
				int(st.Position)/5, time.Now().UnixNano()/int64(beat))
		}
		if key != lastKey && a.report(&sink, ok, st) == nil {
			lastKey = key
		}
		if stop(ok) {
			return
		}
		time.Sleep(a.poll())
	}
}

// remember keeps what the page knew about a link (its title and channel) for
// while that link plays. The table is small and is cleared when it grows.
func (a *App) remember(url string, h hint) {
	if h == (hint{}) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.hints == nil || len(a.hints) >= 64 {
		a.hints = map[string]hint{}
	}
	a.hints[url] = h
}

// playing names what mpv is playing. mpv's own path wins, because a playlist
// advance or another launch changes the video without passing through Start.
// The last link handed over is used only while mpv has not reported a path.
func (a *App) playingTarget(st mpv.State) (platform.Target, bool) {
	if st.Path != "" {
		t, err := platform.Normalize(strings.TrimPrefix(st.Path, "ytdl://"))
		return t, err == nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cur, a.hasCur
}

// syncNow writes the sidecar for the current player state and returns the card,
// or nil when nothing is playing. The start time stays fixed for one video, so
// seeking does not move the elapsed clock.
func (a *App) syncNow(st mpv.State, ok bool) (*presence.Activity, error) {
	if !ok {
		a.mu.Lock()
		a.startKey, a.startAt = "", 0
		a.mu.Unlock()
		return nil, presence.Sidecar(a.opt.Home, nil)
	}
	t, has := a.playingTarget(st)
	act := &presence.Activity{
		Title: st.Title, Paused: st.Paused, Position: st.Position, Duration: st.Duration,
		Platform: "Kirameki",
	}
	a.mu.Lock()
	key := st.Path + "|" + st.Title
	if key != a.startKey {
		a.startKey = key
		a.startAt = time.Now().Unix() - int64(st.Position)
	}
	act.Start = a.startAt
	if has {
		act.Platform, act.ID, act.URL = t.Name, t.ID, t.URL
		h := a.hints[t.URL]
		act.Channel = h.Channel
		// Until mpv has the real title it reports the address itself.
		if h.Title != "" && (st.Title == "" || strings.Contains(st.Path, st.Title)) {
			act.Title = h.Title
		}
	}
	a.mu.Unlock()
	return act, presence.Sidecar(a.opt.Home, act)
}

// report writes the sidecar on every state change and, only when an
// application id is configured, publishes the same card to Discord. An
// unconfigured install never reaches the connection code. A card counts as
// shown only once Discord accepts it, so Discord starting late, or refusing a
// card, is retried on a later poll even while the card stays the same. The
// returned error is the sidecar write, so the monitor can retry it.
func (a *App) report(s *presenceSink, ok bool, st mpv.State) error {
	act, err := a.syncNow(st, ok)
	if s.appID == "" {
		return err
	}
	if act == nil {
		if s.client != nil {
			_ = s.client.Set(nil)
		}
		s.lastCard = ""
		return err
	}
	card := fmt.Sprintf("%s|%s|%v|%s", act.Platform, act.Title, act.Paused, act.Channel)
	now := time.Now()
	if (card == s.lastCard && s.client != nil) || now.Before(s.retryAt) {
		return err
	}
	if s.client == nil {
		s.client, _ = a.opt.Dial(s.appID)
	}
	if s.client == nil || s.client.Set(act) != nil {
		s.failed(now)
		return err
	}
	s.lastCard, s.wait = card, 0
	return err
}

// searchYTDLP asks yt-dlp for the first twelve matches of q.
func searchYTDLP(exe string) func(string) ([]Result, error) {
	return func(q string) ([]Result, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "--no-warnings", "--flat-playlist", "--print",
			"%(id)s\t%(title)s\t%(channel)s\t%(duration)s", "ytsearch12:"+q)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		out, err := cmd.Output()
		if ctx.Err() != nil {
			return nil, errors.New("search timed out")
		}
		if err != nil {
			return nil, err
		}
		var results []Result
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			f := strings.Split(line, "\t")
			if len(f) < 2 || f[0] == "" || f[0] == "NA" || f[1] == "" {
				continue
			}
			r := Result{ID: f[0], Title: f[1], URL: "https://www.youtube.com/watch?v=" + f[0]}
			if len(f) > 2 && f[2] != "NA" {
				r.Channel = f[2]
			}
			if len(f) > 3 {
				_, _ = fmt.Sscanf(f[3], "%d", &r.Duration)
			}
			results = append(results, r)
		}
		return results, nil
	}
}
