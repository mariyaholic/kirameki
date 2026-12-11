//go:build windows

// Package presence publishes what Kirameki is playing to Discord and to a
// small JSON sidecar that other local tools can read.
package presence

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Schema is the now-playing.json contract version; docs/now-playing.md
// describes every field.
const Schema = 2

// Activity is the card Discord shows and the now-playing.json record.
type Activity struct {
	Schema   int     `json:"schema"`
	Updated  int64   `json:"updated_at"`
	Platform string  `json:"platform"`
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Channel  string  `json:"channel,omitempty"`
	URL      string  `json:"url"`
	Start    int64   `json:"started_at"`
	Paused   bool    `json:"paused"`
	Position float64 `json:"position,omitempty"`
	Duration float64 `json:"duration,omitempty"`
}

// Client is one Discord IPC connection.
type Client struct {
	rw    io.ReadWriter
	appID string
}

// newClient wraps any framed stream. Dial passes a named pipe; tests pass a
// buffer so the bytes on the wire can be asserted without Discord running.
func newClient(rw io.ReadWriter, appID string) *Client {
	return &Client{rw: rw, appID: appID}
}

// Dial finds the first free Discord IPC socket. Discord must be running.
func Dial(appID string) (*Client, error) {
	if appID == "" {
		return nil, errors.New("no Discord application id configured")
	}
	for i := 0; i < 10; i++ {
		f, err := os.OpenFile(fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i), os.O_RDWR, 0)
		if err != nil {
			continue
		}
		c := newClient(f, appID)
		if err := c.handshake(); err != nil {
			f.Close()
			continue
		}
		return c, nil
	}
	return nil, errors.New("Discord is not running")
}

func (c *Client) handshake() error {
	payload, err := c.exchange(0, map[string]any{"v": 1, "client_id": c.appID})
	if err != nil {
		return err
	}
	var m struct {
		Evt string `json:"evt"`
	}
	_ = json.Unmarshal(payload, &m)
	if m.Evt == "ERROR" {
		return errors.New("Discord rejected the application id")
	}
	return nil
}

// Frame is one Discord IPC message: a little-endian opcode, a length, then
// that many bytes of JSON.
func Frame(op uint32, v any) ([]byte, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	head := make([]byte, 8)
	binary.LittleEndian.PutUint32(head[0:4], op)
	binary.LittleEndian.PutUint32(head[4:8], uint32(len(body)))
	return append(head, body...), nil
}

// exchange writes one frame and returns the single reply frame that follows.
// Discord answers every op exactly once, so a second read would desynchronise
// the stream.
func (c *Client) exchange(op uint32, v any) ([]byte, error) {
	frame, err := Frame(op, v)
	if err != nil {
		return nil, err
	}
	if _, err := c.rw.Write(frame); err != nil {
		return nil, err
	}
	_, payload, err := read(c.rw)
	return payload, err
}

// send writes one command and fails when Discord answers it with an ERROR
// event, so a rejected card is retried rather than assumed shown.
func (c *Client) send(op uint32, v any) error {
	payload, err := c.exchange(op, v)
	if err != nil {
		return err
	}
	var m struct {
		Evt  string `json:"evt"`
		Data struct {
			Message string `json:"message"`
		} `json:"data"`
	}
	if json.Unmarshal(payload, &m) == nil && m.Evt == "ERROR" {
		return errors.New("Discord refused the activity: " + m.Data.Message)
	}
	return nil
}

func read(r io.Reader) (uint32, []byte, error) {
	head := make([]byte, 8)
	if _, err := io.ReadFull(r, head); err != nil {
		return 0, nil, err
	}
	n := binary.LittleEndian.Uint32(head[4:8])
	if n > 1<<20 {
		return 0, nil, errors.New("discord frame too large")
	}
	body := make([]byte, n)
	_, err := io.ReadFull(r, body)
	return binary.LittleEndian.Uint32(head[0:4]), body, err
}

func card(a *Activity) any {
	if a == nil {
		return nil
	}
	state := firstNonEmpty(a.Channel, a.Platform)
	c := map[string]any{"type": 3, "details": truncate(a.Title, 128)}
	// A paused card says so and drops the elapsed clock, which would otherwise
	// keep counting on the profile.
	if a.Paused {
		state = "Paused · " + state
	} else {
		c["timestamps"] = map[string]any{"start": a.Start}
	}
	c["state"] = truncate(state, 128)
	return c
}

// Set publishes the activity, or clears it when a is nil.
func (c *Client) Set(a *Activity) error {
	return c.send(1, map[string]any{
		"cmd":   "SET_ACTIVITY",
		"args":  map[string]any{"pid": os.Getpid(), "activity": card(a)},
		"nonce": fmt.Sprintf("%d", time.Now().UnixNano()),
	})
}

// Close clears the card and ends the connection.
func (c *Client) Close() error {
	_ = c.Set(nil)
	if closer, ok := c.rw.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return "Kirameki"
}

// Sidecar writes the same state for other local tools. A nil activity removes
// the file. Each write stamps Schema and Updated, so a reader can tell a live
// file from one left behind. A reader holding the file open makes the rename or
// the removal fail briefly on Windows, so both are retried.
func Sidecar(dir string, a *Activity) error {
	path := filepath.Join(dir, "now-playing.json")
	if a == nil {
		return retry(func() error {
			err := os.Remove(path)
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		})
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := record(a, time.Now())
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return retry(func() error { return os.Rename(tmp, path) })
}

// record is the exact bytes of one now-playing.json write at time now.
func record(a *Activity, now time.Time) ([]byte, error) {
	rec := *a
	rec.Schema, rec.Updated = Schema, now.Unix()
	data, err := json.MarshalIndent(rec, "", "  ")
	return append(data, '\n'), err
}

func retry(fn func() error) error {
	err := fn()
	for i := 0; err != nil && i < 3; i++ {
		time.Sleep(50 * time.Millisecond)
		err = fn()
	}
	return err
}
