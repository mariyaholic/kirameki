// Package omoi reads the local watch history that Omoi collects, through
// Omoi's own export command so Kirameki needs no database driver.
package omoi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Item is one distinct video with its most recent opening.
type Item struct {
	Platform string `json:"platform"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Channel  string `json:"channel"`
	Watched  int64  `json:"watched"`
}

type view struct {
	Platform  string  `json:"platform"`
	External  string  `json:"external_id"`
	Title     *string `json:"title"`
	Channel   *string `json:"channel"`
	StartedAt int64   `json:"started_at"`
}

// Path returns the Omoi executable, honouring KIRAMEKI_OMOI and the default
// install location before falling back to PATH.
func Path(configured string) string {
	if configured != "" {
		if _, err := os.Stat(configured); err == nil {
			return configured
		}
	}
	if p := os.Getenv("KIRAMEKI_OMOI"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if base, err := os.UserConfigDir(); err == nil {
		// %LOCALAPPDATA%\Programs\Omoi\omoi.exe
		p := filepath.Join(filepath.Dir(base), "Local", "Programs", "Omoi", "omoi.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
		p = filepath.Join(base, "..", "Local", "Programs", "Omoi", "omoi.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("omoi.exe"); err == nil {
		return p
	}
	return ""
}

// ErrAbsent means Omoi is not installed here.
var ErrAbsent = errors.New("Omoi is not installed")

var (
	mu         sync.Mutex
	cached     []Item
	lastErr    error
	triedAt    time.Time // last export attempt, successful or not
	refreshing bool
	refreshed  = make(chan struct{}) // closed and replaced when an export ends
	cacheFor   = 5 * time.Minute
	runExport  = export
)

// Recent returns up to limit distinct videos, newest first, from the last
// export. It never waits for Omoi: when the rows are five minutes old, or have
// never been read, one export starts in the background and the next call sees
// its result. A failed export keeps the previous rows and is not retried for
// five minutes either.
func Recent(exe string, limit int) ([]Item, error) {
	if exe == "" {
		return nil, ErrAbsent
	}
	mu.Lock()
	defer mu.Unlock()
	if !refreshing && time.Since(triedAt) >= cacheFor {
		refreshing = true
		go refresh(exe)
	}
	if cached == nil {
		return nil, lastErr
	}
	return take(cached, limit), nil
}

// RecentWait is Recent for a list that must not change under the reader: when
// the rows have never been read it waits, until ctx ends, for the first export.
func RecentWait(ctx context.Context, exe string, limit int) ([]Item, error) {
	if exe == "" {
		return nil, ErrAbsent
	}
	mu.Lock()
	if cached != nil || (!refreshing && !triedAt.IsZero() && time.Since(triedAt) < cacheFor) {
		mu.Unlock()
		return Recent(exe, limit)
	}
	if !refreshing {
		refreshing = true
		go refresh(exe)
	}
	wait := refreshed
	mu.Unlock()
	select {
	case <-wait:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return Recent(exe, limit)
}

// Fresh runs a new export, or joins the one already running, and waits for it
// until ctx ends. A failed export returns the previous rows with its error.
func Fresh(ctx context.Context, exe string, limit int) ([]Item, error) {
	if exe == "" {
		return nil, ErrAbsent
	}
	mu.Lock()
	if !refreshing {
		refreshing = true
		go refresh(exe)
	}
	wait := refreshed
	mu.Unlock()
	select {
	case <-wait:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	mu.Lock()
	defer mu.Unlock()
	if cached == nil {
		return nil, lastErr
	}
	return take(cached, limit), lastErr
}

func refresh(exe string) {
	items, err := runExport(exe)
	mu.Lock()
	defer mu.Unlock()
	if err == nil {
		cached = items
	}
	lastErr, triedAt, refreshing = err, time.Now(), false
	close(refreshed)
	refreshed = make(chan struct{})
}

func take(items []Item, limit int) []Item {
	if limit > 0 && len(items) > limit {
		return items[:limit]
	}
	return items
}

func export(exe string) ([]Item, error) {
	cmd := exec.Command(exe, "export", "--json")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, errors.New("omoi export: " + errb.String() + err.Error())
	}
	return Parse(out.Bytes())
}

// Parse turns Omoi's export rows into one entry per video, newest opening
// winning, ordered newest first.
func Parse(data []byte) ([]Item, error) {
	var views []view
	if err := json.Unmarshal(data, &views); err != nil {
		return nil, err
	}
	best := map[string]Item{}
	for _, v := range views {
		if v.External == "" || v.Platform == "local" {
			continue
		}
		key := v.Platform + "\x00" + v.External
		cur, seen := best[key]
		if seen && cur.Watched >= v.StartedAt {
			continue
		}
		title := ""
		if v.Title != nil {
			title = clean(*v.Title)
		}
		channel := ""
		if v.Channel != nil {
			channel = *v.Channel
		}
		best[key] = Item{Platform: v.Platform, ID: v.External, Title: title, Channel: channel, Watched: v.StartedAt}
	}
	items := make([]Item, 0, len(best))
	for _, it := range best {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Watched > items[j].Watched })
	if len(items) > 200 {
		items = items[:200]
	}
	return items, nil
}

// clean drops the " - YouTube" suffix browser titles carry.
func clean(t string) string {
	for _, suffix := range []string{" - YouTube", " - YouTube Music", " | Twitch", " - SoundCloud"} {
		t = strings.TrimSuffix(t, suffix)
	}
	return strings.TrimSpace(t)
}
