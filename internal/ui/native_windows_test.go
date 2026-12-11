//go:build windows && amd64

package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

func TestNativeWindowAndRenderer(t *testing.T) {
	if os.Getenv("KIRAMEKI_TEST_NATIVE_UI") != "1" {
		t.Skip("set KIRAMEKI_TEST_NATIVE_UI=1 to exercise the hidden HWND and graphics device")
	}
	st := &State{View: ViewWatch}
	var stage Rect
	var called bool
	w := NewWindow(st, nil, Callbacks{
		OnStageRect: func(r Rect) {
			if r.W != 0 {
				stage = r
			}
		},
		OnClose: func() { called = true },
	})
	var drawErr error
	var usedComposition bool
	w.Post(func() {
		drawErr = func() error {
			if err := w.paintFrame(w.HWND()); err != nil {
				return err
			}
			d := w.device.impl.(*nativeDevice)
			usedComposition = d.composition != nil
			return exerciseRenderer(w.device, d)
		}()
		// Exercise the actual WM_APP dispatch and Close's worker-safe queue.
		go w.Close()
	})
	w.started = true
	timeout := time.AfterFunc(10*time.Second, w.Close)
	defer timeout.Stop()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Keep the HWND hidden so the test can run without interrupting the desktop.
	if err := w.run(false); err != nil {
		t.Fatal(err)
	}
	if drawErr != nil {
		t.Fatal(drawErr)
	}
	if w.HWND() != 0 || !called || stage.W == 0 || stage.W*9 != stage.H*16 {
		t.Fatalf("window lifecycle: hwnd=%v closed=%t stage=%+v", w.HWND(), called, stage)
	}
	t.Logf("DirectComposition=%t", usedComposition)
	hwnd, _, createErr := createWindow.Call(0, uintptr(unsafe.Pointer(className)), 0, windowStyle, 0, 0, 320, 240, 0, 0, windowClass.module, 0)
	if hwnd == 0 {
		t.Fatal(createErr)
	}
	defer destroyWindow.Call(hwnd)
	direct, err := NewDevice(hwnd, 256, 160)
	if err != nil {
		t.Fatal(err)
	}
	defer direct.Release()
	if err := exerciseRenderer(direct, direct.impl.(*nativeDevice)); err != nil {
		t.Fatalf("direct HWND swap chain: %v", err)
	}
}

func exerciseRenderer(dev *Device, d *nativeDevice) error {
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		return err
	}
	bitmap, err := dev.BitmapFromBytes(pngBytes.Bytes())
	if err != nil {
		return err
	}
	defer bitmap.Release()
	fontData, err := os.ReadFile(filepath.Join(os.Getenv("WINDIR"), "Fonts", "segoeui.ttf"))
	if err != nil {
		return err
	}
	fonts, err := dev.NewFontSet(fontData)
	if err != nil {
		return err
	}
	defer fonts.Release()
	r := Rect{8, 8, 192, 96}
	ink, paper := Color{0.1, 0.2, 0.4, 1}, Color{0.9, 0.9, 0.9, 1}
	style := TextStyle{Family: "Segoe UI", Size: 16, Fonts: fonts, TabularNums: true, Ellipsis: true, Italic: true, Weight: 600}
	input := &TextInput{}
	input.SetText("type 日本語")
	input.SetComposition("😀", 1)
	c := &DrawCtx{Device: dev, Now: time.Now()}
	const shader = `
cbuffer Params : register(b0) { float4 data; };
float4 main(float4 p : SV_Position) : SV_Target {
    return float4(p.xy/data.xy, data.z, 1.0);
}
`
	for _, size := range [][2]uint32{{256, 160}, {320, 180}} {
		if err := dev.Resize(size[0], size[1]); err != nil {
			return err
		}
		var shaderErr, blurErr error
		if err := d.frame(func() {
			c.Clear(paper)
			shaderErr = c.DrawShaderBackground(shader, r, 0.5)
			blurErr = c.DrawBlurRect(r, 3)
			c.PushClip(r)
			c.FillRect(Rect{12, 12, 8, 8}, ink)
			c.StrokeRect(Rect{18, 18, 12, 12}, paper, 1)
			c.FillRoundedRect(Rect{33, 33, 16, 16}, 4, ink)
			c.StrokeRoundedRect(Rect{33, 33, 16, 16}, 4, paper, 1)
			stops := []GradientStop{{0, ink}, {1, paper}}
			c.FillLinearGradient(Rect{50, 15, 20, 20}, Point{50, 15}, Point{70, 35}, stops)
			c.FillRadialGradient(Rect{80, 15, 20, 20}, Point{90, 25}, Point{10, 10}, stops)
			c.DrawLine(Point{20, 45}, Point{120, 50}, paper, 2)
			c.DrawText("123  日本語", r, paper, style)
			c.drawInputCaret(input, r, paper, style)
			c.DrawBitmap(bitmap, Rect{125, 30, 20, 20}, 0.75)
			c.PopClip()
		}); err != nil {
			return fmt.Errorf("render frame: %w (shader=%v, blur=%v)", err, shaderErr, blurErr)
		}
		if shaderErr != nil {
			return shaderErr
		}
		if blurErr != nil {
			return blurErr
		}
	}
	if len(d.shaders.pixels) != 1 {
		return fmt.Errorf("shader cache has %d entries after reuse and resize", len(d.shaders.pixels))
	}
	return shaderPixel(d)
}

func shaderPixel(d *nativeDevice) error {
	idTexture := guid("{6F15AAF2-D208-4E89-9AB4-489535D34F9C}")
	var surface, texture, staging *comObject
	if err := checkHR("ID2D1Bitmap1.GetSurface", d.shaders.image.call(13, uintptr(unsafe.Pointer(&surface)))); err != nil {
		return err
	}
	defer surface.release()
	if err := surface.query(&idTexture, &texture); err != nil {
		return err
	}
	defer texture.release()
	desc := [11]uint32{d.shaders.width, d.shaders.height, 1, 1, bgra8, 1, 0, 3, 0, 0x20000, 0}
	if err := checkHR("CreateTexture2D(readback)", d.d3d.call(5, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&staging)))); err != nil {
		return err
	}
	d.immediate.call(47, uintptr(unsafe.Pointer(staging)), uintptr(unsafe.Pointer(texture))) // CopyResource
	defer staging.release()
	mapped := struct {
		data                 unsafe.Pointer
		rowPitch, depthPitch uint32
	}{}
	if err := checkHR("Map(readback)", d.immediate.call(14, uintptr(unsafe.Pointer(staging)), 0, 1, 0, uintptr(unsafe.Pointer(&mapped)))); err != nil {
		return err
	}
	defer d.immediate.call(15, uintptr(unsafe.Pointer(staging)), 0) // Unmap
	pixel := *(*[4]byte)(unsafe.Add(mapped.data, uintptr(mapped.rowPitch)*(uintptr(d.shaders.height)/2)+4*(uintptr(d.shaders.width)/2)))
	for i := 0; i < 3; i++ {
		if pixel[i] < 126 || pixel[i] > 131 || pixel[3] != 255 {
			return fmt.Errorf("shader center pixel = %v, want approximately [128 128 128 255]", pixel)
		}
	}
	return nil
}
