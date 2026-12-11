//go:build windows

package host

import "testing"

func TestNewRejectsNoParent(t *testing.T) {
	if _, err := New(0); err == nil {
		t.Fatal("a stage was created with no parent window")
	}
}

func TestNilStageIsSafe(t *testing.T) {
	var w *Window
	w.Place(1, 2, 3, 4)
	w.Destroy()
	if w.Handle() != 0 {
		t.Fatal("a nil stage reported a handle")
	}
}
