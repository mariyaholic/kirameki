//go:build windows

package signin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"

	"github.com/mariyaholic/kirameki/internal/yt"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	getModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	registerClassExW = user32.NewProc("RegisterClassExW")
	createWindowExW  = user32.NewProc("CreateWindowExW")
	destroyWindowW   = user32.NewProc("DestroyWindow")
	defWindowProcW   = user32.NewProc("DefWindowProcW")
	getMessageW      = user32.NewProc("GetMessageW")
	translateMsgW    = user32.NewProc("TranslateMessage")
	dispatchMsgW     = user32.NewProc("DispatchMessageW")
	postMessageW     = user32.NewProc("PostMessageW")
	postQuitMessageW = user32.NewProc("PostQuitMessage")
	showWindowW      = user32.NewProc("ShowWindow")
	loadCursorW      = user32.NewProc("LoadCursorW")
	setTimerW        = user32.NewProc("SetTimer")
	killTimerW       = user32.NewProc("KillTimer")
	getClientRectW   = user32.NewProc("GetClientRect")
	coInitializeEx   = windows.NewLazySystemDLL("ole32.dll").NewProc("CoInitializeEx")
	coUninitialize   = windows.NewLazySystemDLL("ole32.dll").NewProc("CoUninitialize")

	signInClassName = windows.StringToUTF16Ptr("Kirameki.SignIn")
	signInWndProc   = windows.NewCallback(signInWindowProc)
	signInClassOnce struct {
		once   sync.Once
		module uintptr
		err    error
	}
	signInWindows sync.Map

	iidICoreWebView2_2 = guid("{9E8F0CF8-E670-4B5E-B2BC-73E061E3184C}")
	iidUnknown         = guid("{00000000-0000-0000-C000-000000000046}")
	iidCookieHandler   = guid(cookieHandlerIIDString)

	cookieHandlerVtbl = [4]uintptr{
		windows.NewCallback(cookieHandlerQueryInterface),
		windows.NewCallback(cookieHandlerAddRef),
		windows.NewCallback(cookieHandlerRelease),
		windows.NewCallback(cookieHandlerInvoke),
	}
	cookieHandlers sync.Map
	nextHandlerID  atomic.Uintptr
)

const (
	wmDestroy          = 0x0002
	wmSize             = 0x0005
	wmClose            = 0x0010
	wmTimer            = 0x0113
	wmAppCancel        = 0x8002
	pollCookiesTimer   = 1
	wsOverlappedWindow = 0x00cf0000
	swShow             = 5
	swHide             = 0
	cwUseDefault       = 0x80000000
)

type wndClassEx struct {
	size, style                        uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	smallIcon                          uintptr
}

type winMsg struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	pt             struct{ x, y int32 }
	private        uint32
}

type comObj struct{ vtbl *[96]uintptr }

//go:uintptrescapes
func (o *comObj) call(slot int, args ...uintptr) uintptr {
	var argv [16]uintptr
	argv[0] = uintptr(unsafe.Pointer(o))
	n := copy(argv[1:], args)
	r, _, _ := syscall.SyscallN(o.vtbl[slot], argv[:n+1]...)
	runtime.KeepAlive(o)
	return r
}

func (o *comObj) release() {
	if o != nil {
		o.call(2)
	}
}

func guid(s string) windows.GUID {
	id, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return id
}

// SignIn opens a WebView2 sign-in window on Google Accounts, captures Kirameki's
// YouTube and Google cookies once authenticated, saves them to store, and tears
// down WebView2 immediately.
func SignIn(ctx context.Context, store *yt.SessionStore, profileDir string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if _, err := webviewloader.GetInstalledVersion(); err != nil {
		return false, errors.New("WebView2 runtime is not installed")
	}
	return runCookieSession(ctx, store, profileDir, true)
}

func importProfileCookies(ctx context.Context, store *yt.SessionStore, profileDir string) (bool, error) {
	if _, err := webviewloader.GetInstalledVersion(); err != nil {
		return false, nil
	}
	return runCookieSession(ctx, store, profileDir, false)
}

type signInSession struct {
	hwnd            uintptr
	chromium        *edge.Chromium
	store           *yt.SessionStore
	interactive     bool
	embedding       bool
	cancelRequested bool
	checking        bool
	signedIn        bool
	finished        bool
	activeMgr       *comObj
	err             error
	pin             runtime.Pinner
}

func runCookieSession(ctx context.Context, store *yt.SessionStore, profileDir string, interactive bool) (bool, error) {
	type result struct {
		ok  bool
		err error
	}
	done := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hr, _, _ := coInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
		if int32(hr) >= 0 {
			defer coUninitialize.Call()
		}

		if err := ensureSignInClass(); err != nil {
			done <- result{false, err}
			return
		}
		sess := &signInSession{
			store:       store,
			interactive: interactive,
		}
		var style uintptr = wsOverlappedWindow
		var w, h uintptr = 540, 720
		var x, y uintptr = cwUseDefault, cwUseDefault
		if !interactive {
			w, h = 320, 240
			x, y = 0, 0
		}
		title := windows.StringToUTF16Ptr("Sign in to YouTube - Kirameki")
		hwnd, _, err := createWindowExW.Call(0, uintptr(unsafe.Pointer(signInClassName)), uintptr(unsafe.Pointer(title)),
			style, x, y, w, h, 0, 0, signInClassOnce.module, 0)
		if hwnd == 0 {
			done <- result{false, fmt.Errorf("create sign-in window: %w", err)}
			return
		}
		sess.hwnd = hwnd
		signInWindows.Store(hwnd, sess)
		defer func() {
			signInWindows.Delete(hwnd)
			sess.pin.Unpin()
		}()

		if interactive {
			showWindowW.Call(hwnd, swShow)
		} else {
			showWindowW.Call(hwnd, swHide)
		}

		chromium := edge.NewChromium()
		chromium.DataPath = profileDir
		sess.chromium = chromium
		chromium.NavigationCompletedCallback = func(sender *edge.ICoreWebView2, _ *edge.ICoreWebView2NavigationCompletedEventArgs) {
			if sess.finished {
				return
			}
			if !interactive || isYouTubeURL(webviewSource(sender)) {
				sess.checkCookies()
			}
		}

		stopWatch := context.AfterFunc(ctx, func() {
			postMessageW.Call(hwnd, wmAppCancel, 0, 0)
		})
		defer stopWatch()

		sess.embedding = true
		embedded := chromium.Embed(hwnd)
		sess.embedding = false
		if !embedded {
			sess.closeSession()
			var msg winMsg
			for {
				r, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(r) <= 0 {
					break
				}
				translateMsgW.Call(uintptr(unsafe.Pointer(&msg)))
				dispatchMsgW.Call(uintptr(unsafe.Pointer(&msg)))
			}
			done <- result{false, errors.New("failed to initialize WebView2")}
			return
		}
		if sess.cancelRequested || ctx.Err() != nil {
			sess.closeSession()
			var msg winMsg
			for {
				r, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(r) <= 0 {
					break
				}
				translateMsgW.Call(uintptr(unsafe.Pointer(&msg)))
				dispatchMsgW.Call(uintptr(unsafe.Pointer(&msg)))
			}
			err := ctx.Err()
			if err == nil {
				err = nil
			}
			done <- result{false, err}
			return
		}

		chromium.Resize()
		if interactive {
			chromium.Navigate(loginURL)
			setTimerW.Call(hwnd, pollCookiesTimer, 1000, 0)
		} else {
			chromium.Navigate("https://www.youtube.com/")
			setTimerW.Call(hwnd, pollCookiesTimer, 300, 0)
		}

		var msg winMsg
		for {
			r, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			translateMsgW.Call(uintptr(unsafe.Pointer(&msg)))
			dispatchMsgW.Call(uintptr(unsafe.Pointer(&msg)))
		}

		if !sess.signedIn && ctx.Err() != nil && sess.err == nil {
			sess.err = ctx.Err()
		}
		done <- result{sess.signedIn, sess.err}
	}()
	res := <-done
	return res.ok, res.err
}

func ensureSignInClass() error {
	signInClassOnce.once.Do(func() {
		mod, _, err := getModuleHandleW.Call(0)
		if mod == 0 {
			signInClassOnce.err = fmt.Errorf("GetModuleHandleW: %w", err)
			return
		}
		cursor, _, _ := loadCursorW.Call(0, 32512)
		wc := wndClassEx{
			wndProc:   signInWndProc,
			instance:  mod,
			cursor:    cursor,
			className: signInClassName,
		}
		wc.size = uint32(unsafe.Sizeof(wc))
		if atom, _, err := registerClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
			signInClassOnce.err = fmt.Errorf("RegisterClassExW: %w", err)
			return
		}
		signInClassOnce.module = mod
	})
	return signInClassOnce.err
}

func signInWindowProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	if v, ok := signInWindows.Load(hwnd); ok {
		s := v.(*signInSession)
		switch msg {
		case wmSize:
			if s.chromium != nil {
				s.chromium.Resize()
			}
			return 0
		case wmTimer:
			if wp == pollCookiesTimer && !s.finished {
				if !s.interactive {
					s.checkCookies()
				} else if s.chromium != nil {
					if ctrl := s.chromium.GetController(); ctrl != nil {
						ctrlObj := (*comObj)(unsafe.Pointer(ctrl))
						var wv *edge.ICoreWebView2
						ctrlObj.call(25, uintptr(unsafe.Pointer(&wv))) // GetCoreWebView2
						if wv != nil {
							src := webviewSource(wv)
							(*comObj)(unsafe.Pointer(wv)).release()
							if isYouTubeURL(src) {
								s.checkCookies()
							}
						}
					}
				}
			}
			return 0
		case wmAppCancel, wmClose:
			if s.embedding || (s.chromium != nil && s.chromium.GetController() == nil) {
				s.cancelRequested = true
				return 0
			}
			s.closeSession()
			return 0
		case wmDestroy:
			killTimerW.Call(hwnd, pollCookiesTimer)
			postQuitMessageW.Call(0)
			return 0
		}
	}
	r, _, _ := defWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func (s *signInSession) releaseActiveMgr() {
	if s.activeMgr != nil {
		s.activeMgr.release()
		s.activeMgr = nil
	}
}

func (s *signInSession) closeSession() {
	if s.finished {
		return
	}
	s.finished = true
	killTimerW.Call(s.hwnd, pollCookiesTimer)
	s.releaseActiveMgr()
	if s.chromium != nil {
		if ctrl := s.chromium.GetController(); ctrl != nil {
			(*comObj)(unsafe.Pointer(ctrl)).call(24) // Close
		}
		s.chromium = nil
	}
	destroyWindowW.Call(s.hwnd)
}

func (s *signInSession) checkCookies() {
	if s.checking || s.finished || s.chromium == nil {
		return
	}
	ctrl := s.chromium.GetController()
	if ctrl == nil {
		return
	}
	var wv *edge.ICoreWebView2
	hr := (*comObj)(unsafe.Pointer(ctrl)).call(25, uintptr(unsafe.Pointer(&wv))) // GetCoreWebView2
	if int32(hr) < 0 || wv == nil {
		return
	}
	wvObj := (*comObj)(unsafe.Pointer(wv))
	defer wvObj.release()

	var wv2 *comObj
	hr = wvObj.call(0, uintptr(unsafe.Pointer(&iidICoreWebView2_2)), uintptr(unsafe.Pointer(&wv2)))
	if int32(hr) < 0 || wv2 == nil {
		return
	}
	defer wv2.release()

	var mgr *comObj
	hr = wv2.call(66, uintptr(unsafe.Pointer(&mgr))) // ICoreWebView2_2::get_CookieManager
	if int32(hr) < 0 || mgr == nil {
		return
	}

	s.checking = true
	s.activeMgr = mgr
	var collected []yt.Cookie
	remaining := len(youtubeOrigins)
	var mu sync.Mutex
	finishOne := func(cookies []yt.Cookie) {
		mu.Lock()
		collected = append(collected, cookies...)
		remaining--
		done := remaining == 0
		mu.Unlock()
		if !done {
			return
		}
		s.releaseActiveMgr()
		s.checking = false
		if s.finished {
			return
		}
		filtered := filterCookies(collected, time.Now())
		if hasYouTubeAuth(filtered) {
			if s.store != nil {
				if err := s.store.Save(yt.Session{Cookies: filtered}); err != nil {
					s.err = err
					s.closeSession()
					return
				}
			}
			s.signedIn = true
			s.closeSession()
			return
		}
		if !s.interactive {
			s.closeSession()
		}
	}

	for _, origin := range youtubeOrigins {
		if err := getCookiesForOrigin(mgr, origin, finishOne); err != nil {
			finishOne(nil)
		}
	}
}

func webviewSource(wv *edge.ICoreWebView2) string {
	if wv == nil {
		return ""
	}
	var uriPtr *uint16
	hr := (*comObj)(unsafe.Pointer(wv)).call(4, uintptr(unsafe.Pointer(&uriPtr))) // GetSource
	if int32(hr) < 0 || uriPtr == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(uriPtr))
	return windows.UTF16PtrToString(uriPtr)
}

func isYouTubeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "www.youtube.com" || host == "youtube.com"
}

type cookieCallback struct {
	vtbl *[4]uintptr
	id   uintptr
	refs atomic.Int32
	done func([]yt.Cookie)
	pin  runtime.Pinner
}

func getCookiesForOrigin(mgr *comObj, origin string, done func([]yt.Cookie)) error {
	uriPtr, err := windows.UTF16PtrFromString(origin)
	if err != nil {
		return err
	}
	id := nextHandlerID.Add(1)
	cb := &cookieCallback{
		vtbl: &cookieHandlerVtbl,
		id:   id,
		done: done,
	}
	cb.refs.Store(1)
	cb.pin.Pin(cb)
	cb.pin.Pin(&cookieHandlerVtbl[0])
	cookieHandlers.Store(uintptr(unsafe.Pointer(cb)), cb)

	hr := mgr.call(5, uintptr(unsafe.Pointer(uriPtr)), uintptr(unsafe.Pointer(cb))) // GetCookies
	cookieHandlerRelease(uintptr(unsafe.Pointer(cb)))
	if int32(hr) < 0 {
		if v, ok := cookieHandlers.LoadAndDelete(uintptr(unsafe.Pointer(cb))); ok {
			v.(*cookieCallback).pin.Unpin()
		}
		return fmt.Errorf("ICoreWebView2CookieManager.GetCookies: 0x%08X", uint32(hr))
	}
	return nil
}

// nativePointer restores a pointer passed from a native COM callback.
func nativePointer(address uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&address))
}

func cookieHandlerQueryInterface(this, iid, out uintptr) uintptr {
	if out == 0 || iid == 0 {
		return 0x80004003
	}
	g := *(*windows.GUID)(nativePointer(iid))
	if g != iidUnknown && g != iidCookieHandler {
		*(*uintptr)(nativePointer(out)) = 0
		return 0x80004002
	}
	cookieHandlerAddRef(this)
	*(*uintptr)(nativePointer(out)) = this
	return 0
}

func cookieHandlerAddRef(this uintptr) uintptr {
	if v, ok := cookieHandlers.Load(this); ok {
		return uintptr(v.(*cookieCallback).refs.Add(1))
	}
	return 1
}

func cookieHandlerRelease(this uintptr) uintptr {
	if v, ok := cookieHandlers.Load(this); ok {
		cb := v.(*cookieCallback)
		refs := cb.refs.Add(-1)
		if refs <= 0 {
			cookieHandlers.Delete(this)
			cb.pin.Unpin()
			return 0
		}
		return uintptr(refs)
	}
	return 0
}

func cookieHandlerInvoke(this, hr, listPtr uintptr) uintptr {
	var cookies []yt.Cookie
	if int32(hr) >= 0 && listPtr != 0 {
		list := (*comObj)(nativePointer(listPtr))
		var count uint32
		if int32(list.call(3, uintptr(unsafe.Pointer(&count)))) >= 0 {
			for i := uint32(0); i < count; i++ {
				var c *comObj
				if int32(list.call(4, uintptr(i), uintptr(unsafe.Pointer(&c)))) >= 0 && c != nil {
					cookies = append(cookies, readWebViewCookie(c))
					c.release()
				}
			}
		}
	}
	if v, ok := cookieHandlers.Load(this); ok {
		cb := v.(*cookieCallback)
		if cb.done != nil {
			fn := cb.done
			cb.done = nil
			fn(cookies)
		}
	}
	return 0
}

func readWebViewCookie(c *comObj) yt.Cookie {
	var out yt.Cookie
	out.Name = readCookieBSTR(c, cookieSlotName)
	out.Value = readCookieBSTR(c, cookieSlotValue)
	out.Domain = readCookieBSTR(c, cookieSlotDomain)
	out.Path = readCookieBSTR(c, cookieSlotPath)
	var expires float64
	if int32(c.call(cookieSlotExpires, uintptr(unsafe.Pointer(&expires)))) >= 0 && expires > 0 {
		out.Expires = int64(expires)
	}
	var httpOnly int32
	if int32(c.call(cookieSlotIsHttpOnly, uintptr(unsafe.Pointer(&httpOnly)))) >= 0 {
		out.HTTPOnly = httpOnly != 0
	}
	var secure int32
	if int32(c.call(cookieSlotIsSecure, uintptr(unsafe.Pointer(&secure)))) >= 0 {
		out.Secure = secure != 0
	}
	var isSession int32
	if int32(c.call(cookieSlotIsSession, uintptr(unsafe.Pointer(&isSession)))) >= 0 && isSession != 0 {
		out.Expires = 0
	}
	return out
}

func readCookieBSTR(c *comObj, slot int) string {
	var ptr *uint16
	if int32(c.call(slot, uintptr(unsafe.Pointer(&ptr)))) < 0 || ptr == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(ptr))
	return windows.UTF16PtrToString(ptr)
}
