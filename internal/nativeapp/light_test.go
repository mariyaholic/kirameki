package nativeapp

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mariyaholic/kirameki/internal/mpv"
	"github.com/mariyaholic/kirameki/internal/ui"
)

// Light playback starts mpv with the 480p ladder and the small buffer, and a
// toggle tells the open mpv and is saved; off puts the normal values back.
func TestLightPlaybackReachesMpvAndConfig(t *testing.T) {
	var (
		mu    sync.Mutex
		spawn []string
		tuned [][][2]string
		saved []bool
	)
	c, err := New(Options{
		Home:      t.TempDir(),
		Engines:   makeFakeEngines(t),
		Omoi:      filepath.Join(t.TempDir(), "omoi.tsv"),
		LightMode: true,
		Player: mpv.Player{
			MPV:    "mpv.exe",
			Attach: func(string) bool { return false },
			Exec: func(_ string, args []string) (func() error, error) {
				mu.Lock()
				spawn = append([]string(nil), args...)
				mu.Unlock()
				return func() error { return nil }, nil
			},
		},
		Volume: func(int) error { return nil },
		Tune: func(p [][2]string) error {
			mu.Lock()
			tuned = append(tuned, p)
			mu.Unlock()
			return nil
		},
		SaveLightMode: func(on bool) error {
			mu.Lock()
			saved = append(saved, on)
			mu.Unlock()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !c.StateSnapshot().LightMode {
		t.Fatal("Light Playback saved as on starts off")
	}
	if err := c.Play(ui.MediaCard{ID: "f5P2K7q9mLx", Platform: "youtube", URL: "https://www.youtube.com/watch?v=f5P2K7q9mLx"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got := append([]string(nil), spawn...)
	mu.Unlock()
	url := slices.Index(got, "--")
	for _, arg := range mpv.LightArgs {
		at := slices.Index(got, arg)
		// mpv takes the last of a repeated option, so the light ladder must
		// come after the normal one and before the URL.
		if at < 0 || at > url || at < slices.Index(got, "--ytdl-format="+mpv.Format) {
			t.Fatalf("light arg %q missing or out of order in %v", arg, got)
		}
	}

	c.SetLight(false)
	c.SetLight(true)
	mu.Lock()
	defer mu.Unlock()
	// Play told mpv its replay settings first; the toggles come after.
	tuned = tuned[len(tuned)-2:]
	if !slices.Equal(tuned[0], mpv.NormalProps) || !slices.Equal(tuned[1], mpv.LightProps) {
		t.Fatalf("properties sent to mpv: %v", tuned)
	}
	if !slices.Equal(saved, []bool{false, true}) {
		t.Fatalf("saved settings: %v", saved)
	}
}

// The light ladder caps every rung at 480p, and both ladders prefer an MP4
// when a site gives no codec.
func TestLaddersCapHeightAndPreferMP4(t *testing.T) {
	light := mpv.Ladder(480)
	if strings.Contains(light, "1080") || strings.Count(light, "[height<=?480]") != 7 {
		t.Fatalf("light ladder: %s", light)
	}
	if !strings.Contains(mpv.Format, "/b[height<=?1080][ext=mp4]/b[height<=?1080]/b") {
		t.Fatalf("normal ladder lost its mp4 rung: %s", mpv.Format)
	}
}
