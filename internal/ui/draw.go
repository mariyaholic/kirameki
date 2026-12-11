package ui

import (
	"errors"
	"time"
)

type GradientStop struct {
	Position float32
	Color    Color
}

type Point struct{ X, Y float32 }

type TextAlign uint8

const (
	AlignLeft TextAlign = iota
	AlignRight
	AlignCenter
)

type TextStyle struct {
	Family                        string
	Size                          float32
	Weight                        uint16
	Italic, TabularNums, Ellipsis bool
	Align                         TextAlign
	Fonts                         *FontSet
}

type drawBackend interface {
	clear(Color)
	rectangle(Rect, float32, Color, float32)
	gradient(Rect, Point, Point, []GradientStop, bool)
	line(Point, Point, Color, float32)
	text(string, Rect, Color, TextStyle)
	inputCaret(*TextInput, Rect, Color, TextStyle)
	bitmap(*Bitmap, Rect, float32)
	blur(Rect, float32) error
	shader(string, Rect, float32) error
	pushClip(Rect)
	popClip()
}

type deviceBackend interface {
	drawBackend
	resize(uint32, uint32) error
	release()
	resetThemeResources()
	bitmapFromBytes([]byte) (*Bitmap, error)
	newFontSet(...[]byte) (*FontSet, error)
}

// Device owns graphics resources on its creating window thread.
type Device struct{ impl deviceBackend }

func (d *Device) Resize(w, h uint32) error {
	if d == nil || d.impl == nil {
		return nil
	}
	return d.impl.resize(w, h)
}

func (d *Device) Release() {
	if d != nil && d.impl != nil {
		d.impl.release()
		d.impl = nil
	}
}

func (d *Device) resetThemeResources() {
	if d != nil && d.impl != nil {
		d.impl.resetThemeResources()
	}
}

// Bitmap owns a decoded GPU image. Release it on the creating device's thread.
type Bitmap struct{ resource interface{ release() } }

func (b *Bitmap) Release() {
	if b != nil && b.resource != nil {
		b.resource.release()
		b.resource = nil
	}
}

// BitmapFromBytes decodes an image in a format supported by WIC.
func (d *Device) BitmapFromBytes(encoded []byte) (*Bitmap, error) {
	if d == nil || d.impl == nil {
		return nil, errors.New("bitmap requires a graphics device")
	}
	return d.impl.bitmapFromBytes(encoded)
}

// FontSet holds a DirectWrite collection. Themes release it from Destroy.
type FontSet struct {
	resource interface{ release() }
	cleanup  func()
}

func (f *FontSet) Release() {
	if f != nil && f.resource != nil {
		f.resource.release()
		f.resource = nil
	}
	if f != nil && f.cleanup != nil {
		f.cleanup()
		f.cleanup = nil
	}
}

// NewFontSet creates a collection from TTF, OTF, or WOFF2 data. Empty input
// selects the system collection. TextStyle.Family selects a face.
func (d *Device) NewFontSet(files ...[]byte) (*FontSet, error) {
	if d == nil || d.impl == nil {
		return &FontSet{}, nil
	}
	return d.impl.newFontSet(files...)
}

// DrawCtx is valid during Theme.Draw. A context without a Device is safe to
// use in headless layout and drawing tests. Coordinates are physical pixels.
type DrawCtx struct {
	Device *Device
	Now    time.Time
	thumbs map[string]*Bitmap
	// missing collects the keys a frame asked for and did not have, so the
	// window can ask for them again.
	missing map[string]bool
	clips   int
}

// Thumbnail looks up a decoded GPU bitmap by MediaCard.ThumbKey().
func (c *DrawCtx) Thumbnail(key string) *Bitmap {
	if c == nil || key == "" {
		return nil
	}
	if bmp := c.thumbs[key]; bmp != nil {
		return bmp
	}
	if c.missing != nil {
		c.missing[key] = true
	}
	return nil
}

func (c *DrawCtx) frameTime() time.Time {
	if c != nil && !c.Now.IsZero() {
		return c.Now
	}
	return time.Now()
}

func (c *DrawCtx) drawInputCaret(input *TextInput, r Rect, color Color, style TextStyle) {
	if b := c.backend(); b != nil && r.W > 0 && r.H > 0 {
		b.inputCaret(input, r, color, style)
	}
}

func (c *DrawCtx) backend() drawBackend {
	if c == nil || c.Device == nil {
		return nil
	}
	return c.Device.impl
}

func (c *DrawCtx) Clear(color Color) {
	if b := c.backend(); b != nil {
		b.clear(color)
	}
}

func (c *DrawCtx) FillRect(r Rect, color Color) { c.FillRoundedRect(r, 0, color) }

func (c *DrawCtx) StrokeRect(r Rect, color Color, width float32) {
	c.StrokeRoundedRect(r, 0, color, width)
}

func (c *DrawCtx) FillRoundedRect(r Rect, radius float32, color Color) {
	if b := c.backend(); b != nil && r.W > 0 && r.H > 0 {
		b.rectangle(r, min(max(0, radius), min(r.W, r.H)/2), color, 0)
	}
}

func (c *DrawCtx) StrokeRoundedRect(r Rect, radius float32, color Color, width float32) {
	if b := c.backend(); b != nil && r.W > 0 && r.H > 0 && width > 0 {
		b.rectangle(r, min(max(0, radius), min(r.W, r.H)/2), color, width)
	}
}

func (c *DrawCtx) FillLinearGradient(r Rect, start, end Point, stops []GradientStop) {
	if b := c.backend(); b != nil && r.W > 0 && r.H > 0 && len(stops) > 0 {
		b.gradient(r, start, end, stops, false)
	}
}

func (c *DrawCtx) FillRadialGradient(r Rect, center, radii Point, stops []GradientStop) {
	if b := c.backend(); b != nil && r.W > 0 && r.H > 0 && radii.X > 0 && radii.Y > 0 && len(stops) > 0 {
		b.gradient(r, center, radii, stops, true)
	}
}

func (c *DrawCtx) DrawLine(start, end Point, color Color, width float32) {
	if b := c.backend(); b != nil && width > 0 {
		b.line(start, end, color, width)
	}
}

func (c *DrawCtx) DrawText(s string, r Rect, color Color, style TextStyle) {
	if b := c.backend(); b != nil && s != "" && r.W > 0 && r.H > 0 {
		b.text(s, r, color, style)
	}
}

func (c *DrawCtx) DrawBitmap(image *Bitmap, r Rect, opacity float32) {
	if b := c.backend(); b != nil && image != nil && r.W > 0 && r.H > 0 && opacity > 0 {
		b.bitmap(image, r, min(opacity, 1))
	}
}

// DrawBlurRect blurs the pixels already drawn under r. Sigma is measured in pixels.
func (c *DrawCtx) DrawBlurRect(r Rect, sigma float32) error {
	if b := c.backend(); b != nil && r.W > 0 && r.H > 0 && sigma > 0 {
		return b.blur(r, min(sigma, 250))
	}
	return nil
}

// DrawShaderBackground draws an HLSL pixel shader with a main entry point.
// Constant buffer b0 holds float4(width, height, phase, 0). SV_Position is
// local to r in pixels and phase is normalized to [0, 1).
func (c *DrawCtx) DrawShaderBackground(hlsl string, r Rect, phase float32) error {
	if b := c.backend(); b != nil && hlsl != "" && r.W > 0 && r.H > 0 {
		return b.shader(hlsl, r, phase)
	}
	return nil
}

func (c *DrawCtx) PushClip(r Rect) {
	if b := c.backend(); b != nil {
		b.pushClip(r)
		c.clips++
	}
}

func (c *DrawCtx) PopClip() {
	if b := c.backend(); b != nil && c.clips > 0 {
		b.popClip()
		c.clips--
	}
}
