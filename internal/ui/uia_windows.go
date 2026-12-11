//go:build windows

package ui

import (
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	uiaCore               = windows.NewLazySystemDLL("UIAutomationCore.dll")
	uiaReturnProvider     = uiaCore.NewProc("UiaReturnRawElementProvider")
	uiaHostProvider       = uiaCore.NewProc("UiaHostProviderFromHwnd")
	uiaDisconnectProvider = uiaCore.NewProc("UiaDisconnectProvider")
	sysAllocString        = windows.NewLazySystemDLL("oleaut32.dll").NewProc("SysAllocString")

	iidUnknown                  = guid("{00000000-0000-0000-C000-000000000046}")
	iidRawElementProviderSimple = guid("{D6DD68D1-86FD-4332-8666-9ABEDEA2D24C}")
	uiaName                     = windows.StringToUTF16Ptr("Kirameki")
	uiaVtable                   = [...]uintptr{
		windows.NewCallback(providerQuery),
		windows.NewCallback(providerAddRef),
		windows.NewCallback(providerRelease),
		windows.NewCallback(providerOptions),
		windows.NewCallback(providerPattern),
		windows.NewCallback(providerProperty),
		windows.NewCallback(providerHost),
	}
)

const (
	uiaRootObjectID        = -25
	uiaElementNotAvailable = 0x80040201
	hresultPointer         = 0x80004003
	hresultNoInterface     = 0x80004002
)

type uiaProvider struct {
	vtbl uintptr
	refs atomic.Uint32
	hwnd atomic.Uintptr
}

// uiaVariant matches the Windows VARIANT header and largest union member.
type uiaVariant struct {
	kind     uint16
	reserved [3]uint16
	value    [2]uintptr
}

func (w *Window) getUIA(hwnd, wp, lp uintptr) (uintptr, bool) {
	if int32(lp) != uiaRootObjectID || w.closing || uiaReturnProvider.Find() != nil {
		return 0, false
	}
	if w.provider == nil {
		block, _, _ := globalAlloc.Call(0x40, unsafe.Sizeof(uiaProvider{})) // GMEM_FIXED | GMEM_ZEROINIT
		if block == 0 {
			return 0, false
		}
		w.provider = (*uiaProvider)(nativePointer(block))
		w.provider.vtbl = uintptr(unsafe.Pointer(&uiaVtable[0]))
		w.provider.refs.Store(1)
		w.provider.hwnd.Store(hwnd)
	}
	result, _, _ := uiaReturnProvider.Call(hwnd, wp, lp, uintptr(unsafe.Pointer(w.provider)))
	return result, true
}

func (w *Window) disconnectUIA(hwnd uintptr) {
	p := w.provider
	if p == nil {
		return
	}
	w.provider = nil
	p.hwnd.Store(0)
	if uiaDisconnectProvider.Find() == nil {
		uiaDisconnectProvider.Call(uintptr(unsafe.Pointer(p)))
	}
	uiaReturnProvider.Call(hwnd, 0, 0, 0)
	providerRelease(p)
}

func providerQuery(p *uiaProvider, iid *windows.GUID, out **uiaProvider) uintptr {
	if out == nil || iid == nil {
		return hresultPointer
	}
	*out = nil
	if *iid != iidUnknown && *iid != iidRawElementProviderSimple {
		return hresultNoInterface
	}
	providerAddRef(p)
	*out = p
	return 0
}

func providerAddRef(p *uiaProvider) uintptr { return uintptr(p.refs.Add(1)) }

func providerRelease(p *uiaProvider) uintptr {
	refs := p.refs.Add(^uint32(0))
	if refs == 0 {
		globalFree.Call(uintptr(unsafe.Pointer(p)))
	}
	return uintptr(refs)
}

func providerOptions(_ *uiaProvider, flags *uint32) uintptr {
	if flags == nil {
		return hresultPointer
	}
	*flags = 2 // ProviderOptions_ServerSideProvider
	return 0
}

func providerPattern(_ *uiaProvider, _ uintptr, out *uintptr) uintptr {
	if out == nil {
		return hresultPointer
	}
	*out = 0
	return 0
}

func providerProperty(p *uiaProvider, id uintptr, out *uiaVariant) uintptr {
	if out == nil {
		return hresultPointer
	}
	*out = uiaVariant{}
	if p.hwnd.Load() == 0 {
		return uiaElementNotAvailable
	}
	switch id {
	case 30003: // UIA_ControlTypePropertyId
		out.kind, out.value[0] = 3, 50032 // VT_I4, UIA_WindowControlTypeId
	case 30005: // UIA_NamePropertyId
		bstr, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(uiaName)))
		if bstr == 0 {
			return 0x8007000e // E_OUTOFMEMORY
		}
		out.kind, out.value[0] = 8, bstr // VT_BSTR
	}
	return 0
}

func providerHost(p *uiaProvider, out *uintptr) uintptr {
	if out == nil {
		return hresultPointer
	}
	*out = 0
	hwnd := p.hwnd.Load()
	if hwnd == 0 {
		return uiaElementNotAvailable
	}
	hr, _, _ := uiaHostProvider.Call(hwnd, uintptr(unsafe.Pointer(out)))
	return hr
}
