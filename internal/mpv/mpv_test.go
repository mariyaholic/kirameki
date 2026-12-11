package mpv

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestArgsKeepURLAfterDoubleDash(t *testing.T) {
	p := Player{MPV: `C:\k\mpv.exe`, YTDLP: `C:\k\yt-dlp.exe`}
	args := p.Args("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	if len(args) < 2 || args[len(args)-2] != "--" {
		t.Fatalf("url is not behind --: %v", args)
	}
	if !strings.Contains(strings.Join(args, " "), `ytdl_hook-ytdl_path=C:\k\yt-dlp.exe`) {
		t.Fatalf("yt-dlp path not passed: %v", args)
	}
}

func TestFormatPrefersH264AndAvoidsAV1(t *testing.T) {
	if !strings.Contains(Format, "vcodec^=avc1") || !strings.Contains(Format, "vcodec!^=av01") {
		t.Fatalf("format does not prefer H.264 / avoid AV1: %s", Format)
	}
	if strings.Index(Format, "avc1") > strings.Index(Format, "av01") {
		t.Fatalf("AV1 is tried before H.264: %s", Format)
	}
	if strings.Count(Format, "height<=?1080") < 5 {
		t.Fatalf("not every choice is capped at 1080p: %s", Format)
	}
}

func TestConfigEnablesHardwareDecoding(t *testing.T) {
	if !strings.Contains(Config, "hwdec=auto-safe") {
		t.Fatal("hardware decoding not enabled")
	}
	if !strings.Contains(Config, "ytdl-format="+Format) {
		t.Fatal("config and format drifted apart")
	}
}

func TestConnStateTelemetryParsing(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()

	props := map[string]any{
		"media-title":            "Test Video",
		"path":                   "https://www.youtube.com/watch?v=f5P2K7q9mLx",
		"time-pos":               42.5,
		"duration":               300.0,
		"pause":                  false,
		"video-params/w":         1920,
		"video-params/h":         1080,
		"estimated-vf-fps":       59.94,
		"video-codec":            "H.264 / AVC / MPEG-4 AVC",
		"audio-codec-name":       "aac",
		"video-bitrate":          4200000.0,
		"demuxer-cache-duration": 12.4,
		"frame-drop-count":       2,
		"avsync":                 0.0015,
		"hwdec-current":          "d3d11va",
		"speed":                  1.25,
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer server.Close()
		r := bufio.NewScanner(server)
		for r.Scan() {
			var req struct {
				Command   []any `json:"command"`
				RequestID int64 `json:"request_id"`
			}
			if err := json.Unmarshal(r.Bytes(), &req); err != nil {
				return
			}
			var resp map[string]any
			if len(req.Command) >= 2 && req.Command[0] == "get_property" {
				name, _ := req.Command[1].(string)
				if val, ok := props[name]; ok {
					resp = map[string]any{"request_id": req.RequestID, "data": val, "error": "success"}
				} else {
					resp = map[string]any{"request_id": req.RequestID, "error": "property unavailable"}
				}
			}
			b, _ := json.Marshal(resp)
			_, _ = server.Write(append(b, '\n'))
		}
	}()

	c := newConn(client)
	st, err := c.State()
	_ = client.Close()
	<-done
	if err != nil {
		t.Fatalf("State() error = %v", err)
	}
	if st.Title != "Test Video" || st.Width != 1920 || st.Height != 1080 || st.FPS != 59.94 {
		t.Fatalf("unexpected resolution/fps: %+v", st)
	}
	if st.VideoCodec != "H.264 / AVC / MPEG-4 AVC" || st.AudioCodec != "aac" {
		t.Fatalf("unexpected codecs: %+v", st)
	}
	if st.Bitrate != 4200000 || st.CacheSec != 12.4 || st.Drops != 2 || st.AVSync != 0.0015 || st.Hwdec != "d3d11va" || st.Speed != 1.25 {
		t.Fatalf("unexpected telemetry: %+v", st)
	}
}
