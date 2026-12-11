//go:build windows

package ui

import (
	"container/list"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const maxThumbCache = 96

type thumbCacheEntry struct {
	key string
	bmp *Bitmap
}

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	dwmapi           = windows.NewLazySystemDLL("dwmapi.dll")
	getModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	registerClass    = user32.NewProc("RegisterClassExW")
	createWindow     = user32.NewProc("CreateWindowExW")
	destroyWindow    = user32.NewProc("DestroyWindow")
	defWindowProc    = user32.NewProc("DefWindowProcW")
	getMessage       = user32.NewProc("GetMessageW")
	translateMessage = user32.NewProc("TranslateMessage")
	dispatchMessage  = user32.NewProc("DispatchMessageW")
	postMessage      = user32.NewProc("PostMessageW")
	showWindow       = user32.NewProc("ShowWindow")
	invalidateRect   = user32.NewProc("InvalidateRect")
	clientRect       = user32.NewProc("GetClientRect")
	getWindowRect    = user32.NewProc("GetWindowRect")
	screenToClient   = user32.NewProc("ScreenToClient")
	isZoomed         = user32.NewProc("IsZoomed")
	monitorFromWin   = user32.NewProc("MonitorFromWindow")
	getMonitorInfo   = user32.NewProc("GetMonitorInfoW")
	beginPaint       = user32.NewProc("BeginPaint")
	endPaint         = user32.NewProc("EndPaint")
	loadCursor       = user32.NewProc("LoadCursorW")
	loadImage        = user32.NewProc("LoadImageW")
	systemMetrics    = user32.NewProc("GetSystemMetrics")
	setCursor        = user32.NewProc("SetCursor")
	getCursorPos     = user32.NewProc("GetCursorPos")
	getWindowLongPtr = user32.NewProc("GetWindowLongPtrW")
	setWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	setProcessDPI    = user32.NewProc("SetProcessDpiAwarenessContext")
	setThreadDPI     = user32.NewProc("SetThreadDpiAwarenessContext")
	systemDPI        = user32.NewProc("GetDpiForSystem")
	windowDPI        = user32.NewProc("GetDpiForWindow")
	setWindowPos     = user32.NewProc("SetWindowPos")
	systemParameters = user32.NewProc("SystemParametersInfoW")
	setTimer         = user32.NewProc("SetTimer")
	killTimer        = user32.NewProc("KillTimer")
	dwmExtendFrame   = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	dwmSetWindowAttr = dwmapi.NewProc("DwmSetWindowAttribute")

	className      = windows.StringToUTF16Ptr("Kirameki.Native.UI")
	windowProcAddr = windows.NewCallback(windowProc)
	windowClass    struct {
		once   sync.Once
		module uintptr
		err    error
	}
	windowsByHandle sync.Map
)

const (
	wmDestroy         = 0x0002
	wmActivate        = 0x0006
	wmSize            = 0x0005
	wmKillFocus       = 0x0008
	wmPaint           = 0x000f
	wmClose           = 0x0010
	wmEraseBackground = 0x0014
	wmSettingChange   = 0x001a
	wmSetCursor       = 0x0020
	wmGetObject       = 0x003d
	wmNCDestroy       = 0x0082
	wmNCCalcSize      = 0x0083
	wmNCHitTest       = 0x0084
	wmKeyDown         = 0x0100
	wmChar            = 0x0102
	wmIMEStart        = 0x010d
	wmIMEEnd          = 0x010e
	wmIMEComposition  = 0x010f
	wmTimer           = 0x0113
	wmMouseMove       = 0x0200
	wmButtonDown      = 0x0201
	wmButtonUp        = 0x0202
	wmLButtonDblClk   = 0x0203
	wmMouseWheel      = 0x020a
	wmCaptureChanged  = 0x0215
	wmIMEChar         = 0x0286
	wmMouseLeave      = 0x02a3
	wmDPIChanged      = 0x02e0
	wmPosted          = 0x8001
	animationTimer    = 1
	windowStyle       = 0x00cf0000 | 0x02000000 // WS_OVERLAPPEDWINDOW | WS_CLIPCHILDREN
	wsPopup           = 0x80000000
	wsVisible         = 0x10000000
	wsClipChildren    = 0x02000000
	wsMaximize        = 0x01000000
	gwlStyle          = ^uintptr(15) // GWL_STYLE (-16)
	idcArrow          = 32512
	idcIBeam          = 32513
	idcHand           = 32649

	htClient      = 1
	htCaption     = 2
	htLeft        = 10
	htRight       = 11
	htTop         = 12
	htTopLeft     = 13
	htTopRight    = 14
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17

	swMinimize = 6
	swMaximize = 3
	swRestore  = 9

	dwmwaWindowCornerPreference = 33
	dwmwaBorderColor            = 34
	dwmwcDoNotRound             = 1
	dwmwcRound                  = 2
	monitorDefaultToNearest     = 2
	swpFrameChanged             = 0x0020
	swpNoSize                   = 0x0001
	swpNoMove                   = 0x0002
	swpNoZOrder                 = 0x0004
	swpNoActivate               = 0x0010
	swpNoOwnerZOrder            = 0x0200
)

type winPoint struct{ x, y int32 }
type winRect struct{ left, top, right, bottom int32 }
type dwmMargins struct{ left, right, top, bottom int32 }
type monitorInfo struct {
	size    uint32
	monitor winRect
	work    winRect
	flags   uint32
}
type ncCalcSizeParams struct {
	rects [3]winRect
	lppos uintptr
}

type message struct {
	hwnd           uintptr
	kind           uint32
	wParam, lParam uintptr
	time           uint32
	point          winPoint
	private        uint32
}

type windowClassEx struct {
	size, style                        uint32
	windowProc                         uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	smallIcon                          uintptr
}

type paintStruct struct {
	dc              uintptr
	erase           int32
	rect            winRect
	restore, update int32
	reserved        [32]byte
}

// Window runs Win32 and the renderer on the thread that calls Run. Its public
// message methods can be called by workers while Run is dispatching events.
type Window struct {
	hwnd               atomic.Uintptr
	queueMu            sync.Mutex
	queue              []func()
	started, closed    bool
	state              *State
	themes             *ThemeManager
	callbacks          Callbacks
	device             *Device
	provider           *uiaProvider
	width, height      uint32
	dpi                float32
	layout             LayoutResult
	stage              Rect
	stageKnown         bool
	timer              uint32 // the animation timer's interval in ms; 0 when off
	phase, phaseCycle  float32
	lastFrame          time.Time
	runErr             error
	minimized, closing bool
	inactive           bool      // another window is in front; the ambient drift holds
	lastInput          time.Time // last mouse or keyboard input; the drift holds after ambientIdle
	mouseTracking      bool
	shareGen           uint64 // counts Share clicks so only the last one clears ShareCopied
	pressed, dragKind  string
	composing          bool
	highSurrogate      uint16
	thumbOrder         *list.List
	thumbs             map[string]*list.Element
	thumbLookup        map[string]*Bitmap
	thumbAsked         map[string]time.Time
	savedRect          winRect
	savedStyle         uintptr
	wasZoomed          bool
	cursorArrow        uintptr
	cursorIBeam        uintptr
	cursorHand         uintptr
}

// NewWindow creates a window controller. Run creates the HWND and shows it.
// Pass the caller's State and theme manager, or nil to use the placeholder.
func NewWindow(state *State, themes *ThemeManager, callbacks Callbacks) *Window {
	if state == nil {
		state = &State{SelectedIdx: -1, Playback: PlaybackState{VolumePct: 100}}
	}
	if state.Query == nil {
		state.Query = &TextInput{}
	}
	if themes == nil {
		themes = NewThemeManager(nil)
	}
	if themes.factories == nil {
		themes.factories = make(map[string]func() Theme)
	}
	if themes.factories["placeholder"] == nil {
		themes.factories["placeholder"] = func() Theme { return &PlaceholderTheme{} }
	}
	return &Window{
		state:       state,
		themes:      themes,
		callbacks:   callbacks,
		dpi:         1,
		thumbOrder:  list.New(),
		thumbs:      make(map[string]*list.Element),
		thumbLookup: make(map[string]*Bitmap),
	}
}

func (w *Window) HWND() uintptr { return w.hwnd.Load() }

func (w *Window) Post(fn func()) {
	if fn == nil {
		return
	}
	w.queueMu.Lock()
	defer w.queueMu.Unlock()
	if w.closed {
		return
	}
	wasEmpty := len(w.queue) == 0
	w.queue = append(w.queue, fn)
	if hwnd := w.HWND(); wasEmpty && hwnd != 0 {
		postMessage.Call(hwnd, wmPosted, 0, 0)
	}
}

func (w *Window) Invalidate() {
	if hwnd := w.HWND(); hwnd != 0 {
		invalidateRect.Call(hwnd, 0, 0)
	}
}

func (w *Window) Close() {
	w.queueMu.Lock()
	if !w.started {
		w.closed = true
		w.queue = nil
		w.queueMu.Unlock()
		return
	}
	w.queueMu.Unlock()
	// Queue the request even while Run is still creating the HWND.
	w.Post(func() {
		if hwnd := w.HWND(); hwnd != 0 {
			w.handleClose(hwnd)
		}
	})
}

func (w *Window) Run() error {
	w.queueMu.Lock()
	if w.started {
		w.queueMu.Unlock()
		return errors.New("window Run can only be called once")
	}
	if w.closed {
		w.queueMu.Unlock()
		return nil
	}
	w.started = true
	w.queueMu.Unlock()
	defer w.stopQueue()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return w.run(true)
}

func (w *Window) run(visible bool) error {
	dpiContext := ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	setProcessDPI.Call(dpiContext)
	oldContext, _, err := setThreadDPI.Call(dpiContext)
	if oldContext == 0 {
		return fmt.Errorf("SetThreadDpiAwarenessContext: %w", err)
	}
	defer setThreadDPI.Call(oldContext)
	if err := ensureWindowClass(); err != nil {
		return err
	}
	dpi, _, _ := systemDPI.Call()
	dpi = max(96, dpi)
	winW, winH := uintptr(1120*dpi/96), uintptr(780*dpi/96)
	title := windows.StringToUTF16Ptr("Kirameki")
	const defaultPosition = 0x80000000
	hwnd, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)), windowStyle,
		defaultPosition, defaultPosition, winW, winH,
		0, 0, windowClass.module, 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW: %w", err)
	}
	windowsByHandle.Store(hwnd, w)
	w.hwnd.Store(hwnd)
	m := dwmMargins{bottom: 1}
	dwmExtendFrame.Call(hwnd, uintptr(unsafe.Pointer(&m)))
	setWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpFrameChanged|swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate)
	defer func() {
		if w.HWND() != 0 {
			destroyWindow.Call(hwnd)
		}
		w.clearThumbnails()
		w.themes.Destroy()
		w.device.Release()
		w.device = nil
	}()
	w.updateDPI(hwnd)
	w.readSystemSettings()
	w.width, w.height = getClientSize(hwnd)
	if err := w.initGraphics(hwnd); err != nil {
		return err
	}
	// Windows sends WM_ACTIVATE when it brings the window to the front. One
	// started behind another window never gets it, so it starts held.
	w.inactive = true
	if visible {
		showWindow.Call(hwnd, 5) // SW_SHOW
	}
	w.drainQueue()
	w.Invalidate()
	for w.HWND() != 0 && w.runErr == nil {
		var m message
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&m)), hwnd, 0, 0)
		switch int32(result) {
		case -1:
			return fmt.Errorf("GetMessageW: %w", err)
		case 0:
			return nil
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	return w.runErr
}

func (w *Window) stopQueue() {
	w.queueMu.Lock()
	w.closed = true
	w.queue = nil
	w.queueMu.Unlock()
}

func ensureWindowClass() error {
	windowClass.once.Do(func() {
		module, _, err := getModuleHandle.Call(0)
		if module == 0 {
			windowClass.err = fmt.Errorf("GetModuleHandleW: %w", err)
			return
		}
		cursor, _, _ := loadCursor.Call(0, 32512) // IDC_ARROW
		// Icon resource 1 comes from rsrc_windows_amd64.syso in the main package.
		// A binary without it (a test binary) gets 0 here and Windows' default icon.
		const appIconID, imageIcon, smIconSize, lrDefaultSize, lrShared = 1, 1, 49, 0x40, 0x8000
		icon, _, _ := loadImage.Call(module, appIconID, imageIcon, 0, 0, lrDefaultSize|lrShared)
		small, _, _ := systemMetrics.Call(smIconSize)
		smallIcon, _, _ := loadImage.Call(module, appIconID, imageIcon, small, small, lrShared)
		wc := windowClassEx{style: 0x0008, windowProc: windowProcAddr, instance: module, icon: icon, cursor: cursor, className: className, smallIcon: smallIcon}
		wc.size = uint32(unsafe.Sizeof(wc))
		if atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
			windowClass.err = fmt.Errorf("RegisterClassExW: %w", err)
			return
		}
		windowClass.module = module
	})
	return windowClass.err
}

func (w *Window) initGraphics(hwnd uintptr) error {
	id := w.state.ActiveTheme
	if id == "" {
		id = w.themes.ActiveID()
	}
	w.clearThumbnails()
	w.themes.Destroy()
	w.device.Release()
	device, err := newDevice(hwnd, w.width, w.height, true)
	if err != nil {
		return err
	}
	w.device = device
	if id == "" || w.themes.factories[id] == nil {
		id = "placeholder"
	}
	if err := w.themes.Switch(id, device); err != nil {
		if fallbackErr := w.themes.Switch("placeholder", device); fallbackErr != nil {
			return errors.Join(err, fallbackErr)
		}
	}
	w.state.ActiveTheme = w.themes.ActiveID()
	applyThemeChrome(hwnd, w.state.ActiveTheme, w.state.Fullscreen)
	return nil
}

// SwitchTheme changes the active theme. Call it on the UI thread, for example
// in a Post callback. A failed switch tries to restore the previous theme.
func (w *Window) SwitchTheme(id string) error {
	if w.device == nil {
		return errors.New("theme switching requires a running window")
	}
	old := w.themes.ActiveID()
	err := w.themes.Switch(id, w.device)
	if err != nil && w.themes.Active() == nil {
		if restoreErr := w.themes.Switch(old, w.device); restoreErr != nil {
			err = errors.Join(err, restoreErr, w.themes.Switch("placeholder", w.device))
		}
	}
	w.state.ActiveTheme = w.themes.ActiveID()
	applyThemeChrome(w.HWND(), w.state.ActiveTheme, w.state.Fullscreen)
	w.phase, w.phaseCycle = 0, 0
	if w.themes.Active() != nil && w.width > 0 && w.height > 0 {
		l := w.themes.Active().Layout(w.state, float32(w.width), float32(w.height), w.dpi)
		if clamped := clampScroll(w.state.ScrollY, l.MaxScrollY); clamped != w.state.ScrollY {
			w.state.ScrollY = clamped
			l = w.themes.Active().Layout(w.state, float32(w.width), float32(w.height), w.dpi)
		}
		w.layout = l
	} else {
		w.state.ScrollY = 0
		w.layout = LayoutResult{}
	}
	w.Invalidate()
	if err == nil && old != id && w.callbacks.OnSwitchTheme != nil {
		w.callbacks.OnSwitchTheme(id)
	}
	return err
}

// SetThumbnail decodes an encoded image on the UI thread into the bounded
// LRU thumbnail bitmap cache and triggers a repaint.
func (w *Window) SetThumbnail(key string, encoded []byte) {
	if w == nil || key == "" || len(encoded) == 0 {
		return
	}
	buf := append([]byte(nil), encoded...)
	w.Post(func() {
		w.setThumbnailOnUI(key, buf)
	})
}

func (w *Window) setThumbnailOnUI(key string, encoded []byte) {
	if w.closing || w.device == nil || key == "" || len(encoded) == 0 {
		return
	}
	if w.thumbOrder == nil {
		w.thumbOrder = list.New()
	}
	if w.thumbs == nil {
		w.thumbs = make(map[string]*list.Element)
	}
	if w.thumbLookup == nil {
		w.thumbLookup = make(map[string]*Bitmap)
	}
	if elem := w.thumbs[key]; elem != nil {
		w.thumbOrder.MoveToFront(elem)
		return
	}
	bmp, err := w.device.BitmapFromBytes(encoded)
	if err != nil || bmp == nil {
		return
	}
	elem := w.thumbOrder.PushFront(&thumbCacheEntry{key: key, bmp: bmp})
	w.thumbs[key] = elem
	w.thumbLookup[key] = bmp
	limit := maxThumbCache
	if w.state.ThumbsMax {
		limit /= 2
	}
	for w.thumbOrder.Len() > limit {
		back := w.thumbOrder.Back()
		if back == nil {
			break
		}
		evicted := w.thumbOrder.Remove(back).(*thumbCacheEntry)
		delete(w.thumbs, evicted.key)
		delete(w.thumbLookup, evicted.key)
		evicted.bmp.Release()
	}
}

func (w *Window) clearThumbnails() {
	for _, elem := range w.thumbs {
		entry := elem.Value.(*thumbCacheEntry)
		entry.bmp.Release()
	}
	if w.thumbOrder != nil {
		w.thumbOrder.Init()
	}
	clear(w.thumbs)
	clear(w.thumbLookup)
}

func (w *Window) drainQueue() {
	w.queueMu.Lock()
	queue := w.queue
	w.queue = nil
	w.queueMu.Unlock()
	for _, fn := range queue {
		if w.closing {
			break
		}
		fn()
	}
	w.Invalidate()
}

func windowProc(hwnd uintptr, kind uint32, a, b uintptr) uintptr {
	if value, ok := windowsByHandle.Load(hwnd); ok {
		if result, handled := value.(*Window).dispatch(hwnd, kind, a, b); handled {
			return result
		}
	}
	result, _, _ := defWindowProc.Call(hwnd, uintptr(kind), a, b)
	return result
}

func (w *Window) dispatch(hwnd uintptr, kind uint32, a, b uintptr) (uintptr, bool) {
	switch kind {
	case wmKeyDown, wmChar, wmMouseMove, wmButtonDown, wmButtonUp, wmLButtonDblClk, wmMouseWheel:
		w.noteInput(time.Now())
	}
	switch kind {
	case wmPosted:
		w.drainQueue()
	case wmClose:
		w.handleClose(hwnd)
	case wmDestroy:
		w.closing = true
		w.stopQueue()
		w.updateTimer(hwnd, 0)
		w.disconnectUIA(hwnd)
		w.placeStage(Rect{})
		if w.callbacks.OnClose != nil {
			w.callbacks.OnClose()
		}
	case wmNCDestroy:
		windowsByHandle.Delete(hwnd)
		w.hwnd.Store(0)
		return 0, false
	case wmPaint:
		var ps paintStruct
		beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		w.paint(hwnd)
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	case wmEraseBackground:
		return 1, true
	case wmActivate:
		// LOWORD(wParam) is WA_INACTIVE (0) when another window takes the front.
		w.inactive = uint16(a) == 0
		if !w.inactive {
			w.Invalidate()
		}
		return 0, false
	case wmSize:
		w.minimized = a == 1
		w.width, w.height = getClientSize(hwnd)
		if w.minimized {
			w.updateTimer(hwnd, 0)
			w.placeStage(Rect{})
		} else {
			w.Invalidate()
		}
	case wmDPIChanged:
		dpi := uint16(a)
		if dpi != 0 {
			w.dpi = float32(dpi) / 96
		}
		if b != 0 {
			rect := *(*winRect)(nativePointer(b))
			setWindowPos.Call(hwnd, 0, uintptr(rect.left), uintptr(rect.top), uintptr(rect.right-rect.left), uintptr(rect.bottom-rect.top), 0x14)
		}
		w.Invalidate()
	case wmSettingChange:
		w.readSystemSettings()
		w.Invalidate()
		return 0, false
	case wmSetCursor:
		if uint16(b) == htClient {
			return w.setClientCursor(hwnd), true
		}
		return 0, false
	case wmTimer:
		if a != animationTimer {
			return 0, false
		}
		w.Invalidate()
	case wmKeyDown:
		return 0, w.keyDown(hwnd, a)
	case wmChar:
		return 0, w.character(a)
	case wmIMEStart, wmIMEComposition, wmIMEEnd, wmIMEChar:
		return 0, w.imeMessage(hwnd, kind, b)
	case wmMouseMove, wmButtonDown, wmButtonUp, wmLButtonDblClk, wmMouseWheel, wmMouseLeave, wmCaptureChanged:
		w.mouse(hwnd, kind, a, b)
	case wmKillFocus:
		w.highSurrogate = 0
		w.cancelIME(hwnd)
		return 0, false
	case wmGetObject:
		return w.getUIA(hwnd, a, b)
	case wmNCCalcSize:
		if a == 0 {
			return 0, false
		}
		if (w.state == nil || !w.state.Fullscreen) && b != 0 {
			if zoomed, _, _ := isZoomed.Call(hwnd); zoomed != 0 {
				mon, _, _ := monitorFromWin.Call(hwnd, monitorDefaultToNearest)
				var mi monitorInfo
				mi.size = uint32(unsafe.Sizeof(mi))
				if ok, _, _ := getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
					params := (*ncCalcSizeParams)(nativePointer(b))
					params.rects[0] = mi.work
				}
			}
		}
		return 0, true
	case wmNCHitTest:
		return w.ncHitTest(hwnd, b), true
	default:
		return 0, false
	}
	return 0, true
}

func themeChromeStyle(id string) (corner uint32, border uint32) {
	// DWMWA_BORDER_COLOR expects a Win32 COLORREF (0x00BBGGRR) matching each skin rim.
	switch id {
	case "ember-hifi":
		return dwmwcDoNotRound, 0x00364c8c
	case "msn-98":
		return dwmwcDoNotRound, 0x00b06a5a
	case "ava-aurora":
		return dwmwcRound, 0x00595724
	case "yahoo-messenger":
		return dwmwcRound, 0x00a93b5e
	case "msn-live":
		return dwmwcRound, 0x00664a16
	default: // uika-velvet and fallback
		return dwmwcRound, 0x00384659
	}
}

func applyThemeChrome(hwnd uintptr, id string, fullscreen bool) {
	if hwnd == 0 {
		return
	}
	corner, border := themeChromeStyle(id)
	if fullscreen {
		corner = dwmwcDoNotRound
	}
	dwmSetWindowAttr.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&corner)), 4)
	dwmSetWindowAttr.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&border)), 4)
}

// ToggleFullscreen switches native monitor-filling fullscreen on the UI thread.
func (w *Window) ToggleFullscreen() {
	if w == nil {
		return
	}
	w.Post(func() {
		if w.state != nil {
			w.setFullscreen(!w.state.Fullscreen)
		}
	})
}

func (w *Window) setFullscreen(on bool) {
	if w.state == nil || w.state.Fullscreen == on {
		return
	}
	hwnd := w.HWND()
	if hwnd == 0 {
		w.state.Fullscreen = on
		return
	}
	if on {
		w.wasZoomed = false
		if zoomed, _, _ := isZoomed.Call(hwnd); zoomed != 0 {
			w.wasZoomed = true
		}
		w.savedStyle, _, _ = getWindowLongPtr.Call(hwnd, gwlStyle)
		if !w.wasZoomed {
			getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&w.savedRect)))
		}
		w.state.Fullscreen = true
		w.state.SettingsOpen = false
		w.state.KeysOpen = false
		w.closeOmnibox(hwnd)
		fsStyle := (w.savedStyle &^ (windowStyle | wsMaximize)) | wsPopup | wsVisible | wsClipChildren
		setWindowLongPtr.Call(hwnd, gwlStyle, fsStyle)
		mon, _, _ := monitorFromWin.Call(hwnd, monitorDefaultToNearest)
		var mi monitorInfo
		mi.size = uint32(unsafe.Sizeof(mi))
		if ok, _, _ := getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			mr := mi.monitor
			setWindowPos.Call(hwnd, 0, uintptr(mr.left), uintptr(mr.top),
				uintptr(mr.right-mr.left), uintptr(mr.bottom-mr.top),
				swpNoOwnerZOrder|swpFrameChanged)
		}
	} else {
		w.state.Fullscreen = false
		restoreStyle := (w.savedStyle &^ wsMaximize) | windowStyle | wsVisible
		if w.savedStyle == 0 {
			restoreStyle = windowStyle | wsVisible
		}
		setWindowLongPtr.Call(hwnd, gwlStyle, restoreStyle)
		if w.wasZoomed {
			showWindow.Call(hwnd, swMaximize)
			mon, _, _ := monitorFromWin.Call(hwnd, monitorDefaultToNearest)
			var mi monitorInfo
			mi.size = uint32(unsafe.Sizeof(mi))
			if ok, _, _ := getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
				wr := mi.work
				setWindowPos.Call(hwnd, 0, uintptr(wr.left), uintptr(wr.top),
					uintptr(wr.right-wr.left), uintptr(wr.bottom-wr.top),
					swpNoZOrder|swpNoOwnerZOrder|swpFrameChanged)
			}
		} else if w.savedRect.right > w.savedRect.left && w.savedRect.bottom > w.savedRect.top {
			sr := w.savedRect
			setWindowPos.Call(hwnd, 0, uintptr(sr.left), uintptr(sr.top),
				uintptr(sr.right-sr.left), uintptr(sr.bottom-sr.top),
				swpNoZOrder|swpNoOwnerZOrder|swpFrameChanged)
		} else {
			setWindowPos.Call(hwnd, 0, 0, 0, 0, 0,
				swpFrameChanged|swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate)
		}
	}
	applyThemeChrome(hwnd, w.state.ActiveTheme, w.state.Fullscreen)
	w.Invalidate()
}

func (w *Window) setClientCursor(hwnd uintptr) uintptr {
	if w.cursorArrow == 0 {
		w.cursorArrow, _, _ = loadCursor.Call(0, idcArrow)
		w.cursorIBeam, _, _ = loadCursor.Call(0, idcIBeam)
		w.cursorHand, _, _ = loadCursor.Call(0, idcHand)
	}
	cursor := w.cursorArrow
	if w.state != nil && !w.state.Fullscreen {
		var pt winPoint
		if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
			screenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
			hit := hitAt(w.layout.Hits, float32(pt.x), float32(pt.y))
			switch {
			case hit.Kind == HitOmnibox:
				cursor = w.cursorIBeam
			case hit.ID != "":
				cursor = w.cursorHand
			}
		}
	}
	if cursor != 0 {
		setCursor.Call(cursor)
	}
	return 1
}

func (w *Window) ncHitTest(hwnd, lParam uintptr) uintptr {
	if w.state != nil && w.state.Fullscreen {
		return htClient
	}
	sx := int32(int16(uint16(lParam)))
	sy := int32(int16(uint16(lParam >> 16)))
	if zoomed, _, _ := isZoomed.Call(hwnd); zoomed == 0 {
		var wr winRect
		if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); ok != 0 {
			edge := int32(max(float32(6), 8*w.dpi))
			left := sx >= wr.left && sx < wr.left+edge
			right := sx <= wr.right && sx > wr.right-edge
			top := sy >= wr.top && sy < wr.top+edge
			bottom := sy <= wr.bottom && sy > wr.bottom-edge
			switch {
			case top && left:
				return htTopLeft
			case top && right:
				return htTopRight
			case bottom && left:
				return htBottomLeft
			case bottom && right:
				return htBottomRight
			case left:
				return htLeft
			case right:
				return htRight
			case top:
				return htTop
			case bottom:
				return htBottom
			}
		}
	}
	pt := winPoint{x: sx, y: sy}
	screenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	cx, cy := float32(pt.x), float32(pt.y)
	if hit := hitAt(w.layout.Hits, cx, cy); hit.ID != "" {
		return htClient
	}
	if w.state != nil && w.state.SettingsOpen && w.layout.SettingsRect.Contains(cx, cy) {
		return htClient
	}
	if w.layout.CaptionRect.Contains(cx, cy) {
		return htCaption
	}
	return htClient
}

func (w *Window) handleClose(hwnd uintptr) {
	if !w.closing {
		w.closing = true
		destroyWindow.Call(hwnd)
	}
}

func (w *Window) updateDPI(hwnd uintptr) {
	if dpi, _, _ := windowDPI.Call(hwnd); dpi != 0 {
		w.dpi = float32(dpi) / 96
	}
}

func getClientSize(hwnd uintptr) (uint32, uint32) {
	var r winRect
	clientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return uint32(max(0, r.right-r.left)), uint32(max(0, r.bottom-r.top))
}

func (w *Window) readSystemSettings() {
	var animation int32
	if ok, _, _ := systemParameters.Call(0x1042, 0, uintptr(unsafe.Pointer(&animation)), 0); ok != 0 {
		w.state.ReducedMotion = animation == 0
	}
	hc := struct {
		size, flags uint32
		scheme      *uint16
	}{}
	hc.size = uint32(unsafe.Sizeof(hc))
	if ok, _, _ := systemParameters.Call(0x0042, uintptr(hc.size), uintptr(unsafe.Pointer(&hc)), 0); ok != 0 {
		w.state.HighContrast = hc.flags&1 != 0
	}
}

func (w *Window) paint(hwnd uintptr) {
	if w.closing || w.minimized || w.device == nil || w.width == 0 || w.height == 0 {
		return
	}
	err := w.paintFrame(hwnd)
	var hr hresultError
	if errors.As(err, &hr) && (hr.code == 0x8899000c || hr.code == 0x887a0005 || hr.code == 0x887a0007) {
		if recoverErr := w.initGraphics(hwnd); recoverErr != nil {
			err = errors.Join(err, recoverErr)
		} else {
			err = w.paintFrame(hwnd)
		}
	}
	if err != nil {
		w.runErr = err
	}
}

func (w *Window) paintFrame(hwnd uintptr) error {
	if err := w.device.Resize(w.width, w.height); err != nil {
		return err
	}
	theme := w.themes.Active()
	if theme == nil {
		return nil
	}
	now := time.Now()
	if w.state.Fullscreen && w.state.View != ViewWatch {
		w.setFullscreen(false)
	}
	w.layout = frameLayout(theme, w.state, float32(w.width), float32(w.height), w.dpi)
	stage := w.layout.StageRect
	if w.state.View == ViewWatch && w.state.Transition != nil {
		if w.state.Transition.Start.IsZero() {
			w.state.Transition.Start = now
		}
		w.state.Transition.To = stage
		if _, done := w.state.Transition.Current(now, w.state.ReducedMotion); done || stage.W == 0 {
			w.state.Transition = nil
		} else {
			stage = Rect{}
		}
	}
	if stage.W == 0 {
		w.placeStage(stage)
	}
	ambient := w.advancePhase(now, theme.CycleSeconds())
	draw := &DrawCtx{Device: w.device, Now: now, thumbs: w.thumbLookup, missing: map[string]bool{}}
	if err := w.device.impl.(*nativeDevice).frame(func() {
		theme.Draw(draw, w.state, w.layout, w.phase)
		for draw.clips > 0 {
			draw.PopClip()
		}
	}); err != nil {
		return err
	}
	w.placeStage(stage)
	w.askForThumbnails(draw.missing, now)
	w.updateTimer(hwnd, frameInterval(ambient, w.state.View == ViewWatch && w.state.Transition != nil))
	return nil
}

// thumbRetry is how long the window waits before asking again for a
// thumbnail it drew without.
const thumbRetry = 5 * time.Second

// askForThumbnails passes the keys a frame drew without to OnThumbsMissing,
// each at most once per thumbRetry, so a thumbnail that was evicted, lost with
// the graphics device or failed to download comes back once it is on screen.
func (w *Window) askForThumbnails(missing map[string]bool, now time.Time) {
	if len(missing) == 0 || w.callbacks.OnThumbsMissing == nil {
		return
	}
	if w.thumbAsked == nil {
		w.thumbAsked = make(map[string]time.Time)
	}
	var keys []string
	for key := range missing {
		if at, ok := w.thumbAsked[key]; ok && now.Sub(at) < thumbRetry {
			continue
		}
		w.thumbAsked[key] = now
		keys = append(keys, key)
	}
	if len(w.thumbAsked) > 4*maxThumbCache {
		for key, at := range w.thumbAsked {
			if now.Sub(at) >= thumbRetry {
				delete(w.thumbAsked, key)
			}
		}
	}
	if len(keys) > 0 {
		slices.Sort(keys)
		w.callbacks.OnThumbsMissing(keys)
	}
}

func (w *Window) advancePhase(now time.Time, cycle float32) bool {
	if w.lastInput.IsZero() {
		w.lastInput = now
	}
	running := cycle > 0 && !w.state.ReducedMotion && !w.state.Playback.Playing && !w.inactive &&
		now.Sub(w.lastInput) < ambientIdle
	if w.phaseCycle != cycle {
		w.phase, w.phaseCycle = 0, cycle
		w.lastFrame = time.Time{}
	}
	if running {
		if !w.lastFrame.IsZero() {
			delta := min(float32(now.Sub(w.lastFrame).Seconds()), 0.1)
			w.phase += delta / cycle
			w.phase -= float32(int(w.phase))
		}
		w.lastFrame = now
	} else {
		w.lastFrame = time.Time{}
	}
	if w.state.ReducedMotion {
		w.phase = 0
	}
	return running
}

func (w *Window) placeStage(r Rect) {
	if !w.stageKnown || w.stage != r {
		w.stage, w.stageKnown = r, true
		if w.callbacks.OnStageRect != nil {
			w.callbacks.OnStageRect(r)
		}
	}
}

// Frame intervals in milliseconds. The ambient drift takes 10-18 s a cycle,
// so about 15 frames a second keep it smooth; a full redraw at 60 Hz cost an
// idle window about 60% of a core. The watch transition moves fast and keeps
// the full rate.
const (
	ambientInterval    = 66
	transitionInterval = 16
)

// ambientIdle is how long the drift runs after the last mouse or keyboard
// input. A window left on screen then stops redrawing until it is used again.
const ambientIdle = time.Minute

// noteInput records mouse or keyboard input, and asks for a frame when the
// drift had stopped for lack of it.
func (w *Window) noteInput(now time.Time) {
	idle := !w.lastInput.IsZero() && now.Sub(w.lastInput) >= ambientIdle
	w.lastInput = now
	if idle {
		w.Invalidate()
	}
}

// frameInterval is how often the window must redraw: 0 when nothing moves.
func frameInterval(ambient, transition bool) uint32 {
	switch {
	case transition:
		return transitionInterval
	case ambient:
		return ambientInterval
	}
	return 0
}

// updateTimer runs the animation timer at interval ms, or stops it for 0.
// SetTimer with the same id replaces the interval of a running timer.
func (w *Window) updateTimer(hwnd uintptr, interval uint32) {
	if interval == w.timer {
		return
	}
	if interval > 0 {
		if ok, _, _ := setTimer.Call(hwnd, animationTimer, uintptr(interval), 0); ok != 0 {
			w.timer = interval
		} else {
			w.timer = 0
		}
	} else {
		killTimer.Call(hwnd, animationTimer)
		w.timer = 0
	}
}
