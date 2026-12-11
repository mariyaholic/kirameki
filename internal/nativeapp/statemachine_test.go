//go:build windows

package nativeapp

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mariyaholic/kirameki/internal/mpv"
	"github.com/mariyaholic/kirameki/internal/platform"
	"github.com/mariyaholic/kirameki/internal/ui"
)

// A standalone player (no stage) carries only --volume in its extra
// arguments. A repair retry of it must not mark playback as embedded, so a
// later window close leaves the standalone player running.
func TestRepairOfStandalonePlayerStaysStandalone(t *testing.T) {
	home := t.TempDir()
	eng := makeFakeEngines(t)
	var quits atomic.Int32
	c, err := New(Options{
		Home: home, Engines: eng, Store: newTestStore(t, home),
		Player: mpv.Player{
			MPV: eng.MPV(), YTDLP: eng.YTDLP(),
			Exec:   func(string, []string) (func() error, error) { return func() error { return nil }, nil },
			Attach: func(string) bool { return false },
		},
		Quit: func() { quits.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	c.updatePlayer = func(time.Duration) error { return nil }
	target, _ := platform.Normalize("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
	c.mu.Lock()
	gen := c.gen
	c.mu.Unlock()
	c.repair(target, []string{"--volume=72"}, gen)(errors.New("exit status 2"))
	c.mu.Lock()
	embedded := c.embedded
	c.mu.Unlock()
	if embedded {
		t.Fatal("repair of a standalone player marked playback as embedded")
	}
	c.Close()
	if n := quits.Load(); n != 0 {
		t.Fatalf("window close quit a standalone player %d time(s)", n)
	}
}

// A feed that lands while Watch is showing replaces Section and Items. Back
// must return to the section those items belong to.
func TestBackAfterLateFeedShowsTheFeedsSection(t *testing.T) {
	home := t.TempDir()
	c, err := New(Options{Home: home, Engines: makeFakeEngines(t), Store: newTestStore(t, home), Quit: func() {}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.postState(func(s *ui.State) {
		s.View, s.Section = ui.ViewBrowse, ui.NavHome
	})
	// Play from Home: Watch records Home as the section to return to.
	c.postState(func(s *ui.State) {
		s.ReturnSection = s.Section
		s.View = ui.ViewWatch
		s.Playback.Active = &ui.MediaCard{ID: "x"}
	})
	// A Subscriptions load started before Play lands now.
	c.mu.Lock()
	c.feedGen++
	gen := c.feedGen
	c.mu.Unlock()
	c.applyFeed(gen, ui.NavSubscriptions, []ui.MediaCard{{ID: "sub-1"}})
	c.Back()
	st := c.StateSnapshot()
	if st.View != ui.ViewBrowse || st.Section != ui.NavSubscriptions || len(st.Items) != 1 || st.Items[0].ID != "sub-1" {
		t.Fatalf("Back shows section %d with items %+v; want Subscriptions with its feed", st.Section, st.Items)
	}
}
