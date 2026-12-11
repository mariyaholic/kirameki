//go:build windows

package nativeapp

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/mariyaholic/kirameki/internal/mpv"
	"github.com/mariyaholic/kirameki/internal/ui"
)

// The disk cache leaves a gigabyte free, takes at most 1 GiB, and is not used
// at all when less than 128 MiB would be left for it.
func TestReplayCacheLeavesTheDriveRoom(t *testing.T) {
	cases := []struct {
		free uint64
		want int
	}{
		{0, 0},
		{replaySpare, 0},
		{replaySpare + 127<<20, 0},
		{replaySpare + 128<<20, 128},
		{replaySpare + 600<<20, 600},
		{200 << 30, replayCacheMax},
	}
	for _, c := range cases {
		if got := replayCacheSize(c.free); got != c.want {
			t.Errorf("free %d MiB: cache %d MiB, want %d", c.free>>20, got, c.want)
		}
	}
}

func TestReplayPropsKeepOnDiskOrStream(t *testing.T) {
	keep := mpv.ReplayProps(`C:\cache`, 512, true)
	want := [][2]string{{"loop-file", "no"}, {"cache-on-disk", "yes"}, {"demuxer-cache-dir", `C:\cache`}, {"demuxer-max-back-bytes", "512MiB"}}
	if !slices.Equal(keep, want) {
		t.Fatalf("keep: %v", keep)
	}
	for light, back := range map[bool]string{true: "4MiB", false: "16MiB"} {
		stream := mpv.ReplayProps(`C:\cache`, 0, light)
		if !slices.Equal(stream, [][2]string{{"loop-file", "no"}, {"cache-on-disk", "no"}, {"demuxer-max-back-bytes", back}}) {
			t.Fatalf("stream, light %v: %v", light, stream)
		}
	}
}

// A new mpv starts with the replay settings after the light ones, an open mpv
// is told them before the video loads, and the Replays choice is saved.
func TestReplaySettingsReachMpvAndConfig(t *testing.T) {
	var (
		mu    sync.Mutex
		spawn []string
		tuned [][][2]string
		saved []bool
	)
	home := t.TempDir()
	c, err := New(Options{
		Home:      home,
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
		SaveReplays: func(keep bool) error {
			mu.Lock()
			saved = append(saved, keep)
			mu.Unlock()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !c.StateSnapshot().KeepReplays {
		t.Fatal("Replays does not start as Keep a Copy")
	}
	c.SetReplays(false)
	if err := c.Play(ui.MediaCard{ID: "f5P2K7q9mLx", Platform: "youtube", URL: "https://www.youtube.com/watch?v=f5P2K7q9mLx"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := mpv.ReplayProps(filepath.Join(home, "cache", "mpv"), 0, true)
	if len(tuned) != 1 || !slices.Equal(tuned[0], want) {
		t.Fatalf("properties sent to mpv: %v", tuned)
	}
	url := slices.Index(spawn, "--")
	light := slices.Index(spawn, mpv.LightArgs[len(mpv.LightArgs)-1])
	for _, arg := range mpv.PropArgs(want) {
		at := slices.Index(spawn, arg)
		if at < 0 || at > url || at < light {
			t.Fatalf("replay arg %q missing or out of order in %v", arg, spawn)
		}
	}
	if !slices.Equal(saved, []bool{false}) || c.StateSnapshot().KeepReplays {
		t.Fatalf("saved %v, state keep %v", saved, c.StateSnapshot().KeepReplays)
	}
}
