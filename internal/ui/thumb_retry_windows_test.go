//go:build windows

package ui

import (
	"slices"
	"testing"
	"time"
)

func TestDrawRecordsMissingThumbnails(t *testing.T) {
	ctx := &DrawCtx{thumbs: map[string]*Bitmap{"have": {}}, missing: map[string]bool{}}
	if ctx.Thumbnail("have") == nil || ctx.Thumbnail("gone") != nil || ctx.Thumbnail("") != nil {
		t.Fatal("wrong lookups")
	}
	if len(ctx.missing) != 1 || !ctx.missing["gone"] {
		t.Fatalf("missing = %v, want only gone", ctx.missing)
	}
}

func TestWindowAsksAgainForMissingThumbnails(t *testing.T) {
	var asked [][]string
	w := NewWindow(nil, nil, Callbacks{OnThumbsMissing: func(keys []string) { asked = append(asked, keys) }})
	start := time.Unix(1000, 0)
	w.askForThumbnails(map[string]bool{"b": true, "a": true}, start)
	w.askForThumbnails(map[string]bool{"a": true, "c": true}, start.Add(time.Second))
	w.askForThumbnails(map[string]bool{"a": true}, start.Add(thumbRetry))
	want := [][]string{{"a", "b"}, {"c"}, {"a"}}
	if len(asked) != len(want) {
		t.Fatalf("asked %v, want %v", asked, want)
	}
	for i := range want {
		if !slices.Equal(asked[i], want[i]) {
			t.Fatalf("asked %v, want %v", asked, want)
		}
	}
}
