package ui

import "strconv"

type PlaceholderTheme struct{}

func (*PlaceholderTheme) ID() string            { return "placeholder" }
func (*PlaceholderTheme) Label() string         { return "Placeholder" }
func (*PlaceholderTheme) CycleSeconds() float32 { return 0 }
func (*PlaceholderTheme) Init(*Device) error    { return nil }
func (*PlaceholderTheme) Destroy()              {}

func (*PlaceholderTheme) Layout(st *State, w, h, dpi float32) LayoutResult {
	var l LayoutResult
	if st == nil || w <= 0 || h <= 0 {
		return l
	}
	if dpi <= 0 {
		dpi = 1
	}
	pad, gap := 16*dpi, 8*dpi
	add := func(id, kind, label string, r Rect, idx int) {
		if r.W > 0 && r.H > 0 && r.X >= 0 && r.Y >= 0 && r.X+r.W <= w && r.Y+r.H <= h {
			l.Hits = append(l.Hits, HitRegion{ID: id, Kind: kind, Label: label, Rect: r, ItemIdx: idx})
		}
	}
	top := Rect{pad, pad, w - 2*pad, 36 * dpi}
	l.OmniboxRect = Rect{top.X, top.Y, max(0, top.W-164*dpi), top.H}
	add("search", HitOmnibox, "Search", l.OmniboxRect, -1)
	add("keys", HitKeys, "Keys", Rect{w - pad - 156*dpi, pad, 54 * dpi, top.H}, -1)
	accountLabel, accountKind := "Sign in", HitSignIn
	if st.SignedIn {
		accountLabel, accountKind = "Sign out", HitSignOut
	}
	add("account", accountKind, accountLabel, Rect{w - pad - 94*dpi, pad, 94 * dpi, top.H}, -1)
	navY, navH := top.Y+top.H+gap, 32*dpi
	labels := [...]string{"Home", "Subscriptions", "History", "Watch Later", "Search", "Omoi"}
	navW := (top.W - 5*gap) / 6
	for i, label := range labels {
		add("nav-"+strconv.Itoa(i), HitNav, label, Rect{pad + float32(i)*(navW+gap), navY, navW, navH}, i)
	}
	contentY := navY + navH + gap
	if st.KeysOpen {
		contentY += 28 * dpi
	}
	if st.View == ViewWatch {
		barY := h - pad - 30*dpi
		l.StageRect = FitStage16x9(Rect{pad, contentY, top.W, barY - gap - contentY})
		l.SeekBar = Rect{pad + 148*dpi, barY, max(0, top.W-282*dpi), 30 * dpi}
		l.VolumeBar = Rect{w - pad - 126*dpi, barY, 126 * dpi, 30 * dpi}
		pauseLabel := "Play"
		if st.Playback.Playing {
			pauseLabel = "Pause"
		}
		add("pause", HitPause, pauseLabel, Rect{pad, barY, 78 * dpi, 30 * dpi}, -1)
		add("stop", HitStop, "Stop", Rect{pad + 86*dpi, barY, 54 * dpi, 30 * dpi}, -1)
		add("seek", HitSeek, "Seek", l.SeekBar, -1)
		add("volume", HitVolume, "Volume", l.VolumeBar, -1)
		return l
	}
	row := 44 * dpi
	l.MaxScrollY = max(0, float32(len(st.Items))*row-(h-pad-contentY))
	l.ScrollStep, l.ScrollPage = row, max(row, h-pad-contentY)
	scrollY := clampScroll(st.ScrollY, l.MaxScrollY)
	for i, item := range st.Items {
		y := contentY + float32(i)*row - scrollY
		if y+row <= contentY {
			continue
		}
		if y >= h-pad {
			break
		}
		start := max(y, contentY)
		end := min(y+row-gap, h-pad)
		add("card-"+strconv.Itoa(i), HitCard, item.Title, Rect{pad, start, top.W, end - start}, i)
	}
	return l
}

func (*PlaceholderTheme) Draw(ctx *DrawCtx, st *State, l LayoutResult, _ float32) {
	if st == nil {
		return
	}
	bg, panel := Color{0.07, 0.08, 0.10, 1}, Color{0.15, 0.17, 0.21, 1}
	active, fg := Color{0.26, 0.44, 0.69, 1}, Color{0.96, 0.97, 1, 1}
	if st.HighContrast {
		bg, panel = Color{0, 0, 0, 1}, Color{0, 0, 0, 1}
		active, fg = Color{0.28, 0.28, 0.28, 1}, Color{1, 1, 1, 1}
	}
	ctx.Clear(bg)
	ctx.FillRect(l.StageRect, Color{A: 1})
	for _, hit := range l.Hits {
		fill := panel
		selected := hit.Kind == HitNav && hit.ItemIdx == int(st.Section) || hit.Kind == HitCard && hit.ItemIdx == st.SelectedIdx
		if hit.ID == st.HoveredHit || selected {
			fill = active
		}
		ctx.FillRect(hit.Rect, fill)
		if st.HighContrast || hit.ID == st.FocusedHit {
			ctx.StrokeRect(hit.Rect, fg, 1)
		}
		label := hit.Label
		switch hit.Kind {
		case HitOmnibox:
			if st.Query != nil && (st.OmniboxOpen || st.Query.DisplayText() != "") {
				label = st.Query.DisplayText()
			}
		case HitSeek:
			if st.Playback.DurationSec > 0 {
				drawBar(ctx, hit.Rect, float32(st.Playback.PositionSec/st.Playback.DurationSec), active)
			}
		case HitVolume:
			volume := st.Playback.VolumePct
			if st.Playback.Muted {
				volume = 0
			}
			drawBar(ctx, hit.Rect, float32(volume)/100, active)
			label = strconv.Itoa(volume) + "%"
		}
		r := hit.Rect
		r.X += 8
		r.W -= 16
		style := TextStyle{Size: min(24, hit.Rect.H*0.46), Ellipsis: true}
		ctx.DrawText(label, r, fg, style)
		if hit.Kind == HitOmnibox && st.OmniboxOpen && st.Query != nil {
			ctx.drawInputCaret(st.Query, r, fg, style)
		}
	}
	if st.KeysOpen && l.OmniboxRect.H > 0 {
		r := l.OmniboxRect
		r.Y += 2.45 * r.H
		r.H *= 0.65
		ctx.DrawText("Ctrl+K  Search     Tab  Focus     Enter  Activate     Esc  Close", r, fg, TextStyle{Size: r.H * 0.61, Ellipsis: true})
	}
	if st.View == ViewWatch && st.Transition != nil {
		r, done := st.Transition.Current(ctx.frameTime(), st.ReducedMotion)
		if !done {
			ctx.FillRect(r, active)
		}
	}
}

func drawBar(ctx *DrawCtx, r Rect, fraction float32, fill Color) {
	r.W *= max(0, min(1, fraction))
	ctx.FillRect(r, fill)
}
