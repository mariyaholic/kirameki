//go:build windows

// Package host owns the child window mpv draws into. It is a plain STATIC
// control with a black rectangle style: the page sends the stage rectangle, the
// shell moves this window to match, and mpv renders inside it through --wid.
package host

import (
	"errors"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32      = windows.NewLazySystemDLL("user32.dll")
	kernel32    = windows.NewLazySystemDLL("kernel32.dll")
	procCreate  = user32.NewProc("CreateWindowExW")
	procPos     = user32.NewProc("SetWindowPos")
	procShow    = user32.NewProc("ShowWindow")
	procDestroy = user32.NewProc("DestroyWindow")
	procModule  = kernel32.NewProc("GetModuleHandleW")
	procChild   = user32.NewProc("GetWindow")
)

const (
	wsChild       = 0x40000000
	wsDisabled    = 0x08000000
	ssBlackRect   = 0x00000004
	swHide        = 0
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
	swpShowWindow = 0x0040
	gwChild       = 5
	// mpv creates its window as a child of the host. It needs a sane size even
	// before the page reports one, or the video output may fail to start.
	initialWidth  = 640
	initialHeight = 360
)

// Window is the child mpv draws into.
type Window struct {
	hwnd   uintptr
	parent uintptr
}

// New creates the child hidden inside parent, the Kirameki window.
func New(parent uintptr) (*Window, error) {
	if parent == 0 {
		return nil, errors.New("host: no parent window")
	}
	class, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		return nil, err
	}
	empty, _ := windows.UTF16PtrFromString("")
	instance, _, _ := procModule.Call(0)
	hwnd, _, e := procCreate.Call(
		0,
		uintptr(unsafe.Pointer(class)),
		uintptr(unsafe.Pointer(empty)),
		wsChild|wsDisabled|ssBlackRect,
		0, 0, initialWidth, initialHeight,
		parent,
		0,
		instance,
		0,
	)
	if hwnd == 0 {
		return nil, errors.New("host: cannot create the stage window: " + e.Error())
	}
	return &Window{hwnd: hwnd, parent: parent}, nil
}

// Handle is the HWND mpv receives through --wid.
func (w *Window) Handle() uintptr {
	if w == nil {
		return 0
	}
	return w.hwnd
}

// Place moves and shows the stage in physical pixels, relative to the client
// area of the Kirameki window. A zero or negative size hides it.
func (w *Window) Place(x, y, width, height float64) {
	if w == nil || w.hwnd == 0 {
		return
	}
	if width < 1 || height < 1 {
		procShow.Call(w.hwnd, swHide)
		return
	}
	w32, h32 := int32(math.Round(width)), int32(math.Round(height))
	procPos.Call(
		w.hwnd,
		0, // HWND_TOP: the stage sits above the WebView2 child
		uintptr(int32(math.Round(x))),
		uintptr(int32(math.Round(y))),
		uintptr(w32),
		uintptr(h32),
		swpNoActivate|swpShowWindow,
	)
	// mpv's window is a child of the host and does not follow its parent's
	// size on its own. Give it the host's client area after every move.
	if child, _, _ := procChild.Call(w.hwnd, gwChild); child != 0 {
		procPos.Call(child, 0, 0, 0, uintptr(w32), uintptr(h32),
			swpNoActivate|swpNoZOrder)
	}
}

// Destroy removes the stage. The parent also destroys it when the window
// closes; this is the explicit path.
func (w *Window) Destroy() {
	if w != nil && w.hwnd != 0 {
		procDestroy.Call(w.hwnd)
	}
}
