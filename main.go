//go:build windows

// Kirameki plays videos in mpv, a small hardware-accelerated player, instead of
// a browser tab. Its own window browses YouTube and hands each video to mpv
// before the watch page can start a stream. A kirameki: link or a copied
// address opens the same window with that video queued.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/mariyaholic/kirameki/internal/engines"
	"github.com/mariyaholic/kirameki/internal/mpv"
	"github.com/mariyaholic/kirameki/internal/nativeapp"
	"github.com/mariyaholic/kirameki/internal/omoi"
	"github.com/mariyaholic/kirameki/internal/platform"
	"github.com/mariyaholic/kirameki/internal/shell"
	"github.com/mariyaholic/kirameki/internal/ui"
	"github.com/mariyaholic/kirameki/internal/ui/themes"
	"github.com/mariyaholic/kirameki/internal/winsys"
)

const appName = "Kirameki"

// updateEvery is how often yt-dlp is refreshed; YouTube changes often enough
// that a stale copy is the usual reason playback stops working.
const updateEvery = 7 * 24 * time.Hour

type config struct {
	DiscordAppID string `json:"discord_app_id,omitempty"`
	OmoiPath     string `json:"omoi_path,omitempty"`
	YtdlpUpdated int64  `json:"ytdlp_updated,omitempty"`
	Theme        string `json:"theme,omitempty"`
	Volume       *int   `json:"volume,omitempty"`
	DebugMode    bool   `json:"debug_mode,omitempty"`
	LightMode    bool   `json:"light_mode,omitempty"`
	// StreamReplays, ShareNoTag and ShareFromTime are the Replays and
	// Sharing settings; their zero values are the defaults.
	StreamReplays bool `json:"stream_replays,omitempty"`
	ShareNoTag    bool `json:"share_no_tag,omitempty"`
	ShareFromTime bool `json:"share_from_time,omitempty"`
	ThumbsMax     bool `json:"thumbs_max,omitempty"`
}

func main() {
	home := dataDir()
	cfg := loadConfig(home)
	if exe, err := os.Executable(); err == nil {
		_ = winsys.RegisterProtocol(exe)
	}
	eng := engines.New(filepath.Join(home, "bin"))
	player := mpv.Player{MPV: eng.MPV(), YTDLP: eng.YTDLP()}

	legacy := slices.Contains(os.Args[1:], "--legacy-shell")
	pending := requestedLink()
	if !winsys.SingleInstance() {
		// Another Kirameki is open: play the video in its player and leave.
		if pending != "" {
			var err error
			if legacy {
				err = shell.Forward(player, eng.Ready(), pending, home)
			} else {
				err = nativeapp.Forward(player, eng.Ready(), pending, home)
			}
			if err != nil {
				winsys.Tell(appName, err.Error(), true)
			}
		}
		return
	}
	go refreshEngines(home, player)

	if legacy {
		// Legacy WebView2 shell fallback; without WebView2 a link still plays headless.
		if err := shell.Run(shell.Options{
			Home:    home,
			Engines: eng,
			Player:  player,
			Omoi:    omoi.Path(cfg.OmoiPath),
			AppID:   cfg.DiscordAppID,
			Pending: pending,
		}); err != nil {
			winsys.Tell(appName, err.Error(), true)
		}
		return
	}

	tm := ui.NewThemeManager(nil)
	themes.RegisterAll(tm)
	if err := nativeapp.Run(nativeapp.Options{
		Home:          home,
		Engines:       eng,
		Player:        player,
		Omoi:          omoi.Path(cfg.OmoiPath),
		AppID:         cfg.DiscordAppID,
		Pending:       pending,
		Theme:         cfg.Theme,
		VolumePct:     cfg.Volume,
		DebugMode:     cfg.DebugMode,
		LightMode:     cfg.LightMode,
		StreamReplays: cfg.StreamReplays,
		ShareNoTag:    cfg.ShareNoTag,
		ShareFromTime: cfg.ShareFromTime,
		ThumbsMax:     cfg.ThumbsMax,
		Themes:        tm,
		SaveTheme: func(id string) error {
			updateConfig(home, func(c *config) {
				c.Theme = id
			})
			return nil
		},
		SaveVolume: func(pct int) error {
			updateConfig(home, func(c *config) {
				v := pct
				c.Volume = &v
			})
			return nil
		},
		SaveDebugMode: func(on bool) error {
			updateConfig(home, func(c *config) {
				c.DebugMode = on
			})
			return nil
		},
		SaveLightMode: func(on bool) error {
			updateConfig(home, func(c *config) {
				c.LightMode = on
			})
			return nil
		},
		SaveReplays: func(keep bool) error {
			updateConfig(home, func(c *config) {
				c.StreamReplays = !keep
			})
			return nil
		},
		SaveThumbs: func(max bool) error {
			updateConfig(home, func(c *config) {
				c.ThumbsMax = max
			})
			return nil
		},
		SaveShare: func(tag, fromTime bool) error {
			updateConfig(home, func(c *config) {
				c.ShareNoTag, c.ShareFromTime = !tag, fromTime
			})
			return nil
		},
	}); err != nil {
		winsys.Tell(appName, err.Error(), true)
	}
}

// requestedLink returns the video asked for on the command line or clipboard.
func requestedLink() string {
	raw := ""
	for _, arg := range os.Args[1:] {
		switch arg {
		case "", "--welcome", "--shell", "--legacy-shell":
			continue
		default:
			raw = arg
		}
		break
	}
	if raw == "" {
		raw = platform.Find(winsys.ClipboardText())
	}
	if raw == "" {
		return ""
	}
	t, err := platform.Normalize(raw)
	if err != nil {
		winsys.Tell(appName, "Kirameki plays video and audio links from YouTube, Twitch, Bilibili, Vimeo, "+
			"Dailymotion, Niconico, SoundCloud, Rumble, Odysee, Streamable, Reddit and Facebook.\n\n"+
			"This is not one of those:\n\n"+clip(raw, 200), true)
		return ""
	}
	return t.URL
}

func dataDir() string {
	base, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, appName)
}

var configMu sync.Mutex

func loadConfig(home string) config {
	var c config
	if data, err := os.ReadFile(filepath.Join(home, "config.json")); err == nil {
		_ = json.Unmarshal(data, &c)
	}
	return c
}

func saveConfig(home string, c config) {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(home, 0o755)
	tmp, err := os.CreateTemp(home, "config-*.json.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	_, writeErr := tmp.Write(append(data, '\n'))
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, filepath.Join(home, "config.json")); err != nil {
		_ = os.Remove(tmpName)
	}
}

func updateConfig(home string, fn func(*config)) {
	configMu.Lock()
	defer configMu.Unlock()
	c := loadConfig(home)
	fn(&c)
	saveConfig(home, c)
}

// refreshEngines updates yt-dlp when it is older than a week, and records the
// time only when the update actually succeeded.
func refreshEngines(home string, player mpv.Player) {
	configMu.Lock()
	cfg := loadConfig(home)
	configMu.Unlock()
	if cfg.YtdlpUpdated != 0 && time.Since(time.Unix(cfg.YtdlpUpdated, 0)) < updateEvery {
		return
	}
	if player.Update(90*time.Second) != nil {
		return
	}
	updateConfig(home, func(c *config) {
		c.YtdlpUpdated = time.Now().Unix()
	})
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
