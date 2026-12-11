//go:build windows && amd64

package ui_test

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mariyaholic/kirameki/internal/ui"
	"github.com/mariyaholic/kirameki/internal/ui/themes"
)

// TestThemeMatrixRenders draws the theme matrix through Direct2D on an
// offscreen texture (WARP, or the GPU when WARP is missing). Set
// KIRAMEKI_MATRIX_DIR to keep every frame as a PNG for review.
func TestThemeMatrixRenders(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	outDir := os.Getenv("KIRAMEKI_MATRIX_DIR")
	for _, sz := range []matrixSize{{w: 740, h: 500, dpi: 1}, {w: 1120, h: 780, dpi: 1}, {w: 1680, h: 1170, dpi: 1.5}} {
		dev, err := ui.NewOffscreenDevice(uint32(sz.w), uint32(sz.h))
		if err != nil {
			if os.Getenv("KIRAMEKI_TEST_NATIVE_UI") == "1" {
				t.Fatal(err)
			}
			t.Skipf("headless graphics unavailable: %v", err)
		}
		manager := ui.NewThemeManager(nil)
		themes.RegisterAll(manager)
		render := func(t *testing.T, id string, st *ui.State, phase float32) []byte {
			t.Helper()
			if err := manager.Switch(id, dev); err != nil {
				t.Fatal(err)
			}
			theme := manager.Active()
			st.ActiveTheme = id
			l := ui.FrameLayout(theme, st, sz.w, sz.h, sz.dpi)
			px, err := ui.RenderPixels(dev, matrixClock, func(ctx *ui.DrawCtx) { theme.Draw(ctx, st, l, phase) })
			if err != nil {
				t.Fatal(err)
			}
			return px
		}
		var firstTheme []byte
		for _, id := range themes.IDs() {
			for _, sc := range matrixScenarios {
				t.Run(id+"/"+sc.name+"/"+sz.String(), func(t *testing.T) {
					st := sc.build()
					px := render(t, id, st, 0.37)
					l := ui.FrameLayout(manager.Active(), st, sz.w, sz.h, sz.dpi)
					checkPixels(t, px, int(sz.w), int(sz.h), st, l)
					if sz.w == 1120 && sc.name == "browse-home" && id == themes.IDs()[0] {
						firstTheme = px
					}
					if sz.w == 1120 {
						if again := render(t, id, sc.build(), 0.37); !bytes.Equal(px, again) {
							t.Errorf("a second render of the same state differs in %d bytes", diffBytes(px, again))
						}
					}
					if outDir != "" {
						writeMatrixPNG(t, filepath.Join(outDir, sz.String()), id+"-"+sc.name, px, int(sz.w), int(sz.h))
					}
				})
			}
			if sz.w != 1120 {
				continue
			}
			t.Run(id+"/motion", func(t *testing.T) {
				cycle := manager.Active().CycleSeconds()
				reduced := func() *ui.State { s := sc("browse-home"); s.ReducedMotion = true; return s }
				a, b := render(t, id, reduced(), 0), render(t, id, reduced(), 0.37)
				if !bytes.Equal(a, b) {
					t.Errorf("reduced motion still animates: phase 0 and 0.37 differ in %d bytes", diffBytes(a, b))
				}
				if cycle > 0 {
					a, b = render(t, id, sc("browse-home"), 0), render(t, id, sc("browse-home"), 0.37)
					if bytes.Equal(a, b) {
						t.Errorf("theme declares a %.0fs cycle but phase 0 and 0.37 render the same frame", cycle)
					}
				}
			})
		}
		if sz.w == 1120 && firstTheme != nil {
			t.Run("switch-round-trip", func(t *testing.T) {
				// Every theme has been active since the first frame. Returning
				// to the first theme must reproduce its frame exactly.
				if back := render(t, themes.IDs()[0], sc("browse-home"), 0.37); !bytes.Equal(firstTheme, back) {
					t.Errorf("%s renders differently after visiting every theme (%d bytes)", themes.IDs()[0], diffBytes(firstTheme, back))
				}
			})
		}
		manager.Destroy()
		dev.Release()
	}
}

func sc(name string) *ui.State {
	for _, s := range matrixScenarios {
		if s.name == name {
			return s.build()
		}
	}
	panic("unknown scenario " + name)
}

func diffBytes(a, b []byte) int {
	n := 0
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			n++
		}
	}
	return n + max(len(a), len(b)) - min(len(a), len(b))
}

func pixelAt(px []byte, w, x, y int) uint32 {
	i := 4 * (y*w + x)
	return uint32(px[i]) | uint32(px[i+1])<<8 | uint32(px[i+2])<<16
}

func checkPixels(t *testing.T, px []byte, w, h int, st *ui.State, l ui.LayoutResult) {
	t.Helper()
	if len(px) != 4*w*h {
		t.Fatalf("got %d bytes for %dx%d", len(px), w, h)
	}
	colors := map[uint32]bool{}
	for y := 0; y < h; y += 7 {
		for x := 0; x < w; x += 7 {
			colors[pixelAt(px, w, x, y)] = true
		}
	}
	// A fullscreen frame is the stage alone; mpv paints over all of it.
	if len(colors) < 16 && !(st.Fullscreen && st.View == ui.ViewWatch) {
		t.Errorf("frame has %d sampled colours; the theme drew little or nothing", len(colors))
	}
	// Every control must be visible: its rectangle holds more than one colour
	// (a label, an icon, an edge or a fill against the surface).
	for _, hit := range l.Hits {
		x0, y0 := max(0, int(hit.Rect.X)), max(0, int(hit.Rect.Y))
		x1, y1 := min(w, int(hit.Rect.X+hit.Rect.W)), min(h, int(hit.Rect.Y+hit.Rect.H))
		if x1-x0 < 6 || y1-y0 < 6 {
			continue
		}
		first, varied := pixelAt(px, w, x0, y0), false
		for y := y0; y < y1 && !varied; y++ {
			for x := x0; x < x1; x++ {
				if pixelAt(px, w, x, y) != first {
					varied = true
					break
				}
			}
		}
		if !varied {
			t.Errorf("control %q (%s) at %+v is a flat block with no visible label or edge", hit.ID, hit.Kind, hit.Rect)
		}
	}
}

func writeMatrixPNG(t *testing.T, dir, name string, px []byte, w, h int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(px); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = px[i+2], px[i+1], px[i], 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, strings.ReplaceAll(name, "/", "-")+".png"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
