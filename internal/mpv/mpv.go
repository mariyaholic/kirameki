//go:build windows

// Package mpv starts mpv with Kirameki's settings, hands new videos to the
// window that is already open, and reports what is playing.
package mpv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// Pipe is the mpv control channel, so a second video replaces the first in
// the same window instead of opening another.
const Pipe = `\\.\pipe\kirameki-mpv`

// Ladder asks yt-dlp for streams the graphics hardware can decode, at most
// maxH pixels tall: H.264 first (decoded in hardware by practically every PC
// since 2010), then VP9, never AV1 unless nothing else exists. Some sites
// (Internet Archive, Twitch clips, Kick, Odysee, Facebook) publish no codec
// for their files; among those an MP4 is taken before anything else, because
// the alternative is often Theora or VP8, which only the CPU decodes.
func Ladder(maxH int) string {
	h := "[height<=?" + strconv.Itoa(maxH) + "]"
	return "bv*" + h + "[vcodec^=avc1]+ba[acodec^=mp4a]/" +
		"bv*" + h + "[vcodec^=avc1]+ba/" +
		"b" + h + "[vcodec^=avc1]/" +
		"bv*" + h + "[vcodec!^=av01]+ba/" +
		"b" + h + "[vcodec!^=av01]/" +
		"b" + h + "[ext=mp4]/" +
		"b" + h + "/b"
}

// Format is the ladder for normal playback, at most 1080p.
var Format = Ladder(1080)

// LightArgs make mpv use less memory: at most 480p, which also lightens the
// decoder's frame pool, and a quarter of the normal stream buffer. Later
// options win on mpv's command line, so these override Format and mpv.conf.
var LightArgs = []string{
	"--ytdl-format=" + Ladder(480),
	"--demuxer-max-bytes=16MiB",
	"--demuxer-max-back-bytes=4MiB",
}

// LightProps are LightArgs as properties, for an mpv that is already open;
// NormalProps put the mpv.conf values back. Both apply from the next video.
var (
	LightProps  = [][2]string{{"ytdl-format", Ladder(480)}, {"demuxer-max-bytes", "16MiB"}, {"demuxer-max-back-bytes", "4MiB"}}
	NormalProps = [][2]string{{"ytdl-format", Format}, {"demuxer-max-bytes", "64MiB"}, {"demuxer-max-back-bytes", "16MiB"}}
)

// ReplayProps set how the next video is kept for a loop or a seek back, and
// turn looping off, since a loop belongs to one video. With cacheMiB above
// zero, mpv keeps up to that much of what it has played in files under dir
// (it deletes them when the video closes), so a loop replays from disk.
// Otherwise the back buffer is the in-memory one, and a loop fetches the
// video again.
func ReplayProps(dir string, cacheMiB int, light bool) [][2]string {
	props := [][2]string{{"loop-file", "no"}}
	if cacheMiB > 0 {
		return append(props, [2]string{"cache-on-disk", "yes"}, [2]string{"demuxer-cache-dir", dir},
			[2]string{"demuxer-max-back-bytes", strconv.Itoa(cacheMiB) + "MiB"})
	}
	back := "16MiB"
	if light {
		back = "4MiB"
	}
	return append(props, [2]string{"cache-on-disk", "no"}, [2]string{"demuxer-max-back-bytes", back})
}

// LoopProps turn looping of the video on screen on or off.
func LoopProps(on bool) [][2]string {
	if on {
		return [][2]string{{"loop-file", "inf"}}
	}
	return [][2]string{{"loop-file", "no"}}
}

// PropArgs writes properties as command-line options for a new mpv.
func PropArgs(props [][2]string) []string {
	args := make([]string, 0, len(props))
	for _, p := range props {
		args = append(args, "--"+p[0]+"="+p[1])
	}
	return args
}

// Config is mpv.conf in the portable_config folder beside mpv.exe.
var Config = `# Written by Kirameki. Edit freely: Kirameki only writes this file if it is missing.
hwdec=auto-safe
profile=fast
ytdl-format=` + Format + `
demuxer-max-bytes=64MiB
demuxer-max-back-bytes=16MiB
force-window=immediate
keep-open=no
autofit-larger=80%x80%
title=${media-title} - Kirameki
`

// Player knows where mpv and yt-dlp live.
type Player struct {
	MPV, YTDLP string

	// Exec starts the player. Tests replace it; nil uses os/exec.
	Exec func(exe string, args []string) (wait func() error, err error)
	// Attach hands a URL to a player that is already open. Nil uses the pipe.
	Attach func(url string) bool
}

// Handoff gives url to the mpv window Kirameki opened earlier, replacing what
// it plays, or reports that there is none.
func (p Player) Handoff(url string) bool {
	if p.Attach != nil {
		return p.Attach(url)
	}
	f, err := openPipe(Pipe)
	if err != nil {
		return false
	}
	defer f.Close()
	_ = f.SetWriteDeadline(time.Now().Add(2 * time.Second))
	msg, _ := json.Marshal(map[string]any{"command": []string{"loadfile", url, "replace"}})
	_, err = f.Write(append(msg, '\n'))
	return err == nil
}

// WriteConfig creates portable_config/mpv.conf if it does not exist.
func (p Player) WriteConfig() error {
	dir := filepath.Join(filepath.Dir(p.MPV), "portable_config")
	path := filepath.Join(dir, "mpv.conf")
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(Config), 0o644)
}

// Args is the mpv command line for url: the H.264-first ladder, the control
// pipe, then the URL after "--" so mpv can never read it as an option.
func (p Player) Args(url string, extra ...string) []string {
	args := []string{
		"--input-ipc-server=" + Pipe,
		"--script-opts=ytdl_hook-ytdl_path=" + p.YTDLP,
		// The ladder travels with the launch, so an edited mpv.conf cannot
		// silently put AV1 back in front of H.264.
		"--ytdl-format=" + Format,
	}
	args = append(args, extra...)
	return append(args, "--", url)
}

// ErrPlayback means mpv started but could not play the video.
var ErrPlayback = errors.New("the video could not be played")

// Play starts mpv without waiting for it to exit. onExit, when non-nil, runs
// once with ErrPlayback when mpv reports it could not open the video.
func (p Player) Play(url string, onExit func(error), extra ...string) error {
	args := p.Args(url, extra...)
	if p.Exec != nil {
		wait, err := p.Exec(p.MPV, args)
		if err != nil {
			return err
		}
		if onExit != nil {
			go func() { onExit(classify(wait())) }()
		}
		return nil
	}
	cmd := exec.Command(p.MPV, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	if onExit != nil {
		go func() { onExit(classify(cmd.Wait())) }()
	} else {
		go cmd.Wait()
	}
	return nil
}

// classify turns mpv's "could not open the file" exit into ErrPlayback.
func classify(err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 2 {
		return ErrPlayback
	}
	return nil
}

// State is what mpv reports about the open window.
type State struct {
	// Path is the address mpv is playing, which can differ from the last link
	// Kirameki handed over: a playlist advances, or another launch replaces it.
	Path       string  `json:"path"`
	Title      string  `json:"title"`
	Position   float64 `json:"position"`
	Duration   float64 `json:"duration"`
	Paused     bool    `json:"paused"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	FPS        float64 `json:"fps"`
	VideoCodec string  `json:"video_codec"`
	AudioCodec string  `json:"audio_codec"`
	Bitrate    float64 `json:"bitrate"`
	CacheSec   float64 `json:"cache_sec"`
	Drops      int     `json:"drops"`
	AVSync     float64 `json:"avsync"`
	Hwdec      string  `json:"hwdec"`
	Speed      float64 `json:"speed"`
}

// Conn is one connection to mpv's control pipe. Requests and replies are
// serialized on it: each request writes, then reads its own reply, with a
// deadline on both so a request mpv never answers fails instead of blocking.
type Conn struct {
	rw     io.ReadWriteCloser
	reader *bufio.Reader
	mu     sync.Mutex
	nextID int64
}

// Dial connects to the running mpv. It fails when no window is open.
func Dial() (*Conn, error) {
	f, err := openPipe(Pipe)
	if err != nil {
		return nil, err
	}
	return newConn(f), nil
}

// openPipe opens a named pipe for overlapped I/O. os.OpenFile opens it for
// synchronous I/O, where SetReadDeadline fails with "file type does not
// support deadline" and a read mpv never answers blocks for good: that froze
// the monitor, and with it the playback clock and now-playing.json.
func openPipe(name string) (*os.File, error) {
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(h), name), nil
}

func newConn(rw io.ReadWriteCloser) *Conn {
	return &Conn{rw: rw, reader: bufio.NewReader(rw)}
}

func (c *Conn) request(timeout time.Duration, command ...any) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	id := c.nextID
	msg, _ := json.Marshal(map[string]any{"command": command, "request_id": id})
	if d, ok := c.rw.(interface{ SetDeadline(time.Time) error }); ok {
		_ = d.SetDeadline(time.Now().Add(timeout))
		defer func() { _ = d.SetDeadline(time.Time{}) }()
	}
	if _, err := c.rw.Write(append(msg, '\n')); err != nil {
		return nil, err
	}
	for {
		line, err := c.reader.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		var m struct {
			ID    *int64 `json:"request_id"`
			Data  any    `json:"data"`
			Error string `json:"error"`
		}
		if json.Unmarshal(line, &m) != nil || m.ID == nil || *m.ID != id {
			continue
		}
		if m.Error != "success" {
			return nil, mpvReplyError(m.Error)
		}
		return m.Data, nil
	}
}

type mpvReplyError string

func (e mpvReplyError) Error() string { return string(e) }

// State reads the properties the UI shows.
func (c *Conn) State() (State, error) {
	// A property mpv cannot answer reads as its zero value, while a transport or
	// timeout error aborts immediately so a closed pipe fails fast.
	var ioErr error
	get := func(name string) any {
		if ioErr != nil {
			return nil
		}
		v, err := c.request(2*time.Second, "get_property", name)
		if err != nil {
			var replyErr mpvReplyError
			if !errors.As(err, &replyErr) {
				ioErr = err
			}
			return nil
		}
		return v
	}
	var s State
	title, ok := get("media-title").(string)
	if ioErr != nil {
		return State{}, ioErr
	}
	if !ok {
		return s, errors.New("mpv is not playing anything")
	}
	s.Title = title
	s.Path, _ = get("path").(string)
	s.Position = asFloat64(get("time-pos"))
	s.Duration = asFloat64(get("duration"))
	s.Paused, _ = get("pause").(bool)
	s.Width = asInt(get("video-params/w"))
	if s.Width <= 0 {
		s.Width = asInt(get("width"))
	}
	s.Height = asInt(get("video-params/h"))
	if s.Height <= 0 {
		s.Height = asInt(get("height"))
	}
	s.FPS = asFloat64(get("estimated-vf-fps"))
	if s.FPS <= 0 {
		s.FPS = asFloat64(get("container-fps"))
	}
	s.VideoCodec, _ = get("video-codec").(string)
	if s.VideoCodec == "" {
		s.VideoCodec, _ = get("video-format").(string)
	}
	s.AudioCodec, _ = get("audio-codec-name").(string)
	if s.AudioCodec == "" {
		s.AudioCodec, _ = get("audio-codec").(string)
	}
	s.Bitrate = asFloat64(get("video-bitrate"))
	s.CacheSec = asFloat64(get("demuxer-cache-duration"))
	s.Drops = asInt(get("frame-drop-count"))
	s.AVSync = asFloat64(get("avsync"))
	s.Hwdec, _ = get("hwdec-current").(string)
	s.Speed = asFloat64(get("speed"))
	if ioErr != nil {
		return State{}, ioErr
	}
	return s, nil
}

func asFloat64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case float32:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	default:
		return 0
	}
}

// Set runs one mpv command, such as "set_property pause".
func (c *Conn) Set(command ...any) error {
	_, err := c.request(2*time.Second, command...)
	return err
}

// Close ends the connection. mpv keeps running.
func (c *Conn) Close() error { return c.rw.Close() }

// latestLine is the line yt-dlp -U prints whether or not it updates, such as
// "Latest version: stable@2026.12.06 from yt-dlp/yt-dlp".
var latestLine = regexp.MustCompile(`(?m)^Latest version: \S+@(\S+)`)

// runYTDLP runs yt-dlp without a console window and returns its output.
var runYTDLP = func(ctx context.Context, exe string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd.CombinedOutput()
}

// Update runs yt-dlp's self-update and returns nil only when, within timeout,
// the installed yt-dlp reports the version that -U named as the latest. The
// exit code alone is not trusted: -U once exited 0 and left a build three
// releases old.
func (p Player) Update(timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := runYTDLP(ctx, p.YTDLP, "-U")
	if err != nil {
		return fmt.Errorf("yt-dlp -U: %w: %s", err, lastLine(out))
	}
	m := latestLine.FindSubmatch(out)
	if m == nil {
		return fmt.Errorf("yt-dlp -U did not name the latest version: %s", lastLine(out))
	}
	have, err := runYTDLP(ctx, p.YTDLP, "--version")
	if err != nil {
		return fmt.Errorf("yt-dlp --version: %w", err)
	}
	if got, want := strings.TrimSpace(string(have)), string(m[1]); got != want {
		return fmt.Errorf("yt-dlp is still %s after -U; the latest is %s: %s", got, want, lastLine(out))
	}
	return nil
}

func lastLine(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
