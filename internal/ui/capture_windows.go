//go:build windows

package ui

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clsidWICPngEncoder  = guid("{27949969-876A-41D7-9447-568F6A35A4DC}")
	iidWICBitmapEncoder = guid("{00000103-A8F2-4877-BA0A-FD2B6645FB94}")
	wicStraightBGRA     = guid("{6FDDC324-4E03-4BFE-B185-3D77768DC90F}")
)

type offscreenDevice struct {
	nativeDevice
	texture *comObject
}

// NewOffscreenDevice creates a Direct2D renderer with a texture target. The
// caller must keep its OS thread locked until after Release, as with NewDevice.
func NewOffscreenDevice(w, h uint32) (*Device, error) {
	if runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf("graphics requires Windows amd64 (running %s)", runtime.GOARCH)
	}
	d := &offscreenDevice{}
	if err := d.initOffscreen(); err != nil {
		d.release()
		return nil, err
	}
	if err := d.resize(w, h); err != nil {
		d.release()
		return nil, err
	}
	return &Device{impl: d}, nil
}

func (d *offscreenDevice) initOffscreen() error {
	hr, _, _ := coInitialize.Call(0, 2) // COINIT_APARTMENTTHREADED
	if err := checkHR("CoInitializeEx", hr); err != nil {
		return err
	}
	d.comInitialized = true
	createDevice := func(driver uintptr) error {
		hr, _, _ := createD3DDevice.Call(0, driver, 0, 0x20, 0, 0, 7,
			uintptr(unsafe.Pointer(&d.d3d)), 0, uintptr(unsafe.Pointer(&d.immediate)))
		return checkHR("D3D11CreateDevice", hr)
	}
	// Offscreen frames render on WARP, Direct3D's software rasterizer, which
	// gives the same pixels on every run. A GPU can differ in a tile of a few
	// pixels between two draws of one frame, which the matrix's repeat check
	// reports as a change. The GPU is the fallback when WARP is missing.
	if warpErr := createDevice(5); warpErr != nil {
		d.immediate.release()
		d.d3d.release()
		d.immediate, d.d3d = nil, nil
		if hardwareErr := createDevice(1); hardwareErr != nil {
			return errors.Join(warpErr, hardwareErr)
		}
	}

	var dxgiDevice, d2dDevice *comObject
	if err := d.d3d.query(&iidDXGIDevice, &dxgiDevice); err != nil {
		return err
	}
	defer dxgiDevice.release()
	hr, _, _ = createD2DDevice.Call(uintptr(unsafe.Pointer(dxgiDevice)), 0, uintptr(unsafe.Pointer(&d2dDevice)))
	if err := checkHR("D2D1CreateDevice", hr); err != nil {
		return err
	}
	defer d2dDevice.release()
	if err := checkHR("ID2D1Device.CreateDeviceContext", d2dDevice.call(4, 0, uintptr(unsafe.Pointer(&d.context)))); err != nil {
		return err
	}
	d.context.call(80, 1) // D2D1_UNIT_MODE_PIXELS
	black := Color{A: 1}
	if err := checkHR("ID2D1DeviceContext.CreateSolidColorBrush", d.context.call(8, uintptr(unsafe.Pointer(&black)), 0, uintptr(unsafe.Pointer(&d.brush)))); err != nil {
		return err
	}
	hr, _, _ = createDWriteFactory.Call(0, uintptr(unsafe.Pointer(&iidDWriteFactory)), uintptr(unsafe.Pointer(&d.write)))
	if err := checkHR("DWriteCreateFactory", hr); err != nil {
		return err
	}
	hr, _, _ = coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidWICFactory)), 0, 1,
		uintptr(unsafe.Pointer(&iidWICFactory)), uintptr(unsafe.Pointer(&d.imaging)))
	return checkHR("CoCreateInstance(WICImagingFactory)", hr)
}

type captureTextureDesc struct {
	width, height, mipLevels, arraySize, format uint32
	sampleCount, sampleQuality                  uint32
	usage, bindFlags, cpuAccess, miscFlags      uint32
}

func (d *offscreenDevice) resize(w, h uint32) error {
	if w == 0 || h == 0 || uint64(w)*uint64(h) > math.MaxUint32/4 {
		return fmt.Errorf("invalid capture dimensions %dx%d", w, h)
	}
	if w == d.width && h == d.height {
		return nil
	}
	var texture, surface, target *comObject
	desc := captureTextureDesc{width: w, height: h, mipLevels: 1, arraySize: 1, format: bgra8, sampleCount: 1, bindFlags: 0x20} // D3D11_BIND_RENDER_TARGET
	if err := checkHR("ID3D11Device.CreateTexture2D(target)", d.d3d.call(5, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&texture)))); err != nil {
		return err
	}
	defer texture.release()
	if err := texture.query(&iidDXGISurface, &surface); err != nil {
		return err
	}
	defer surface.release()
	props := bitmapProperties{format: bgra8, alpha: alphaIgnore, dpiX: 96, dpiY: 96, options: 3} // TARGET | CANNOT_DRAW
	if err := checkHR("ID2D1DeviceContext.CreateBitmapFromDxgiSurface", d.context.call(62,
		uintptr(unsafe.Pointer(surface)), uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&target)))); err != nil {
		return err
	}
	d.dropTarget()
	d.resetScratch()
	d.texture.release()
	texture.call(1) // AddRef for the device's readback source.
	d.texture, d.target = texture, target
	d.width, d.height = w, h
	d.context.call(74, uintptr(unsafe.Pointer(d.target))) // SetTarget
	return nil
}

func (d *offscreenDevice) release() {
	d.texture.release()
	d.texture = nil
	d.nativeDevice.release()
}

// RenderThemePNG captures one frame at w by h physical pixels. dpi is the
// scale factor used by Theme.Layout. The capture owns an independent theme
// instance and leaves the caller's active theme and State intact.
func RenderThemePNG(tm *ThemeManager, themeID string, st *State, w, h uint32, dpi float32, outPath string) error {
	if tm == nil || st == nil {
		return errors.New("theme capture requires a theme manager and state")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dev, err := NewOffscreenDevice(w, h)
	if err != nil {
		return err
	}
	defer dev.Release()
	manager := NewThemeManager(tm.factories)
	defer manager.Destroy()
	if err := manager.Switch(themeID, dev); err != nil {
		return err
	}
	theme := manager.Active()
	state := *st
	state.ActiveTheme = themeID
	return dev.RenderOffscreenPNG(dpi, outPath, func(ctx *DrawCtx) {
		layout := theme.Layout(&state, float32(w), float32(h), dpi)
		theme.Draw(ctx, &state, layout, 0)
	})
}

// RenderOffscreenPNG draws one frame on a device from NewOffscreenDevice and
// encodes an opaque PNG. Use the device's owning OS thread.
func (d *Device) RenderOffscreenPNG(dpi float32, outPath string, draw func(*DrawCtx)) error {
	if d == nil {
		return errors.New("capture requires an offscreen graphics device")
	}
	if dpi <= 0 || math.IsNaN(float64(dpi)) || math.IsInf(float64(dpi), 0) || draw == nil || outPath == "" {
		return errors.New("capture requires a positive DPI scale, output path and draw function")
	}
	pixels, err := d.renderOffscreen(time.Time{}, draw)
	if err != nil {
		return err
	}
	native := d.impl.(*offscreenDevice)
	// Encode beside the destination so the rename publishes a complete PNG.
	f, err := os.CreateTemp(filepath.Dir(outPath), ".kirameki-*.png")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Close(); err != nil {
		return err
	}
	if err := native.encodePNG(f.Name(), float64(dpi)*96, pixels); err != nil {
		return err
	}
	return os.Rename(f.Name(), outPath)
}

// renderOffscreen draws one frame on an offscreen device and returns its
// opaque BGRA pixels, top row first. A zero now leaves DrawCtx.Now unset.
func (d *Device) renderOffscreen(now time.Time, draw func(*DrawCtx)) ([]byte, error) {
	native, ok := d.impl.(*offscreenDevice)
	if !ok {
		return nil, errors.New("capture requires an offscreen graphics device")
	}
	if draw == nil {
		return nil, errors.New("capture requires a draw function")
	}
	ctx := &DrawCtx{Device: d, Now: now}
	native.context.call(48) // BeginDraw
	defer native.layouts.endFrame()
	ctx.Clear(Color{A: 1})
	draw(ctx)
	for ctx.clips > 0 {
		ctx.PopClip()
	}
	if err := checkHR("ID2D1DeviceContext.EndDraw", native.context.call(49, 0, 0)); err != nil {
		return nil, err
	}
	return native.readPixels()
}

func (d *offscreenDevice) readPixels() ([]byte, error) {
	var staging *comObject
	desc := captureTextureDesc{
		width: d.width, height: d.height, mipLevels: 1, arraySize: 1, format: bgra8,
		sampleCount: 1, usage: 3, cpuAccess: 0x20000, // D3D11_USAGE_STAGING | D3D11_CPU_ACCESS_READ
	}
	if err := checkHR("ID3D11Device.CreateTexture2D(readback)", d.d3d.call(5, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&staging)))); err != nil {
		return nil, err
	}
	defer staging.release()
	d.immediate.call(47, uintptr(unsafe.Pointer(staging)), uintptr(unsafe.Pointer(d.texture))) // CopyResource
	mapped := struct {
		data                 unsafe.Pointer
		rowPitch, depthPitch uint32
	}{}
	if err := checkHR("ID3D11DeviceContext.Map", d.immediate.call(14, uintptr(unsafe.Pointer(staging)), 0, 1, 0,
		uintptr(unsafe.Pointer(&mapped)))); err != nil {
		return nil, err
	}
	defer d.immediate.call(15, uintptr(unsafe.Pointer(staging)), 0) // Unmap
	stride := 4 * int(d.width)
	pixels := make([]byte, stride*int(d.height))
	for y := range int(d.height) {
		row := unsafe.Slice((*byte)(unsafe.Add(mapped.data, y*int(mapped.rowPitch))), stride)
		copy(pixels[y*stride:], row)
	}
	// The target uses D2D1_ALPHA_MODE_IGNORE, so it only defines RGB values.
	for i := 3; i < len(pixels); i += 4 {
		pixels[i] = 255
	}
	return pixels, nil
}

func (d *offscreenDevice) encodePNG(path string, dpi float64, pixels []byte) error {
	filename, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	var stream, encoder, frame, options *comObject
	if err := checkHR("IWICImagingFactory.CreateStream", d.imaging.call(14, uintptr(unsafe.Pointer(&stream)))); err != nil {
		return err
	}
	defer stream.release()
	if err := checkHR("IWICStream.InitializeFromFilename", stream.call(15, uintptr(unsafe.Pointer(filename)), windows.GENERIC_WRITE)); err != nil {
		return err
	}
	hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidWICPngEncoder)), 0, 1,
		uintptr(unsafe.Pointer(&iidWICBitmapEncoder)), uintptr(unsafe.Pointer(&encoder)))
	if err := checkHR("CoCreateInstance(WICPngEncoder)", hr); err != nil {
		return err
	}
	defer encoder.release()
	if err := checkHR("IWICBitmapEncoder.Initialize", encoder.call(3, uintptr(unsafe.Pointer(stream)), 2)); err != nil { // WICBitmapEncoderNoCache
		return err
	}
	if err := checkHR("IWICBitmapEncoder.CreateNewFrame", encoder.call(10, uintptr(unsafe.Pointer(&frame)), uintptr(unsafe.Pointer(&options)))); err != nil {
		return err
	}
	defer options.release()
	defer frame.release()
	if err := checkHR("IWICBitmapFrameEncode.Initialize", frame.call(3, uintptr(unsafe.Pointer(options)))); err != nil {
		return err
	}
	if err := checkHR("IWICBitmapFrameEncode.SetSize", frame.call(4, uintptr(d.width), uintptr(d.height))); err != nil {
		return err
	}
	resolution := uintptr(math.Float64bits(dpi))
	if err := checkHR("IWICBitmapFrameEncode.SetResolution", frame.call(5, resolution, resolution)); err != nil {
		return err
	}
	format := wicStraightBGRA
	if err := checkHR("IWICBitmapFrameEncode.SetPixelFormat", frame.call(6, uintptr(unsafe.Pointer(&format)))); err != nil {
		return err
	}
	if format != wicStraightBGRA {
		return fmt.Errorf("PNG encoder selected pixel format %s for BGRA input", format.String())
	}
	if err := checkHR("IWICBitmapFrameEncode.WritePixels", frame.call(10, uintptr(d.height), uintptr(4*d.width), uintptr(len(pixels)),
		uintptr(unsafe.Pointer(&pixels[0])))); err != nil {
		return err
	}
	if err := checkHR("IWICBitmapFrameEncode.Commit", frame.call(12)); err != nil {
		return err
	}
	return checkHR("IWICBitmapEncoder.Commit", encoder.call(11))
}
