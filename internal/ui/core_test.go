package ui

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"
)

type trackedTheme struct {
	PlaceholderTheme
	id     string
	live   *int
	events *[]string
	fail   bool
}

func (t *trackedTheme) ID() string { return t.id }

func (t *trackedTheme) Init(*Device) error {
	if *t.live != 0 {
		return errors.New("another theme still owns resources")
	}
	*t.live++
	*t.events = append(*t.events, "init:"+t.id)
	if t.fail {
		return errors.New("allocation failed")
	}
	return nil
}

func (t *trackedTheme) Destroy() {
	*t.live--
	*t.events = append(*t.events, "destroy:"+t.id)
}

func TestThemeManagerLazyLifecycle(t *testing.T) {
	var allocations, live int
	var events []string
	factories := make(map[string]func() Theme)
	for i := 0; i < 6; i++ {
		id := fmt.Sprint(i)
		factories[id] = func() Theme {
			allocations++
			events = append(events, "new:"+id)
			return &trackedTheme{id: id, live: &live, events: &events, fail: id == "5"}
		}
	}
	m := NewThemeManager(factories)
	if got := m.Available(); !reflect.DeepEqual(got, []string{"0", "1", "2", "3", "4", "5"}) || allocations != 0 {
		t.Fatalf("registration instantiated themes or returned unexpected IDs: %v, %d", got, allocations)
	}
	var want []string
	for i, id := range []string{"0", "1", "2", "3", "4", "0"} {
		if i > 0 {
			want = append(want, "destroy:"+fmt.Sprint(i-1))
		}
		want = append(want, "new:"+id, "init:"+id)
		if err := m.Switch(id, nil); err != nil || live != 1 || m.ActiveID() != id {
			t.Fatalf("switch %s: active=%s live=%d err=%v", id, m.ActiveID(), live, err)
		}
	}
	if err := m.Switch("0", nil); err != nil || allocations != 6 {
		t.Fatalf("switch to active theme recreated it: %d, %v", allocations, err)
	}
	if err := m.Switch("unknown", nil); err == nil || m.ActiveID() != "0" {
		t.Fatalf("unknown theme changed the active state: %s, %v", m.ActiveID(), err)
	}
	if err := m.Switch("5", nil); err == nil || live != 0 || m.Active() != nil || m.ActiveID() != "" {
		t.Fatalf("failed switch: active=%s live=%d err=%v", m.ActiveID(), live, err)
	}
	want = append(want, "destroy:0", "new:5", "init:5", "destroy:5")
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("lifecycle events = %v, want %v", events, want)
	}
	if err := m.Switch("2", nil); err != nil {
		t.Fatal(err)
	}
	m.Destroy()
	m.Destroy()
	if live != 0 || m.Active() != nil {
		t.Fatalf("destroy: live=%d active=%v", live, m.Active())
	}
}

func TestTextInputAndIME(t *testing.T) {
	var in TextInput
	in.Insert("ab日本😀")
	in.MoveLeft(true)
	in.MoveLeft(true)
	if got := in.SelectedText(); got != "本😀" {
		t.Fatalf("selection = %q", got)
	}
	in.Insert("語")
	in.Backspace()
	in.Home(false)
	in.Delete()
	in.MoveRight(false)
	in.SetComposition("にほん", 2)
	if got := in.DisplayText(); got != "bにほん日" || in.CompCursor != 2 {
		t.Fatalf("composition = %q cursor=%d", got, in.CompCursor)
	}
	in.SetComposition("日本", 99)
	if in.CompCursor != 2 {
		t.Fatalf("clamped composition cursor = %d", in.CompCursor)
	}
	in.CommitComposition("日本")
	in.CancelComposition()
	if got := in.DisplayText(); got != "b日本日" || in.Caret != 3 {
		t.Fatalf("commit = %q caret=%d", got, in.Caret)
	}
	in.SelectAll()
	in.SetComposition("仮", 1)
	if got := in.DisplayText(); got != "仮" {
		t.Fatalf("composition over selection = %q", got)
	}
	in.CancelComposition()
	if got := in.SelectedText(); got != "b日本日" {
		t.Fatalf("cancel lost selection: %q", got)
	}
	in.MoveLeft(false)
	if in.Caret != 0 || in.SelectedText() != "" {
		t.Fatalf("left did not collapse selection: %d", in.Caret)
	}
	in.End(true)
	in.MoveRight(false)
	if in.Caret != 4 || in.SelectedText() != "" {
		t.Fatalf("right did not collapse selection: %d", in.Caret)
	}
	in.SetText("検索")
	in.Backspace()
	if in.DisplayText() != "検" {
		t.Fatal("SetText must place the caret at the end")
	}
	in.Clear()
	if in.DisplayText() != "" || in.Caret != 0 || in.SelAnchor != 0 {
		t.Fatal("Clear left text or selection")
	}
}

func TestStageTransitionAnd16x9Fit(t *testing.T) {
	now := time.Unix(100, 0)
	from, to := Rect{1, 2, 16, 9}, Rect{101, 72, 640, 360}
	tr := StageTransition{From: from, To: to, Start: now}
	got, done := tr.Current(now.Add(-time.Millisecond), false)
	if got != from || done {
		t.Fatalf("before start: %v %t", got, done)
	}
	prev := from.X
	for ms := 0; ms < 240; ms++ {
		got, done = tr.Current(now.Add(time.Duration(ms)*time.Millisecond), false)
		if got.X < prev || got.X > to.X || done {
			t.Fatalf("non-monotonic frame at %d ms: %v %t", ms, got, done)
		}
		prev = got.X
	}
	got, done = tr.Current(now.Add(120*time.Millisecond), false)
	if done || math.Abs(float64(got.X)-97.138) > 0.02 {
		t.Fatalf("bezier midpoint: %v %t", got, done)
	}
	for _, reduced := range []bool{false, true} {
		at := now.Add(240 * time.Millisecond)
		if reduced {
			at = now
		}
		if got, done := tr.Current(at, reduced); got != to || !done {
			t.Fatalf("snap: %v %t", got, done)
		}
	}
	for _, tc := range []struct{ bounds, want Rect }{
		{Rect{0, 0, 1120, 780}, Rect{0, 75, 1120, 630}},
		{Rect{0, 0, 200, 95}, Rect{20, 2, 160, 90}},
		{Rect{0.25, -0.5, 33.75, 19.5}, Rect{1, 0, 32, 18}},
		{Rect{0, 0, 15, 9}, Rect{}},
		{Rect{0, 0, -1, 9}, Rect{}},
		{Rect{0, 0, float32(math.Inf(1)), 90}, Rect{}},
	} {
		if got := FitStage16x9(tc.bounds); got != tc.want {
			t.Fatalf("fit %v = %v, want %v", tc.bounds, got, tc.want)
		}
	}
	for _, bar := range []LayoutResult{
		{StageRect: to, SeekBar: Rect{to.X, to.Y, 80, 4}},
		{StageRect: to, VolumeBar: Rect{to.X, to.Y, 80, 4}},
		{StageRect: to, OmniboxRect: Rect{to.X, to.Y, 80, 4}},
	} {
		if stage := visibleStage(bar, 1120, 780); stage != (Rect{}) {
			t.Fatalf("stage covers a control: %+v", bar)
		}
	}
}

func TestPlaceholderThemeLayoutAndDraw(t *testing.T) {
	theme := &PlaceholderTheme{}
	for _, dpi := range []float32{1, 1.5} {
		for _, size := range [][2]float32{{1120, 780}, {1120 * dpi, 780 * dpi}} {
			s := &State{View: ViewWatch, Items: []MediaCard{{Title: "Current"}}, Query: &TextInput{}, OmniboxOpen: true, KeysOpen: true}
			l := theme.Layout(s, size[0], size[1], dpi)
			r := l.StageRect
			if r.W <= 0 || r.W*9 != r.H*16 || r.X < 0 || r.Y < 0 || r.X+r.W > size[0] || r.Y+r.H > size[1] {
				t.Fatalf("%v @ %v: invalid stage %v", size, dpi, r)
			}
			if len(l.Hits) == 0 || l.SeekBar.W <= 0 || l.VolumeBar.W <= 0 || l.OmniboxRect.W <= 0 {
				t.Fatalf("%v @ %v: missing controls: %+v", size, dpi, l)
			}
			for _, h := range l.Hits {
				if r.X < h.Rect.X+h.Rect.W && h.Rect.X < r.X+r.W && r.Y < h.Rect.Y+h.Rect.H && h.Rect.Y < r.Y+r.H {
					t.Fatalf("stage intersects %s: %v vs %v", h.ID, r, h.Rect)
				}
			}
			theme.Draw(nil, s, l, 0)
			theme.Draw(&DrawCtx{}, s, l, 0)
		}
	}
}

func TestScrollYClamp(t *testing.T) {
	theme := &PlaceholderTheme{}
	items := make([]MediaCard, 20)
	for i := range items {
		items[i] = MediaCard{Title: fmt.Sprintf("Item %d", i)}
	}
	s := &State{View: ViewBrowse, Items: items, Query: &TextInput{}}
	l := theme.Layout(s, 1120, 780, 1)
	if l.MaxScrollY <= 0 {
		t.Fatalf("expected positive MaxScrollY for 20 items, got %v", l.MaxScrollY)
	}
	// Repeated wheel-down ticks past the end must stay clamped at MaxScrollY.
	for range 20 {
		s.ScrollY = clampScroll(s.ScrollY+120, l.MaxScrollY)
	}
	if s.ScrollY != l.MaxScrollY {
		t.Fatalf("ScrollY = %v, want %v", s.ScrollY, l.MaxScrollY)
	}
	// A single wheel-up tick immediately reduces ScrollY without dead ticks.
	s.ScrollY = clampScroll(s.ScrollY-120, l.MaxScrollY)
	if s.ScrollY != l.MaxScrollY-120 {
		t.Fatalf("ScrollY after scroll-up = %v, want %v", s.ScrollY, l.MaxScrollY-120)
	}
	if got := clampScroll(-50, l.MaxScrollY); got != 0 {
		t.Fatalf("negative ScrollY = %v, want 0", got)
	}
	if got := clampScroll(100, 0); got != 0 {
		t.Fatalf("ScrollY with MaxScrollY=0 = %v, want 0", got)
	}
}
