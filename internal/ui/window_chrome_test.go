//go:build windows

package ui

import (
	"fmt"
	"sync/atomic"
	"testing"
)

func TestThemeChromeStyleAndHitPrecedence(t *testing.T) {
	cases := []struct {
		id         string
		wantCorner uint32
	}{
		{"uika-velvet", dwmwcRound},
		{"ava-aurora", dwmwcRound},
		{"ember-hifi", dwmwcDoNotRound},
		{"yahoo-messenger", dwmwcRound},
		{"msn-98", dwmwcDoNotRound},
		{"msn-live", dwmwcRound},
	}
	for _, tc := range cases {
		corner, border := themeChromeStyle(tc.id)
		if corner != tc.wantCorner {
			t.Errorf("%s: corner = %d, want %d", tc.id, corner, tc.wantCorner)
		}
		if border == 0 {
			t.Errorf("%s: border COLORREF should be non-zero", tc.id)
		}
	}

	hits := []HitRegion{
		{ID: "avatar", Kind: HitCard, Rect: Rect{X: 800, Y: 100, W: 200, H: 150}},
		{ID: "uika-velvet", Kind: HitTheme, Rect: Rect{X: 820, Y: 120, W: 160, H: 24}},
	}
	got := hitAt(hits, 850, 130)
	if got.ID != "uika-velvet" || got.Kind != HitTheme {
		t.Fatalf("hitAt = %+v, want Settings drawer HitTheme to take precedence", got)
	}
}

type mockThumbResource struct {
	released *atomic.Int32
}

func (m *mockThumbResource) release() {
	m.released.Add(1)
}

type mockThumbBackend struct {
	released atomic.Int32
}

func (*mockThumbBackend) clear(Color)                                       {}
func (*mockThumbBackend) rectangle(Rect, float32, Color, float32)           {}
func (*mockThumbBackend) gradient(Rect, Point, Point, []GradientStop, bool) {}
func (*mockThumbBackend) line(Point, Point, Color, float32)                 {}
func (*mockThumbBackend) text(string, Rect, Color, TextStyle)               {}
func (*mockThumbBackend) inputCaret(*TextInput, Rect, Color, TextStyle)     {}
func (*mockThumbBackend) bitmap(*Bitmap, Rect, float32)                     {}
func (*mockThumbBackend) blur(Rect, float32) error                          { return nil }
func (*mockThumbBackend) shader(string, Rect, float32) error                { return nil }
func (*mockThumbBackend) pushClip(Rect)                                     {}
func (*mockThumbBackend) popClip()                                          {}
func (*mockThumbBackend) resize(uint32, uint32) error                       { return nil }
func (*mockThumbBackend) release()                                          {}
func (*mockThumbBackend) resetThemeResources()                              {}
func (b *mockThumbBackend) bitmapFromBytes([]byte) (*Bitmap, error) {
	return &Bitmap{resource: &mockThumbResource{released: &b.released}}, nil
}
func (*mockThumbBackend) newFontSet(...[]byte) (*FontSet, error) { return &FontSet{}, nil }

func TestThumbnailCacheLRUEviction(t *testing.T) {
	backend := &mockThumbBackend{}
	w := NewWindow(nil, nil, Callbacks{})
	w.device = &Device{impl: backend}

	for i := 0; i < maxThumbCache+8; i++ {
		w.setThumbnailOnUI(fmt.Sprintf("https://i.ytimg.com/vi/id%d/hqdefault.jpg", i), []byte("img"))
	}
	if got := len(w.thumbs); got != maxThumbCache {
		t.Fatalf("cached thumbs = %d, want %d", got, maxThumbCache)
	}
	if got := backend.released.Load(); got != 8 {
		t.Fatalf("evicted bitmaps released = %d, want 8", got)
	}

	ctx := &DrawCtx{Device: w.device, thumbs: w.thumbLookup}
	oldCard := MediaCard{ThumbURL: "https://i.ytimg.com/vi/id0/hqdefault.jpg"}
	if ctx.Thumbnail(oldCard.ThumbKey()) != nil {
		t.Fatal("oldest entry should have been evicted")
	}
	newCard := MediaCard{ID: "id100", Platform: "youtube", ThumbURL: "https://i.ytimg.com/vi/id100/hqdefault.jpg"}
	if ctx.Thumbnail(newCard.ThumbKey()) == nil {
		t.Fatal("newest entry should be available via DrawCtx.Thumbnail(card.ThumbKey())")
	}

	w.clearThumbnails()
	if got := backend.released.Load(); got != int32(maxThumbCache+8) {
		t.Fatalf("total released after clearThumbnails = %d, want %d", got, maxThumbCache+8)
	}
}
