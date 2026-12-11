package ui

import (
	"math"
	"time"
)

const DefaultStageTransitionDuration = 240 * time.Millisecond

type StageTransition struct {
	From, To Rect
	Start    time.Time
	Duration time.Duration
}

func (t StageTransition) Current(now time.Time, reducedMotion bool) (Rect, bool) {
	duration := t.Duration
	if duration <= 0 {
		duration = DefaultStageTransitionDuration
	}
	elapsed := now.Sub(t.Start)
	switch {
	case reducedMotion || elapsed >= duration:
		return t.To, true
	case elapsed <= 0:
		return t.From, false
	}
	progress := stageEase(float64(elapsed) / float64(duration))
	lerp := func(a, b float32) float32 { return a + (b-a)*float32(progress) }
	return Rect{lerp(t.From.X, t.To.X), lerp(t.From.Y, t.To.Y), lerp(t.From.W, t.To.W), lerp(t.From.H, t.To.H)}, false
}

func stageEase(progress float64) float64 {
	lo, hi := 0.0, 1.0
	for range 24 {
		t := (lo + hi) / 2
		x := 3*(1-t)*(1-t)*t*0.22 + 3*(1-t)*t*t*0.36 + t*t*t
		if x < progress {
			lo = t
		} else {
			hi = t
		}
	}
	t := (lo + hi) / 2
	return 1 - (1-t)*(1-t)*(1-t)
}

// FitStage16x9 returns the largest exact 16:9 rectangle on integer pixel
// boundaries inside bounds. An odd remaining pixel goes on the right or bottom.
func FitStage16x9(bounds Rect) Rect {
	x0, y0 := math.Ceil(float64(bounds.X)), math.Ceil(float64(bounds.Y))
	x1 := math.Floor(float64(bounds.X) + float64(bounds.W))
	y1 := math.Floor(float64(bounds.Y) + float64(bounds.H))
	units := math.Floor(min((x1-x0)/16, (y1-y0)/9))
	if units < 1 || math.IsNaN(units) || math.IsInf(x0, 0) || math.IsInf(y0, 0) || math.IsInf(x1, 0) || math.IsInf(y1, 0) {
		return Rect{}
	}
	w, h := units*16, units*9
	return Rect{float32(x0 + math.Floor((x1-x0-w)/2)), float32(y0 + math.Floor((y1-y0-h)/2)), float32(w), float32(h)}
}
