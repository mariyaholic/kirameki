//go:build windows

package ui

import (
	"fmt"
	"math"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	compileHLSL  = windows.NewLazySystemDLL("d3dcompiler_47.dll").NewProc("D3DCompile")
	gaussianBlur = guid("{1FEB6D69-2FE6-4AC9-8C58-1D7F93E7A6A5}")
)

func (d *nativeDevice) blur(r Rect, sigma float32) error {
	left := max(0, math.Floor(float64(r.X)))
	top := max(0, math.Floor(float64(r.Y)))
	right := min(float64(d.width), math.Ceil(float64(r.X)+float64(r.W)))
	bottom := min(float64(d.height), math.Ceil(float64(r.Y)+float64(r.H)))
	if right <= left || bottom <= top {
		return nil
	}
	w, h := uint32(right-left), uint32(bottom-top)
	if err := checkHR("ID2D1DeviceContext.Flush", d.context.call(42, 0, 0)); err != nil {
		return err
	}
	if d.blurEffect == nil {
		if err := checkHR("ID2D1DeviceContext.CreateEffect(GaussianBlur)", d.context.call(63, uintptr(unsafe.Pointer(&gaussianBlur)),
			uintptr(unsafe.Pointer(&d.blurEffect)))); err != nil {
			return err
		}
		hardBorder := uint32(1)
		if err := checkHR("GaussianBlur.SetValue(border mode)", d.blurEffect.call(9, 2, 11,
			uintptr(unsafe.Pointer(&hardBorder)), 4)); err != nil {
			d.blurEffect.release()
			d.blurEffect = nil
			return err
		}
	}
	if d.blurBuffer == nil || d.blurWidth != w || d.blurHeight != h {
		d.blurEffect.call(14, 0, 0, 1) // SetInput, detach the previous buffer
		d.blurBuffer.release()
		d.blurBuffer = nil
		props := bitmapProperties{format: bgra8, alpha: alphaIgnore, dpiX: 96, dpiY: 96}
		if err := checkHR("ID2D1DeviceContext.CreateBitmap(blur scratch)", d.context.call(57, packUint32(w, h), 0, 0,
			uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&d.blurBuffer)))); err != nil {
			return err
		}
		d.blurWidth, d.blurHeight = w, h
	}
	source := [4]uint32{uint32(left), uint32(top), uint32(right), uint32(bottom)}
	if err := checkHR("ID2D1Bitmap.CopyFromBitmap", d.blurBuffer.call(8, 0, uintptr(unsafe.Pointer(d.target)), uintptr(unsafe.Pointer(&source)))); err != nil {
		return err
	}
	if err := checkHR("GaussianBlur.SetValue(standard deviation)", d.blurEffect.call(9, 0, 5, uintptr(unsafe.Pointer(&sigma)), 4)); err != nil {
		return err
	}
	d.blurEffect.call(14, 0, uintptr(unsafe.Pointer(d.blurBuffer)), 1) // SetInput
	var output *comObject
	d.blurEffect.call(18, uintptr(unsafe.Pointer(&output))) // GetOutput
	defer output.release()
	if output != nil {
		offset := Point{float32(left), float32(top)}
		d.pushClip(r)
		d.context.call(83, uintptr(unsafe.Pointer(output)), uintptr(unsafe.Pointer(&offset)), 0, 1, 0) // DrawImage
		d.popClip()
	}
	return nil
}

type shaderResources struct {
	vertex, constants *comObject
	pixels            map[string]shaderEntry
	view, image       *comObject
	width, height     uint32
	source            string
	phase             float32
}

type shaderEntry struct {
	pixel *comObject
	err   error
}

func (s *shaderResources) dropSurface() {
	s.image.release()
	s.view.release()
	s.image, s.view = nil, nil
	s.width, s.height = 0, 0
	s.source = ""
}

func (s *shaderResources) release() {
	s.dropSurface()
	for _, shader := range s.pixels {
		shader.pixel.release()
	}
	s.vertex.release()
	s.constants.release()
	*s = shaderResources{}
}

const fullscreenVertexShader = `
float4 main(uint id : SV_VertexID) : SV_Position {
    return float4((id == 1 ? 3.0 : -1.0), (id == 2 ? -3.0 : 1.0), 0.0, 1.0);
}
`

func compileShader(source, profile string) (*comObject, error) {
	if err := compileHLSL.Find(); err != nil {
		return nil, err
	}
	profileZ := append([]byte(profile), 0)
	entry := [5]byte{'m', 'a', 'i', 'n', 0}
	var blob, diagnostic *comObject
	hr, _, _ := compileHLSL.Call(uintptr(unsafe.Pointer(unsafe.StringData(source))), uintptr(len(source)), 0, 0, 0,
		uintptr(unsafe.Pointer(&entry)), uintptr(unsafe.Pointer(&profileZ[0])), 1<<11, 0, uintptr(unsafe.Pointer(&blob)),
		uintptr(unsafe.Pointer(&diagnostic)))
	defer diagnostic.release()
	if err := checkHR("D3DCompile("+profile+")", hr); err != nil {
		blob.release()
		if diagnostic != nil {
			count := min(diagnostic.call(4), 4096)
			bytes := unsafe.Slice((*byte)(nativePointer(diagnostic.call(3))), int(count))
			return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(strings.TrimRight(string(bytes), "\x00")))
		}
		return nil, err
	}
	return blob, nil
}

func (d *nativeDevice) makeShader(source, profile string, slot int) (*comObject, error) {
	bytecode, err := compileShader(source, profile)
	if err != nil {
		return nil, err
	}
	defer bytecode.release()
	var out *comObject
	if err := checkHR("ID3D11Device.CreateShader("+profile+")", d.d3d.call(slot, bytecode.call(3), bytecode.call(4), 0,
		uintptr(unsafe.Pointer(&out)))); err != nil {
		return nil, err
	}
	return out, nil
}

func (d *nativeDevice) initShaderPipeline() error {
	s := &d.shaders
	if s.vertex == nil {
		vertex, err := d.makeShader(fullscreenVertexShader, "vs_4_0", 12)
		if err != nil {
			return err
		}
		s.vertex = vertex
	}
	if s.constants == nil {
		desc := [6]uint32{16, 0, 4, 0, 0, 0} // D3D11_BIND_CONSTANT_BUFFER
		if err := checkHR("ID3D11Device.CreateBuffer", d.d3d.call(3, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&s.constants)))); err != nil {
			return err
		}
	}
	return nil
}

func (d *nativeDevice) shaderSurface(w, h uint32) error {
	s := &d.shaders
	if s.image != nil && s.width == w && s.height == h {
		return nil
	}
	s.dropSurface()
	// D3D11_TEXTURE2D_DESC, render target with shader resource access.
	desc := [11]uint32{w, h, 1, 1, bgra8, 1, 0, 0, 0x28, 0, 0}
	var texture, surface *comObject
	if err := checkHR("ID3D11Device.CreateTexture2D", d.d3d.call(5, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&texture)))); err != nil {
		return err
	}
	defer texture.release()
	if err := texture.query(&iidDXGISurface, &surface); err != nil {
		return err
	}
	defer surface.release()
	if err := checkHR("ID3D11Device.CreateRenderTargetView", d.d3d.call(9, uintptr(unsafe.Pointer(texture)), 0,
		uintptr(unsafe.Pointer(&s.view)))); err != nil {
		return err
	}
	props := bitmapProperties{format: bgra8, alpha: alphaPremultiplied, dpiX: 96, dpiY: 96}
	if err := checkHR("ID2D1DeviceContext.CreateBitmapFromDxgiSurface(shader)", d.context.call(62, uintptr(unsafe.Pointer(surface)),
		uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&s.image)))); err != nil {
		s.dropSurface()
		return err
	}
	s.width, s.height = w, h
	return nil
}

func (d *nativeDevice) shader(source string, r Rect, phase float32) error {
	w, h := uint32(min(math.Ceil(float64(r.W)), float64(d.width))), uint32(min(math.Ceil(float64(r.H)), float64(d.height)))
	if w == 0 || h == 0 {
		return nil
	}
	if err := d.initShaderPipeline(); err != nil {
		return err
	}
	s := &d.shaders
	if s.pixels == nil {
		s.pixels = make(map[string]shaderEntry)
	}
	entry, exists := s.pixels[source]
	if !exists {
		entry.pixel, entry.err = d.makeShader(source, "ps_4_0", 15)
		s.pixels[source] = entry
	}
	if entry.err != nil {
		return entry.err
	}
	if s.image == nil || s.width != w || s.height != h || s.source != source || s.phase != phase {
		if err := checkHR("ID2D1DeviceContext.Flush", d.context.call(42, 0, 0)); err != nil {
			return err
		}
		if err := d.shaderSurface(w, h); err != nil {
			return err
		}
		d.renderShader(entry.pixel, w, h, phase)
		s.source, s.phase = source, phase
	}
	bounds := rectEdges(r)
	d.context.call(26, uintptr(unsafe.Pointer(s.image)), uintptr(unsafe.Pointer(&bounds)), floatArg(1), 1, 0)
	return nil
}

func (d *nativeDevice) renderShader(pixel *comObject, w, h uint32, phase float32) {
	s := &d.shaders
	uniforms := [4]float32{float32(w), float32(h), phase, 0}
	viewport := [6]float32{0, 0, float32(w), float32(h), 0, 1}
	ctx := d.immediate
	ctx.call(48, uintptr(unsafe.Pointer(s.constants)), 0, 0, uintptr(unsafe.Pointer(&uniforms)), 0, 0) // UpdateSubresource
	ctx.call(44, 1, uintptr(unsafe.Pointer(&viewport)))                                                // RSSetViewports
	ctx.call(33, 1, uintptr(unsafe.Pointer(&s.view)), 0)                                               // OMSetRenderTargets
	ctx.call(24, 4)                                                                                    // IASetPrimitiveTopology, triangle list
	ctx.call(11, uintptr(unsafe.Pointer(s.vertex)), 0, 0)                                              // VSSetShader
	ctx.call(9, uintptr(unsafe.Pointer(pixel)), 0, 0)                                                  // PSSetShader
	ctx.call(16, 0, 1, uintptr(unsafe.Pointer(&s.constants)))                                          // PSSetConstantBuffers
	ctx.call(13, 3, 0)                                                                                 // Draw
	ctx.call(110)                                                                                      // ClearState releases D3D bindings before D2D reads the texture.
}

func packUint32(low, high uint32) uintptr { return uintptr(uint64(high)<<32 | uint64(low)) }

// nativePointer restores an address returned by a native allocator or COM.
func nativePointer(address uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&address))
}
