package ui

import "slices"

// TextInput stores caret, selection, and composition cursor positions in runes.
// When composing, Text returns the committed buffer for copying or submitting.
type TextInput struct {
	buffer           []rune
	Caret, SelAnchor int
	Composition      string
	CompCursor       int
}

func (t *TextInput) Text() string { return string(t.buffer) }

func (t *TextInput) selection() (int, int) {
	caret := clampIndex(t.Caret, len(t.buffer))
	anchor := clampIndex(t.SelAnchor, len(t.buffer))
	return min(caret, anchor), max(caret, anchor)
}

func clampIndex(index, length int) int { return max(0, min(index, length)) }

func (t *TextInput) move(to int, sel bool) {
	t.CancelComposition()
	t.Caret = clampIndex(to, len(t.buffer))
	if !sel {
		t.SelAnchor = t.Caret
	}
}

func (t *TextInput) replace(lo, hi int, text []rune) {
	t.buffer = slices.Replace(t.buffer, lo, hi, text...)
	t.move(lo+len(text), false)
}

func (t *TextInput) Insert(s string) {
	lo, hi := t.selection()
	t.replace(lo, hi, []rune(s))
}

func (t *TextInput) Backspace() {
	lo, hi := t.selection()
	if lo == hi {
		lo = max(0, lo-1)
	}
	t.replace(lo, hi, nil)
}

func (t *TextInput) Delete() {
	lo, hi := t.selection()
	if lo == hi {
		hi = min(len(t.buffer), hi+1)
	}
	t.replace(lo, hi, nil)
}

func (t *TextInput) MoveLeft(sel bool) {
	lo, hi := t.selection()
	if !sel && lo != hi {
		t.move(lo, false)
		return
	}
	t.move(clampIndex(t.Caret, len(t.buffer))-1, sel)
}

func (t *TextInput) MoveRight(sel bool) {
	lo, hi := t.selection()
	if !sel && lo != hi {
		t.move(hi, false)
		return
	}
	t.move(clampIndex(t.Caret, len(t.buffer))+1, sel)
}

func (t *TextInput) Home(sel bool) { t.move(0, sel) }

func (t *TextInput) End(sel bool) { t.move(len(t.buffer), sel) }

func (t *TextInput) SelectAll() {
	t.SelAnchor = 0
	t.End(true)
}

func (t *TextInput) SelectedText() string {
	lo, hi := t.selection()
	return string(t.buffer[lo:hi])
}

func (t *TextInput) SetComposition(text string, cursor int) {
	t.Composition = string([]rune(text))
	t.CompCursor = clampIndex(cursor, len([]rune(t.Composition)))
}

func (t *TextInput) CommitComposition(text string) { t.Insert(text) }

func (t *TextInput) CancelComposition() {
	t.Composition = ""
	t.CompCursor = 0
}

func (t *TextInput) DisplayText() string {
	if t.Composition == "" {
		return t.Text()
	}
	lo, hi := t.selection()
	return string(t.buffer[:lo]) + t.Composition + string(t.buffer[hi:])
}

// DisplayCaret returns the insertion point in DisplayText, in runes.
func (t *TextInput) DisplayCaret() int {
	if t.Composition != "" {
		start, _ := t.selection()
		return start + t.CompCursor
	}
	return clampIndex(t.Caret, len(t.buffer))
}

func (t *TextInput) SetText(s string) {
	t.buffer = []rune(s)
	t.End(false)
}

func (t *TextInput) Clear() { t.SetText("") }
