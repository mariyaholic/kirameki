//go:build windows

// Package winsys holds the Windows touches Kirameki needs: its link protocol,
// the clipboard, message boxes and the single-instance mutex.
package winsys

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procMessageBoxW      = user32.NewProc("MessageBoxW")
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procGetClipboardData = user32.NewProc("GetClipboardData")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalSize       = kernel32.NewProc("GlobalSize")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
)

// Scheme is the custom protocol the browser button opens.
const Scheme = "kirameki"

// RegisterProtocol makes kirameki: links open exe, for the current user only.
// It rewrites the command only when it changed, so a normal start is read-only.
func RegisterProtocol(exe string) error {
	want := `"` + exe + `" "%1"`
	if ProtocolTarget() == want {
		return nil
	}
	base := `Software\Classes\` + Scheme
	k, _, err := registry.CreateKey(registry.CURRENT_USER, base, registry.SET_VALUE)
	if err != nil {
		return err
	}
	k.SetStringValue("", "URL:Kirameki")
	k.SetStringValue("URL Protocol", "")
	k.Close()
	if ik, _, err := registry.CreateKey(registry.CURRENT_USER, base+`\DefaultIcon`, registry.SET_VALUE); err == nil {
		ik.SetStringValue("", `"`+exe+`",0`)
		ik.Close()
	}
	ck, _, err := registry.CreateKey(registry.CURRENT_USER, base+`\shell\open\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer ck.Close()
	return ck.SetStringValue("", want)
}

// ProtocolTarget returns the command registered for the scheme, or "".
func ProtocolTarget() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\`+Scheme+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue("")
	return v
}

const cfUnicodeText = 13

// ClipboardText returns the clipboard's text, or "".
func ClipboardText() string {
	if r, _, _ := procOpenClipboard.Call(0); r == 0 {
		return ""
	}
	defer procCloseClipboard.Call()
	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	size, _, _ := procGlobalSize.Call(h)
	if size < 2 || size > 1<<20 {
		return ""
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(h)
	buf := make([]uint16, size/2)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), p, size)
	for i, c := range buf {
		if c == 0 {
			buf = buf[:i]
			break
		}
	}
	return string(utf16.Decode(buf))
}

const (
	mbOK           = 0x0
	mbOKCancel     = 0x1
	mbIconQuestion = 0x20
	mbIconInfo     = 0x40
	mbIconWarning  = 0x30
	idOK           = 1
)

// Ask shows an OK/Cancel question and reports whether OK was chosen.
func Ask(title, text string) bool {
	return box(title, text, mbOKCancel|mbIconQuestion) == idOK
}

// Tell shows a message.
func Tell(title, text string, warning bool) {
	flags := uintptr(mbOK | mbIconInfo)
	if warning {
		flags = mbOK | mbIconWarning
	}
	box(title, text, flags)
}

func box(title, text string, flags uintptr) uintptr {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
	return r
}

var mutex windows.Handle

const slot = `Local\KiramekiShell`

// SingleInstance claims the per-user app slot. It returns false when another
// Kirameki already holds it.
func SingleInstance() bool {
	return claim(slot)
}

// claim is SingleInstance with an explicit name, so a test can use its own
// slot. CreateMutex reports an existing mutex as ERROR_ALREADY_EXISTS with a
// valid handle; that is the second launch, not a failure.
func claim(name string) bool {
	h, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(name))
	if h == 0 {
		return true // a broken mutex must not block playback
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		return false
	}
	mutex = h
	return true
}

// ReleaseSingleInstance gives up the slot, so the next launch opens a window.
func ReleaseSingleInstance() {
	if mutex != 0 {
		windows.CloseHandle(mutex)
		mutex = 0
	}
}

// OtherInstance reports whether another Kirameki holds the slot. Call it only
// after ReleaseSingleInstance; before that it finds this process's own slot.
func OtherInstance() bool {
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, windows.StringToUTF16Ptr(slot))
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

// Token returns 16 random bytes as hex, for the local UI.
func Token() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "kirameki"
	}
	return hex.EncodeToString(b)
}
