package ui

import "math"

// FrameLayout exposes the window's per-frame layout to external tests.
func FrameLayout(theme Theme, st *State, w, h, dpi float32) LayoutResult {
	return frameLayout(theme, st, w, h, dpi)
}

// OpenClips reports clips a Draw pushed and did not pop.
func OpenClips(ctx *DrawCtx) int { return ctx.clips }

// DrawCall is one backend call seen by a Recorder.
type DrawCall struct {
	Op     string
	Text   string
	Rect   Rect
	Color  Color
	Style  TextStyle
	Floats []float32
}

// Recorder is a draw backend that keeps every call for inspection.
type Recorder struct {
	Calls             []DrawCall
	Depth, MaxDepth   int
	Underflows        int
	ThemeResets       int
	FontSets, Bitmaps int
}

// NewRecordingDevice returns a Device whose drawing is recorded, not shown.
func NewRecordingDevice() (*Device, *Recorder) {
	r := &Recorder{}
	return &Device{impl: r}, r
}

func (r *Recorder) add(c DrawCall) { r.Calls = append(r.Calls, c) }

func (r *Recorder) clear(c Color) { r.add(DrawCall{Op: "clear", Color: c}) }
func (r *Recorder) rectangle(rect Rect, radius float32, c Color, width float32) {
	r.add(DrawCall{Op: "rect", Rect: rect, Color: c, Floats: []float32{radius, width}})
}
func (r *Recorder) gradient(rect Rect, a, b Point, stops []GradientStop, radial bool) {
	f := []float32{a.X, a.Y, b.X, b.Y}
	for _, s := range stops {
		f = append(f, s.Position, s.Color.R, s.Color.G, s.Color.B, s.Color.A)
	}
	op := "linear"
	if radial {
		op = "radial"
	}
	r.add(DrawCall{Op: op, Rect: rect, Floats: f})
}
func (r *Recorder) line(a, b Point, c Color, width float32) {
	r.add(DrawCall{Op: "line", Color: c, Floats: []float32{a.X, a.Y, b.X, b.Y, width}})
}
func (r *Recorder) text(s string, rect Rect, c Color, style TextStyle) {
	r.add(DrawCall{Op: "text", Text: s, Rect: rect, Color: c, Style: style})
}
func (r *Recorder) inputCaret(in *TextInput, rect Rect, c Color, style TextStyle) {
	r.add(DrawCall{Op: "caret", Text: in.Text(), Rect: rect, Color: c, Style: style})
}
func (r *Recorder) bitmap(_ *Bitmap, rect Rect, opacity float32) {
	r.add(DrawCall{Op: "bitmap", Rect: rect, Floats: []float32{opacity}})
}
func (r *Recorder) blur(rect Rect, sigma float32) error {
	r.add(DrawCall{Op: "blur", Rect: rect, Floats: []float32{sigma}})
	return nil
}
func (r *Recorder) shader(_ string, rect Rect, phase float32) error {
	r.add(DrawCall{Op: "shader", Rect: rect, Floats: []float32{phase}})
	return nil
}
func (r *Recorder) pushClip(rect Rect) {
	r.add(DrawCall{Op: "push", Rect: rect})
	r.Depth++
	r.MaxDepth = max(r.MaxDepth, r.Depth)
}
func (r *Recorder) popClip() {
	r.add(DrawCall{Op: "pop"})
	if r.Depth == 0 {
		r.Underflows++
		return
	}
	r.Depth--
}
func (r *Recorder) resize(uint32, uint32) error { return nil }
func (r *Recorder) release()                    {}
func (r *Recorder) resetThemeResources()        { r.ThemeResets++ }
func (r *Recorder) bitmapFromBytes([]byte) (*Bitmap, error) {
	r.Bitmaps++
	return &Bitmap{resource: nopResource{}}, nil
}
func (r *Recorder) newFontSet(...[]byte) (*FontSet, error) {
	r.FontSets++
	return &FontSet{resource: nopResource{}}, nil
}

type nopResource struct{}

func (nopResource) release() {}

// Reset forgets recorded calls before the next frame.
func (r *Recorder) Reset() { r.Calls, r.Depth, r.MaxDepth, r.Underflows = nil, 0, 0, 0 }

// Finite reports whether every number in the call is finite.
func (c DrawCall) Finite() bool {
	vals := append([]float32{c.Rect.X, c.Rect.Y, c.Rect.W, c.Rect.H, c.Color.R, c.Color.G, c.Color.B, c.Color.A, c.Style.Size}, c.Floats...)
	for _, v := range vals {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return false
		}
	}
	return true
}
