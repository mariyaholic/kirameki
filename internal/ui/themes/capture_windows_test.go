//go:build windows && amd64

package themes

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mariyaholic/kirameki/internal/ui"
)

func TestNativeThemeFonts(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dev, err := ui.NewOffscreenDevice(32, 32)
	if err != nil {
		if os.Getenv("KIRAMEKI_TEST_NATIVE_UI") == "1" {
			t.Fatal(err)
		}
		t.Skipf("headless graphics unavailable: %v", err)
	}
	defer dev.Release()

	for _, entry := range catalog {
		theme := entry.makeTheme()
		if err := theme.Init(dev); err != nil {
			t.Errorf("%s: %v", entry.id, err)
		} else if !theme.(interface{ hasCustomFonts() bool }).hasCustomFonts() {
			t.Errorf("%s: DirectWrite did not load the embedded fonts", entry.id)
		}
		theme.Destroy()
	}
}

func (r *resources) hasCustomFonts() bool { return r.customFonts }

func TestCaptureNativeThemesPNG(t *testing.T) {
	dir := os.Getenv("KIRAMEKI_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set KIRAMEKI_CAPTURE_DIR to export the native theme PNGs")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manager := ui.NewThemeManager(nil)
	RegisterAll(manager)
	t.Cleanup(manager.Destroy)
	type captureJob struct {
		name     string
		id       string
		mode     ui.ViewMode
		w, h     int
		scale    float32
		debug    bool
		settings bool
	}
	var jobs []captureJob
	for _, id := range themeIDs {
		jobs = append(jobs,
			captureJob{name: id + "-browse", id: id, mode: ui.ViewBrowse, w: 1680, h: 1170, scale: 1.5, debug: false},
			captureJob{name: id + "-watch", id: id, mode: ui.ViewWatch, w: 1680, h: 1170, scale: 1.5, debug: false},
		)
	}
	jobs = append(jobs,
		captureJob{name: "uika-velvet-watch-1080", id: "uika-velvet", mode: ui.ViewWatch, w: 1920, h: 1080, scale: 1.0, debug: false},
		captureJob{name: "ava-aurora-watch-settings-1080", id: "ava-aurora", mode: ui.ViewWatch, w: 1920, h: 1080, scale: 1.0, debug: false, settings: true},
		captureJob{name: "ember-hifi-watch-1080", id: "ember-hifi", mode: ui.ViewWatch, w: 1920, h: 1080, scale: 1.0, debug: false},
		captureJob{name: "msn-98-watch-1080", id: "msn-98", mode: ui.ViewWatch, w: 1920, h: 1080, scale: 1.0, debug: false},
		captureJob{name: "msn-live-browse-1080", id: "msn-live", mode: ui.ViewBrowse, w: 1920, h: 1080, scale: 1.0, debug: false},
		captureJob{name: "msn-live-watch-1080", id: "msn-live", mode: ui.ViewWatch, w: 1920, h: 1080, scale: 1.0, debug: false},
		captureJob{name: "msn-live-watch-debug-1080", id: "msn-live", mode: ui.ViewWatch, w: 1920, h: 1080, scale: 1.0, debug: true},
		captureJob{name: "uika-velvet-watch-debug-1080", id: "uika-velvet", mode: ui.ViewWatch, w: 1920, h: 1080, scale: 1.0, debug: true},
		captureJob{name: "uika-paper-roll-watch-debug-1080", id: "uika-paper-roll", mode: ui.ViewWatch, w: 1920, h: 1080, scale: 1.0, debug: true},
	)
	for _, job := range jobs {
		t.Run(job.name, func(t *testing.T) {
			st := captureState(job.mode)
			st.DebugMode = job.debug
			st.SettingsOpen = job.settings
			path := filepath.Join(dir, job.name+".png")
			if err := ui.RenderThemePNG(manager, job.id, &st, uint32(job.w), uint32(job.h), job.scale, path); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			img, err := png.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			if b := img.Bounds(); b.Dx() != job.w || b.Dy() != job.h {
				t.Fatalf("PNG bounds = %v, want %dx%d", b, job.w, job.h)
			}
			if !img.(interface{ Opaque() bool }).Opaque() {
				t.Fatal("capture contains transparent pixels")
			}
			bg := img.At(0, 0)
			for y := 0; y < job.h; y += 16 {
				for x := 0; x < job.w; x += 16 {
					if img.At(x, y) != bg {
						return
					}
				}
			}
			t.Fatal("capture contains only one sampled color")
		})
	}
}

func captureState(view ui.ViewMode) ui.State {
	items := []ui.MediaCard{
		{
			ID: "f5P2K7q9mLx", Platform: "youtube", Title: "Why Black Holes Warp Time", Channel: "Veritasium",
			Duration: 1347, ShortURL: "youtu.be/f5P2K7q9mLx", Res: "1920x1080", FPS: "60 fps", VCodec: "h264",
		},
		{
			ID: "aqz-KE-bpKQ", Platform: "youtube", Title: "Big Buck Bunny", Channel: "Blender Foundation",
			Duration: 596, ShortURL: "youtu.be/aqz-KE-bpKQ", Res: "3840x2160", FPS: "60 fps", VCodec: "h264",
		},
		{
			ID: "uika-ym2608", Platform: "soundcloud", Title: "Korobeiniki (YM2608)", Channel: "Uika",
			Duration: 197, ShortURL: "soundcloud.com/uika/uika-ym2608", ACodec: "aac",
		},
		{
			ID: "optics-30fps", Platform: "youtube", Title: "Phase-Contrast Microscopy", Channel: "Applied Science",
			Duration: 1138, Res: "1920x1080", FPS: "30 fps", VCodec: "h264",
		},
		{
			ID: "odakyu-night", Platform: "youtube", Title: "Midnight Cab Ride on the Odakyu Line", Channel: "Rail Archive",
			Duration: 2462, Res: "1920x1080", FPS: "60 fps", VCodec: "h264",
		},
		{
			ID: "lagrange-l2", Platform: "youtube", Title: "Lagrange Point Station", Channel: "Orbital Notes",
			Duration: 781, Res: "1920x1080", FPS: "30 fps", VCodec: "vp9",
		},
	}
	playing := items[0]
	playing.Bitrate, playing.ACodec, playing.Cache = "5.8 Mbps", "aac", "18.4s"
	playing.Drops, playing.AVSync, playing.Color, playing.Speed = "0", "0.3 ms", "d3d11va", "1.0x"
	return ui.State{
		View: view, Section: ui.NavHome, Items: items, SelectedIdx: 0,
		UpNext: items[1:], SignedIn: true, AccountName: "Mariya",
		Playback: ui.PlaybackState{
			Active: &playing, Playing: true, PositionSec: 192.4, DurationSec: float64(playing.Duration), VolumePct: 72,
		},
	}
}
