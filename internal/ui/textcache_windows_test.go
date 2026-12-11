//go:build windows && amd64

package ui

import (
	"runtime"
	"testing"
	"time"
)

// A frame redrawn with the same text reuses the text layouts of the frame
// before, so an ambient redraw does not shape every string again. Text that
// leaves the screen is released after one frame without it. Before this,
// every DrawText built a new format and layout, and shaping them kept an idle
// window busy.
func TestTextLayoutsCarryOverOneFrame(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dev, err := NewOffscreenDevice(320, 120)
	if err != nil {
		t.Skip(err)
	}
	defer dev.Release()
	native := &dev.impl.(*offscreenDevice).nativeDevice
	style := TextStyle{Size: 14}
	frame := func(texts ...string) {
		t.Helper()
		if _, err := dev.renderOffscreen(time.Time{}, func(c *DrawCtx) {
			for i, s := range texts {
				c.DrawText(s, Rect{X: 4, Y: float32(4 + 20*i), W: 300, H: 18}, Color{R: 1, G: 1, B: 1, A: 1}, style)
			}
		}); err != nil {
			t.Fatal(err)
		}
	}

	frame("Home", "History")
	built := native.layouts.built
	if built != 2 {
		t.Fatalf("first frame built %d layouts, want 2", built)
	}
	frame("Home", "History")
	frame("Home", "History")
	if native.layouts.built != built {
		t.Fatalf("unchanged frames built %d more layouts", native.layouts.built-built)
	}

	frame("Home", "Search")
	if native.layouts.built != built+1 {
		t.Fatalf("one new string built %d layouts, want 1", native.layouts.built-built)
	}
	if n := native.layouts.held(); n != 2 {
		t.Fatalf("holding %d layouts after History left the screen, want 2", n)
	}
}
