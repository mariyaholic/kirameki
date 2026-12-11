package ui

import "math"

// frameLayout is the layout the window paints each frame. Fullscreen Watch
// gives the whole client area to the stage. Otherwise it clamps st.ScrollY to
// the theme's range, lays out again when the clamp moved it, and empties a
// stage that would cover a control.
func frameLayout(theme Theme, st *State, w, h, dpi float32) LayoutResult {
	if st.Fullscreen && st.View == ViewWatch {
		return LayoutResult{StageRect: Rect{X: 0, Y: 0, W: w, H: h}}
	}
	l := theme.Layout(st, w, h, dpi)
	if clamped := clampScroll(st.ScrollY, l.MaxScrollY); clamped != st.ScrollY {
		st.ScrollY = clamped
		l = theme.Layout(st, w, h, dpi)
	}
	l.StageRect = visibleStage(l, w, h)
	return l
}

// visibleStage checks the host contract even when a theme supplies a layout
// during a resize. Return an empty stage for a rectangle that covers controls.
func visibleStage(l LayoutResult, w, h float32) Rect {
	r := l.StageRect
	for _, n := range []float32{r.X, r.Y, r.W, r.H} {
		if math.IsNaN(float64(n)) || math.IsInf(float64(n), 0) {
			return Rect{}
		}
	}
	left, top := max(0, r.X), max(0, r.Y)
	right, bottom := min(w, r.X+r.W), min(h, r.Y+r.H)
	r = FitStage16x9(Rect{left, top, right - left, bottom - top})
	if r.W == 0 {
		return Rect{}
	}
	for _, hit := range l.Hits {
		if rectanglesOverlap(r, hit.Rect) {
			return Rect{}
		}
	}
	for _, bar := range [...]Rect{l.SeekBar, l.VolumeBar, l.OmniboxRect} {
		if rectanglesOverlap(r, bar) {
			return Rect{}
		}
	}
	return r
}

func rectanglesOverlap(a, b Rect) bool {
	return a.W > 0 && a.H > 0 && b.W > 0 && b.H > 0 &&
		a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func hitAt(hits []HitRegion, x, y float32) HitRegion {
	for i := len(hits) - 1; i >= 0; i-- {
		if hits[i].Rect.Contains(x, y) {
			return hits[i]
		}
	}
	return HitRegion{}
}

func hitByID(hits []HitRegion, id string) HitRegion {
	if id != "" {
		for _, hit := range hits {
			if hit.ID == id {
				return hit
			}
		}
	}
	return HitRegion{}
}

func clampScroll(scroll, maxScroll float32) float32 {
	if maxScroll <= 0 || scroll <= 0 || math.IsNaN(float64(scroll)) || math.IsNaN(float64(maxScroll)) {
		return 0
	}
	return min(scroll, maxScroll)
}
