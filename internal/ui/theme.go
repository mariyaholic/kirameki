package ui

import (
	"fmt"
	"maps"
	"slices"
)

type Rect struct{ X, Y, W, H float32 }

func (r Rect) Contains(x, y float32) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

type Color struct{ R, G, B, A float32 }

type HitRegion struct {
	ID, Kind string
	Rect     Rect
	ItemIdx  int
	Label    string
}

// Hit kinds are shared by themes and the window's input dispatcher.
const (
	HitCard         = "card"
	HitUpNext       = "up-next"
	HitNav          = "nav"
	HitOmnibox      = "omnibox"
	HitSearchSubmit = "search-submit"
	HitKeys         = "keys"
	HitPause        = "pause"
	HitStop         = "stop"
	HitSeek         = "seek"
	HitVolume       = "volume"
	HitTheme        = "theme"
	HitSignIn       = "sign-in"
	HitSignOut      = "sign-out"
	HitSettings     = "settings"
	HitWinMin       = "win-min"
	HitWinMax       = "win-max"
	HitWinClose     = "win-close"
	HitFullscreen   = "fullscreen"
	HitBack         = "back"
	HitReturnWatch  = "return-watch"
	HitDebug        = "debug"
	// HitRefresh reloads the list on screen.
	HitRefresh = "refresh"
	// HitLight turns light playback on or off.
	HitLight = "light"
	// HitSkip seeks relative to the current position; ItemIdx holds the
	// signed step in seconds.
	HitSkip = "skip"
	// HitShare copies the playing video's link; HitLoop turns looping of
	// the playing video on or off.
	HitShare = "share"
	HitLoop  = "loop"
	// HitReplays, HitShareTag and HitShareTime are the Cache and Sharing
	// settings rows.
	HitReplays   = "replays"
	HitShareTag  = "share-tag"
	HitShareTime = "share-time"
	// HitThumbs switches thumbnails between YouTube's standard size and the
	// sharpest one it has.
	HitThumbs = "thumbs"
)

type LayoutResult struct {
	// StageRect is a square-cornered 16:9 rectangle in physical client pixels.
	// An empty rectangle hides the player. Controls must stay outside it.
	StageRect                       Rect
	CaptionRect                     Rect
	SettingsRect                    Rect
	Hits                            []HitRegion
	SeekBar, VolumeBar, OmniboxRect Rect
	MaxScrollY                      float32
	// ScrollStep is one step of the Browse list (a row, a tile, or a page of
	// wells) and ScrollPage is one screenful. The keyboard scrolls by them.
	ScrollStep, ScrollPage float32
}

// Theme uses physical client pixels for layout and drawing. The dpi argument
// is the scale factor (1 at 96 DPI). Destroy also cleans up a partial Init.
type Theme interface {
	ID() string
	Label() string
	CycleSeconds() float32
	Init(dev *Device) error
	Layout(st *State, w, h, dpi float32) LayoutResult
	Draw(ctx *DrawCtx, st *State, layout LayoutResult, phase float32)
	Destroy()
}

// ThemeManager owns the active theme on the UI thread.
type ThemeManager struct {
	factories map[string]func() Theme
	active    Theme
	activeID  string
	device    *Device
}

func NewThemeManager(factories map[string]func() Theme) *ThemeManager {
	return &ThemeManager{factories: maps.Clone(factories)}
}

func (m *ThemeManager) Switch(id string, dev *Device) error {
	if m.active != nil && m.activeID == id {
		return nil
	}
	factory := m.factories[id]
	if factory == nil {
		return fmt.Errorf("unknown theme %q", id)
	}
	m.Destroy()
	next := factory()
	if next == nil {
		return fmt.Errorf("theme factory %q returned nil", id)
	}
	if next.ID() != id {
		next.Destroy()
		return fmt.Errorf("theme factory %q returned a different ID", id)
	}
	if err := next.Init(dev); err != nil {
		next.Destroy()
		dev.resetThemeResources()
		return fmt.Errorf("initialize theme %q: %w", id, err)
	}
	m.active = next
	m.activeID = id
	m.device = dev
	return nil
}

func (m *ThemeManager) Active() Theme { return m.active }

func (m *ThemeManager) ActiveID() string { return m.activeID }

func (m *ThemeManager) Available() []string { return slices.Sorted(maps.Keys(m.factories)) }

func (m *ThemeManager) Destroy() {
	if m.active != nil {
		m.active.Destroy()
		m.device.resetThemeResources()
		m.active = nil
		m.activeID = ""
		m.device = nil
	}
}
