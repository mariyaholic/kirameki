//go:build windows

package ui

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dxgi   = windows.NewLazySystemDLL("dxgi.dll")
	d3d11  = windows.NewLazySystemDLL("d3d11.dll")
	d2d1   = windows.NewLazySystemDLL("d2d1.dll")
	dwrite = windows.NewLazySystemDLL("dwrite.dll")
	dcomp  = windows.NewLazySystemDLL("dcomp.dll")
	ole32  = windows.NewLazySystemDLL("ole32.dll")

	createDXGIFactory       = dxgi.NewProc("CreateDXGIFactory2")
	createD3DDevice         = d3d11.NewProc("D3D11CreateDevice")
	createD2DDevice         = d2d1.NewProc("D2D1CreateDevice")
	createDWriteFactory     = dwrite.NewProc("DWriteCreateFactory")
	createCompositionDevice = dcomp.NewProc("DCompositionCreateDevice")
	coInitialize            = ole32.NewProc("CoInitializeEx")
	coUninitialize          = ole32.NewProc("CoUninitialize")
	coCreateInstance        = ole32.NewProc("CoCreateInstance")

	iidDXGIFactory2      = guid("{50C83A1C-E072-4C48-87B0-3630FA36A6D0}")
	iidDXGIDevice        = guid("{54EC77FA-1377-44E6-8C32-88FD5F44C84C}")
	iidDXGISurface       = guid("{CAFCB56C-6AC3-4889-BF47-9E23BBD260EC}")
	iidDWriteFactory     = guid("{B859EE5A-D838-4B5B-A2E8-1ADC7D93DB48}")
	iidCompositionDevice = guid("{C37EA93A-E7AA-450D-B16F-9746CB0407F3}")
	iidWICFactory        = guid("{EC5EC8A9-C395-4314-9C77-54D7A935FF70}")
	clsidWICFactory      = guid("{CACAF262-9370-4615-A13B-9F5539DA4C0A}")
)

func guid(s string) windows.GUID {
	id, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return id
}

type comObject struct{ vtbl *[128]uintptr }

//go:uintptrescapes
func (o *comObject) call(slot int, args ...uintptr) uintptr {
	var argv [16]uintptr
	argv[0] = uintptr(unsafe.Pointer(o))
	n := copy(argv[1:], args)
	if n != len(args) {
		panic("too many COM arguments")
	}
	r, _, _ := syscall.SyscallN(o.vtbl[slot], argv[:n+1]...)
	runtime.KeepAlive(o)
	return r
}

func (o *comObject) release() {
	if o != nil {
		o.call(2) // IUnknown::Release
	}
}

func (o *comObject) query(iid *windows.GUID, out **comObject) error {
	return checkHR("IUnknown.QueryInterface", o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(out))))
}

type hresultError struct {
	operation string
	code      uint32
}

func (e hresultError) Error() string { return fmt.Sprintf("%s: HRESULT 0x%08X", e.operation, e.code) }

func checkHR(operation string, hr uintptr) error {
	if int32(hr) < 0 {
		return hresultError{operation, uint32(hr)}
	}
	return nil
}

const (
	bgra8              = 87
	alphaPremultiplied = 1
	alphaIgnore        = 3
	flipSequential     = 3
	flipDiscard        = 4
)

type swapDesc struct {
	width, height, format, stereo            uint32
	sampleCount, sampleQuality, usage, count uint32
	scaling, effect, alpha, flags            uint32
}

type bitmapProperties struct {
	format, alpha uint32
	dpiX, dpiY    float32
	options       uint32
	colorContext  *comObject
}

type nativeDevice struct {
	d3d, immediate, swap, context, target, brush, write, imaging *comObject
	composition, compTarget, compVisual                          *comObject
	width, height                                                uint32
	comInitialized                                               bool
	shaders                                                      shaderResources
	blurBuffer, blurEffect                                       *comObject
	blurWidth, blurHeight                                        uint32
	layouts                                                      layoutCache
}

// NewDevice creates the renderer on the calling thread. Keep that thread
// locked with runtime.LockOSThread until after Release.
func NewDevice(hwnd uintptr, w, h uint32) (*Device, error) {
	return newDevice(hwnd, w, h, false)
}

func newDevice(hwnd uintptr, w, h uint32, composition bool) (*Device, error) {
	// The drawing ABI uses packed D2D points and the Windows x64 float convention.
	if runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf("graphics requires Windows amd64 (running %s)", runtime.GOARCH)
	}
	d := &nativeDevice{}
	if err := d.init(hwnd, max(1, w), max(1, h), composition); err != nil {
		d.release()
		return nil, err
	}
	return &Device{impl: d}, nil
}

func (d *nativeDevice) init(hwnd uintptr, w, h uint32, composition bool) error {
	hr, _, _ := coInitialize.Call(0, 2) // COINIT_APARTMENTTHREADED
	if err := checkHR("CoInitializeEx", hr); err != nil {
		return err
	}
	d.comInitialized = true
	initD3D := func(driver uintptr) error {
		hr, _, _ := createD3DDevice.Call(0, driver, 0, 0x20, 0, 0, 7,
			uintptr(unsafe.Pointer(&d.d3d)), 0, uintptr(unsafe.Pointer(&d.immediate)))
		return checkHR("D3D11CreateDevice", hr)
	}
	if hardwareErr := initD3D(1); hardwareErr != nil {
		d.immediate.release()
		d.d3d.release()
		d.immediate, d.d3d = nil, nil
		if warpErr := initD3D(5); warpErr != nil {
			return errors.Join(hardwareErr, warpErr)
		}
	}

	var dxDevice, factory, d2Device *comObject
	if err := d.d3d.query(&iidDXGIDevice, &dxDevice); err != nil {
		return err
	}
	defer dxDevice.release()
	hr, _, _ = createDXGIFactory.Call(0, uintptr(unsafe.Pointer(&iidDXGIFactory2)), uintptr(unsafe.Pointer(&factory)))
	if err := checkHR("CreateDXGIFactory2", hr); err != nil {
		return err
	}
	defer factory.release()
	if err := d.createSwapChain(hwnd, w, h, dxDevice, factory, composition); err != nil {
		return err
	}
	hr, _, _ = createD2DDevice.Call(uintptr(unsafe.Pointer(dxDevice)), 0, uintptr(unsafe.Pointer(&d2Device)))
	if err := checkHR("D2D1CreateDevice", hr); err != nil {
		return err
	}
	defer d2Device.release()
	if err := checkHR("ID2D1Device.CreateDeviceContext", d2Device.call(4, 0, uintptr(unsafe.Pointer(&d.context)))); err != nil {
		return err
	}
	d.context.call(80, 1) // D2D1_UNIT_MODE_PIXELS
	hr, _, _ = createDWriteFactory.Call(0, uintptr(unsafe.Pointer(&iidDWriteFactory)), uintptr(unsafe.Pointer(&d.write)))
	if err := checkHR("DWriteCreateFactory", hr); err != nil {
		return err
	}
	// The registered in-process WIC factory is provided by windowscodecs.dll.
	hr, _, _ = coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidWICFactory)), 0, 1,
		uintptr(unsafe.Pointer(&iidWICFactory)), uintptr(unsafe.Pointer(&d.imaging)))
	if err := checkHR("CoCreateInstance(WICImagingFactory)", hr); err != nil {
		return err
	}
	black := Color{A: 1}
	if err := checkHR("ID2D1DeviceContext.CreateSolidColorBrush", d.context.call(8, uintptr(unsafe.Pointer(&black)), 0, uintptr(unsafe.Pointer(&d.brush)))); err != nil {
		return err
	}
	d.width, d.height = w, h
	return d.bindTarget()
}

func (d *nativeDevice) createSwapChain(hwnd uintptr, w, h uint32, dxDevice, factory *comObject, composition bool) error {
	desc := swapDesc{width: w, height: h, format: bgra8, sampleCount: 1, usage: 0x20, count: 2}
	var compErr error
	if composition {
		desc.effect, desc.alpha = flipSequential, alphaIgnore
		compErr = d.attachComposition(hwnd, dxDevice, factory, &desc)
		if compErr == nil {
			return nil
		}
		d.releaseComposition()
		d.swap.release()
		d.swap = nil
	}
	desc.effect, desc.alpha = flipDiscard, 0
	if err := checkHR("IDXGIFactory2.CreateSwapChainForHwnd",
		factory.call(15, uintptr(unsafe.Pointer(d.d3d)), hwnd, uintptr(unsafe.Pointer(&desc)), 0, 0, uintptr(unsafe.Pointer(&d.swap)))); err != nil {
		return errors.Join(compErr, err)
	}
	factory.call(8, hwnd, 2) // DXGI_MWA_NO_ALT_ENTER
	return nil
}

func (d *nativeDevice) attachComposition(hwnd uintptr, dxDevice, factory *comObject, desc *swapDesc) error {
	if err := createCompositionDevice.Find(); err != nil {
		return err
	}
	hr, _, _ := createCompositionDevice.Call(uintptr(unsafe.Pointer(dxDevice)), uintptr(unsafe.Pointer(&iidCompositionDevice)), uintptr(unsafe.Pointer(&d.composition)))
	if err := checkHR("DCompositionCreateDevice", hr); err != nil {
		return err
	}
	// The bottom visual tree leaves child HWNDs, including the player, visible.
	if err := checkHR("IDCompositionDevice.CreateTargetForHwnd", d.composition.call(6, hwnd, 0, uintptr(unsafe.Pointer(&d.compTarget)))); err != nil {
		return err
	}
	if err := checkHR("IDCompositionDevice.CreateVisual", d.composition.call(7, uintptr(unsafe.Pointer(&d.compVisual)))); err != nil {
		return err
	}
	if err := checkHR("IDXGIFactory2.CreateSwapChainForComposition",
		factory.call(24, uintptr(unsafe.Pointer(d.d3d)), uintptr(unsafe.Pointer(desc)), 0, uintptr(unsafe.Pointer(&d.swap)))); err != nil {
		return err
	}
	if err := checkHR("IDCompositionVisual.SetContent", d.compVisual.call(15, uintptr(unsafe.Pointer(d.swap)))); err != nil {
		return err
	}
	if err := checkHR("IDCompositionTarget.SetRoot", d.compTarget.call(3, uintptr(unsafe.Pointer(d.compVisual)))); err != nil {
		return err
	}
	return checkHR("IDCompositionDevice.Commit", d.composition.call(3))
}

func (d *nativeDevice) releaseComposition() {
	if d.compTarget != nil {
		d.compTarget.call(3, 0) // SetRoot
		d.composition.call(3)   // Commit
	}
	d.compVisual.release()
	d.compTarget.release()
	d.composition.release()
	d.compVisual, d.compTarget, d.composition = nil, nil, nil
}

func (d *nativeDevice) bindTarget() error {
	var surface *comObject
	if err := checkHR("IDXGISwapChain.GetBuffer", d.swap.call(9, 0, uintptr(unsafe.Pointer(&iidDXGISurface)), uintptr(unsafe.Pointer(&surface)))); err != nil {
		return err
	}
	defer surface.release()
	props := bitmapProperties{format: bgra8, alpha: alphaIgnore, dpiX: 96, dpiY: 96, options: 3} // TARGET | CANNOT_DRAW
	if err := checkHR("ID2D1DeviceContext.CreateBitmapFromDxgiSurface", d.context.call(62, uintptr(unsafe.Pointer(surface)), uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&d.target)))); err != nil {
		return err
	}
	d.context.call(74, uintptr(unsafe.Pointer(d.target))) // SetTarget
	return nil
}

func (d *nativeDevice) dropTarget() {
	if d.context != nil {
		d.context.call(74, 0)
	}
	d.target.release()
	d.target = nil
}

func (d *nativeDevice) resize(w, h uint32) error {
	if w == 0 || h == 0 || (w == d.width && h == d.height && d.target != nil) {
		return nil
	}
	d.dropTarget()
	d.resetScratch()
	d.immediate.call(111) // Flush deferred destruction before ResizeBuffers.
	if err := checkHR("IDXGISwapChain.ResizeBuffers", d.swap.call(13, 0, uintptr(w), uintptr(h), 0, 0)); err != nil {
		return err
	}
	d.width, d.height = w, h
	return d.bindTarget()
}

func (d *nativeDevice) frame(draw func()) error {
	defer d.layouts.endFrame()
	d.context.call(48) // ID2D1RenderTarget::BeginDraw
	draw()
	if err := checkHR("ID2D1DeviceContext.EndDraw", d.context.call(49, 0, 0)); err != nil {
		return err
	}
	return checkHR("IDXGISwapChain.Present", d.swap.call(8, 1, 0))
}

func (d *nativeDevice) resetScratch() {
	d.blurEffect.release()
	d.blurBuffer.release()
	d.blurEffect, d.blurBuffer = nil, nil
	d.blurWidth, d.blurHeight = 0, 0
	d.shaders.dropSurface()
}

func (d *nativeDevice) resetThemeResources() {
	d.resetScratch()
	d.shaders.release()
}

func (d *nativeDevice) release() {
	d.resetThemeResources()
	d.dropTarget()
	d.brush.release()
	d.context.release()
	d.releaseComposition()
	d.swap.release()
	d.imaging.release()
	d.layouts.release()
	d.write.release()
	if d.immediate != nil {
		d.immediate.call(110) // ClearState
		d.immediate.call(111) // Flush deferred DXGI releases before recreation.
	}
	d.immediate.release()
	d.d3d.release()
	if d.comInitialized {
		coUninitialize.Call()
	}
	*d = nativeDevice{}
}
