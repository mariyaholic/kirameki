//go:build windows

package ui

import "testing"

func barWindow(seeks *[]float64, volumes *[]int, pauses *int) *Window {
	return &Window{
		state: &State{View: ViewWatch, Playback: PlaybackState{Active: &MediaCard{}, Playing: true,
			PositionSec: 100, DurationSec: 200, VolumePct: 50}},
		layout: LayoutResult{
			SeekBar: Rect{X: 0, Y: 0, W: 200, H: 10}, VolumeBar: Rect{X: 0, Y: 20, W: 100, H: 10},
			Hits: []HitRegion{
				{ID: "seek", Kind: HitSeek, Label: "Seek", Rect: Rect{X: 0, Y: 0, W: 200, H: 10}, ItemIdx: -1},
				{ID: "volume", Kind: HitVolume, Label: "Volume", Rect: Rect{X: 0, Y: 20, W: 100, H: 10}, ItemIdx: -1},
			},
		},
		callbacks: Callbacks{
			OnSeek:        func(p float64) { *seeks = append(*seeks, p) },
			OnVolume:      func(v int) { *volumes = append(*volumes, v) },
			OnTogglePause: func() { *pauses++ },
		},
	}
}

// Keyboard focus on a slider used to "activate" it as a click at its centre:
// Enter or Space jumped playback to 50% and volume to 50.
func TestFocusedSlidersStepWithArrowsAndIgnoreEnter(t *testing.T) {
	var seeks []float64
	var volumes []int
	var pauses int
	w := barWindow(&seeks, &volumes, &pauses)

	w.state.FocusedHit = "seek"
	w.keyDown(0, vkReturn)
	if len(seeks) != 0 {
		t.Fatalf("Enter on the focused seek bar seeked to %v", seeks)
	}
	w.keyDown(0, vkSpace)
	if len(seeks) != 0 || pauses != 1 {
		t.Fatalf("Space on the focused seek bar: seeks %v, pauses %d; want a pause toggle only", seeks, pauses)
	}
	w.keyDown(0, vkRight)
	w.keyDown(0, vkLeft)
	if len(seeks) != 2 || seeks[0] != 105.0/200 || seeks[1] != 95.0/200 {
		t.Fatalf("arrows on the seek bar sent %v; want 5 s steps from 100 s", seeks)
	}

	w.state.FocusedHit = "volume"
	w.keyDown(0, vkReturn)
	w.keyDown(0, vkRight)
	w.keyDown(0, vkLeft)
	if len(volumes) != 2 || volumes[0] != 55 || volumes[1] != 50 {
		t.Fatalf("volume bar keys sent %v; want 55 then 50", volumes)
	}

	// Steps clamp at the ends of the range.
	w.state.Playback.PositionSec, w.state.Playback.VolumePct = 198, 98
	w.state.FocusedHit = "seek"
	w.keyDown(0, vkRight)
	w.state.FocusedHit = "volume"
	w.keyDown(0, vkRight)
	if seeks[len(seeks)-1] != 1 || volumes[len(volumes)-1] != 100 {
		t.Fatalf("steps past the end sent seek %v volume %v", seeks[len(seeks)-1], volumes[len(volumes)-1])
	}
	// A live stream has no duration to seek in.
	w.state.Playback.DurationSec = 0
	w.state.FocusedHit = "seek"
	n := len(seeks)
	w.keyDown(0, vkLeft)
	if len(seeks) != n {
		t.Fatal("arrow seeked in a stream with no duration")
	}
}

// The overlays (Settings drawer, shortcut strip, search box) and fullscreen
// form one machine driven by keys and clicks. Random input must never leave
// two overlays that exclude each other open, fullscreen outside Watch, or
// focus on a control the layout no longer has while the search box is open.
func TestOverlayMachineInvariantsUnderRandomInput(t *testing.T) {
	r := func() func(int) int {
		x := uint64(0x9e3779b97f4a7c15)
		return func(n int) int { x ^= x << 13; x ^= x >> 7; x ^= x << 17; return int(x % uint64(n)) }
	}()
	hits := []HitRegion{
		{ID: "search", Kind: HitOmnibox, Label: "Search", Rect: Rect{0, 0, 100, 20}},
		{ID: "search-submit", Kind: HitSearchSubmit, Label: "Search", Rect: Rect{100, 0, 40, 20}},
		{ID: "keys", Kind: HitKeys, Label: "Keys", Rect: Rect{140, 0, 40, 20}},
		{ID: "settings", Kind: HitSettings, Label: "Settings", Rect: Rect{180, 0, 40, 20}},
		{ID: "settings-close", Kind: HitSettings, Label: "Close", Rect: Rect{220, 0, 20, 20}},
		{ID: "settings-debug", Kind: HitDebug, Label: "Debug", Rect: Rect{240, 0, 20, 20}},
		{ID: "fullscreen", Kind: HitFullscreen, Label: "Fullscreen", Rect: Rect{260, 0, 20, 20}},
		{ID: "back", Kind: HitBack, Label: "Back", Rect: Rect{280, 0, 20, 20}},
		{ID: "stop", Kind: HitStop, Label: "Stop", Rect: Rect{300, 0, 20, 20}},
		{ID: "pause", Kind: HitPause, Label: "Pause", Rect: Rect{320, 0, 20, 20}},
		{ID: "now-return", Kind: HitReturnWatch, Label: "Return to Watch", Rect: Rect{340, 0, 20, 20}},
		{ID: "nav-1", Kind: HitNav, Label: "Subs", Rect: Rect{360, 0, 20, 20}, ItemIdx: 1},
		{ID: "card-0", Kind: HitCard, Label: "Card", Rect: Rect{380, 0, 20, 20}, ItemIdx: 0},
	}
	var w *Window
	w = &Window{
		state:  &State{View: ViewBrowse, Query: &TextInput{}, Items: []MediaCard{{ID: "a"}}},
		layout: LayoutResult{Hits: hits},
		callbacks: Callbacks{
			OnPlay: func(MediaCard) {
				w.state.View, w.state.Playback.Active = ViewWatch, &MediaCard{ID: "a"}
			},
			OnBack:        func() { w.state.View = ViewBrowse },
			OnStop:        func() { w.state.View, w.state.Playback.Active = ViewBrowse, nil },
			OnReturnWatch: func() { w.state.View = ViewWatch },
			OnSearch:      func(string) { w.state.View = ViewBrowse },
			OnNav:         func(NavSection) { w.state.View = ViewBrowse },
		},
	}
	keys := []uintptr{vkEscape, vkF1, vkF11, 'F', vkTab, vkReturn, vkSpace, vkLeft, vkRight, 'Q'}
	for step := range 5000 {
		if r(2) == 0 {
			key := keys[r(len(keys))]
			if !w.keyDown(0, key) && key == 'Q' && w.state.OmniboxOpen {
				w.state.Query.Insert("q")
			}
		} else {
			w.activate(0, hits[r(len(hits))])
		}
		// The window's paint drops fullscreen outside Watch; mirror it here.
		if w.state.Fullscreen && w.state.View != ViewWatch {
			w.setFullscreen(false)
		}
		s := w.state
		switch {
		case s.SettingsOpen && s.KeysOpen:
			t.Fatalf("step %d: Settings and the shortcut strip are both open", step)
		case s.SettingsOpen && s.OmniboxOpen:
			t.Fatalf("step %d: Settings and the search box are both open", step)
		case s.Fullscreen && s.View != ViewWatch:
			t.Fatalf("step %d: fullscreen outside Watch", step)
		case s.OmniboxOpen && hitByID(w.layout.Hits, s.FocusedHit).Kind != HitOmnibox:
			t.Fatalf("step %d: search box open with focus on %q", step, s.FocusedHit)
		}
	}
}

// The -5s and +5s keys were drawn without a hit, so clicks did nothing. They
// now seek relative to the position, clamped to the video.
func TestSkipKeysSeekRelative(t *testing.T) {
	var seeks []float64
	var volumes []int
	var pauses int
	w := barWindow(&seeks, &volumes, &pauses)
	back := HitRegion{ID: "skip-back", Kind: HitSkip, Label: "Back 5 seconds", ItemIdx: -5}
	forward := HitRegion{ID: "skip-forward", Kind: HitSkip, Label: "Forward 5 seconds", ItemIdx: 5}
	w.activate(0, back)
	w.activate(0, forward)
	w.state.Playback.PositionSec = 2
	w.activate(0, back)
	if len(seeks) != 3 || seeks[0] != 95.0/200 || seeks[1] != 105.0/200 || seeks[2] != 0 {
		t.Fatalf("skip keys sent %v; want 95 s, 105 s, then the start", seeks)
	}
}

// Browse had no keyboard scrolling: Tab only reached the cards already on
// screen, so the rest of a long list needed a mouse.
func TestListKeysScrollBrowse(t *testing.T) {
	w := &Window{
		state:  &State{View: ViewBrowse},
		layout: LayoutResult{MaxScrollY: 600, ScrollStep: 100, ScrollPage: 300},
	}
	for _, step := range []struct {
		key  uintptr
		want float32
	}{
		{vkDown, 100}, {vkNext, 400}, {vkNext, 600}, {vkDown, 600}, {vkUp, 500},
		{vkPrior, 200}, {vkPrior, 0}, {vkUp, 0}, {vkEnd, 600}, {vkHome, 0},
	} {
		if !w.keyDown(0, step.key) {
			t.Fatalf("key %#x was not handled", step.key)
		}
		if w.state.ScrollY != step.want {
			t.Fatalf("key %#x left scroll at %v, want %v", step.key, w.state.ScrollY, step.want)
		}
	}

	// A theme that reports no step still scrolls by a screenful or by 1.
	w.layout = LayoutResult{MaxScrollY: 50}
	w.keyDown(0, vkDown)
	if w.state.ScrollY != 1 {
		t.Fatalf("Down with no step scrolled to %v, want 1", w.state.ScrollY)
	}

	// The search box keeps Home and End for the caret, and Watch keeps the
	// list still.
	w.layout = LayoutResult{MaxScrollY: 600, ScrollStep: 100, ScrollPage: 300}
	w.state.ScrollY, w.state.OmniboxOpen, w.state.Query = 0, true, &TextInput{}
	w.keyDown(0, vkEnd)
	if w.state.ScrollY != 0 {
		t.Fatal("End in the search box scrolled the list")
	}
	w.state.OmniboxOpen, w.state.View = false, ViewWatch
	w.keyDown(0, vkNext)
	if w.state.ScrollY != 0 {
		t.Fatal("Page Down in Watch scrolled the Browse list")
	}
}

// L and the Loop key turn looping of the video on screen on and off; L does
// nothing in Browse, where it is a letter like any other.
func TestLoopKeyTogglesTheVideosLoop(t *testing.T) {
	var seeks []float64
	var volumes []int
	var pauses int
	w := barWindow(&seeks, &volumes, &pauses)
	var loops []bool
	w.callbacks.OnToggleLoop = func(on bool) { loops = append(loops, on) }
	w.keyDown(0, 'L')
	w.activate(0, HitRegion{ID: "loop", Kind: HitLoop})
	if len(loops) != 2 || !loops[0] || loops[1] || w.state.Playback.Loop {
		t.Fatalf("L then the Loop key sent %v and left Loop %v", loops, w.state.Playback.Loop)
	}
	w.state.View = ViewBrowse
	w.keyDown(0, 'L')
	if len(loops) != 2 {
		t.Fatalf("L in Browse toggled the loop: %v", loops)
	}
}
