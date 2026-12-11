//go:build windows

// Package nativeapp wires the native Direct2D window, themes, YouTube client,
// sign-in session, Omoi history, mpv stage host, and Discord/sidecar presence.
package nativeapp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mariyaholic/kirameki/internal/engines"
	"github.com/mariyaholic/kirameki/internal/host"
	"github.com/mariyaholic/kirameki/internal/mpv"
	"github.com/mariyaholic/kirameki/internal/omoi"
	"github.com/mariyaholic/kirameki/internal/platform"
	"github.com/mariyaholic/kirameki/internal/presence"
	"github.com/mariyaholic/kirameki/internal/ui"
	"github.com/mariyaholic/kirameki/internal/ui/themes"
	"github.com/mariyaholic/kirameki/internal/winsys"
	"github.com/mariyaholic/kirameki/internal/yt"
	"github.com/mariyaholic/kirameki/internal/yt/signin"
)

const windowName = "window.json"

// StageHost abstracts the native child HWND mpv draws into.
type StageHost interface {
	Handle() uintptr
	Place(x, y, width, height float64)
	Destroy()
}

// Options configures a native Kirameki session.
type Options struct {
	Home          string
	Engines       *engines.Engines
	Player        mpv.Player
	Omoi          string
	AppID         string
	Pending       string
	Theme         string
	SaveTheme     func(id string) error
	VolumePct     *int
	SaveVolume    func(pct int) error
	DebugMode     bool
	SaveDebugMode func(on bool) error
	LightMode     bool
	SaveLightMode func(on bool) error
	// StreamReplays fetches a video again for a loop or a seek back instead of
	// keeping it in a disk cache. SaveReplays receives the new keep setting.
	StreamReplays bool
	SaveReplays   func(keep bool) error
	// ShareNoTag leaves the "watching with Kirameki" line off a shared link;
	// ShareFromTime starts it at the current position. SaveShare receives
	// both after either changes.
	ShareNoTag, ShareFromTime bool
	SaveShare                 func(tag, fromTime bool) error
	// ThumbsMax fetches the sharpest YouTube thumbnails; SaveThumbs saves it.
	ThumbsMax  bool
	SaveThumbs func(max bool) error
	// Tune sets properties on the open mpv; nil uses the pipe.
	Tune          func(props [][2]string) error
	Themes        *ui.ThemeManager
	Store         *yt.SessionStore
	YouTube       *yt.Client
	Thumbs        *yt.ThumbCache
	HTTPClient    *http.Client
	NewStage      func(hwnd uintptr) (StageHost, error)
	SignIn        func(ctx context.Context, store *yt.SessionStore, profileDir string) (bool, error)
	SignOut       func(store *yt.SessionStore, profileDir string) error
	ImportProfile func(ctx context.Context, store *yt.SessionStore, profileDir string) (bool, error)
	RotateURL     string
	RotateEvery   time.Duration
	Dial          func(string) (*presence.Client, error)
	Read          func() (mpv.State, bool)
	Quit          func()
	Pause         func(paused bool) error
	Seek          func(posSec float64) error
	Volume        func(pct int) error
	Install       func(context.Context) error
	Ask           func(question string) bool
	Poll          time.Duration
	Heartbeat     time.Duration
	RunWindow     func(*Controller) error
}

type hint struct {
	Title    string
	Channel  string
	ShortURL string
}

// Controller coordinates playback, feeds, presence, and the native UI state.
type Controller struct {
	opt          Options
	token        string
	store        *yt.SessionStore
	yt           *yt.Client
	thumbs       *yt.ThumbCache
	themes       *ui.ThemeManager
	state        *ui.State
	stateMu      sync.Mutex
	win          *ui.Window
	stage        StageHost
	stageErr     error
	ctx          context.Context
	cancel       context.CancelFunc
	updatePlayer func(time.Duration) error

	mu            sync.Mutex
	closed        bool
	gen           uint64
	feedGen       uint64
	repairs       int
	installing    bool
	watching      bool
	pending       string
	lastHand      time.Time
	lastURL       string
	inflight      string
	cur           platform.Target
	hasCur        bool
	st            mpv.State
	playing       bool
	embedded      bool
	lastStart     time.Time
	startKey      string
	startAt       int64
	hints         map[string]hint
	lastQuery     string
	activeVideoID string
	activePings   *yt.PlaybackPings
	watchStartSec float64
	lastWatchPing time.Time
	volumePct     int
	light         bool // light playback for the next launch
	keepReplays   bool // keep the next video in a disk cache for replays
	thumbsMax     bool // fetch the sharpest thumbnails; guarded by thumbMu
	volSaveTimer  *time.Timer
	volSaveDirty  bool

	launchMu   sync.Mutex
	sidecarMu  sync.Mutex
	profileMu  sync.Mutex
	authMu     sync.Mutex
	signingIn  bool
	authCancel context.CancelFunc
	authDone   chan struct{}

	thumbMu       sync.Mutex
	thumbInflight map[string]bool
	thumbFailed   map[string]time.Time
	thumbSem      chan struct{}
}

// New constructs a Controller with default production wiring for omitted hooks.
func New(opt Options) (*Controller, error) {
	if opt.Themes == nil {
		opt.Themes = ui.NewThemeManager(nil)
		themes.RegisterAll(opt.Themes)
	}
	store := opt.Store
	if store == nil {
		var err error
		store, err = yt.NewSessionStore(opt.Home)
		if err != nil {
			return nil, err
		}
	}
	client := opt.YouTube
	if client == nil {
		client = &yt.Client{Store: store, HTTPClient: opt.HTTPClient}
	} else if client.Store == nil {
		client.Store = store
	}
	var thumbs *yt.ThumbCache
	if opt.Thumbs != nil {
		thumbs = opt.Thumbs
	} else if opt.Home != "" {
		thumbs, _ = yt.NewThumbCache(filepath.Join(opt.Home, "thumbnails"), 0, 0)
	}
	if opt.NewStage == nil {
		opt.NewStage = func(hwnd uintptr) (StageHost, error) { return host.New(hwnd) }
	}
	if opt.SignIn == nil {
		opt.SignIn = signin.SignIn
	}
	if opt.SignOut == nil {
		opt.SignOut = signin.SignOut
	}
	if opt.ImportProfile == nil {
		opt.ImportProfile = signin.ImportExistingProfile
	}
	if opt.Dial == nil {
		opt.Dial = presence.Dial
	}
	if opt.Ask == nil {
		opt.Ask = func(q string) bool { return winsys.Ask("Kirameki", q) }
	}
	if opt.Install == nil && opt.Engines != nil {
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
	if opt.Pause == nil {
		opt.Pause = func(paused bool) error {
			c, err := mpv.Dial()
			if err != nil {
				return err
			}
			defer c.Close()
			return c.Set("set_property", "pause", paused)
		}
	}
	if opt.Seek == nil {
		opt.Seek = func(posSec float64) error {
			c, err := mpv.Dial()
			if err != nil {
				return err
			}
			defer c.Close()
			return c.Set("seek", posSec, "absolute")
		}
	}
	if opt.Tune == nil {
		opt.Tune = func(props [][2]string) error {
			c, err := mpv.Dial()
			if err != nil {
				return err
			}
			defer c.Close()
			for _, p := range props {
				if err := c.Set("set_property", p[0], p[1]); err != nil {
					return err
				}
			}
			return nil
		}
	}
	if opt.Volume == nil {
		opt.Volume = func(pct int) error {
			c, err := mpv.Dial()
			if err != nil {
				return err
			}
			defer c.Close()
			return c.Set("set_property", "volume", pct)
		}
	}
	activeTheme := opt.Theme
	if activeTheme == "" {
		activeTheme = "uika-velvet"
	}
	volumePct := 100
	if opt.VolumePct != nil {
		volumePct = min(100, max(0, *opt.VolumePct))
	}
	ctx, cancel := context.WithCancel(context.Background())
	snap := store.Snapshot()
	st := &ui.State{
		View:          ui.ViewBrowse,
		Section:       ui.NavHome,
		SelectedIdx:   -1,
		Query:         &ui.TextInput{},
		SignedIn:      store.HasAuth(),
		AccountName:   snap.AccountName,
		ActiveTheme:   activeTheme,
		DebugMode:     opt.DebugMode,
		LightMode:     opt.LightMode,
		KeepReplays:   !opt.StreamReplays,
		ShareTag:      !opt.ShareNoTag,
		ShareFromTime: opt.ShareFromTime,
		ThumbsMax:     opt.ThumbsMax,
		Playback:      ui.PlaybackState{VolumePct: volumePct, Muted: volumePct == 0},
	}
	c := &Controller{
		opt:           opt,
		token:         winsys.Token(),
		store:         store,
		yt:            client,
		thumbs:        thumbs,
		themes:        opt.Themes,
		state:         st,
		ctx:           ctx,
		cancel:        cancel,
		pending:       opt.Pending,
		updatePlayer:  opt.Player.Update,
		volumePct:     volumePct,
		light:         opt.LightMode,
		keepReplays:   !opt.StreamReplays,
		thumbsMax:     opt.ThumbsMax,
		thumbInflight: make(map[string]bool),
		thumbSem:      make(chan struct{}, 4),
	}
	if opt.Home != "" {
		go clearReplayCache(opt.Home)
	}
	return c, nil
}

// Run starts the loopback forwarding server, background tasks, monitor loop,
// and native window, blocking until exit.
func Run(opt Options) error {
	c, err := New(opt)
	if err != nil {
		return err
	}
	return c.Run()
}

// Run executes the controller lifecycle.
func (c *Controller) Run() error {
	defer c.cancel()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: c.Handler(), ReadHeaderTimeout: 5 * time.Second}
	defer srv.Close()
	go func() { _ = srv.Serve(ln) }()

	var windowPath string
	if c.opt.Home != "" {
		windowPath = filepath.Join(c.opt.Home, windowName)
		_ = writeWindowFile(c.opt.Home, ln.Addr().String(), c.token)
		defer os.Remove(windowPath)
	}

	var w *ui.Window
	if c.opt.RunWindow == nil {
		w = ui.NewWindow(c.state, c.themes, c.callbacks())
		c.mu.Lock()
		c.win = w
		c.mu.Unlock()
	}

	var closed atomic.Bool
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		c.follow(func() bool { return !closed.Load() }, winsys.OtherInstance, 0)
	}()

	go c.backgroundStartup()
	go c.rotateLoop()

	var runErr error
	if c.opt.RunWindow != nil {
		runErr = c.opt.RunWindow(c)
	} else {
		runErr = c.runNativeWindow(w)
	}

	if windowPath != "" {
		_ = os.Remove(windowPath)
	}
	c.Close()
	winsys.ReleaseSingleInstance()
	closed.Store(true)
	<-monitorDone
	return runErr
}

func (c *Controller) window() *ui.Window {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.win
}

func (c *Controller) runNativeWindow(w *ui.Window) error {
	w.Post(func() {
		c.ensureStage(w.HWND())
		if pending := c.takePending(); pending != "" {
			go func() { _, _ = c.HandleLink(pending) }()
		}
	})
	return w.Run()
}

func (c *Controller) callbacks() ui.Callbacks {
	return ui.Callbacks{
		OnPlay: func(card ui.MediaCard) {
			go func() { _ = c.Play(card) }()
		},
		OnStop: func() {
			go c.Stop()
		},
		OnBack: func() {
			go c.Back()
		},
		OnReturnWatch: func() {
			go c.ReturnToWatch()
		},
		OnTogglePause: func() {
			go c.TogglePause()
		},
		OnSeek: func(pct float64) {
			go c.SeekFraction(pct)
		},
		OnVolume: func(pct int) {
			go c.SetVolume(pct)
		},
		OnSearch: func(query string) {
			go func() { _ = c.Search(c.ctx, query) }()
		},
		OnNav: func(section ui.NavSection) {
			go func() { _ = c.Navigate(c.ctx, section) }()
		},
		OnRefresh: func(section ui.NavSection) {
			go func() { _ = c.Refresh(c.ctx, section) }()
		},
		OnSwitchTheme: func(id string) {
			if c.opt.SaveTheme != nil {
				go func() { _ = c.opt.SaveTheme(id) }()
			}
		},
		OnToggleDebug: func(on bool) {
			if c.opt.SaveDebugMode != nil {
				go func() { _ = c.opt.SaveDebugMode(on) }()
			}
		},
		OnToggleLight: func(on bool) {
			go c.SetLight(on)
		},
		OnToggleLoop: func(on bool) {
			go c.tune(mpv.LoopProps(on))
		},
		OnToggleReplays: func(keep bool) {
			go c.SetReplays(keep)
		},
		OnToggleThumbs: func(max bool) {
			// Set before the window asks for thumbnails again.
			c.thumbMu.Lock()
			c.thumbsMax = max
			clear(c.thumbFailed)
			c.thumbMu.Unlock()
			if c.opt.SaveThumbs != nil {
				go func() { _ = c.opt.SaveThumbs(max) }()
			}
		},
		OnShareSettings: func(tag, fromTime bool) {
			if c.opt.SaveShare != nil {
				go func() { _ = c.opt.SaveShare(tag, fromTime) }()
			}
		},
		OnSignIn: func() {
			go c.TriggerSignIn()
		},
		OnSignOut: func() {
			go c.TriggerSignOut()
		},
		OnStageRect: func(r ui.Rect) {
			c.placeStage(r)
		},
		OnThumbsMissing: func(keys []string) {
			for _, key := range keys {
				// A card's thumbnail key is its URL whenever it has one.
				if strings.HasPrefix(key, "https://") || strings.HasPrefix(key, "http://") {
					c.fetchThumb(key, key)
				}
			}
		},
		OnClose: func() {
			c.Close()
		},
	}
}

func (c *Controller) ensureStage(parent uintptr) {
	c.mu.Lock()
	if c.stage != nil || c.stageErr != nil || parent == 0 {
		c.mu.Unlock()
		return
	}
	newStage := c.opt.NewStage
	c.mu.Unlock()
	st, err := newStage(parent)
	c.mu.Lock()
	if err != nil {
		c.stageErr = err
	} else {
		c.stage = st
	}
	c.mu.Unlock()
}

func (c *Controller) placeStage(r ui.Rect) {
	if r.W > 0 && r.H > 0 {
		if w := c.window(); w != nil {
			c.ensureStage(w.HWND())
		}
	}
	c.mu.Lock()
	st := c.stage
	c.mu.Unlock()
	if st != nil {
		st.Place(float64(r.X), float64(r.Y), float64(r.W), float64(r.H))
	}
}

// Close marks the controller closed, invalidates in-flight launches, tears down
// embedded playback, and releases the stage host.
func (c *Controller) Close() {
	c.cancel()
	c.authMu.Lock()
	if c.authCancel != nil {
		c.authCancel()
	}
	c.authMu.Unlock()

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.watching = false
	c.gen++
	flushVol := c.volSaveDirty
	volPct := c.volumePct
	if c.volSaveTimer != nil {
		c.volSaveTimer.Stop()
		c.volSaveTimer = nil
	}
	c.volSaveDirty = false
	c.mu.Unlock()
	if flushVol && c.opt.SaveVolume != nil {
		_ = c.opt.SaveVolume(volPct)
	}

	c.endEmbedded()
	c.flushWatchtime()

	c.mu.Lock()
	st := c.stage
	c.stage = nil
	c.mu.Unlock()
	if st != nil {
		st.Destroy()
	}
}

func (c *Controller) takePending() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pending
	c.pending = ""
	return p
}

func (c *Controller) profileDir() string {
	if c.opt.Home == "" {
		return ""
	}
	return filepath.Join(c.opt.Home, "webview")
}

func (c *Controller) runProfileOp(isSignIn bool, fn func(context.Context)) bool {
	c.authMu.Lock()
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed || (isSignIn && c.signingIn) {
		c.authMu.Unlock()
		return false
	}
	subCtx, cancel := context.WithCancel(c.ctx)
	done := make(chan struct{})
	c.authCancel = cancel
	c.authDone = done
	if isSignIn {
		c.signingIn = true
	}
	c.authMu.Unlock()

	defer func() {
		cancel()
		c.authMu.Lock()
		if c.authDone == done {
			c.authCancel = nil
			c.authDone = nil
		}
		if isSignIn {
			c.signingIn = false
		}
		close(done)
		c.authMu.Unlock()
	}()

	c.profileMu.Lock()
	defer c.profileMu.Unlock()
	if subCtx.Err() == nil {
		fn(subCtx)
	}
	return true
}

func (c *Controller) backgroundStartup() {
	if !c.store.HasAuth() && c.opt.ImportProfile != nil {
		c.runProfileOp(false, func(ctx context.Context) {
			if imported, err := c.opt.ImportProfile(ctx, c.store, c.profileDir()); err == nil && imported {
				snap := c.store.Snapshot()
				c.postState(func(s *ui.State) {
					s.SignedIn = c.store.HasAuth()
					s.AccountName = snap.AccountName
				})
			}
		})
	}
	// Start Omoi's first export now, so History rarely has to wait for it.
	_, _ = omoi.Recent(c.opt.Omoi, 1)
	_ = c.LoadSection(c.ctx, ui.NavHome)
	if c.window() == nil {
		if pending := c.takePending(); pending != "" {
			_, _ = c.HandleLink(pending)
		}
	}
}

func (c *Controller) rotateLoop() {
	every := c.opt.RotateEvery
	if every <= 0 {
		every = 15 * time.Minute
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			if c.store.HasAuth() {
				ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
				_ = c.store.RotateCookies(ctx, c.opt.HTTPClient, c.opt.RotateURL)
				cancel()
			}
		}
	}
}

// TriggerSignIn opens the lazy WebView2 sign-in window and reloads the active section.
func (c *Controller) TriggerSignIn() {
	if c.opt.SignIn == nil {
		return
	}
	var signedIn bool
	c.runProfileOp(true, func(ctx context.Context) {
		ok, err := c.opt.SignIn(ctx, c.store, c.profileDir())
		if err == nil && ok {
			signedIn = true
		}
	})
	if !signedIn {
		return
	}
	snap := c.store.Snapshot()
	c.postState(func(s *ui.State) {
		s.SignedIn = c.store.HasAuth()
		s.AccountName = snap.AccountName
	})
	_ = c.LoadSection(c.ctx, c.currentSection())
}

// TriggerSignOut cancels any in-flight sign-in or profile import, clears the
// persisted session and profile directory, and reloads the active section.
func (c *Controller) TriggerSignOut() {
	c.authMu.Lock()
	cancel := c.authCancel
	done := c.authDone
	c.authMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}

	c.profileMu.Lock()
	if c.opt.SignOut != nil {
		_ = c.opt.SignOut(c.store, c.profileDir())
	} else {
		_ = c.store.SignOut()
	}
	c.profileMu.Unlock()

	c.postState(func(s *ui.State) {
		s.SignedIn = false
		s.AccountName = ""
	})
	_ = c.LoadSection(c.ctx, c.currentSection())
}

func (c *Controller) currentSection() ui.NavSection {
	w := c.window()
	if w == nil {
		c.stateMu.Lock()
		defer c.stateMu.Unlock()
		return c.state.Section
	}
	ch := make(chan ui.NavSection, 1)
	w.Post(func() { ch <- c.state.Section })
	select {
	case sec := <-ch:
		return sec
	case <-c.ctx.Done():
		return ui.NavHome
	}
}

func (c *Controller) isWatching() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.watching
}

func (c *Controller) currentFeedGen(gen uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed && c.feedGen == gen
}

// Navigate switches to Browse while keeping active mpv playback alive and loads section.
func (c *Controller) Navigate(ctx context.Context, section ui.NavSection) error {
	c.postState(func(s *ui.State) {
		if s.View == ui.ViewWatch {
			s.View = ui.ViewBrowse
		}
		s.Fullscreen = false
		s.Transition = nil
	})
	return c.LoadSection(ctx, section)
}

// Back returns from Watch to the previous Browse section while keeping mpv playing.
func (c *Controller) Back() {
	c.postState(func(s *ui.State) {
		s.View = ui.ViewBrowse
		s.Fullscreen = false
		s.Transition = nil
		s.Section = s.ReturnSection
	})
}

// ReturnToWatch switches back to Watch view when playback is active.
func (c *Controller) ReturnToWatch() {
	c.postState(func(s *ui.State) {
		if s.Playback.Active == nil {
			return
		}
		s.View = ui.ViewWatch
		s.Fullscreen = false
		s.Transition = nil
	})
}

// Refresh reloads section the way LoadSection does, except that Omoi is read
// again instead of from its five-minute cache.
func (c *Controller) Refresh(ctx context.Context, section ui.NavSection) error {
	return c.loadSection(ctx, section, true)
}

// LoadSection fetches YouTube feeds and/or Omoi history for section and updates UI state.
func (c *Controller) LoadSection(ctx context.Context, section ui.NavSection) error {
	return c.loadSection(ctx, section, false)
}

func (c *Controller) loadSection(ctx context.Context, section ui.NavSection, fresh bool) error {
	if section == ui.NavSearch {
		c.mu.Lock()
		q := c.lastQuery
		c.mu.Unlock()
		if q != "" {
			return c.Search(ctx, q)
		}
	}
	gen := c.startFeed()
	defer c.endFeed(gen)
	omoiRecent := c.omoiRecent
	if fresh {
		omoiRecent = c.omoiFresh
	}

	var items []yt.VideoItem
	var err error
	switch section {
	case ui.NavHome:
		var feed yt.FeedResult
		feed, err = c.yt.Home(ctx, "")
		if err == nil && len(feed.Items) > 0 {
			items = feed.Items
		} else {
			omoiItems, oerr := omoiRecent(ctx)
			if oerr == nil && len(omoiItems) > 0 {
				items = yt.MergeHistory(nil, omoiItems)
				err = nil
			}
		}
	case ui.NavSubscriptions:
		var feed yt.FeedResult
		feed, err = c.yt.Subscriptions(ctx, "")
		items = feed.Items
	case ui.NavHistory:
		var account []yt.VideoItem
		if c.store.HasAuth() {
			if feed, herr := c.yt.History(ctx, ""); herr == nil {
				account = feed.Items
			} else {
				err = herr
			}
		}
		omoiItems, _ := omoiRecent(ctx)
		items = yt.MergeHistory(account, omoiItems)
		if len(items) > 0 {
			err = nil
		}
	case ui.NavWatchLater:
		var feed yt.FeedResult
		feed, err = c.yt.WatchLater(ctx, "")
		items = feed.Items
	case ui.NavOmoi:
		omoiItems, oerr := omoiRecent(ctx)
		err = oerr
		items = yt.MergeHistory(nil, omoiItems)
	}
	if !c.currentFeedGen(gen) {
		return nil
	}
	cards := make([]ui.MediaCard, 0, len(items))
	for _, it := range items {
		cards = append(cards, mediaCardFromYT(it))
	}
	c.applyFeed(gen, section, cards)
	return err
}

// omoiRecent reads Omoi's history, waiting a few seconds for the first export
// so a list does not load without it and change on the next visit.
func (c *Controller) omoiRecent(ctx context.Context) ([]omoi.Item, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return omoi.RecentWait(ctx, c.opt.Omoi, 48)
}

// omoiFresh reads Omoi's history again for a refresh the reader asked for.
func (c *Controller) omoiFresh(ctx context.Context) ([]omoi.Item, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	items, err := omoi.Fresh(ctx, c.opt.Omoi, 48)
	if items == nil && err != nil {
		// A timed-out or failed export still leaves the cached rows usable.
		return omoi.Recent(c.opt.Omoi, 48)
	}
	return items, nil
}

// startFeed begins a list load: it makes gen the newest load and shows that a
// list is loading.
func (c *Controller) startFeed() uint64 {
	c.mu.Lock()
	c.feedGen++
	gen := c.feedGen
	c.mu.Unlock()
	c.postState(func(s *ui.State) {
		if c.currentFeedGen(gen) {
			s.Loading = true
		}
	})
	return gen
}

// endFeed clears Loading when gen is still the newest load, whether it
// succeeded, failed or found nothing.
func (c *Controller) endFeed(gen uint64) {
	c.postState(func(s *ui.State) {
		if c.currentFeedGen(gen) {
			s.Loading = false
		}
	})
}

// Search runs InnerTube search for query, or plays query directly if it is a supported URL.
func (c *Controller) Search(ctx context.Context, query string) error {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	if _, err := platform.Normalize(q); err == nil {
		_, playErr := c.HandleLink(q)
		return playErr
	}
	c.postState(func(s *ui.State) {
		if s.View == ui.ViewWatch {
			s.View = ui.ViewBrowse
		}
		s.Fullscreen = false
		s.Transition = nil
	})
	c.mu.Lock()
	c.lastQuery = q
	c.mu.Unlock()
	gen := c.startFeed()
	defer c.endFeed(gen)
	feed, err := c.yt.Search(ctx, q, "")
	if err != nil {
		return err
	}
	if !c.currentFeedGen(gen) {
		return nil
	}
	cards := make([]ui.MediaCard, 0, len(feed.Items))
	for _, it := range feed.Items {
		cards = append(cards, mediaCardFromYT(it))
	}
	c.applyFeed(gen, ui.NavSearch, cards)
	return nil
}

// applyFeed shows cards as the feed of section when gen is still the newest
// load. The selection stays on its index when that index is still in range.
func (c *Controller) applyFeed(gen uint64, section ui.NavSection, cards []ui.MediaCard) {
	c.postState(func(s *ui.State) {
		if !c.currentFeedGen(gen) {
			return
		}
		s.Section = section
		if s.View == ui.ViewWatch {
			// Back, Stop and playback end return to the list on screen.
			s.ReturnSection = section
		}
		s.Items = cards
		s.ScrollY = 0
		if len(cards) == 0 {
			s.SelectedIdx = -1
		} else if s.SelectedIdx < 0 || s.SelectedIdx >= len(cards) || section == ui.NavSearch {
			s.SelectedIdx = 0
		}
	})
	c.prefetchThumbs(cards)
}

// Play remembers card metadata and starts playback of card.URL.
func (c *Controller) Play(card ui.MediaCard) error {
	raw := card.URL
	if raw == "" && card.ShortURL != "" {
		raw = card.ShortURL
	}
	if raw == "" && card.ID != "" && (card.Platform == "" || card.Platform == "youtube") {
		raw = "https://www.youtube.com/watch?v=" + card.ID
	}
	t, err := platform.Normalize(raw)
	if err != nil {
		c.clearTransition()
		return err
	}
	c.remember(t.URL, hint{Title: strings.TrimSpace(card.Title), Channel: strings.TrimSpace(card.Channel), ShortURL: strings.TrimSpace(card.ShortURL)})
	return c.startWithCard(t, card)
}

func (c *Controller) clearTransition() {
	c.postState(func(s *ui.State) {
		s.Transition = nil
	})
}

// HandleLink validates raw and starts playback.
func (c *Controller) HandleLink(raw string) (string, error) {
	t, err := platform.Normalize(raw)
	if err != nil {
		return "", err
	}
	return t.URL, c.Start(t)
}

// Start hands target to mpv using the generation guard and handoff wait.
func (c *Controller) Start(t platform.Target) error {
	return c.startWithCard(t, ui.MediaCard{
		ID:       t.ID,
		Platform: t.Name,
		URL:      t.URL,
	})
}

func (c *Controller) startWithCard(t platform.Target, card ui.MediaCard) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		c.clearTransition()
		return errors.New("window closed")
	}
	if t.URL == c.inflight || (t.URL == c.lastURL && time.Since(c.lastHand) < 1500*time.Millisecond) {
		c.mu.Unlock()
		c.clearTransition()
		return nil
	}
	if c.opt.Engines != nil && !c.opt.Engines.Ready() {
		c.pending = t.URL
		c.mu.Unlock()
		c.clearTransition()
		c.ensureEngines()
		return errors.New("the player is not installed yet")
	}
	c.gen++
	gen := c.gen
	c.inflight = t.URL
	c.lastURL, c.lastHand = t.URL, time.Now()
	c.mu.Unlock()

	clearDedup := false
	defer func() {
		c.mu.Lock()
		if c.gen == gen {
			if c.inflight == t.URL {
				c.inflight = ""
			}
			if clearDedup {
				c.lastURL, c.lastHand = "", time.Time{}
			}
		}
		c.mu.Unlock()
	}()

	c.mu.Lock()
	vol := c.volumePct
	c.mu.Unlock()

	c.launchMu.Lock()
	var extra []string
	started := false
	// A new video starts with looping off and the replay cache settled; an
	// open mpv takes these before it loads the video.
	replay := c.replayProps()
	c.postState(func(s *ui.State) { s.Playback.Loop = false })
	c.tune(replay)
	handedOff := c.opt.Player.Handoff(t.URL)
	if !handedOff {
		stage := c.stageArgs()
		if len(stage) == 0 || !c.handoffSoon(t.URL, gen) {
			extra = append(append([]string(nil), stage...), "--volume="+strconv.Itoa(vol))
			if c.lightMode() {
				extra = append(extra, mpv.LightArgs...)
			}
			extra = append(extra, mpv.PropArgs(replay)...)
			_ = c.opt.Player.WriteConfig()
			if !c.currentGeneration(gen) {
				c.launchMu.Unlock()
				clearDedup = true
				c.clearTransition()
				return nil
			}
			if err := c.opt.Player.Play(t.URL, c.repair(t, extra, gen), extra...); err != nil {
				c.launchMu.Unlock()
				clearDedup = true
				c.clearTransition()
				return err
			}
			started = true
			c.mu.Lock()
			c.lastStart = time.Now()
			c.embedded = c.embedded || len(stage) > 0
			c.mu.Unlock()
		} else {
			handedOff = true
		}
	}
	c.launchMu.Unlock()
	if handedOff && c.opt.Volume != nil {
		_ = c.opt.Volume(vol)
	}

	c.flushWatchtime()
	c.mu.Lock()
	if started {
		if c.closed && embeddedArgs(extra) {
			c.embedded = false
			c.mu.Unlock()
			c.opt.Quit()
			return nil
		}
	}
	if c.closed || c.gen != gen {
		c.mu.Unlock()
		return nil
	}
	c.cur, c.hasCur = t, true
	c.watching = true
	c.activeVideoID = ""
	c.activePings = nil
	c.watchStartSec = 0
	c.lastWatchPing = time.Time{}
	c.mu.Unlock()

	if card.URL == "" {
		card.URL = t.URL
	}
	if card.ShortURL == "" && t.Site == "youtube" && t.Kind == "video" {
		card.ShortURL = "https://youtu.be/" + t.ID
	}
	if card.Platform == "" {
		card.Platform = t.Name
	}
	if card.Title == "" {
		card.Title = t.URL
	}
	c.postState(func(s *ui.State) {
		if s.View == ui.ViewBrowse {
			s.ReturnSection = s.Section
		}
		s.View = ui.ViewWatch
		s.Fullscreen = false
		s.Playback.Active = &card
		s.Playback.Playing = true
		s.Playback.PositionSec = 0
		if card.Duration > 0 {
			s.Playback.DurationSec = float64(card.Duration)
		}
		s.UpNext = nil
	})

	if t.Site == "youtube" && t.Kind == "video" {
		go c.loadWatchMetadata(t, gen)
	}
	return nil
}

func (c *Controller) loadWatchMetadata(t platform.Target, gen uint64) {
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	if next, err := c.yt.Next(ctx, t.ID); err == nil && c.currentGeneration(gen) {
		upNext := make([]ui.MediaCard, 0, len(next.Related))
		for _, item := range next.Related {
			upNext = append(upNext, mediaCardFromYT(item))
		}
		if next.Title != "" || next.Channel != "" {
			c.remember(t.URL, hint{Title: next.Title, Channel: next.Channel, ShortURL: "https://youtu.be/" + t.ID})
		}
		c.postState(func(s *ui.State) {
			if !c.currentGeneration(gen) {
				return
			}
			s.UpNext = upNext
			if s.Playback.Active != nil && s.Playback.Active.ID == t.ID {
				if next.Title != "" && (s.Playback.Active.Title == "" || s.Playback.Active.Title == t.URL) {
					s.Playback.Active.Title = next.Title
				}
				if next.Channel != "" && s.Playback.Active.Channel == "" {
					s.Playback.Active.Channel = next.Channel
				}
				if s.Playback.Active.ShortURL == "" {
					s.Playback.Active.ShortURL = "https://youtu.be/" + t.ID
				}
			}
		})
		c.prefetchThumbs(upNext)
	}
	if pings, err := c.yt.PlayerPings(ctx, t.ID); err == nil && c.currentGeneration(gen) {
		_ = c.yt.ReportPlayback(ctx, pings)
		c.mu.Lock()
		if !c.closed && c.gen == gen {
			c.activeVideoID = t.ID
			c.activePings = &pings
			c.watchStartSec = 0
			c.lastWatchPing = time.Now()
		}
		c.mu.Unlock()
	}
}

// Stop quits playback, clears sidecar and watch state, and returns to Browse.
func (c *Controller) Stop() {
	c.flushWatchtime()
	c.mu.Lock()
	c.embedded = false
	c.watching = false
	c.invalidateLaunchLocked()
	c.resetPlaybackLocked()
	c.mu.Unlock()
	c.opt.Quit()
	c.sidecarMu.Lock()
	if c.opt.Home != "" {
		_ = presence.Sidecar(c.opt.Home, nil)
	}
	c.sidecarMu.Unlock()
	c.postState(func(s *ui.State) {
		s.View = ui.ViewBrowse
		s.Fullscreen = false
		s.Transition = nil
		s.Playback.Active = nil
		s.Playback.Playing = false
		s.Playback.PositionSec = 0
		s.Playback.DurationSec = 0
	})
}

// TogglePause toggles pause in mpv and updates UI state.
func (c *Controller) TogglePause() {
	c.mu.Lock()
	paused := c.st.Paused
	c.mu.Unlock()
	next := !paused
	if err := c.opt.Pause(next); err != nil {
		return
	}
	c.mu.Lock()
	c.st.Paused = next
	c.mu.Unlock()
	c.postState(func(s *ui.State) {
		s.Playback.Playing = !next
	})
}

// SeekFraction seeks mpv to pct of current duration.
func (c *Controller) SeekFraction(pct float64) {
	if pct < 0 {
		pct = 0
	} else if pct > 1 {
		pct = 1
	}
	c.mu.Lock()
	dur := c.st.Duration
	c.mu.Unlock()
	if dur <= 0 {
		return
	}
	c.flushWatchtime()
	pos := pct * dur
	if err := c.opt.Seek(pos); err != nil {
		return
	}
	c.mu.Lock()
	c.st.Position = pos
	c.watchStartSec = pos
	c.lastWatchPing = time.Now()
	c.mu.Unlock()
	c.postState(func(s *ui.State) {
		s.Playback.PositionSec = pos
	})
}

// SetLight turns light playback on or off. A video already playing keeps its
// stream; the open mpv takes the new format and buffer from the next video.
func (c *Controller) SetLight(on bool) {
	c.mu.Lock()
	c.light = on
	c.mu.Unlock()
	props := mpv.NormalProps
	if on {
		props = mpv.LightProps
	}
	if c.opt.Tune != nil {
		_ = c.opt.Tune(props)
	}
	if c.opt.SaveLightMode != nil {
		_ = c.opt.SaveLightMode(on)
	}
	c.postState(func(s *ui.State) { s.LightMode = on })
}

// SetReplays chooses between keeping videos in a disk cache for loops and
// seeks back, and fetching them again. It applies from the next video.
func (c *Controller) SetReplays(keep bool) {
	c.mu.Lock()
	c.keepReplays = keep
	c.mu.Unlock()
	if c.opt.SaveReplays != nil {
		_ = c.opt.SaveReplays(keep)
	}
	c.postState(func(s *ui.State) { s.KeepReplays = keep })
}

// replayProps are the replay settings for the next video. Keep a Copy uses
// the disk cache only when the cache folder's drive has room to spare.
func (c *Controller) replayProps() [][2]string {
	c.mu.Lock()
	keep, light := c.keepReplays, c.light
	c.mu.Unlock()
	dir := filepath.Join(c.opt.Home, "cache", "mpv")
	mib := 0
	if keep && c.opt.Home != "" {
		mib = replayCacheMiB(dir)
	}
	return mpv.ReplayProps(dir, mib, light)
}

func (c *Controller) tune(props [][2]string) {
	if c.opt.Tune != nil {
		_ = c.opt.Tune(props)
	}
}

func (c *Controller) lightMode() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.light
}

// SetVolume updates mpv volume percentage and schedules persisted config write.
func (c *Controller) SetVolume(pct int) {
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	c.mu.Lock()
	c.volumePct = pct
	if c.opt.SaveVolume != nil && !c.closed {
		c.volSaveDirty = true
		if c.volSaveTimer != nil {
			c.volSaveTimer.Stop()
		}
		c.volSaveTimer = time.AfterFunc(200*time.Millisecond, func() {
			c.mu.Lock()
			if c.closed || !c.volSaveDirty {
				c.mu.Unlock()
				return
			}
			v := c.volumePct
			c.volSaveDirty = false
			c.mu.Unlock()
			_ = c.opt.SaveVolume(v)
		})
	}
	c.mu.Unlock()
	if c.opt.Volume != nil {
		_ = c.opt.Volume(pct)
	}
	c.postState(func(s *ui.State) {
		s.Playback.VolumePct = pct
		s.Playback.Muted = pct == 0
	})
}

func (c *Controller) ensureEngines() {
	c.mu.Lock()
	if c.installing || c.opt.Install == nil {
		c.mu.Unlock()
		return
	}
	c.installing = true
	c.mu.Unlock()
	go func() {
		err := c.opt.Install(c.ctx)
		c.mu.Lock()
		c.installing = false
		pending := c.pending
		c.pending = ""
		c.mu.Unlock()
		if err == nil && pending != "" {
			_, _ = c.HandleLink(pending)
		}
	}()
}

func (c *Controller) stageArgs() []string {
	c.mu.Lock()
	st := c.stage
	c.mu.Unlock()
	if st == nil {
		return nil
	}
	if hwnd := st.Handle(); hwnd != 0 {
		return []string{
			"--wid=" + strconv.FormatUint(uint64(hwnd), 10),
			"--force-window=no",
			"--osc=no",
		}
	}
	return nil
}

func (c *Controller) currentGeneration(gen uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed && c.gen == gen
}

func (c *Controller) handoffSoon(url string, gen uint64) bool {
	c.mu.Lock()
	wait := !c.closed && c.gen == gen && !c.lastStart.IsZero() && time.Since(c.lastStart) < 5*time.Second
	c.mu.Unlock()
	if !wait {
		return false
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		if !c.currentGeneration(gen) {
			return false
		}
		if c.opt.Player.Handoff(url) {
			return true
		}
	}
	return false
}

func (c *Controller) repair(t platform.Target, extra []string, gen uint64) func(error) {
	return func(err error) {
		if err == nil {
			return
		}
		c.mu.Lock()
		if c.closed || c.gen != gen {
			c.mu.Unlock()
			return
		}
		c.repairs++
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			c.repairs--
			c.mu.Unlock()
		}()
		if c.updatePlayer == nil || c.updatePlayer(90*time.Second) != nil || !c.currentGeneration(gen) {
			return
		}
		if err := c.opt.Player.Play(t.URL, nil, extra...); err != nil {
			return
		}
		c.mu.Lock()
		if !c.closed && c.gen == gen {
			c.lastStart = time.Now()
			c.embedded = c.embedded || embeddedArgs(extra)
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
		if embeddedArgs(extra) {
			c.opt.Quit()
		}
	}
}

// embeddedArgs reports whether mpv arguments place the player in the stage.
// The arguments always carry --volume, so their count says nothing.
func embeddedArgs(extra []string) bool {
	return slices.ContainsFunc(extra, func(a string) bool { return strings.HasPrefix(a, "--wid=") })
}

func (c *Controller) endEmbedded() {
	c.mu.Lock()
	c.invalidateLaunchLocked()
	embedded := c.embedded
	c.embedded = false
	if embedded {
		c.resetPlaybackLocked()
	}
	c.mu.Unlock()
	if embedded {
		c.opt.Quit()
	}
}

func (c *Controller) invalidateLaunchLocked() {
	c.gen++
	c.inflight = ""
	c.lastURL, c.lastHand, c.lastStart = "", time.Time{}, time.Time{}
}

func (c *Controller) resetPlaybackLocked() {
	c.playing, c.st = false, mpv.State{}
	c.cur, c.hasCur = platform.Target{}, false
	c.activeVideoID = ""
	c.activePings = nil
	c.watchStartSec = 0
}

// Handler exposes the loopback /api/play endpoint for second-instance forwarding.
func (c *Controller) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/play", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Kirameki-Token") != c.token {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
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
		c.remember(t.URL, hint{Title: strings.TrimSpace(req.Title), Channel: strings.TrimSpace(req.Channel)})
		if err := c.Start(t); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"playing": t.URL})
	})
	return mux
}

type windowFile struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

func writeWindowFile(home, addr, token string) error {
	data, _ := json.Marshal(windowFile{URL: "http://" + addr + "/api/play", Token: token})
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, windowName), data, 0o600)
}

// Forward hands link to a running Kirameki window, or falls back to mpv.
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
	client := &http.Client{Timeout: 6 * time.Second}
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

type presenceSink struct {
	client   *presence.Client
	appID    string
	lastCard string
	retryAt  time.Time
	wait     time.Duration
}

func (s *presenceSink) failed(now time.Time) {
	if s.client != nil {
		_ = s.client.Close()
		s.client = nil
	}
	s.wait = min(max(2*s.wait, 30*time.Second), 5*time.Minute)
	s.retryAt = now.Add(s.wait)
}

func (c *Controller) reader() (read func() (mpv.State, bool), closeFn func()) {
	if c.opt.Read != nil {
		return c.opt.Read, func() {}
	}
	var conn *mpv.Conn
	read = func() (mpv.State, bool) {
		if conn == nil {
			conn, _ = mpv.Dial()
		}
		if conn == nil {
			return mpv.State{}, false
		}
		st, err := conn.State()
		if err != nil {
			conn.Close()
			conn = nil
			return mpv.State{}, false
		}
		return st, true
	}
	return read, func() {
		if conn != nil {
			conn.Close()
		}
	}
}

func (c *Controller) pollInterval() time.Duration {
	if c.opt.Poll > 0 {
		return c.opt.Poll
	}
	return 2 * time.Second
}

func (c *Controller) follow(keep, gone func() bool, grace time.Duration) {
	poll := c.pollInterval()
	limit := int(grace/poll) + 1
	idle := 0
	c.monitor(func(playing bool) bool {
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

func (c *Controller) monitor(stop func(playing bool) bool) {
	sink := presenceSink{appID: c.opt.AppID}
	defer func() {
		if sink.client != nil {
			_ = sink.client.Close()
		}
	}()
	beat := c.opt.Heartbeat
	if beat <= 0 {
		beat = 5 * time.Second
	}
	read, closeFn := c.reader()
	defer closeFn()
	lastKey := ""
	for {
		c.mu.Lock()
		genBefore := c.gen
		c.mu.Unlock()
		st, ok := read()
		c.mu.Lock()
		stale := c.closed || c.gen != genBefore
		prevPlaying := c.playing
		repairs := c.repairs
		if !stale && ok {
			c.st, c.playing = st, true
		}
		c.mu.Unlock()

		if !stale {
			if prevPlaying && !ok && repairs == 0 {
				c.flushWatchtime()
				c.mu.Lock()
				c.embedded = false
				c.watching = false
				c.invalidateLaunchLocked()
				c.resetPlaybackLocked()
				c.mu.Unlock()
				c.postState(func(s *ui.State) {
					s.View = ui.ViewBrowse
					s.Fullscreen = false
					s.Transition = nil
					s.Playback.Active = nil
					s.Playback.Playing = false
					s.Playback.PositionSec = 0
					s.Playback.DurationSec = 0
				})
			} else if !ok {
				c.mu.Lock()
				c.st, c.playing = mpv.State{}, false
				c.mu.Unlock()
			}

			c.syncPlaybackUI(st, ok, genBefore)
			c.maybeReportWatchtime(st, ok)
		}

		key := ""
		if !stale && ok {
			key = fmt.Sprintf("%s|%s|%v|%d|%d", st.Path, st.Title, st.Paused,
				int(st.Position)/5, time.Now().UnixNano()/int64(beat))
		}
		c.sidecarMu.Lock()
		if !stale && key != lastKey {
			if (!ok || c.currentGeneration(genBefore)) && c.report(&sink, ok, st) == nil {
				lastKey = key
			}
		} else if stale && !c.isWatching() && lastKey != "" {
			if c.report(&sink, false, mpv.State{}) == nil {
				lastKey = ""
			}
		}
		c.sidecarMu.Unlock()
		if stop(ok && !stale) {
			return
		}
		time.Sleep(c.pollInterval())
	}
}

func (c *Controller) syncPlaybackUI(st mpv.State, ok bool, gen uint64) {
	if !ok || !c.currentGeneration(gen) {
		return
	}
	t, has := c.playingTarget(st)
	c.mu.Lock()
	var h hint
	if has {
		h = c.hints[t.URL]
	}
	c.mu.Unlock()
	c.postState(func(s *ui.State) {
		if !c.currentGeneration(gen) {
			return
		}
		s.Playback.Playing = !st.Paused
		if st.Duration > 0 {
			s.Playback.DurationSec = st.Duration
		}
		if !s.Playback.SeekDragging {
			s.Playback.PositionSec = st.Position
		}
		if s.Playback.Active == nil {
			s.Playback.Active = &ui.MediaCard{}
		}
		if has {
			s.Playback.Active.ID = t.ID
			s.Playback.Active.Platform = t.Name
			s.Playback.Active.URL = t.URL
			if h.ShortURL != "" {
				s.Playback.Active.ShortURL = h.ShortURL
			} else if t.Site == "youtube" && t.Kind == "video" {
				s.Playback.Active.ShortURL = "https://youtu.be/" + t.ID
			}
			if h.Channel != "" {
				s.Playback.Active.Channel = h.Channel
			}
		}
		if st.Title != "" && !strings.Contains(st.Path, st.Title) {
			s.Playback.Active.Title = st.Title
		} else if h.Title != "" {
			s.Playback.Active.Title = h.Title
		}
		active := s.Playback.Active
		if st.Width > 0 && st.Height > 0 {
			active.Res = fmt.Sprintf("%dx%d", st.Width, st.Height)
		}
		if st.FPS > 0 {
			active.FPS = formatFPS(st.FPS)
		}
		if vc := compactCodec(st.VideoCodec); vc != "" {
			active.VCodec = vc
		}
		if ac := compactCodec(st.AudioCodec); ac != "" {
			active.ACodec = ac
		}
		if st.Bitrate > 0 {
			active.Bitrate = formatBitrate(st.Bitrate)
		}
		if st.CacheSec > 0 || st.Bitrate > 0 || st.Width > 0 {
			active.Cache = fmt.Sprintf("%.1fs", max(0, st.CacheSec))
		}
		active.Drops = strconv.Itoa(max(0, st.Drops))
		if st.AVSync != 0 || st.Width > 0 || st.FPS > 0 || st.Speed > 0 {
			active.AVSync = fmt.Sprintf("%.1f ms", st.AVSync*1000)
		}
		if st.Hwdec != "" {
			active.Color = st.Hwdec
		}
		if st.Speed > 0 {
			active.Speed = fmt.Sprintf("%.1fx", st.Speed)
		}
	})
}

func formatFPS(fps float64) string {
	rounded := math.Round(fps)
	if math.Abs(fps-rounded) < 0.05 {
		return fmt.Sprintf("%.0f fps", rounded)
	}
	return fmt.Sprintf("%.2f fps", fps)
}

func formatBitrate(bps float64) string {
	if bps >= 1_000_000 {
		return fmt.Sprintf("%.1f Mbps", bps/1_000_000)
	}
	return fmt.Sprintf("%.0f kbps", bps/1_000)
}

func compactCodec(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	switch {
	case strings.Contains(s, "h.264"), strings.Contains(s, "h264"), strings.Contains(s, "avc"):
		return "h264"
	case strings.Contains(s, "hevc"), strings.Contains(s, "h265"), strings.Contains(s, "h.265"):
		return "hevc"
	case strings.Contains(s, "vp9"):
		return "vp9"
	case strings.Contains(s, "av1"), strings.Contains(s, "av01"):
		return "av1"
	case strings.Contains(s, "aac"):
		return "aac"
	case strings.Contains(s, "opus"):
		return "opus"
	case strings.Contains(s, "mp3"):
		return "mp3"
	case strings.Contains(s, "vorbis"):
		return "vorbis"
	case strings.Contains(s, "flac"):
		return "flac"
	default:
		fields := strings.Fields(s)
		return fields[0]
	}
}

func (c *Controller) maybeReportWatchtime(st mpv.State, ok bool) {
	if !ok || st.Paused || st.Duration <= 0 {
		return
	}
	c.mu.Lock()
	pings := c.activePings
	start := c.watchStartSec
	since := time.Since(c.lastWatchPing)
	if pings == nil || pings.WatchtimeURL == "" || st.Position <= start || st.Position > st.Duration || since < 10*time.Second {
		c.mu.Unlock()
		return
	}
	pCopy := *pings
	c.watchStartSec = st.Position
	c.lastWatchPing = time.Now()
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	_ = c.yt.ReportWatchtime(ctx, pCopy, start, st.Position, st.Duration)
}

func (c *Controller) flushWatchtime() {
	c.mu.Lock()
	st := c.st
	pings := c.activePings
	start := c.watchStartSec
	if pings == nil || pings.WatchtimeURL == "" || st.Duration <= 0 || st.Position <= start || st.Position > st.Duration {
		c.mu.Unlock()
		return
	}
	pCopy := *pings
	c.watchStartSec = st.Position
	c.lastWatchPing = time.Now()
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = c.yt.ReportWatchtime(ctx, pCopy, start, st.Position, st.Duration)
}

func (c *Controller) remember(url string, h hint) {
	if h == (hint{}) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hints == nil || len(c.hints) >= 64 {
		c.hints = map[string]hint{}
	}
	c.hints[url] = h
}

func (c *Controller) playingTarget(st mpv.State) (platform.Target, bool) {
	if st.Path != "" {
		t, err := platform.Normalize(strings.TrimPrefix(st.Path, "ytdl://"))
		return t, err == nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur, c.hasCur
}

func (c *Controller) syncNow(st mpv.State, ok bool) (*presence.Activity, error) {
	if !ok {
		c.mu.Lock()
		c.startKey, c.startAt = "", 0
		c.mu.Unlock()
		if c.opt.Home == "" {
			return nil, nil
		}
		return nil, presence.Sidecar(c.opt.Home, nil)
	}
	t, has := c.playingTarget(st)
	act := &presence.Activity{
		Title: st.Title, Paused: st.Paused, Position: st.Position, Duration: st.Duration,
		Platform: "Kirameki",
	}
	c.mu.Lock()
	key := st.Path + "|" + st.Title
	if key != c.startKey {
		c.startKey = key
		c.startAt = time.Now().Unix() - int64(st.Position)
	}
	act.Start = c.startAt
	if has {
		act.Platform, act.ID, act.URL = t.Name, t.ID, t.URL
		h := c.hints[t.URL]
		act.Channel = h.Channel
		if h.Title != "" && (st.Title == "" || strings.Contains(st.Path, st.Title)) {
			act.Title = h.Title
		}
	}
	c.mu.Unlock()
	if c.opt.Home == "" {
		return act, nil
	}
	return act, presence.Sidecar(c.opt.Home, act)
}

func (c *Controller) report(s *presenceSink, ok bool, st mpv.State) error {
	act, err := c.syncNow(st, ok)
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
		s.client, _ = c.opt.Dial(s.appID)
	}
	if s.client == nil || s.client.Set(act) != nil {
		s.failed(now)
		return err
	}
	s.lastCard, s.wait = card, 0
	return err
}

func (c *Controller) postState(fn func(*ui.State)) {
	if fn == nil {
		return
	}
	if w := c.window(); w != nil {
		w.Post(func() {
			fn(c.state)
			w.Invalidate()
		})
		return
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	fn(c.state)
}

// StateSnapshot returns a copy of the UI state for tests running without a Win32 loop.
func (c *Controller) StateSnapshot() ui.State {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	snap := *c.state
	snap.Items = append([]ui.MediaCard(nil), c.state.Items...)
	snap.UpNext = append([]ui.MediaCard(nil), c.state.UpNext...)
	if c.state.Playback.Active != nil {
		cp := *c.state.Playback.Active
		snap.Playback.Active = &cp
	}
	return snap
}

func (c *Controller) prefetchThumbs(cards []ui.MediaCard) {
	for _, card := range cards {
		c.fetchThumb(card.ThumbKey(), card.ThumbURL)
	}
}

// thumbBackoff is how long a failed thumbnail waits before another try.
const thumbBackoff = 30 * time.Second

// fetchThumb downloads one thumbnail, once at a time per key, and hands it to
// the window. The window asks again for thumbnails it draws without, so a
// failure here waits thumbBackoff and is then tried again.
func (c *Controller) fetchThumb(key, imageURL string) {
	if c.thumbs == nil || key == "" || imageURL == "" || c.window() == nil {
		return
	}
	c.thumbMu.Lock()
	if c.thumbInflight == nil {
		c.thumbInflight = make(map[string]bool)
	}
	if c.thumbFailed == nil {
		c.thumbFailed = make(map[string]time.Time)
	}
	if c.thumbInflight[key] || time.Since(c.thumbFailed[key]) < thumbBackoff {
		c.thumbMu.Unlock()
		return
	}
	c.thumbInflight[key] = true
	urls := []string{imageURL}
	if c.thumbsMax {
		urls = yt.BestThumbURLs(imageURL)
	}
	c.thumbMu.Unlock()

	go func() {
		ok := false
		defer func() {
			c.thumbMu.Lock()
			delete(c.thumbInflight, key)
			if ok {
				delete(c.thumbFailed, key)
			} else if c.ctx.Err() == nil {
				c.thumbFailed[key] = time.Now()
			}
			c.thumbMu.Unlock()
		}()
		if c.thumbSem != nil {
			select {
			case c.thumbSem <- struct{}{}:
				defer func() { <-c.thumbSem }()
			case <-c.ctx.Done():
				return
			}
		}
		ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
		defer cancel()
		var data []byte
		for _, u := range urls {
			if d, err := c.thumbs.Fetch(ctx, u); err == nil && len(d) > 0 {
				data = d
				break
			}
		}
		if len(data) == 0 {
			return
		}
		ok = true
		if win := c.window(); win != nil {
			win.SetThumbnail(key, data)
		}
	}()
}

func mediaCardFromYT(v yt.VideoItem) ui.MediaCard {
	thumbURL := v.ThumbURL
	if thumbURL == "" && (v.Platform == "" || v.Platform == "youtube") && v.ID != "" {
		thumbURL = "https://i.ytimg.com/vi/" + v.ID + "/hqdefault.jpg"
	}
	return ui.MediaCard{
		ID:        v.ID,
		Platform:  v.Platform,
		Title:     v.Title,
		Channel:   v.Channel,
		URL:       v.URL,
		ShortURL:  v.ShortURL,
		ThumbURL:  thumbURL,
		Duration:  parseDurationSeconds(v.Duration),
		Spec:      v.ViewCount,
		Origin:    cmp.Or(v.Origin, yt.OriginYouTube),
		Published: v.Published,
		WatchedAt: v.WatchedAt,
	}
}

func parseDurationSeconds(raw string) int {
	if raw == "" {
		return 0
	}
	parts := strings.Split(raw, ":")
	total := 0
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return total
}
