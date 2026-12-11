//go:build windows

package ui

import (
	"errors"
	"math"
	"runtime"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

type d2Rect struct{ left, top, right, bottom float32 }
type d2RoundedRect struct {
	bounds           d2Rect
	radiusX, radiusY float32
}

func rectEdges(r Rect) d2Rect    { return d2Rect{r.X, r.Y, r.X + r.W, r.Y + r.H} }
func floatArg(f float32) uintptr { return uintptr(math.Float32bits(f)) }
func pointArg(p Point) uintptr {
	return uintptr(uint64(math.Float32bits(p.Y))<<32 | uint64(math.Float32bits(p.X)))
}

func (d *nativeDevice) setBrush(c Color) uintptr {
	d.brush.call(8, uintptr(unsafe.Pointer(&c))) // ID2D1SolidColorBrush::SetColor
	return uintptr(unsafe.Pointer(d.brush))
}

func (d *nativeDevice) clear(c Color) {
	d.context.call(47, uintptr(unsafe.Pointer(&c))) // Clear
}

func (d *nativeDevice) rectangle(r Rect, radius float32, c Color, width float32) {
	brush := d.setBrush(c)
	bounds := rectEdges(r)
	if radius > 0 {
		rounded := d2RoundedRect{bounds, radius, radius}
		if width > 0 {
			d.context.call(18, uintptr(unsafe.Pointer(&rounded)), brush, floatArg(width), 0) // DrawRoundedRectangle
		} else {
			d.context.call(19, uintptr(unsafe.Pointer(&rounded)), brush) // FillRoundedRectangle
		}
	} else if width > 0 {
		d.context.call(16, uintptr(unsafe.Pointer(&bounds)), brush, floatArg(width), 0) // DrawRectangle
	} else {
		d.context.call(17, uintptr(unsafe.Pointer(&bounds)), brush) // FillRectangle
	}
}

func (d *nativeDevice) line(start, end Point, c Color, width float32) {
	d.context.call(15, pointArg(start), pointArg(end), d.setBrush(c), floatArg(width), 0) // DrawLine
}

func (d *nativeDevice) gradient(r Rect, start, end Point, stops []GradientStop, radial bool) {
	var collection, brush *comObject
	if checkHR("CreateGradientStopCollection", d.context.call(9, uintptr(unsafe.Pointer(&stops[0])), uintptr(len(stops)), 0, 0,
		uintptr(unsafe.Pointer(&collection)))) != nil {
		return
	}
	defer collection.release()
	var hr uintptr
	if radial {
		props := [3]Point{start, {}, end}
		hr = d.context.call(11, uintptr(unsafe.Pointer(&props[0])), 0, uintptr(unsafe.Pointer(collection)), uintptr(unsafe.Pointer(&brush)))
	} else {
		props := [2]Point{start, end}
		hr = d.context.call(10, uintptr(unsafe.Pointer(&props[0])), 0, uintptr(unsafe.Pointer(collection)), uintptr(unsafe.Pointer(&brush)))
	}
	if checkHR("Create gradient brush", hr) != nil {
		return
	}
	defer brush.release()
	bounds := rectEdges(r)
	d.context.call(17, uintptr(unsafe.Pointer(&bounds)), uintptr(unsafe.Pointer(brush)))
}

func (d *nativeDevice) pushClip(r Rect) {
	bounds := rectEdges(r)
	d.context.call(45, uintptr(unsafe.Pointer(&bounds)), 1) // PushAxisAlignedClip, aliased
}

func (d *nativeDevice) popClip() { d.context.call(46) }

func (d *nativeDevice) textLayout(s string, r Rect, style TextStyle) (*comObject, int) {
	var format, layout, collection *comObject
	family := style.Family
	if family == "" {
		family = "Segoe UI"
	}
	familyName, err := windows.UTF16PtrFromString(family)
	if err != nil {
		return nil, 0
	}
	if style.Fonts != nil {
		collection, _ = style.Fonts.resource.(*comObject)
	}
	if collection != nil {
		var index, exists uint32
		if err := checkHR("IDWriteFontCollection.FindFamilyName", collection.call(5, uintptr(unsafe.Pointer(familyName)),
			uintptr(unsafe.Pointer(&index)), uintptr(unsafe.Pointer(&exists)))); err != nil || exists == 0 {
			collection = nil
		}
	}
	locale := [1]uint16{0}
	size := style.Size
	if size <= 0 {
		size = 14
	}
	weight := uintptr(style.Weight)
	if weight == 0 {
		weight = 400
	}
	var slant uintptr
	if style.Italic {
		slant = 2
	}
	hr := d.write.call(15, uintptr(unsafe.Pointer(familyName)), uintptr(unsafe.Pointer(collection)), weight, slant, 5,
		floatArg(size), uintptr(unsafe.Pointer(&locale[0])), uintptr(unsafe.Pointer(&format)))
	if checkHR("IDWriteFactory.CreateTextFormat", hr) != nil {
		return nil, 0
	}
	defer format.release()
	format.call(3, uintptr(style.Align)) // SetTextAlignment
	format.call(4, 2)                    // SetParagraphAlignment, center vertically
	format.call(5, 1)                    // SetWordWrapping, no wrap
	if style.Ellipsis {
		var sign *comObject
		if checkHR("IDWriteFactory.CreateEllipsisTrimmingSign", d.write.call(20, uintptr(unsafe.Pointer(format)), uintptr(unsafe.Pointer(&sign)))) == nil {
			trimming := [3]uint32{1, 0, 0} // character granularity
			format.call(9, uintptr(unsafe.Pointer(&trimming)), uintptr(unsafe.Pointer(sign)))
			sign.release()
		}
	}
	units := utf16.Encode([]rune(s))
	if len(units) == 0 {
		return nil, 0
	}
	hr = d.write.call(18, uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)), uintptr(unsafe.Pointer(format)),
		floatArg(r.W), floatArg(r.H), uintptr(unsafe.Pointer(&layout)))
	if checkHR("IDWriteFactory.CreateTextLayout", hr) != nil {
		return nil, 0
	}
	if style.TabularNums {
		var typography *comObject
		if checkHR("IDWriteFactory.CreateTypography", d.write.call(16, uintptr(unsafe.Pointer(&typography)))) == nil {
			typography.call(3, packUint32('t'|'n'<<8|'u'<<16|'m'<<24, 1))
			typography.call(3, packUint32('l'|'n'<<8|'u'<<16|'m'<<24, 1))
			layout.call(40, uintptr(unsafe.Pointer(typography)), packUint32(0, uint32(len(units))))
			typography.release()
		}
	}
	return layout, len(units)
}

func (d *nativeDevice) text(s string, r Rect, c Color, style TextStyle) {
	key := layoutKey{s, r.W, r.H, style}
	layout := d.layouts.get(key)
	if layout == nil {
		if layout, _ = d.textLayout(s, r, style); layout == nil {
			return
		}
		d.layouts.keep(key, layout)
		d.layouts.built++
	}
	d.context.call(28, pointArg(Point{r.X, r.Y}), uintptr(unsafe.Pointer(layout)), d.setBrush(c), 6) // CLIP | ENABLE_COLOR_FONT
}

type textHitMetrics struct {
	start, length                uint32
	left, top, width, height     float32
	bidiLevel, isText, isTrimmed uint32
}

func (d *nativeDevice) inputCaret(in *TextInput, r Rect, c Color, style TextStyle) {
	content := []rune(in.DisplayText())
	caret := clampIndex(in.DisplayCaret(), len(content))
	// A trailing space gives an empty input and the end of a line a hit target.
	layout, _ := d.textLayout(string(append(content, ' ')), r, style)
	if layout == nil {
		return
	}
	defer layout.release()
	position := len(utf16.Encode(content[:caret]))
	var x, y float32
	var hit textHitMetrics
	if checkHR("IDWriteTextLayout.HitTestTextPosition", layout.call(65, uintptr(position), 0, uintptr(unsafe.Pointer(&x)),
		uintptr(unsafe.Pointer(&y)), uintptr(unsafe.Pointer(&hit)))) != nil {
		return
	}
	d.pushClip(r)
	defer d.popClip()
	d.line(Point{r.X + x, r.Y + y}, Point{r.X + x, r.Y + y + hit.height}, c, 1)
}

func (d *nativeDevice) bitmap(image *Bitmap, r Rect, opacity float32) {
	obj, _ := image.resource.(*comObject)
	if obj != nil {
		bounds := rectEdges(r)
		d.context.call(26, uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(&bounds)), floatArg(opacity), 1, 0) // DrawBitmap
	}
}

var wicBGRA = guid("{6FDDC324-4E03-4BFE-B185-3D77768DC910}")

func (d *nativeDevice) bitmapFromBytes(encoded []byte) (*Bitmap, error) {
	if len(encoded) == 0 || uint64(len(encoded)) > math.MaxUint32 {
		return nil, errors.New("invalid WIC image byte length")
	}
	// IWICStream borrows this buffer until the stream and decoder are released.
	var pin runtime.Pinner
	pin.Pin(&encoded[0])
	defer pin.Unpin()
	var stream, decoder, frame, converter, bitmap *comObject
	if err := checkHR("IWICImagingFactory.CreateStream", d.imaging.call(14, uintptr(unsafe.Pointer(&stream)))); err != nil {
		return nil, err
	}
	defer stream.release()
	if err := checkHR("IWICStream.InitializeFromMemory", stream.call(16, uintptr(unsafe.Pointer(&encoded[0])), uintptr(len(encoded)))); err != nil {
		return nil, err
	}
	if err := checkHR("IWICImagingFactory.CreateDecoderFromStream", d.imaging.call(4, uintptr(unsafe.Pointer(stream)), 0, 0,
		uintptr(unsafe.Pointer(&decoder)))); err != nil {
		return nil, err
	}
	defer decoder.release()
	if err := checkHR("IWICBitmapDecoder.GetFrame", decoder.call(13, 0, uintptr(unsafe.Pointer(&frame)))); err != nil {
		return nil, err
	}
	defer frame.release()
	var width, height uint32
	if err := checkHR("IWICBitmapSource.GetSize", frame.call(3, uintptr(unsafe.Pointer(&width)), uintptr(unsafe.Pointer(&height)))); err != nil {
		return nil, err
	}
	limit := uint32(d.context.call(55)) // GetMaximumBitmapSize
	if width == 0 || height == 0 || width > limit || height > limit {
		return nil, errors.New("WIC image dimensions exceed the device limit")
	}
	if err := checkHR("IWICImagingFactory.CreateFormatConverter", d.imaging.call(10, uintptr(unsafe.Pointer(&converter)))); err != nil {
		return nil, err
	}
	defer converter.release()
	if err := checkHR("IWICFormatConverter.Initialize", converter.call(8, uintptr(unsafe.Pointer(frame)), uintptr(unsafe.Pointer(&wicBGRA)), 0, 0, 0, 0)); err != nil {
		return nil, err
	}
	if err := checkHR("ID2D1DeviceContext.CreateBitmapFromWicBitmap", d.context.call(58, uintptr(unsafe.Pointer(converter)), 0,
		uintptr(unsafe.Pointer(&bitmap)))); err != nil {
		return nil, err
	}
	return &Bitmap{resource: bitmap}, nil
}
