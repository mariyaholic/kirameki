//go:build windows

package ui

import (
	"testing"
	"time"
)

// The background drift is slow (10-18 s a cycle), so it redraws at the
// ambient rate, not the 60 Hz a transition needs. Before this, an idle window
// redrew the whole scene every 16 ms and kept one core about 60% busy.
func TestAmbientDriftRedrawsAtTheAmbientRate(t *testing.T) {
	if got := frameInterval(true, false); got != ambientInterval {
		t.Fatalf("ambient only: %d ms, want %d", got, ambientInterval)
	}
	if ambientInterval < 50 {
		t.Fatalf("ambient interval %d ms is close to a full frame rate", ambientInterval)
	}
	if got := frameInterval(true, true); got != transitionInterval {
		t.Fatalf("ambient with a transition: %d ms, want %d", got, transitionInterval)
	}
	if got := frameInterval(false, true); got != transitionInterval {
		t.Fatalf("transition only: %d ms, want %d", got, transitionInterval)
	}
	if got := frameInterval(false, false); got != 0 {
		t.Fatalf("nothing moving: %d ms, want no timer", got)
	}
}

// A window in the background holds its drift where it is and asks for no
// frames; brought to the front it carries on from the same phase.
func TestBackgroundWindowHoldsTheDrift(t *testing.T) {
	w := &Window{state: &State{}}
	start := time.Now()
	if !w.advancePhase(start, 12) || !w.advancePhase(start.Add(50*time.Millisecond), 12) {
		t.Fatal("a front window with an animated theme did not drift")
	}
	held := w.phase
	if held == 0 {
		t.Fatal("the phase did not move")
	}

	w.dispatch(0, wmActivate, 0, 0) // WA_INACTIVE
	if w.advancePhase(start.Add(5*time.Second), 12) {
		t.Fatal("a background window still asks for ambient frames")
	}
	if w.phase != held {
		t.Fatalf("phase moved in the background: %v -> %v", held, w.phase)
	}

	w.dispatch(0, wmActivate, 1, 0) // WA_ACTIVE
	if !w.advancePhase(start.Add(6*time.Second), 12) {
		t.Fatal("the drift did not resume in front")
	}
	if w.phase != held {
		t.Fatalf("resuming jumped the phase: %v -> %v", held, w.phase)
	}
}

// A window left in front with no mouse or keyboard input holds its drift
// after ambientIdle, and the next input brings it back from the same phase
// and asks for a frame.
func TestIdleWindowHoldsTheDriftUntilInput(t *testing.T) {
	w := &Window{state: &State{}}
	start := time.Now()
	w.noteInput(start)
	if !w.advancePhase(start, 12) || !w.advancePhase(start.Add(50*time.Millisecond), 12) {
		t.Fatal("a window just used did not drift")
	}
	if !w.advancePhase(start.Add(ambientIdle-time.Second), 12) {
		t.Fatal("the drift stopped before the idle time")
	}
	held := w.phase
	if w.advancePhase(start.Add(ambientIdle+time.Second), 12) {
		t.Fatal("a window without input for the idle time still asks for frames")
	}
	if w.phase != held {
		t.Fatalf("phase moved while idle: %v -> %v", held, w.phase)
	}

	w.dispatch(0, wmMouseMove, 0, 0)
	if !w.advancePhase(time.Now(), 12) {
		t.Fatal("a mouse move did not bring the drift back")
	}
	if w.phase != held {
		t.Fatalf("resuming jumped the phase: %v -> %v", held, w.phase)
	}
}
