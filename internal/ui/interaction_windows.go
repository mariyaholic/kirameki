//go:build windows

package ui

import (
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	getKeyState     = user32.NewProc("GetKeyState")
	setCapture      = user32.NewProc("SetCapture")
	releaseCapture  = user32.NewProc("ReleaseCapture")
	trackMouseEvent = user32.NewProc("TrackMouseEvent")
	setFocus        = user32.NewProc("SetFocus")

	imm32                = windows.NewLazySystemDLL("imm32.dll")
	immGetContext        = imm32.NewProc("ImmGetContext")
	immReleaseContext    = imm32.NewProc("ImmReleaseContext")
	immCompositionString = imm32.NewProc("ImmGetCompositionStringW")
	immCandidateWindow   = imm32.NewProc("ImmSetCandidateWindow")
	immNotify            = imm32.NewProc("ImmNotifyIME")
)

const (
	vkBack       = 0x08
	vkTab        = 0x09
	vkReturn     = 0x0d
	vkShift      = 0x10
	vkControl    = 0x11
	vkEscape     = 0x1b
	vkSpace      = 0x20
	vkPrior      = 0x21
	vkNext       = 0x22
	vkEnd        = 0x23
	vkHome       = 0x24
	vkLeft       = 0x25
	vkUp         = 0x26
	vkRight      = 0x27
	vkDown       = 0x28
	vkDelete     = 0x2e
	vkF1         = 0x70
	vkF5         = 0x74
	vkF11        = 0x7a
	vkOemComma   = 0xbc
	gcsCompStr   = 0x0008
	gcsCursorPos = 0x0080
	gcsResultStr = 0x0800
)

func keyPressed(key uintptr) bool {
	value, _, _ := getKeyState.Call(key)
	return int16(value) < 0
}

func (w *Window) keyDown(hwnd, key uintptr) bool {
	s := w.state
	ctrl, shift := keyPressed(vkControl), keyPressed(vkShift)
	if key == 'K' && ctrl {
		w.openOmnibox()
		return true
	}
	if w.composing {
		return false
	}
	defer w.Invalidate()
	if key == vkOemComma && ctrl {
		s.SettingsOpen = !s.SettingsOpen
		if s.SettingsOpen {
			s.KeysOpen = false
			w.closeOmnibox(hwnd)
		}
		return true
	}
	if key == vkEscape {
		switch {
		case s.Fullscreen:
			w.setFullscreen(false)
		case s.OmniboxOpen:
			w.closeOmnibox(hwnd)
		case s.SettingsOpen:
			s.SettingsOpen = false
		case s.KeysOpen:
			s.KeysOpen = false
		case s.View == ViewWatch && w.callbacks.OnBack != nil:
			w.callbacks.OnBack()
		case s.View == ViewWatch && w.callbacks.OnStop != nil:
			w.callbacks.OnStop()
		default:
			return false
		}
		return true
	}
	if key == vkF11 && s.View == ViewWatch {
		w.setFullscreen(!s.Fullscreen)
		return true
	}
	if key == 'F' && !ctrl && !s.OmniboxOpen && s.View == ViewWatch {
		w.setFullscreen(!s.Fullscreen)
		return true
	}
	if (key == 'L' || key == 'S') && !ctrl && !s.OmniboxOpen && s.View == ViewWatch {
		if key == 'L' {
			w.toggleLoop()
		} else {
			w.share(hwnd)
		}
		return true
	}
	if key == vkTab {
		w.closeOmnibox(hwnd)
		w.moveFocus(shift)
		return true
	}
	if (key == vkF5 || key == 'R' && ctrl) && s.View == ViewBrowse && !s.OmniboxOpen {
		w.refresh()
		return true
	}
	if key == vkF1 {
		s.KeysOpen = !s.KeysOpen
		if s.KeysOpen {
			s.SettingsOpen = false
		}
		return true
	}
	if !s.OmniboxOpen {
		hit := hitByID(w.layout.Hits, s.FocusedHit)
		slider := hit.Kind == HitSeek || hit.Kind == HitVolume
		if slider && (key == vkLeft || key == vkRight) {
			w.stepBar(hit.Kind, key == vkRight)
			return true
		}
		if key == vkReturn || key == vkSpace {
			// A focused slider has no click action: Enter does nothing and
			// Space keeps its Watch meaning, play/pause.
			if hit.ID != "" && !slider {
				w.activate(hwnd, hit)
				return true
			}
			if key == vkSpace && s.View == ViewWatch && w.callbacks.OnTogglePause != nil {
				w.callbacks.OnTogglePause()
				return true
			}
		}
		if s.View == ViewBrowse && !slider {
			if scroll, ok := scrollByKey(key, w.layout, s.ScrollY); ok {
				w.scrollTo(scroll, hit.Kind == HitCard)
				return true
			}
		}
		return false
	}
	q := s.Query
	if ctrl {
		switch key {
		case 'A':
			q.SelectAll()
		case 'C', 'X':
			if selected := q.SelectedText(); selected != "" {
				if err := WriteClipboardText(hwnd, selected); err == nil && key == 'X' {
					q.Delete()
				}
			}
		case 'V':
			if clip, err := ReadClipboardText(hwnd); err == nil {
				clip = strings.Map(func(r rune) rune {
					if unicode.IsControl(r) {
						return ' '
					}
					return r
				}, clip)
				if clip != "" {
					q.Insert(clip)
				}
			}
		default:
			return false
		}
		return true
	}
	switch key {
	case vkBack:
		q.Backspace()
	case vkDelete:
		q.Delete()
	case vkLeft:
		q.MoveLeft(shift)
	case vkRight:
		q.MoveRight(shift)
	case vkHome:
		q.Home(shift)
	case vkEnd:
		q.End(shift)
	case vkReturn:
		if query := strings.TrimSpace(q.Text()); query != "" && w.callbacks.OnSearch != nil {
			w.closeOmnibox(hwnd)
			w.callbacks.OnSearch(query)
		}
	default:
		return false
	}
	return true
}

func (w *Window) openOmnibox() {
	w.state.SettingsOpen = false
	w.state.OmniboxOpen = true
	fallback := ""
	for _, hit := range w.layout.Hits {
		if hit.Kind == HitOmnibox {
			if hit.Rect == w.layout.OmniboxRect && w.layout.OmniboxRect.W > 0 {
				w.state.FocusedHit = hit.ID
				fallback = ""
				break
			}
			if fallback == "" {
				fallback = hit.ID
			}
		}
	}
	if fallback != "" {
		w.state.FocusedHit = fallback
	}
	w.Invalidate()
}

func (w *Window) closeOmnibox(hwnd uintptr) {
	w.state.OmniboxOpen = false
	w.highSurrogate = 0
	w.cancelIME(hwnd)
}

// scrollByKey returns the Browse scroll offset after a list key: the arrows
// move one step, Page Up and Page Down one screenful, Home and End to the ends.
func scrollByKey(key uintptr, l LayoutResult, scroll float32) (float32, bool) {
	step := max(1, l.ScrollStep)
	page := max(step, l.ScrollPage)
	switch key {
	case vkUp:
		scroll -= step
	case vkDown:
		scroll += step
	case vkPrior:
		scroll -= page
	case vkNext:
		scroll += page
	case vkHome:
		scroll = 0
	case vkEnd:
		scroll = l.MaxScrollY
	default:
		return scroll, false
	}
	return clampScroll(scroll, l.MaxScrollY), true
}

// scrollTo moves the Browse list and lays it out again at once, so a card
// that had focus hands it to the first card now on screen and Enter keeps
// working after Page Down.
func (w *Window) scrollTo(scroll float32, cardFocused bool) {
	s := w.state
	if scroll == s.ScrollY {
		return
	}
	s.ScrollY = scroll
	if w.themes == nil || w.width <= 0 || w.height <= 0 {
		return
	}
	if theme := w.themes.Active(); theme != nil {
		w.layout = frameLayout(theme, s, float32(w.width), float32(w.height), w.dpi)
	}
	if !cardFocused {
		return
	}
	for _, hit := range w.layout.Hits {
		if hit.Kind == HitCard {
			s.FocusedHit = hit.ID
			return
		}
	}
}

func (w *Window) moveFocus(backwards bool) {
	hits := w.layout.Hits
	if len(hits) == 0 {
		w.state.FocusedHit = ""
		return
	}
	step := 1
	index := -1
	if backwards {
		step, index = -1, 0
	}
	for i, hit := range hits {
		if hit.ID == w.state.FocusedHit {
			index = i
			break
		}
	}
	w.state.FocusedHit = hits[(index+step+len(hits))%len(hits)].ID
}

func (w *Window) character(value uintptr) bool {
	unit := uint16(value)
	if unit >= 0xd800 && unit <= 0xdbff {
		if !w.state.OmniboxOpen {
			return false
		}
		w.highSurrogate = unit
		return true
	}
	r := rune(unit)
	if unit >= 0xdc00 && unit <= 0xdfff {
		if !w.state.OmniboxOpen {
			return false
		}
		r = utf16.DecodeRune(rune(w.highSurrogate), r)
	}
	w.highSurrogate = 0
	if !w.state.OmniboxOpen {
		if !w.composing && r == '/' {
			w.openOmnibox()
			w.Invalidate()
			return true
		}
		return false
	}
	if !w.composing && !unicode.IsControl(r) {
		w.state.Query.Insert(string(r))
		w.Invalidate()
	}
	return true
}

func (w *Window) cancelIME(hwnd uintptr) {
	if w.composing {
		w.composing = false
		if himc, _, _ := immGetContext.Call(hwnd); himc != 0 {
			immNotify.Call(himc, 0x0015, 0x0004, 0) // NI_COMPOSITIONSTR, CPS_CANCEL
			immReleaseContext.Call(hwnd, himc)
		}
	}
	w.state.Query.CancelComposition()
}

func (w *Window) imeMessage(hwnd uintptr, kind uint32, flags uintptr) bool {
	if !w.state.OmniboxOpen {
		return false
	}
	q := w.state.Query
	defer w.Invalidate()
	switch kind {
	case wmIMEStart:
		w.composing = true
		q.SetComposition("", 0)
		if himc, _, _ := immGetContext.Call(hwnd); himc != 0 {
			r := w.layout.OmniboxRect
			candidate := struct {
				index, style uint32
				pos          winPoint
				area         winRect
			}{
				style: 0x80, pos: winPoint{int32(r.X), int32(r.Y + r.H)},
				area: winRect{int32(r.X), int32(r.Y), int32(r.X + r.W), int32(r.Y + r.H)},
			}
			immCandidateWindow.Call(himc, uintptr(unsafe.Pointer(&candidate)))
			immReleaseContext.Call(hwnd, himc)
		}
	case wmIMEComposition:
		himc, _, _ := immGetContext.Call(hwnd)
		if himc == 0 {
			return true
		}
		defer immReleaseContext.Call(hwnd, himc)
		if flags&gcsResultStr != 0 {
			if units, ok := imeString(himc, gcsResultStr); ok && len(units) != 0 {
				q.CommitComposition(string(utf16.Decode(units)))
			}
			q.CancelComposition()
		}
		if flags&(gcsCompStr|gcsCursorPos) != 0 {
			if units, ok := imeString(himc, gcsCompStr); ok {
				cursor, _, _ := immCompositionString.Call(himc, gcsCursorPos, 0, 0)
				idx := clampIndex(int(int32(cursor)), len(units))
				if idx > 0 && idx < len(units) && units[idx] >= 0xdc00 && units[idx] <= 0xdfff && units[idx-1] >= 0xd800 && units[idx-1] <= 0xdbff {
					idx--
				}
				q.SetComposition(string(utf16.Decode(units)), len(utf16.Decode(units[:idx])))
			}
		}
		if flags == 0 {
			q.CancelComposition()
		}
	case wmIMEEnd:
		w.composing = false
		q.CancelComposition()
	case wmIMEChar:
		// The result string was handled by WM_IME_COMPOSITION.
	}
	return true
}

func imeString(himc, kind uintptr) ([]uint16, bool) {
	count, _, _ := immCompositionString.Call(himc, kind, 0, 0)
	if int32(count) < 0 || count > 1<<20 || count%2 != 0 {
		return nil, false
	}
	if count == 0 {
		return nil, true
	}
	units := make([]uint16, int(count)/2)
	n, _, _ := immCompositionString.Call(himc, kind, uintptr(unsafe.Pointer(&units[0])), count)
	if int32(n) < 0 || n > count || n%2 != 0 {
		return nil, false
	}
	return units[:n/2], true
}

func (w *Window) mouse(hwnd uintptr, kind uint32, a, b uintptr) {
	x, y := float32(int16(b)), float32(int16(b>>16))
	hit := hitAt(w.layout.Hits, x, y)
	s := w.state
	defer w.Invalidate()
	switch kind {
	case wmMouseMove:
		if !w.mouseTracking {
			tracking := struct {
				size, flags uint32
				hwnd        uintptr
				hover       uint32
			}{flags: 2, hwnd: hwnd}
			tracking.size = uint32(unsafe.Sizeof(tracking))
			ok, _, _ := trackMouseEvent.Call(uintptr(unsafe.Pointer(&tracking)))
			w.mouseTracking = ok != 0
		}
		s.HoveredHit = hit.ID
		if w.dragKind != "" {
			w.adjustBar(w.dragKind, x)
		}
	case wmMouseLeave:
		w.mouseTracking = false
		s.HoveredHit = ""
	case wmButtonDown:
		setFocus.Call(hwnd)
		if s.SettingsOpen && hit.Kind != HitSettings && !w.layout.SettingsRect.Contains(x, y) {
			s.SettingsOpen = false
			w.pressed = ""
			return
		}
		w.pressed = hit.ID
		s.FocusedHit = hit.ID
		if hit.Kind != HitOmnibox {
			w.closeOmnibox(hwnd)
		} else {
			w.openOmnibox()
		}
		if hit.ID != "" {
			setCapture.Call(hwnd)
		}
		if hit.Kind == HitSeek || hit.Kind == HitVolume {
			w.dragKind = hit.Kind
			s.Playback.SeekDragging = hit.Kind == HitSeek
			w.adjustBar(hit.Kind, x)
		}
	case wmButtonUp:
		drag, pressed := w.dragKind, w.pressed
		if drag != "" {
			w.adjustBar(drag, x)
		}
		w.endCapture()
		releaseCapture.Call()
		if drag == "" && hit.ID != "" && hit.ID == pressed {
			w.activate(hwnd, hit)
		}
	case wmCaptureChanged:
		w.endCapture()
	case wmMouseWheel:
		if s.View == ViewBrowse {
			s.ScrollY = clampScroll(s.ScrollY-float32(int16(a>>16))*w.dpi, w.layout.MaxScrollY)
		}
	case wmLButtonDblClk:
		if s.View == ViewWatch && w.layout.StageRect.Contains(x, y) {
			w.setFullscreen(!s.Fullscreen)
		}
	}
}

func (w *Window) endCapture() {
	w.dragKind, w.pressed = "", ""
	w.state.Playback.SeekDragging = false
}

func (w *Window) adjustBar(kind string, x float32) {
	r := w.layout.SeekBar
	if kind == HitVolume {
		r = w.layout.VolumeBar
	}
	if r.W <= 0 {
		return
	}
	pct := float64(max(0, min(1, (x-r.X)/r.W)))
	if kind == HitSeek {
		if w.callbacks.OnSeek != nil {
			w.callbacks.OnSeek(pct)
		}
		return
	}
	w.state.Playback.VolumePct = int(math.Round(pct * 100))
	if w.callbacks.OnVolume != nil {
		w.callbacks.OnVolume(w.state.Playback.VolumePct)
	}
}

func (w *Window) activate(hwnd uintptr, hit HitRegion) {
	cb, s := w.callbacks, w.state
	switch hit.Kind {
	case HitCard, HitUpNext:
		items := s.Items
		if hit.Kind == HitUpNext {
			items = s.UpNext
		}
		if hit.ItemIdx >= 0 && hit.ItemIdx < len(items) && cb.OnPlay != nil {
			if hit.Kind == HitCard {
				s.SelectedIdx = hit.ItemIdx
				s.Transition = &StageTransition{From: hit.Rect}
			}
			cb.OnPlay(items[hit.ItemIdx])
		}
	case HitNav:
		if hit.ItemIdx >= int(NavHome) && hit.ItemIdx <= int(NavOmoi) {
			if s.View == ViewBrowse && NavSection(hit.ItemIdx) == s.Section {
				// The tab already on screen reloads its list.
				w.refresh()
				return
			}
			s.Section, s.ScrollY = NavSection(hit.ItemIdx), 0
			s.Transition = nil
			if cb.OnNav != nil {
				cb.OnNav(s.Section)
			}
		}
	case HitOmnibox:
		w.openOmnibox()
	case HitSearchSubmit:
		query := ""
		if s.Query != nil {
			query = strings.TrimSpace(s.Query.Text())
		}
		if query != "" {
			w.closeOmnibox(hwnd)
			if cb.OnSearch != nil {
				cb.OnSearch(query)
			}
		} else {
			w.openOmnibox()
		}
	case HitRefresh:
		w.refresh()
	case HitKeys:
		s.KeysOpen = !s.KeysOpen
		if s.KeysOpen {
			s.SettingsOpen = false
		}
	case HitSettings:
		s.SettingsOpen = !s.SettingsOpen
		if s.SettingsOpen {
			s.KeysOpen = false
			w.closeOmnibox(hwnd)
		}
	case HitWinMin:
		showWindow.Call(hwnd, swMinimize)
	case HitWinMax:
		if zoomed, _, _ := isZoomed.Call(hwnd); zoomed != 0 {
			showWindow.Call(hwnd, swRestore)
		} else {
			showWindow.Call(hwnd, swMaximize)
		}
	case HitWinClose:
		w.handleClose(hwnd)
	case HitSkip:
		w.seekBy(float64(hit.ItemIdx))
	case HitPause:
		if cb.OnTogglePause != nil {
			cb.OnTogglePause()
		}
	case HitStop:
		if s.Fullscreen {
			w.setFullscreen(false)
		}
		s.Transition = nil
		if cb.OnStop != nil {
			cb.OnStop()
		}
	case HitBack:
		if s.Fullscreen {
			w.setFullscreen(false)
		}
		s.Transition = nil
		if cb.OnBack != nil {
			cb.OnBack()
		}
	case HitReturnWatch:
		s.Transition = nil
		if cb.OnReturnWatch != nil {
			cb.OnReturnWatch()
		}
	case HitFullscreen:
		if s.View == ViewWatch {
			w.setFullscreen(!s.Fullscreen)
		}
	case HitTheme:
		_ = w.SwitchTheme(hit.ID)
	case HitLight:
		s.LightMode = !s.LightMode
		if cb.OnToggleLight != nil {
			cb.OnToggleLight(s.LightMode)
		}
	case HitShare:
		w.share(hwnd)
	case HitLoop:
		w.toggleLoop()
	case HitReplays:
		s.KeepReplays = !s.KeepReplays
		if cb.OnToggleReplays != nil {
			cb.OnToggleReplays(s.KeepReplays)
		}
	case HitThumbs:
		s.ThumbsMax = !s.ThumbsMax
		if cb.OnToggleThumbs != nil {
			cb.OnToggleThumbs(s.ThumbsMax)
		}
		w.clearThumbnails()
		clear(w.thumbAsked)
	case HitShareTag, HitShareTime:
		if hit.Kind == HitShareTag {
			s.ShareTag = !s.ShareTag
		} else {
			s.ShareFromTime = !s.ShareFromTime
		}
		if cb.OnShareSettings != nil {
			cb.OnShareSettings(s.ShareTag, s.ShareFromTime)
		}
	case HitDebug:
		s.DebugMode = !s.DebugMode
		if cb.OnToggleDebug != nil {
			cb.OnToggleDebug(s.DebugMode)
		}
	case HitSignIn:
		if cb.OnSignIn != nil {
			cb.OnSignIn()
		}
	case HitSignOut:
		if cb.OnSignOut != nil {
			cb.OnSignOut()
		}
	}
}

// seekBy seeks sec seconds from the current position, clamped to the video.
// A stream with no duration cannot seek.
func (w *Window) seekBy(sec float64) {
	p := w.state.Playback
	if p.DurationSec <= 0 || w.callbacks.OnSeek == nil {
		return
	}
	w.callbacks.OnSeek(max(0, min(1, (p.PositionSec+sec)/p.DurationSec)))
}

// stepBar moves a focused slider one step: 5 s for seek, 5 points for volume.
func (w *Window) stepBar(kind string, up bool) {
	p := &w.state.Playback
	step := -5.0
	if up {
		step = 5
	}
	if kind == HitSeek {
		w.seekBy(step)
		return
	}
	p.VolumePct = max(0, min(100, p.VolumePct+int(step)))
	if w.callbacks.OnVolume != nil {
		w.callbacks.OnVolume(p.VolumePct)
	}
}

// refresh reloads the Browse list on screen. A refresh while one is loading
// is dropped.
func (w *Window) refresh() {
	s := w.state
	if s.Loading || w.callbacks.OnRefresh == nil {
		return
	}
	s.Loading = true
	w.callbacks.OnRefresh(s.Section)
}

// shareCopiedFor is how long the Share button says "Copied".
const shareCopiedFor = 2 * time.Second

// share copies the playing video's original link, with the tag line when
// ShareTag is on, and lets the Share button say so for a moment.
func (w *Window) share(hwnd uintptr) {
	s := w.state
	if s.Playback.Active == nil {
		return
	}
	text, fragment := ShareText(*s.Playback.Active, s.Playback.PositionSec, s.ShareTag, s.ShareFromTime)
	if text == "" || writeClipboard(hwnd, text, fragment) != nil {
		return
	}
	s.ShareCopied = true
	w.shareGen++
	gen := w.shareGen
	time.AfterFunc(shareCopiedFor, func() {
		w.Post(func() {
			if w.shareGen == gen {
				w.state.ShareCopied = false
				w.Invalidate()
			}
		})
	})
}

func (w *Window) toggleLoop() {
	s := w.state
	if s.Playback.Active == nil {
		return
	}
	s.Playback.Loop = !s.Playback.Loop
	if w.callbacks.OnToggleLoop != nil {
		w.callbacks.OnToggleLoop(s.Playback.Loop)
	}
}
