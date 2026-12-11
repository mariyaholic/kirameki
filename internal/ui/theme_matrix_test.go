package ui_test

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mariyaholic/kirameki/internal/ui"
	"github.com/mariyaholic/kirameki/internal/ui/themes"
)

// The theme matrix runs every native theme through the states the window can
// reach, at the sizes the window can take, using the window's frame layout.
// This file checks layout and the recorded draw stream on any platform;
// theme_render_windows_test.go renders the same matrix through Direct2D.

type matrixSize struct {
	w, h, dpi float32
	// stress sizes are smaller than any usable window: they must not panic or
	// produce invalid geometry, but they may hide the stage.
	stress bool
}

func (s matrixSize) String() string { return fmt.Sprintf("%.0fx%.0f@%.2gx", s.w, s.h, s.dpi) }

var matrixSizes = []matrixSize{
	{w: 740, h: 500, dpi: 1},
	{w: 1120, h: 780, dpi: 1},
	{w: 1680, h: 1170, dpi: 1.5},
	{w: 1920, h: 1080, dpi: 1},
	{w: 2240, h: 1560, dpi: 2},
	{w: 3840, h: 2160, dpi: 1.5},
	{w: 360, h: 240, dpi: 1, stress: true},
	{w: 1, h: 1, dpi: 1, stress: true},
}

var matrixClock = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func matrixCards(n int) []ui.MediaCard {
	base := []ui.MediaCard{
		{ID: "f5P2K7q9mLx", Platform: "youtube", Title: "Why Black Holes Warp Time", Channel: "Veritasium", Duration: 1347, ShortURL: "youtu.be/f5P2K7q9mLx", Origin: "YouTube", Published: "3 days ago", Spec: "1.2M views", Res: "1920x1080", FPS: "60 fps", VCodec: "h264"},
		{ID: "aqz-KE-bpKQ", Platform: "youtube", Title: "Big Buck Bunny", Channel: "Blender Foundation", Duration: 596, ShortURL: "youtu.be/aqz-KE-bpKQ", Origin: "YouTube + Omoi", Published: "15 years ago", Res: "3840x2160", FPS: "60 fps", VCodec: "h264"},
		{ID: "uika-ym2608", Platform: "soundcloud", Title: "Korobeiniki (YM2608)", Channel: "Uika", Duration: 197, ShortURL: "soundcloud.com/uika/uika-ym2608", Origin: "Omoi", WatchedAt: 1793689984, ACodec: "aac"},
		{ID: "optics-30fps", Platform: "youtube", Title: "Phase-Contrast Microscopy", Channel: "Applied Science", Duration: 1138, Origin: "YouTube", Published: "2 weeks ago", Res: "1920x1080", FPS: "30 fps", VCodec: "h264"},
		{ID: "odakyu-night", Platform: "youtube", Title: "Midnight Cab Ride on the Odakyu Line", Channel: "Rail Archive", Duration: 2462, Origin: "YouTube", Published: "Streamed 1 month ago", Res: "1920x1080", FPS: "60 fps", VCodec: "h264"},
		{ID: "lagrange-l2", Platform: "twitch", Title: "Lagrange Point Station", Channel: "Orbital Notes", Duration: 781, Origin: "Omoi", WatchedAt: 1793000000, Res: "1920x1080", FPS: "30 fps", VCodec: "vp9"},
	}
	out := make([]ui.MediaCard, n)
	for i := range out {
		out[i] = base[i%len(base)]
		if i >= len(base) {
			out[i].ID = fmt.Sprintf("%s-%d", out[i].ID, i)
		}
	}
	return out
}

func longCard() ui.MediaCard {
	return ui.MediaCard{
		ID: "long", Platform: "youtube",
		Title:   strings.Repeat("An extremely long upload title that keeps going ", 8) + "東方紅魔郷 ～ the Embodiment of Scarlet Devil 🎹",
		Channel: strings.Repeat("Channel With A Very Long Name ", 5), ShortURL: "youtu.be/" + strings.Repeat("x", 120),
		Duration: 359999, Res: "7680x4320", FPS: "120 fps", VCodec: "av01.0.16M.10", ACodec: "opus", Spec: strings.Repeat("spec ", 40),
	}
}

type matrixScenario struct {
	name  string
	build func() *ui.State
}

func playing(card ui.MediaCard, on bool) ui.PlaybackState {
	return ui.PlaybackState{Active: &card, Playing: on, PositionSec: 192.4, DurationSec: float64(card.Duration), VolumePct: 72}
}

func query(s string) *ui.TextInput {
	in := &ui.TextInput{}
	in.Insert(s)
	return in
}

var matrixScenarios = []matrixScenario{
	{"browse-home", func() *ui.State {
		return &ui.State{View: ui.ViewBrowse, Section: ui.NavHome, Items: matrixCards(6), SignedIn: true, AccountName: "Mariya"}
	}},
	{"browse-empty-signed-out", func() *ui.State {
		return &ui.State{View: ui.ViewBrowse, Section: ui.NavSubscriptions}
	}},
	{"browse-search-typing", func() *ui.State {
		return &ui.State{View: ui.ViewBrowse, Section: ui.NavSearch, OmniboxOpen: true, Query: query("black holes 4k"),
			Items: matrixCards(6), FocusedHit: "search", SignedIn: true, AccountName: "Mariya"}
	}},
	{"browse-ime-composition", func() *ui.State {
		in := query("東京 ")
		in.Composition = "よるのでんしゃ"
		return &ui.State{View: ui.ViewBrowse, Section: ui.NavSearch, OmniboxOpen: true, Query: in, Items: matrixCards(3)}
	}},
	{"browse-return-watch", func() *ui.State {
		items := matrixCards(6)
		return &ui.State{View: ui.ViewBrowse, Section: ui.NavHistory, Items: items, Playback: playing(items[0], true)}
	}},
	{"browse-keys", func() *ui.State {
		return &ui.State{View: ui.ViewBrowse, Section: ui.NavOmoi, Items: matrixCards(6), KeysOpen: true}
	}},
	{"browse-settings-signed-out", func() *ui.State {
		return &ui.State{View: ui.ViewBrowse, Section: ui.NavWatchLater, Items: matrixCards(6), SettingsOpen: true}
	}},
	{"browse-scrolled", func() *ui.State {
		return &ui.State{View: ui.ViewBrowse, Items: matrixCards(40), ScrollY: 900, HoveredHit: "card-12"}
	}},
	{"browse-overscrolled", func() *ui.State {
		return &ui.State{View: ui.ViewBrowse, Items: matrixCards(40), ScrollY: 1e7}
	}},
	{"browse-long-text", func() *ui.State {
		c := longCard()
		return &ui.State{View: ui.ViewBrowse, Items: []ui.MediaCard{c, c, c}, SignedIn: true,
			AccountName: strings.Repeat("Mariya Shidou ", 10), Playback: playing(c, false)}
	}},
	{"browse-accessible", func() *ui.State {
		items := matrixCards(6)
		return &ui.State{View: ui.ViewBrowse, Items: items, HighContrast: true, ReducedMotion: true, Playback: playing(items[1], true)}
	}},
	{"watch-playing", func() *ui.State {
		items := matrixCards(6)
		return &ui.State{View: ui.ViewWatch, Items: items, UpNext: items[1:], Playback: playing(items[0], true), SignedIn: true, AccountName: "Mariya"}
	}},
	{"watch-paused-debug", func() *ui.State {
		items := matrixCards(6)
		p := playing(items[0], false)
		p.Active.Bitrate, p.Active.Cache, p.Active.Drops, p.Active.AVSync, p.Active.Color, p.Active.Speed = "5.8 Mbps", "18.4s", "3", "0.3 ms", "d3d11va", "1.0x"
		return &ui.State{View: ui.ViewWatch, Items: items, UpNext: items[1:], Playback: p, DebugMode: true}
	}},
	{"watch-settings", func() *ui.State {
		items := matrixCards(6)
		return &ui.State{View: ui.ViewWatch, Items: items, UpNext: items[1:3], Playback: playing(items[2], true), SettingsOpen: true, SignedIn: true, AccountName: "Mariya"}
	}},
	{"watch-live-stream", func() *ui.State {
		c := matrixCards(6)[5]
		c.Duration = 0
		p := playing(c, true)
		p.PositionSec = 4000
		return &ui.State{View: ui.ViewWatch, Playback: p}
	}},
	{"watch-overrun-muted", func() *ui.State {
		c := matrixCards(1)[0]
		p := playing(c, false)
		p.PositionSec, p.VolumePct, p.Muted, p.SeekDragging = p.DurationSec+90, 0, true, true
		return &ui.State{View: ui.ViewWatch, Playback: p, UpNext: matrixCards(1)}
	}},
	{"watch-full-volume-search-return", func() *ui.State {
		c := matrixCards(2)[1]
		p := playing(c, true)
		p.VolumePct = 100
		return &ui.State{View: ui.ViewWatch, ReturnSection: ui.NavSearch, Query: query("bunny"), Playback: p}
	}},
	{"watch-opening", func() *ui.State {
		return &ui.State{View: ui.ViewWatch, Items: matrixCards(3)}
	}},
	{"watch-transition", func() *ui.State {
		items := matrixCards(6)
		return &ui.State{View: ui.ViewWatch, Items: items, Playback: playing(items[0], true),
			Transition: &ui.StageTransition{From: ui.Rect{X: 40, Y: 120, W: 320, H: 180}, Start: matrixClock.Add(-100 * time.Millisecond)}}
	}},
	{"watch-long-text", func() *ui.State {
		c := longCard()
		return &ui.State{View: ui.ViewWatch, UpNext: []ui.MediaCard{c, c}, Playback: playing(c, true), DebugMode: true}
	}},
	{"watch-accessible", func() *ui.State {
		items := matrixCards(6)
		return &ui.State{View: ui.ViewWatch, UpNext: items[1:], Playback: playing(items[0], true), HighContrast: true, ReducedMotion: true}
	}},
	{"watch-fullscreen", func() *ui.State {
		items := matrixCards(6)
		return &ui.State{View: ui.ViewWatch, Fullscreen: true, UpNext: items[1:], Playback: playing(items[0], true)}
	}},
}

var knownHitKinds = map[string]bool{
	ui.HitCard: true, ui.HitUpNext: true, ui.HitNav: true, ui.HitOmnibox: true, ui.HitSearchSubmit: true,
	ui.HitKeys: true, ui.HitPause: true, ui.HitStop: true, ui.HitSeek: true, ui.HitVolume: true,
	ui.HitTheme: true, ui.HitSignIn: true, ui.HitSignOut: true, ui.HitSettings: true, ui.HitWinMin: true,
	ui.HitWinMax: true, ui.HitWinClose: true, ui.HitFullscreen: true, ui.HitBack: true,
	ui.HitReturnWatch: true, ui.HitDebug: true, ui.HitSkip: true, ui.HitRefresh: true, ui.HitLight: true,
	ui.HitShare: true, ui.HitLoop: true, ui.HitReplays: true, ui.HitShareTag: true, ui.HitShareTime: true, ui.HitThumbs: true,
}

func finiteRect(r ui.Rect) bool {
	return (ui.DrawCall{Rect: r}).Finite()
}

// checkMatrixLayout asserts the host contract on one frame layout.
func checkMatrixLayout(t *testing.T, st *ui.State, l ui.LayoutResult, sz matrixSize) {
	t.Helper()
	for name, r := range map[string]ui.Rect{"stage": l.StageRect, "caption": l.CaptionRect, "settings": l.SettingsRect,
		"seek": l.SeekBar, "volume": l.VolumeBar, "omnibox": l.OmniboxRect} {
		if !finiteRect(r) || r.W < 0 || r.H < 0 {
			t.Errorf("%s rect is invalid: %+v", name, r)
		}
	}
	if l.MaxScrollY < 0 || !finiteRect(ui.Rect{W: l.MaxScrollY}) {
		t.Errorf("MaxScrollY = %v", l.MaxScrollY)
	}
	if st.ScrollY < 0 || st.ScrollY > max(0, l.MaxScrollY) {
		t.Errorf("frame layout left ScrollY %v outside [0, %v]", st.ScrollY, l.MaxScrollY)
	}
	seen := map[string]bool{}
	for _, hit := range l.Hits {
		if !finiteRect(hit.Rect) || hit.Rect.W <= 0 || hit.Rect.H <= 0 {
			t.Errorf("hit %q has no area: %+v", hit.ID, hit.Rect)
		}
		if !knownHitKinds[hit.Kind] {
			t.Errorf("hit %q has unknown kind %q", hit.ID, hit.Kind)
		}
		if hit.ID == "" || seen[hit.ID] {
			t.Errorf("hit ID %q is empty or repeated", hit.ID)
		}
		seen[hit.ID] = true
		if strings.TrimSpace(hit.Label) == "" {
			t.Errorf("hit %q has no accessible label", hit.ID)
		}
		if sz.stress {
			continue
		}
		// A hit may be clipped by a scrolling list, but its centre must be
		// inside the client area so a click can reach it.
		cx, cy := hit.Rect.X+hit.Rect.W/2, hit.Rect.Y+hit.Rect.H/2
		if cx < 0 || cy < 0 || cx >= sz.w || cy >= sz.h {
			t.Errorf("hit %q centre (%.0f,%.0f) is outside the %s client area", hit.ID, cx, cy, sz)
		}
		if (hit.Kind == ui.HitCard || hit.Kind == ui.HitUpNext) && (hit.ItemIdx < 0 ||
			hit.Kind == ui.HitCard && hit.ItemIdx >= len(st.Items) || hit.Kind == ui.HitUpNext && hit.ItemIdx >= len(st.UpNext)) {
			t.Errorf("hit %q points at item %d of %d cards / %d up next", hit.ID, hit.ItemIdx, len(st.Items), len(st.UpNext))
		}
	}
	switch {
	case st.View == ui.ViewBrowse:
		if l.StageRect != (ui.Rect{}) {
			t.Errorf("Browse has a stage: %+v", l.StageRect)
		}
	case st.Fullscreen:
		if l.StageRect != (ui.Rect{W: sz.w, H: sz.h}) || len(l.Hits) != 0 {
			t.Errorf("fullscreen stage %+v with %d hits", l.StageRect, len(l.Hits))
		}
	case !sz.stress:
		// The frame layout empties a stage that covers a control, which hides
		// the video. Every usable size must keep it.
		if l.StageRect.W < 320 || l.StageRect.H < 180 {
			t.Errorf("Watch at %s lost its stage: %+v", sz, l.StageRect)
		}
		if l.SeekBar.W <= 0 || l.VolumeBar.W <= 0 {
			t.Errorf("Watch at %s has no transport: seek %+v volume %+v", sz, l.SeekBar, l.VolumeBar)
		}
	}
	if st.SettingsOpen && !st.Fullscreen && !sz.stress {
		if l.SettingsRect.W <= 0 || l.SettingsRect.H <= 0 {
			t.Errorf("SettingsOpen without a drawer rect")
		}
		var themesShown int
		for _, hit := range l.Hits {
			if hit.Kind == ui.HitTheme {
				themesShown++
			}
		}
		if themesShown != len(themes.IDs()) {
			t.Errorf("drawer lists %d of %d themes", themesShown, len(themes.IDs()))
		}
		// A click inside the open drawer reaches hitAt, which searches every
		// hit. Any hit reaching into the drawer must be one of its own.
		d := l.SettingsRect
		for _, hit := range l.Hits {
			inside := hit.Rect.X >= d.X && hit.Rect.Y >= d.Y && hit.Rect.X+hit.Rect.W <= d.X+d.W && hit.Rect.Y+hit.Rect.H <= d.Y+d.H
			if overlaps(hit.Rect, d) && !inside && hit.Kind != ui.HitSettings {
				t.Errorf("hit %q (%s) at %+v lies under the open drawer %+v and takes its clicks", hit.ID, hit.Kind, hit.Rect, d)
			}
		}
	}
}

// checkMatrixDraw asserts invariants on one recorded frame.
func checkMatrixDraw(t *testing.T, st *ui.State, ctx *ui.DrawCtx, rec *ui.Recorder, sz matrixSize) {
	t.Helper()
	if n := ui.OpenClips(ctx); n != 0 || rec.Depth != 0 || rec.Underflows != 0 {
		t.Errorf("unbalanced clips: %d open in the context, depth %d, %d underflows", n, rec.Depth, rec.Underflows)
	}
	if len(rec.Calls) == 0 || rec.Calls[0].Op != "clear" {
		t.Errorf("frame does not start with a clear")
	}
	var texts int
	for _, c := range rec.Calls {
		if !c.Finite() {
			t.Errorf("non-finite %s call: %+v", c.Op, c)
			continue
		}
		col := c.Color
		if col.R < 0 || col.G < 0 || col.B < 0 || col.A < 0 || col.R > 1 || col.G > 1 || col.B > 1 || col.A > 1 {
			t.Errorf("%s colour out of range: %+v", c.Op, col)
		}
		if c.Op != "text" {
			continue
		}
		texts++
		if c.Style.Fonts == nil || c.Style.Family == "" {
			t.Errorf("text %q falls back to the system font (family %q)", c.Text, c.Style.Family)
		}
		if strings.ContainsRune(c.Text, 0x2014) || strings.ContainsRune(c.Text, 0) || !isValidUTF8(c.Text) {
			t.Errorf("text %q carries a banned or invalid rune", c.Text)
		}
		// From the 1120x780 design size up, text stays at 9 px per DPI unit or
		// more. Themes that shrink with the window may go to 7.5 px at the
		// compact 740x500 size.
		floor := float32(9)
		if sz.w < 1120 {
			floor = 7.5
		}
		if !sz.stress && c.Style.Size < floor*sz.dpi {
			t.Errorf("text %q at %.1fpx is below the %.1fpx legibility floor at %s", c.Text, c.Style.Size, floor*sz.dpi, sz)
		}
		if col.A < 0.35 {
			t.Errorf("text %q is nearly transparent (alpha %.2f)", c.Text, col.A)
		}
	}
	if texts == 0 && !sz.stress && !(st.Fullscreen && st.View == ui.ViewWatch) {
		t.Errorf("frame draws no text")
	}
}

// checkControlsDrawn asserts that every control has a drawing of its own:
// a call that touches it and is no larger than four times its area, so a
// backdrop or panel fill behind it does not count. A hit with nothing drawn
// is an invisible button.
func checkControlsDrawn(t *testing.T, l ui.LayoutResult, rec *ui.Recorder) {
	t.Helper()
	bounds := func(c ui.DrawCall) (ui.Rect, bool) {
		switch c.Op {
		case "rect", "text", "caret", "bitmap", "linear", "radial":
			return c.Rect, true
		case "line":
			x0, y0, x1, y1, w := c.Floats[0], c.Floats[1], c.Floats[2], c.Floats[3], c.Floats[4]
			return ui.Rect{X: min(x0, x1) - w/2, Y: min(y0, y1) - w/2, W: abs(x1-x0) + w, H: abs(y1-y0) + w}, true
		}
		return ui.Rect{}, false
	}
	calls := visibleCalls(rec.Calls)
	for _, hit := range l.Hits {
		area := hit.Rect.W * hit.Rect.H
		drawn := false
		for _, c := range calls {
			r, ok := bounds(c)
			if ok && overlaps(r, hit.Rect) && r.W*r.H <= 4*area {
				drawn = true
				break
			}
		}
		if !drawn {
			t.Errorf("control %q (%s, %q) at %+v has no drawing of its own", hit.ID, hit.Kind, hit.Label, hit.Rect)
		}
	}
}

// textContrasts pairs each text call with the colour under its centre: the
// last opaque solid fill (or the clear) that covers the point. Text over a
// gradient, bitmap, shader, blur or translucent fill is skipped, since its
// background is not one colour.
func textContrasts(rec *ui.Recorder) (out []struct {
	Text  string
	Ratio float64
}) {
	calls := visibleCalls(rec.Calls)
	for i, c := range calls {
		if c.Op != "text" {
			continue
		}
		cx, cy := c.Rect.X+c.Rect.W/2, c.Rect.Y+c.Rect.H/2
		var bg *ui.Color
	search:
		for j := i - 1; j >= 0; j-- {
			b := calls[j]
			switch b.Op {
			case "clear":
				bg = &b.Color
				break search
			case "rect":
				if b.Floats[1] != 0 || !b.Rect.Contains(cx, cy) {
					continue // strokes and fills elsewhere
				}
				if b.Color.A >= 0.99 {
					bg = &b.Color
				}
				break search
			case "linear", "radial", "bitmap", "shader", "blur":
				if b.Op == "shader" || b.Rect.Contains(cx, cy) {
					break search
				}
			}
		}
		if bg == nil {
			continue
		}
		fg := c.Color
		blend := func(f, b float32) float32 { return f*fg.A + b*(1-fg.A) }
		ratio := contrast(ui.Color{R: blend(fg.R, bg.R), G: blend(fg.G, bg.G), B: blend(fg.B, bg.B)}, *bg)
		out = append(out, struct {
			Text  string
			Ratio float64
		}{c.Text, ratio})
	}
	return out
}

func contrast(a, b ui.Color) float64 {
	lum := func(c ui.Color) float64 {
		ch := func(v float32) float64 {
			x := float64(v)
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
	}
	la, lb := lum(a), lum(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// checkControlsOnTop asserts that no control is painted over: after the last
// drawing of its own, no opaque fill larger than four times its area covers
// its centre. A covered control is hidden but still takes clicks and hover.
func checkControlsOnTop(t *testing.T, l ui.LayoutResult, rec *ui.Recorder) {
	t.Helper()
	calls := visibleCalls(rec.Calls)
	for _, hit := range l.Hits {
		area := hit.Rect.W * hit.Rect.H
		cx, cy := hit.Rect.X+hit.Rect.W/2, hit.Rect.Y+hit.Rect.H/2
		own := -1
		for i, c := range calls {
			if c.Op != "pop" && c.Op != "push" && c.Op != "clear" && c.Op != "shader" &&
				overlaps(c.Rect, hit.Rect) && c.Rect.W*c.Rect.H <= 4*area {
				own = i
			}
		}
		for _, c := range calls[own+1:] {
			fill := c.Op == "rect" && c.Floats[1] == 0 && c.Color.A >= 0.99 || c.Op == "linear" || c.Op == "radial"
			if fill && c.Rect.Contains(cx, cy) && c.Rect.W*c.Rect.H > 4*area {
				t.Errorf("control %q (%s) is painted over by a %s at %+v", hit.ID, hit.Kind, c.Op, c.Rect)
				break
			}
		}
	}
}

// visibleCalls returns the draw calls with each rectangle cut to the clip
// that was active when it was drawn, so a picture cropped by PushClip only
// counts where it can paint.
func visibleCalls(calls []ui.DrawCall) []ui.DrawCall {
	out := make([]ui.DrawCall, len(calls))
	var clips []ui.Rect
	for i, c := range calls {
		switch c.Op {
		case "push":
			if len(clips) > 0 {
				c.Rect = intersect(c.Rect, clips[len(clips)-1])
			}
			clips = append(clips, c.Rect)
		case "pop":
			if len(clips) > 0 {
				clips = clips[:len(clips)-1]
			}
		case "rect", "text", "caret", "bitmap", "linear", "radial":
			if len(clips) > 0 {
				c.Rect = intersect(c.Rect, clips[len(clips)-1])
			}
		}
		out[i] = c
	}
	return out
}

func intersect(a, b ui.Rect) ui.Rect {
	x0, y0 := max(a.X, b.X), max(a.Y, b.Y)
	x1, y1 := min(a.X+a.W, b.X+b.W), min(a.Y+a.H, b.Y+b.H)
	if x1 <= x0 || y1 <= y0 {
		return ui.Rect{X: x0, Y: y0}
	}
	return ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func abs(v float32) float32 { return max(v, -v) }

func overlaps(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func isValidUTF8(s string) bool { return strings.ToValidUTF8(s, "�") == s }

func TestThemeMatrixLayoutAndDrawStream(t *testing.T) {
	dev, rec := ui.NewRecordingDevice()
	manager := ui.NewThemeManager(nil)
	themes.RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	for _, id := range themes.IDs() {
		if err := manager.Switch(id, dev); err != nil {
			t.Fatal(err)
		}
		theme := manager.Active()
		for _, sc := range matrixScenarios {
			for _, sz := range matrixSizes {
				t.Run(id+"/"+sc.name+"/"+sz.String(), func(t *testing.T) {
					st := sc.build()
					st.ActiveTheme = id
					l := ui.FrameLayout(theme, st, sz.w, sz.h, sz.dpi)
					checkMatrixLayout(t, st, l, sz)

					// Layout and Draw must leave State alone and draw the same
					// frame twice, so a repaint never differs from the first.
					want := sc.build()
					want.ActiveTheme, want.ScrollY = id, st.ScrollY
					var frames [2][]ui.DrawCall
					for i := range frames {
						rec.Reset()
						ctx := &ui.DrawCtx{Device: dev, Now: matrixClock}
						ctx.Clear(ui.Color{A: 1})
						theme.Draw(ctx, st, l, 0.37)
						if i == 0 {
							checkMatrixDraw(t, st, ctx, rec, sz)
							if !sz.stress {
								checkControlsDrawn(t, l, rec)
								checkControlsOnTop(t, l, rec)
								// WCAG 2.2: 4.5:1 for text in high contrast, and 3:1
								// (the large-text and UI floor) everywhere else.
								floor := 3.0
								if st.HighContrast {
									floor = 4.5
								}
								for _, tc := range textContrasts(rec) {
									if tc.Ratio < floor {
										t.Errorf("text %q has contrast %.2f:1 against its fill, below %.1f:1", tc.Text, tc.Ratio, floor)
									}
								}
							}
						}
						for ui.OpenClips(ctx) > 0 {
							ctx.PopClip()
						}
						frames[i] = rec.Calls
					}
					if !reflect.DeepEqual(frames[0], frames[1]) {
						t.Errorf("two draws of one state differ (%d vs %d calls)", len(frames[0]), len(frames[1]))
					}
					if !reflect.DeepEqual(st, want) {
						t.Errorf("Layout or Draw mutated State")
					}
				})
			}
		}
	}
}
