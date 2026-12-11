package themes

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mariyaholic/kirameki/internal/ui"
)

var themeIDs = []string{"uika-velvet", "uika-paper-roll", "ava-aurora", "ember-hifi", "yahoo-messenger", "msn-98", "msn-live"}

func TestAllFiveThemesLazySwitch(t *testing.T) {
	manager := ui.NewThemeManager(nil)
	RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	if got := IDs(); strings.Join(got, ",") != strings.Join(themeIDs, ",") {
		t.Fatalf("IDs() = %v, want %v", got, themeIDs)
	}
	if manager.Active() != nil || len(manager.Available()) != len(themeIDs) {
		t.Fatalf("registration activated a theme or registered the wrong set: %v", manager.Available())
	}
	var previous ui.Theme
	for range 2 {
		for _, id := range themeIDs {
			if err := manager.Switch(id, nil); err != nil {
				t.Fatal(err)
			}
			current := manager.Active()
			if manager.ActiveID() != id || current == nil || current == previous {
				t.Fatalf("switch to %s left active ID %q and theme %T", id, manager.ActiveID(), current)
			}
			if fonts := current.(interface{ fontSet() *ui.FontSet }).fontSet(); fonts == nil {
				t.Fatalf("%s did not initialize its font collection", id)
			}
			if previous != nil && previous.(interface{ fontSet() *ui.FontSet }).fontSet() != nil {
				t.Fatalf("%s still holds its font collection", previous.ID())
			}
			previous = current
		}
	}
	manager.Destroy()
	if manager.Active() != nil || manager.ActiveID() != "" || previous.(interface{ fontSet() *ui.FontSet }).fontSet() != nil {
		t.Fatal("Destroy retained the active theme or its font collection")
	}
}

func TestAllFiveThemesLayoutInvariants(t *testing.T) {
	const width, height = 1120, 780
	manager := ui.NewThemeManager(nil)
	RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	item := ui.MediaCard{Title: "Test stream", Channel: "Test channel", ShortURL: "youtu.be/example", Platform: "youtube", Duration: 600}
	for _, id := range themeIDs {
		if err := manager.Switch(id, nil); err != nil {
			t.Fatal(err)
		}
		theme := manager.Active()
		for _, dpi := range []float32{1, 1.5} {
			for _, view := range []ui.ViewMode{ui.ViewBrowse, ui.ViewWatch} {
				t.Run(fmt.Sprintf("%s/%.1fx/view%d", id, dpi, view), func(t *testing.T) {
					st := &ui.State{
						View: view, ActiveTheme: id, Items: []ui.MediaCard{item, item, item, item, item, item},
						UpNext:   []ui.MediaCard{item, item},
						Playback: ui.PlaybackState{Active: &item, Playing: true, DurationSec: 600, PositionSec: 135, VolumePct: 80},
					}
					for _, accessible := range []bool{false, true} {
						st.ReducedMotion, st.HighContrast = accessible, accessible
						layout := theme.Layout(st, width, height, dpi)
						stage := layout.StageRect
						if view == ui.ViewWatch {
							if stage.W < 640 || stage.H < 360 || math.Abs(float64(stage.W)/float64(stage.H)-16.0/9) >= 0.02 {
								t.Fatalf("invalid stage dimensions: %+v", stage)
							}
							if stage.X < 0 || stage.Y < 0 || stage.X+stage.W > width || stage.Y+stage.H > height {
								t.Fatalf("stage outside client area: %+v", stage)
							}
							for _, edge := range []float32{stage.X, stage.Y, stage.X + stage.W, stage.Y + stage.H} {
								if math.Trunc(float64(edge)) != float64(edge) {
									t.Fatalf("fractional stage boundary: %+v", stage)
								}
							}
							for _, hit := range layout.Hits {
								if intersects(stage, hit.Rect) {
									t.Errorf("%s overlaps the stage: %+v", hit.ID, hit.Rect)
								}
							}
							for _, bar := range []ui.Rect{layout.SeekBar, layout.VolumeBar} {
								if bar.W <= 0 || bar.H <= 0 || intersects(stage, bar) {
									t.Errorf("invalid transport bar: %+v", bar)
								}
							}
						} else if stage != (ui.Rect{}) {
							t.Fatalf("Browse contains a stage: %+v", stage)
						}
						theme.Draw(&ui.DrawCtx{}, st, layout, 0.37)
					}
				})
			}
		}
	}
}

func intersects(a, b ui.Rect) bool {
	return a.W > 0 && a.H > 0 && b.W > 0 && b.H > 0 &&
		a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func TestNoMonospaceOrEmDash(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("locate theme sources: %v", err)
	}
	banned := []string{
		"mono" + "space", "con" + "solas", "cour" + "ier", "cas" + "cadia", "jetbrains " + "mono",
		"ibm plex " + "mono", "departure " + "mono", "geist " + "mono", "roboto " + "mono",
		"space " + "mono", "martian " + "mono", "source code " + "pro", "lucida " + "console",
		"fira " + "code", "cutive " + "mono",
	}
	for _, file := range files {
		if file == "themes_test.go" {
			continue
		}
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		normalized := strings.ToLower(string(body))
		normalized = strings.NewReplacer("-", " ", "_", " ").Replace(normalized)
		for _, font := range banned {
			if strings.Contains(normalized, font) {
				t.Errorf("%s contains a banned font family %q", file, font)
			}
		}
		if strings.ContainsRune(string(body), rune(0x2014)) {
			t.Errorf("%s contains U+2014", file)
		}
	}
}

func TestTopBarNoOverlapAt740And1120(t *testing.T) {
	manager := ui.NewThemeManager(nil)
	RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	item := ui.MediaCard{Title: "Test stream", Channel: "Channel", ShortURL: "youtu.be/example"}
	sizes := []struct {
		w, h, dpi float32
	}{
		{740, 500, 1},
		{1120, 780, 1},
		{1120, 780, 1.5},
	}
	for _, id := range themeIDs {
		if err := manager.Switch(id, nil); err != nil {
			t.Fatal(err)
		}
		theme := manager.Active()
		for _, sz := range sizes {
			st := &ui.State{
				View:        ui.ViewBrowse,
				ActiveTheme: id,
				Items:       []ui.MediaCard{item, item, item, item, item},
			}
			l := theme.Layout(st, sz.w, sz.h, sz.dpi)
			var topHits []ui.HitRegion
			for _, hit := range l.Hits {
				if hit.Rect.Y < 80*sz.dpi {
					topHits = append(topHits, hit)
				}
			}
			for i := 0; i < len(topHits); i++ {
				for j := i + 1; j < len(topHits); j++ {
					if intersects(topHits[i].Rect, topHits[j].Rect) {
						t.Errorf("%s at %.0fx%.0f@%.1fx: %s %+v overlaps %s %+v",
							id, sz.w, sz.h, sz.dpi, topHits[i].ID, topHits[i].Rect, topHits[j].ID, topHits[j].Rect)
					}
				}
			}
		}
	}
}

func TestScrollYClampAndMaxScroll(t *testing.T) {
	manager := ui.NewThemeManager(nil)
	RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	items := make([]ui.MediaCard, 25)
	for i := range items {
		items[i] = ui.MediaCard{Title: fmt.Sprintf("Stream %d", i)}
	}
	for _, id := range themeIDs {
		if err := manager.Switch(id, nil); err != nil {
			t.Fatal(err)
		}
		theme := manager.Active()
		browse := theme.Layout(&ui.State{View: ui.ViewBrowse, Items: items}, 1120, 780, 1)
		if browse.MaxScrollY <= 0 {
			t.Fatalf("%s: expected positive MaxScrollY for 25 items, got %v", id, browse.MaxScrollY)
		}
		// Layout with overscrolled ScrollY should clamp cleanly to last window of items.
		atMax := theme.Layout(&ui.State{View: ui.ViewBrowse, Items: items, ScrollY: browse.MaxScrollY}, 1120, 780, 1)
		over := theme.Layout(&ui.State{View: ui.ViewBrowse, Items: items, ScrollY: browse.MaxScrollY + 5000}, 1120, 780, 1)
		if len(atMax.Hits) != len(over.Hits) {
			t.Fatalf("%s: overscroll changed visible hits %d vs %d", id, len(atMax.Hits), len(over.Hits))
		}
		for i := range atMax.Hits {
			if atMax.Hits[i] != over.Hits[i] {
				t.Fatalf("%s: overscroll hit[%d] = %+v, want %+v", id, i, over.Hits[i], atMax.Hits[i])
			}
		}
		short := theme.Layout(&ui.State{View: ui.ViewBrowse, Items: items[:3]}, 1120, 780, 1)
		if short.MaxScrollY != 0 {
			t.Fatalf("%s: expected MaxScrollY=0 for 3 items, got %v", id, short.MaxScrollY)
		}
	}
}

func TestSettingsDrawerAndChromeInvariants(t *testing.T) {
	manager := ui.NewThemeManager(nil)
	RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	item := ui.MediaCard{Title: "Test stream", Channel: "Test channel", ShortURL: "youtu.be/example", Platform: "youtube", Duration: 600}
	for _, id := range themeIDs {
		if err := manager.Switch(id, nil); err != nil {
			t.Fatal(err)
		}
		theme := manager.Active()
		for _, view := range []ui.ViewMode{ui.ViewBrowse, ui.ViewWatch} {
			for _, sz := range []struct{ w, h, dpi float32 }{{740, 500, 1}, {1120, 780, 1}, {1120, 780, 1.5}} {
				closed := theme.Layout(&ui.State{
					View: view, ActiveTheme: id, Items: []ui.MediaCard{item, item, item, item, item},
					UpNext:   []ui.MediaCard{item},
					Playback: ui.PlaybackState{Active: &item, DurationSec: 600, PositionSec: 120, VolumePct: 80},
				}, sz.w, sz.h, sz.dpi)
				if closed.CaptionRect.W <= 0 || closed.CaptionRect.H <= 0 {
					t.Fatalf("%s view%d %.0fx%.0f@%.1fx: missing CaptionRect", id, view, sz.w, sz.h, sz.dpi)
				}
				var hasMin, hasMax, hasClose, hasSettings int
				for _, hit := range closed.Hits {
					switch hit.Kind {
					case ui.HitTheme:
						t.Errorf("%s view%d: unexpected inline HitTheme %q when SettingsOpen=false", id, view, hit.ID)
					case ui.HitWinMin:
						hasMin++
					case ui.HitWinMax:
						hasMax++
					case ui.HitWinClose:
						hasClose++
					case ui.HitSettings:
						hasSettings++
					}
				}
				if hasMin != 1 || hasMax != 1 || hasClose != 1 || hasSettings < 1 {
					t.Errorf("%s view%d %.0fx%.0f@%.1fx: chrome hits min=%d max=%d close=%d settings=%d",
						id, view, sz.w, sz.h, sz.dpi, hasMin, hasMax, hasClose, hasSettings)
				}
			}

			for _, signedIn := range []bool{false, true} {
				st := &ui.State{
					View: view, ActiveTheme: id, SettingsOpen: true, SignedIn: signedIn, AccountName: "Ava",
					Items:    []ui.MediaCard{item, item, item, item, item},
					UpNext:   []ui.MediaCard{item},
					Playback: ui.PlaybackState{Active: &item, Playing: true, DurationSec: 600, PositionSec: 120, VolumePct: 80},
				}
				open := theme.Layout(st, 1120, 780, 1)
				if open.SettingsRect.W <= 0 || open.SettingsRect.H <= 0 {
					t.Fatalf("%s view%d: missing SettingsRect when SettingsOpen=true", id, view)
				}
				if open.SettingsRect.X < 0 || open.SettingsRect.Y < 0 || open.SettingsRect.X+open.SettingsRect.W > 1120 || open.SettingsRect.Y+open.SettingsRect.H > 780 {
					t.Fatalf("%s view%d: SettingsRect out of bounds: %+v", id, view, open.SettingsRect)
				}
				if view == ui.ViewWatch {
					if open.StageRect.W < 640 || open.StageRect.H < 360 {
						t.Errorf("%s watch with SettingsOpen shrank StageRect too far: %+v", id, open.StageRect)
					}
					if intersects(open.StageRect, open.SettingsRect) {
						t.Errorf("%s watch: SettingsRect %+v overlaps StageRect %+v", id, open.SettingsRect, open.StageRect)
					}
				}
				seenThemes := map[string]bool{}
				var hasAuth bool
				var drawerHits []ui.HitRegion
				for _, hit := range open.Hits {
					if view == ui.ViewWatch && intersects(open.StageRect, hit.Rect) {
						t.Errorf("%s watch: hit %q overlaps StageRect", id, hit.ID)
					}
					if open.SettingsRect.Contains(hit.Rect.X+1, hit.Rect.Y+1) &&
						(hit.ID == "settings-close" || hit.ID == "settings-account" || hit.ID == "settings-debug" || hit.ID == "settings-light" || hit.ID == "settings-keys" || hit.Kind == ui.HitTheme ||
							hit.Kind == ui.HitReplays || hit.Kind == ui.HitShareTag || hit.Kind == ui.HitShareTime || hit.Kind == ui.HitThumbs) {
						drawerHits = append(drawerHits, hit)
					}
					if hit.Kind == ui.HitTheme {
						seenThemes[hit.ID] = true
					}
					if (!signedIn && hit.Kind == ui.HitSignIn) || (signedIn && hit.Kind == ui.HitSignOut) {
						hasAuth = true
					}
				}
				for _, tid := range themeIDs {
					if !seenThemes[tid] {
						t.Errorf("%s view%d: Settings drawer missing theme %q", id, view, tid)
					}
				}
				var hasDebug bool
				for _, hit := range open.Hits {
					if hit.ID == "settings-debug" && hit.Kind == ui.HitDebug {
						hasDebug = true
					}
				}
				if !hasDebug {
					t.Errorf("%s view%d: Settings drawer missing debug toggle", id, view)
				}
				if !hasAuth {
					t.Errorf("%s view%d signedIn=%v: Settings drawer missing auth action", id, view, signedIn)
				}
				for i := 0; i < len(drawerHits); i++ {
					for j := i + 1; j < len(drawerHits); j++ {
						if intersects(drawerHits[i].Rect, drawerHits[j].Rect) {
							t.Errorf("%s view%d: drawer hit %q overlaps %q", id, view, drawerHits[i].ID, drawerHits[j].ID)
						}
					}
				}
				theme.Draw(&ui.DrawCtx{}, st, open, 0.25)
			}
		}
	}
}

func TestNoOmniboxAndSearchSubmitExists(t *testing.T) {
	manager := ui.NewThemeManager(nil)
	RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	item := ui.MediaCard{
		ID: "f5P2K7q9mLx", Platform: "youtube", Title: "Test stream", Channel: "Channel",
		ShortURL: "youtu.be/f5P2K7q9mLx", ThumbURL: "https://i.ytimg.com/vi/f5P2K7q9mLx/hqdefault.jpg",
	}
	for _, id := range themeIDs {
		if err := manager.Switch(id, nil); err != nil {
			t.Fatal(err)
		}
		theme := manager.Active()
		for _, view := range []ui.ViewMode{ui.ViewBrowse, ui.ViewWatch} {
			st := &ui.State{
				View: view, ActiveTheme: id, OmniboxOpen: true,
				Query: &ui.TextInput{}, Items: []ui.MediaCard{item, item},
				UpNext:   []ui.MediaCard{item},
				Playback: ui.PlaybackState{Active: &item, DurationSec: 600, VolumePct: 80},
			}
			l := theme.Layout(st, 1120, 780, 1)
			var hasInput, hasSubmit bool
			for _, hit := range l.Hits {
				if strings.Contains(strings.ToLower(hit.Label), "omnibox") || strings.Contains(strings.ToLower(hit.ID), "omnibox") {
					t.Errorf("%s view%d: leftover omnibox reference in hit %+v", id, view, hit)
				}
				if hit.Kind == ui.HitOmnibox {
					hasInput = true
				}
				if hit.Kind == ui.HitSearchSubmit {
					hasSubmit = true
				}
			}
			if !hasInput {
				t.Errorf("%s view%d: expected inline search HitOmnibox input/trigger", id, view)
			}
			if view == ui.ViewBrowse && !hasSubmit {
				t.Errorf("%s Browse: expected HitSearchSubmit button", id)
			}
		}
	}
	if got := item.ThumbKey(); got != item.ThumbURL {
		t.Fatalf("ThumbKey() = %q, want %q", got, item.ThumbURL)
	}
	fallback := ui.MediaCard{ID: "abc", Platform: "youtube"}
	if got := fallback.ThumbKey(); got != "youtube:abc" {
		t.Fatalf("fallback ThumbKey() = %q, want %q", got, "youtube:abc")
	}
}

func TestStandardizedLabelsReturnWatchAndFullscreen(t *testing.T) {
	manager := ui.NewThemeManager(nil)
	RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	item := ui.MediaCard{
		ID: "f5P2K7q9mLx", Platform: "youtube", Title: "Test stream", Channel: "Channel",
		ShortURL: "youtu.be/f5P2K7q9mLx", Res: "1920x1080", FPS: "60 fps", Color: "d3d11va",
	}
	forbidden := []string{"resume", "eject deck", "omoi library", "stage.exe", "msn_75.exe", "omoi.dir", "search.exe"}
	for _, id := range themeIDs {
		if err := manager.Switch(id, nil); err != nil {
			t.Fatal(err)
		}
		theme := manager.Active()

		// Browse with active playback must expose Return to Watch, Pause/Play, Stop.
		browse := theme.Layout(&ui.State{
			View: ui.ViewBrowse, ActiveTheme: id, Items: []ui.MediaCard{item, item},
			Playback: ui.PlaybackState{Active: &item, Playing: true, DurationSec: 600, VolumePct: 80},
		}, 1920, 1080, 1)
		var hasReturnWatch, hasPause, hasStop bool
		for _, hit := range browse.Hits {
			low := strings.ToLower(hit.Label)
			for _, bad := range forbidden {
				if strings.Contains(low, bad) {
					t.Errorf("%s Browse: forbidden legacy label %q in %+v", id, bad, hit)
				}
			}
			switch hit.Kind {
			case ui.HitReturnWatch:
				hasReturnWatch = true
				if hit.Label != "Return to Watch" {
					t.Errorf("%s: ReturnWatch label = %q", id, hit.Label)
				}
			case ui.HitPause:
				hasPause = true
			case ui.HitStop:
				hasStop = true
			}
		}
		if !hasReturnWatch || !hasPause || !hasStop {
			t.Errorf("%s Browse with active stream: returnWatch=%v pause=%v stop=%v", id, hasReturnWatch, hasPause, hasStop)
		}

		// Watch must expose Back and Fullscreen; Fullscreen=true fills screen with zero hits.
		watch := theme.Layout(&ui.State{
			View: ui.ViewWatch, ActiveTheme: id, Items: []ui.MediaCard{item, item},
			UpNext:   []ui.MediaCard{item},
			Playback: ui.PlaybackState{Active: &item, Playing: false, DurationSec: 600, VolumePct: 80},
		}, 1920, 1080, 1)
		var hasBack, hasFullscreen bool
		for _, hit := range watch.Hits {
			low := strings.ToLower(hit.Label)
			for _, bad := range forbidden {
				if strings.Contains(low, bad) {
					t.Errorf("%s Watch: forbidden legacy label %q in %+v", id, bad, hit)
				}
			}
			if hit.Kind == ui.HitBack && hit.Label == "Back" {
				hasBack = true
			}
			if hit.Kind == ui.HitFullscreen && hit.Label == "Fullscreen" {
				hasFullscreen = true
			}
		}
		if !hasBack || !hasFullscreen {
			t.Errorf("%s Watch: back=%v fullscreen=%v", id, hasBack, hasFullscreen)
		}

		fs := theme.Layout(&ui.State{
			View: ui.ViewWatch, Fullscreen: true, ActiveTheme: id,
			Playback: ui.PlaybackState{Active: &item, Playing: true, DurationSec: 600},
		}, 1920, 1080, 1)
		if fs.StageRect != (ui.Rect{X: 0, Y: 0, W: 1920, H: 1080}) || len(fs.Hits) != 0 {
			t.Errorf("%s Fullscreen: stage=%+v hits=%d", id, fs.StageRect, len(fs.Hits))
		}
	}
}

// Every theme's Watch dock carries Loop and Share at 1280 x 720 and up, in the
// free run between the keys and the volume, clear of every other control.
func TestWatchDockHasLoopAndShare(t *testing.T) {
	manager := ui.NewThemeManager(nil)
	RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	item := ui.MediaCard{ID: "f5P2K7q9mLx", Platform: "youtube", Title: "Test stream", Channel: "Channel", ShortURL: "youtu.be/f5P2K7q9mLx"}
	for _, id := range themeIDs {
		if err := manager.Switch(id, nil); err != nil {
			t.Fatal(err)
		}
		for _, size := range [][2]float32{{1280, 720}, {1920, 1080}} {
			for _, copied := range []bool{false, true} {
				st := &ui.State{View: ui.ViewWatch, ActiveTheme: id, UpNext: []ui.MediaCard{item}, ShareCopied: copied,
					Playback: ui.PlaybackState{Active: &item, Playing: true, DurationSec: 600, VolumePct: 80, Loop: copied}}
				l := manager.Active().Layout(st, size[0], size[1], 1)
				var loop, share ui.HitRegion
				for _, hit := range l.Hits {
					switch hit.Kind {
					case ui.HitLoop:
						loop = hit
					case ui.HitShare:
						share = hit
					}
				}
				wantLoop, wantShare := "Loop: Off", "Share"
				if copied {
					wantLoop, wantShare = "Loop: On", "Copied"
				}
				if loop.Label != wantLoop || share.Label != wantShare {
					t.Errorf("%s %v: loop %q, share %q; want %q, %q", id, size, loop.Label, share.Label, wantLoop, wantShare)
					continue
				}
				for _, hit := range l.Hits {
					for _, mine := range []ui.HitRegion{loop, share} {
						if hit.ID != mine.ID && intersects(hit.Rect, mine.Rect) {
							t.Errorf("%s %v: %q overlaps %q", id, size, mine.ID, hit.ID)
						}
					}
				}
				for _, bar := range []ui.Rect{l.SeekBar, l.VolumeBar, l.StageRect} {
					if intersects(bar, loop.Rect) || intersects(bar, share.Rect) {
						t.Errorf("%s %v: Loop or Share overlaps %+v", id, size, bar)
					}
				}
			}
		}
	}
}
