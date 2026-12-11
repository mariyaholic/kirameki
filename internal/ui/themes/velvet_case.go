package themes

import (
	"strconv"
	"strings"

	"github.com/mariyaholic/kirameki/internal/ui"
)

// uika-velvet is a jeweller's case. Browse sets each video in a recessed
// velvet well with a brass plate under it, in feed order, the first two in
// the larger wells, and closes the case with the search row along its bottom
// edge. The tabs and window buttons sit on a brass lip along the top. Watch
// frames the stage in a gold bezel over a toothed brass seek rail and one row
// of keys that carries the channel and link between the transport and the
// volume. Debug adds a hallmark plate with the stream's format and decoder.

const caseWellsPerPage = 6

var brassStops = []ui.GradientStop{
	{Position: 0, Color: rgb(0xf1d99c)}, {Position: .30, Color: rgb(0xd8b878)},
	{Position: .62, Color: rgb(0xa9813f)}, {Position: .85, Color: rgb(0xd3b06a)},
	{Position: 1, Color: rgb(0x8a6a32)},
}

var goldKeyStops = []ui.GradientStop{
	{Position: 0, Color: rgb(0xf2da9d)}, {Position: .50, Color: rgb(0xd9b66c)},
	{Position: .51, Color: rgb(0xb58d3e)}, {Position: 1, Color: rgb(0xcaa355)},
}

const (
	brassInk  = 0x24150b
	brassSub  = 0x3a2410
	caseWine  = 0x6b1635
	caseCream = 0xf3ead6
)

func (t *velvet) Layout(st *ui.State, w, h, dpi float32) ui.LayoutResult {
	if l, ok := fullscreenLayout(st, w, h); ok {
		return l
	}
	s := cinemaScene(w, h, dpi)
	t.frame = s
	if st == nil || w <= 0 || h <= 0 {
		return s.LayoutResult
	}
	u := s.u
	s.feature = box(12*u, 10*u, w-24*u, h-20*u)
	s.top = box(s.feature.X+12*u, s.feature.Y+8*u, s.feature.W-24*u, 34*u)
	s.CaptionRect = box(0, 0, w, bottom(s.top))
	innerY := bottom(s.top) + 12*u
	inner := box(s.top.X+4*u, innerY, s.top.W-8*u, bottom(s.feature)-14*u-innerY)
	if st.View == ui.ViewWatch {
		s.caseWatch(st, inner)
	} else {
		s.caseBrowse(st, inner)
	}
	t.frame = s
	return s.LayoutResult
}

// caseLipEnd adds the window buttons and Settings to the right of the lip and
// returns where the free space ends.
func (s *scene) caseLipEnd() float32 {
	u := s.u
	y, bh := s.top.Y+4*u, s.top.H-8*u
	end := s.windowButtons(box(s.top.X, s.top.Y, s.top.W-6*u, s.top.H), 24*u, 24*u, 4*u) - 8*u
	s.add("settings", ui.HitSettings, "Settings", box(end-70*u, y, 70*u, bh), -1)
	return end - 78*u
}

func (s *scene) caseBrowse(st *ui.State, inner ui.Rect) {
	u := s.u
	y, bh := s.top.Y+4*u, s.top.H-8*u
	end := s.caseLipEnd()
	kind, label := accountHit(st)
	s.add("account", kind, label, box(end-82*u, y, 82*u, bh), -1)
	end -= 90 * u
	s.refresh(st, box(end-78*u, y, 78*u, bh))
	end -= 86 * u
	navW := min(330*u, max(0, end-(s.top.X+124*u)))
	s.nav(box(end-navW, y, navW, bh), cinemaNav...)

	if st.KeysOpen {
		s.keysStrip = box(inner.X, bottom(inner)-28*u, inner.W, 28*u)
		inner.H -= 36 * u
	}
	if st.Playback.Active != nil {
		s.returnWatchBar(st, box(inner.X, inner.Y, inner.W, 34*u))
		inner.Y += 44 * u
		inner.H -= 44 * u
	}
	// The search row closes the case along its bottom edge.
	rowH := 34 * u
	rowY := bottom(inner) - rowH
	s.query("search", "Search YouTube or paste URL...", box(inner.X, rowY, inner.W-96*u, rowH))
	s.add("search-submit", ui.HitSearchSubmit, "Search", box(right(inner)-86*u, rowY, 86*u, rowH), -1)
	inner.H = rowY - 12*u - inner.Y
	if st.DebugMode {
		s.listing = box(inner.X, bottom(inner)-18*u, inner.W, 18*u)
		inner.H -= 24 * u
	}

	n := len(st.Items)
	pages := (n + caseWellsPerPage - 1) / caseWellsPerPage
	step := 120 * u
	s.MaxScrollY = float32(max(0, pages-1)) * step
	s.ScrollStep, s.ScrollPage = step, step
	// The last page ends on the last video, so every page fills the case.
	start := min(scrollIndex(st.ScrollY, step, max(1, pages))*caseWellsPerPage, max(0, n-caseWellsPerPage))
	for k, r := range caseSlots(inner, min(caseWellsPerPage, n-start), 12*u, 62*u) {
		i := start + k
		s.play("tile-"+strconv.Itoa(i), st.Items[i].Title, r, i)
	}
	s.settingsDrawer(st, right(s.top), bottom(s.top)+8*u, 260*u, s.full.H-bottom(s.top)-16*u)
}

// caseSlots cuts r into m wells in reading order. Up to three wells share
// one row, centred, each as tall as a 16:9 picture plus its plate. From four
// wells on, the first two are the larger ones and the rest share a lower row.
func caseSlots(r ui.Rect, m int, gap, plate float32) []ui.Rect {
	if m <= 0 || r.W <= 0 || r.H <= 0 {
		return nil
	}
	if m <= 3 {
		w := (r.W - float32(m-1)*gap) / float32(m)
		h := min(r.H, w*9/16+plate)
		y := r.Y + (r.H-h)/2
		out := make([]ui.Rect, m)
		for i := range out {
			out[i] = box(r.X+float32(i)*(w+gap), y, w, h)
		}
		return out
	}
	lw := (r.W - gap) * .58
	topH := (r.H - gap) * .58
	out := []ui.Rect{box(r.X, r.Y, lw, topH), box(r.X+lw+gap, r.Y, r.W-lw-gap, topH)}
	low, y := m-2, r.Y+topH+gap
	w := (r.W - float32(low-1)*gap) / float32(low)
	for i := range low {
		out = append(out, box(r.X+float32(i)*(w+gap), y, w, bottom(r)-y))
	}
	return out
}

func (s *scene) caseWatch(st *ui.State, inner ui.Rect) {
	u := s.u
	y, bh := s.top.Y+4*u, s.top.H-8*u
	s.add("watch-back", ui.HitBack, "Back", box(s.top.X+6*u, y, 76*u, bh), -1)
	s.headerEnd = s.caseLipEnd() - 8*u
	if st.KeysOpen {
		s.keysStrip = box(inner.X, inner.Y, inner.W, 28*u)
		inner.Y += 36 * u
		inner.H -= 36 * u
	}

	// Seek rail and one row of keys; Debug adds the hallmark row under them.
	blockH := float32(80)
	if st.DebugMode {
		blockH = 146
	}
	blockY := bottom(inner) - blockH*u
	railW := float32(0)
	if len(st.UpNext) > 0 && !st.SettingsOpen {
		railW = max(150*u, inner.W*.19)
	}
	availW := inner.W
	switch {
	case st.SettingsOpen:
		availW = max(0, inner.W-262*u-14*u)
	case railW > 0:
		availW = inner.W - railW - 18*u
	}
	stageTop := inner.Y + 8*u
	stageArea := box(inner.X, stageTop, availW, max(0, blockY-14*u-stageTop))
	s.StageRect = ui.FitStage16x9(inset(stageArea, 8*u, 0))
	if railW > 0 {
		// The rail runs the height of the bezel so its wells line up with it.
		rail := box(right(inner)-railW, s.StageRect.Y-8*u, railW, s.StageRect.H+16*u)
		wellH := (rail.H - 20*u) / 3
		for i := range min(3, len(st.UpNext)) {
			r := box(rail.X, rail.Y+float32(i)*(wellH+10*u), rail.W, wellH)
			if bottom(r) > bottom(rail)+0.01 {
				break
			}
			s.add("up-next-"+strconv.Itoa(i), ui.HitUpNext, st.UpNext[i].Title, r, i)
		}
	}

	s.dock = box(inner.X, blockY-8*u, inner.W, 46*u)
	if st.OmniboxOpen {
		s.watchOmnibox(st)
	} else {
		s.SeekBar = box(inner.X+56*u, blockY+2*u, inner.W-112*u, 22*u)
		s.add("seek", ui.HitSeek, "Seek", s.SeekBar, -1)
	}
	keyY := blockY + 38*u
	stop := box(inner.X, keyY, 66*u, 32*u)
	back := box(right(stop)+16*u, keyY, 60*u, 32*u)
	pause := box(right(back)+6*u, keyY, 86*u, 32*u)
	forward := box(right(pause)+6*u, keyY, 60*u, 32*u)
	label := "Play"
	if st.Playback.Playing {
		label = "Pause"
	}
	s.add("stop", ui.HitStop, "Stop", stop, -1)
	s.add("skip-back", ui.HitSkip, "Back 5 seconds", back, -5)
	s.add("pause", ui.HitPause, label, pause, -1)
	s.add("skip-forward", ui.HitSkip, "Forward 5 seconds", forward, 5)
	keysEnd := right(forward)
	if len(st.UpNext) > 0 {
		next := box(right(forward)+6*u, keyY, 56*u, 32*u)
		s.add("next", ui.HitUpNext, "Next", next, 0)
		keysEnd = right(next)
	}
	fs := box(right(inner)-92*u, keyY, 92*u, 32*u)
	s.VolumeBar = box(fs.X-96*u, keyY+4*u, 84*u, 24*u)
	s.add("volume", ui.HitVolume, "Volume", s.VolumeBar, -1)
	s.add("fullscreen", ui.HitFullscreen, "Fullscreen", fs, -1)
	// The channel and link sit in the row between the keys and the speaker.
	footerEnd := s.watchExtras(st, keysEnd+180*u, s.VolumeBar.X-30*u, keyY, 32*u)
	fx, fw := centeredRun(keysEnd+20*u, footerEnd, inner.X+inner.W/2, 260*u)
	s.footer = box(fx, keyY, fw, 32*u)
	if st.DebugMode {
		plateW := min(460*u, inner.W*.46)
		s.rail = box(inner.X+(inner.W-plateW)/2, keyY+46*u, plateW, 62*u)
	}
	s.settingsDrawer(st, right(inner), inner.Y, 262*u, blockY-20*u-inner.Y)
}

func (t *velvet) Draw(ctx *ui.DrawCtx, st *ui.State, l ui.LayoutResult, phase float32) {
	if st == nil || drawFullscreen(ctx, st) {
		return
	}
	p := makePainter(ctx, st, &t.resources, velvetSkin)
	s := t.frame
	p.backdrop(velvetShader, cinemaPhase(st, phase))
	p.caseFrame(s.feature)
	p.brass(s.top, 8)
	if st.View == ui.ViewWatch {
		p.caseWatch(l)
	} else {
		p.caseBrowse(l)
	}
	p.keys(s.keysStrip)
	p.settingsDrawer(l)
}

func (p painter) caseFrame(r ui.Rect) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	u := p.u
	if p.st.HighContrast {
		p.StrokeRoundedRect(r, 20*u, rgb(p.skin.rim), 2*u)
		return
	}
	p.StrokeRoundedRect(inset(r, -u, -u), 21*u, alpha(rgb(0x000000), .55), 3*u)
	p.StrokeRoundedRect(r, 20*u, rgb(0x5b4430), 2*u)
	p.StrokeRoundedRect(inset(r, 3*u, 3*u), 17*u, rgb(0x1b0d1d), 3*u)
	p.StrokeRoundedRect(inset(r, 5*u, 5*u), 15*u, rgb(0x8a6a32), u)
}

// brass draws a polished brass bar. The ramp runs in rows so the corners stay
// round.
func (p painter) brass(r ui.Rect, radius float32) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	u := p.u
	if p.st.HighContrast {
		p.panel(r, p.skin.panel, radius)
		return
	}
	radius = min(radius*u, r.H/2)
	p.FillRoundedRect(r, radius, rgb(0xc9a45e))
	p.roundedRamp(r, radius, brassStops)
	p.DrawLine(ui.Point{X: r.X + radius, Y: r.Y + .5*u}, ui.Point{X: right(r) - radius, Y: r.Y + .5*u}, alpha(rgb(0xffffff), .55), u)
	p.StrokeRoundedRect(r, radius, alpha(rgb(0x5b4430), .85), u)
}

func (p painter) caseBrowse(l ui.LayoutResult) {
	u, s := p.u, p.res.frame
	if !p.st.HighContrast {
		p.write("Kirameki", box(s.top.X+14*u, s.top.Y, 110*u, s.top.H), 19, 0x3a1f10, velvetItalic, 600, ui.AlignLeft, true)
	}
	if p.st.DebugMode {
		p.caseSpec(s.listing)
	}
	for _, hit := range l.Hits {
		if inSettings(l, hit) || inReturnBar(s.nowPlaying, hit) {
			continue
		}
		switch {
		case hit.Kind == ui.HitCard && strings.HasPrefix(hit.ID, "tile-"):
			p.caseWell(hit, p.st.Items[hit.ItemIdx])
		case hit.ID == "search-submit":
			p.goldKey(hit)
		case hit.ID == "search":
			p.caseSearch(hit)
		case hit.Kind == ui.HitNav:
			p.brassTab(hit)
		default:
			p.cinemaButton(hit, velvetFinish)
		}
	}
	p.drawReturnWatchBar(l)
}

// caseSpec states the selected stream's format in Debug.
func (p painter) caseSpec(r ui.Rect) {
	if r.W <= 0 || r.H <= 0 || len(p.st.Items) == 0 {
		return
	}
	_, item := selected(p.st)
	spec := dot(item.Title, streamSpec(item), joinFields(" + ", item.VCodec, item.ACodec), item.Bitrate, cinemaCacheLabel(item))
	p.write(spec, r, 11.5, 0xd2b273, p.skin.body, 600, ui.AlignLeft, false)
}

// coverRect returns the 16:9 rectangle that covers area, centred on it.
func coverRect(area ui.Rect) ui.Rect {
	w, h := area.W, area.W*9/16
	if h < area.H {
		h, w = area.H, area.H*16/9
	}
	return box(area.X+(area.W-w)/2, area.Y+(area.H-h)/2, w, h)
}

// caseWell draws one recessed well: the artwork, a brass plate with the
// title, and for Browse a dial that fills with the running time.
func (p painter) caseWell(hit ui.HitRegion, card ui.MediaCard) {
	u, r := p.u, hit.Rect
	if r.W < 40*u || r.H < 60*u {
		p.panel(r, p.skin.panel, 10)
		p.text(card.Title, inset(r, 6*u, 0), 12, p.skin.ink)
		p.caseRim(hit, r)
		return
	}
	isSelected := hit.Kind == ui.HitCard && hit.ItemIdx == p.st.SelectedIdx
	if isSelected {
		p.halo(r, 0xd8b878, .26)
	}
	if p.st.HighContrast {
		p.panel(r, p.skin.panel, 12)
	} else {
		p.FillRoundedRect(r, 12*u, rgb(0x150914))
		p.FillLinearGradient(box(r.X+8*u, r.Y+u, r.W-16*u, 16*u), ui.Point{X: r.X, Y: r.Y}, ui.Point{X: r.X, Y: r.Y + 16*u},
			[]ui.GradientStop{{Position: 0, Color: alpha(rgb(0x000000), .75)}, {Position: 1, Color: alpha(rgb(0x000000), 0)}})
		p.DrawLine(ui.Point{X: r.X + 12*u, Y: bottom(r) - .5*u}, ui.Point{X: right(r) - 12*u, Y: bottom(r) - .5*u}, alpha(rgb(0xffdcb4), .14), u)
	}
	plateH := min(40*u, r.H*.32)
	plate := box(r.X+10*u, bottom(r)-8*u-plateH, r.W-20*u, plateH)
	art := box(r.X+8*u, r.Y+8*u, r.W-16*u, plate.Y-6*u-(r.Y+8*u))
	if art.W > 0 && art.H > 0 {
		p.PushClip(art)
		p.preview(card, coverRect(art), 0, false)
		p.PopClip()
		if !p.st.HighContrast {
			p.StrokeRect(art, alpha(rgb(0xd8b878), .38), u)
		}
	}
	p.brass(plate, 4)
	title := box(plate.X+9*u, plate.Y+2*u, plate.W-18*u, plate.H*.56)
	// A long title steps down to 11 px before it is cut short.
	size := float32(13.5)
	if tw := textWidth(card.Title, size*u); tw > title.W && tw > 0 {
		size = max(11, size*title.W/tw)
	}
	p.write(card.Title, title, size, brassInk, p.skin.display, 600, ui.AlignLeft, false)
	// The plate's second line: channel, date and length, and where the video
	// came from engraved at its right end.
	sub := box(title.X, bottom(title)-2*u, title.W, plate.H*.40)
	if origin := card.Origin; origin != "" {
		ow := min(sub.W*.6, textWidth(origin, 11.5*u)*1.15+8*u)
		p.write(origin, box(right(sub)-ow, sub.Y, ow, sub.H), 11.5, caseWine, p.skin.body, 700, ui.AlignRight, false)
		sub.W -= ow + 6*u
	}
	p.write(dot(card.Channel, whenLabel(card), durationLabel(card)), sub, 11.5, brassSub, p.skin.body, 600, ui.AlignLeft, false)
	if isSelected {
		p.StrokeRoundedRect(inset(r, -u, -u), 13*u, rgb(p.skin.accent), 2*u)
	}
	p.caseRim(hit, r)
}

func (p painter) caseRim(hit ui.HitRegion, r ui.Rect) {
	if hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit {
		p.StrokeRoundedRect(inset(r, 2*p.u, 2*p.u), 10*p.u, rgb(0xf7e4b8), 1.5*p.u)
	}
}

func (p painter) goldKey(hit ui.HitRegion) {
	u, r := p.u, hit.Rect
	radius := r.H / 2
	ink := uint32(0x140b1d)
	if p.st.HighContrast {
		p.panel(r, p.skin.panel, radius/u)
		ink = p.skin.ink
	} else {
		p.halo(r, 0xd9b66c, .22)
		p.FillRoundedRect(r, radius, rgb(0xd9b66c))
		p.roundedRamp(r, radius, goldKeyStops)
		p.StrokeRoundedRect(r, radius, rgb(0xf7e4b8), u)
	}
	label := hit.Label
	if hit.Kind == ui.HitSearchSubmit {
		p.drawVectorIcon("search", box(r.X+10*u, r.Y+(r.H-18*u)/2, 16*u, 18*u), ink, ink, false)
		p.center(label, box(r.X+24*u, r.Y, r.W-28*u, r.H), 13, ink)
	} else {
		p.center(label, inset(r, 4*u, 0), 13, ink)
	}
	if hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit {
		p.StrokeRoundedRect(inset(r, -2*u, -2*u), radius+2*u, rgb(0xfff3d6), 1.5*u)
	}
}

func (p painter) caseSearch(hit ui.HitRegion) {
	u, r := p.u, hit.Rect
	radius := r.H / 2
	p.FillRoundedRect(r, radius, rgb(0x0e0b16))
	if !p.st.HighContrast {
		p.FillLinearGradient(box(r.X+radius, r.Y, r.W-2*radius, 6*u), ui.Point{X: r.X, Y: r.Y}, ui.Point{X: r.X, Y: r.Y + 6*u},
			[]ui.GradientStop{{Position: 0, Color: alpha(rgb(0x000000), .8)}, {Position: 1, Color: alpha(rgb(0x000000), 0)}})
	}
	text, activeQ := queryFieldText(p.st, hit.Label)
	ink := uint32(0xa39aa3)
	if activeQ || p.st.Query != nil && p.st.Query.Text() != "" {
		ink = p.skin.ink
	}
	p.write(text, inset(r, 14*u, 0), 13, ink, p.skin.body, 500, ui.AlignLeft, false)
	rim, width := rgb(0x5b4430), u
	if activeQ || hit.ID == p.st.FocusedHit || hit.ID == p.st.HoveredHit {
		rim, width = rgb(p.skin.accent), 2*u
	}
	p.StrokeRoundedRect(r, radius, rim, width)
}

// brassTab is a section name engraved on the lip; the open section sits on a
// cream inset plate.
func (p painter) brassTab(hit ui.HitRegion) {
	u, r := p.u, hit.Rect
	current := hit.ItemIdx == int(p.st.Section)
	ink := uint32(brassInk)
	if p.st.HighContrast {
		ink = p.skin.ink
		if current {
			ink = p.skin.accent
		}
	} else if current {
		p.FillRoundedRect(r, 4*u, rgb(caseCream))
		p.FillLinearGradient(box(r.X, r.Y, r.W, 4*u), ui.Point{X: r.X, Y: r.Y}, ui.Point{X: r.X, Y: r.Y + 4*u},
			[]ui.GradientStop{{Position: 0, Color: alpha(rgb(0x5b4430), .45)}, {Position: 1, Color: alpha(rgb(0x5b4430), 0)}})
		ink = caseWine
	}
	weight := uint16(600)
	if current {
		weight = 700
	}
	p.write(hit.Label, r, 12.5, ink, p.skin.body, weight, ui.AlignCenter, false)
	if hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit {
		rim := rgb(caseWine)
		if p.st.HighContrast {
			rim = rgb(p.skin.accent)
		}
		p.StrokeRoundedRect(r, 4*u, rim, 1.5*u)
	}
}

func (p painter) caseWatch(l ui.LayoutResult) {
	u, s := p.u, p.res.frame
	card := active(p.st)
	p.cinemaStage(l, velvetFinish)
	if r := l.StageRect; r.W > 0 && !p.st.HighContrast {
		p.StrokeRect(inset(r, -3*u, -3*u), rgb(0x1a0c1a), 4*u)
		p.StrokeRect(inset(r, -6.5*u, -6.5*u), rgb(0xa9813f), 3*u)
		p.StrokeRect(inset(r, -8.5*u, -8.5*u), rgb(0xf1d99c), u)
	}
	titleX := s.top.X + 96*u
	if end := s.headerEnd; end > titleX {
		ink := uint32(brassInk)
		p.write(card.Title, box(titleX, s.top.Y, end-titleX, s.top.H), 16, ink, p.skin.display, 600, ui.AlignLeft, false)
	}
	for _, hit := range l.Hits {
		if inSettings(l, hit) {
			continue
		}
		switch {
		case hit.Kind == ui.HitSeek || hit.Kind == ui.HitVolume:
			continue
		case hit.Kind == ui.HitUpNext && hit.ID != "next":
			p.caseWell(hit, p.st.UpNext[hit.ItemIdx])
		case hit.Kind == ui.HitOmnibox:
			p.buttonFace(hit)
		default:
			p.cinemaButton(hit, velvetFinish)
		}
	}
	pb := p.st.Playback
	if seek := l.SeekBar; seek.W > 0 {
		p.escapement(seek, fraction(pb.PositionSec/pb.DurationSec))
		p.write(timecode(pb.PositionSec), box(seek.X-54*u, seek.Y, 48*u, seek.H), 12, 0xf4d898, p.skin.body, 700, ui.AlignLeft, false)
		p.write(timecode(pb.DurationSec), box(right(seek)+6*u, seek.Y, 48*u, seek.H), 12, 0xd2c6d9, p.skin.body, 700, ui.AlignRight, false)
	}
	volume := l.VolumeBar
	value := fraction(float64(pb.VolumePct) / 100)
	if pb.Muted {
		value = 0
	}
	p.cinemaRange(volume, value, velvetFinish, "volume")
	p.speaker(ui.Point{X: volume.X - 18*u, Y: volume.Y + volume.H/2}, pb.Muted)

	p.readout(card, s.footer, 0xf4d898, 0xe6dfd3, 0xd2c6d9, "")
	if p.st.DebugMode {
		p.hallmark(s.rail, card)
	}
}

// escapement draws the seek bar as a toothed brass rail with a sliding block.
func (p painter) escapement(r ui.Rect, value float32) {
	if p.st.HighContrast {
		p.cinemaRange(r, value, velvetFinish, "seek")
		return
	}
	u := p.u
	trough := box(r.X, r.Y+r.H/2-9*u, r.W, 18*u)
	p.FillRoundedRect(trough, 4*u, rgb(0x1e120b))
	for x := trough.X + 5*u; x < right(trough)-4*u; x += 8 * u {
		p.DrawLine(ui.Point{X: x, Y: trough.Y + 3*u}, ui.Point{X: x, Y: bottom(trough) - 3*u}, alpha(rgb(0x8a6a32), .85), 2*u)
	}
	if done := trough.W * value; done > 0 {
		p.FillLinearGradient(box(trough.X, trough.Y+5*u, done, 8*u), ui.Point{X: trough.X, Y: 0}, ui.Point{X: trough.X + max(done, u), Y: 0},
			[]ui.GradientStop{{Position: 0, Color: rgb(0xa2434d)}, {Position: 1, Color: rgb(0xd8b878)}})
	}
	p.StrokeRoundedRect(trough, 4*u, rgb(0x5b4430), u)
	x := trough.X + trough.W*value
	p.brass(box(x-7*u, r.Y-3*u, 14*u, r.H+6*u), 3)
	if p.st.FocusedHit == "seek" || p.st.HoveredHit == "seek" {
		p.StrokeRect(inset(r, -2*u, -2*u), rgb(p.skin.accent), u)
	}
}

// hallmark states what the stream is: its format, codecs and decoder, then
// how it is flowing: bitrate, cache, dropped frames and A-V sync.
func (p painter) hallmark(r ui.Rect, card ui.MediaCard) {
	if r.W < 120*p.u || r.H <= 0 {
		return
	}
	u := p.u
	ink, sub := uint32(brassInk), uint32(brassSub)
	if p.st.HighContrast {
		p.panel(r, p.skin.panel, r.H/2/u)
	} else {
		p.FillRoundedRect(r, r.H/2, rgb(0x8a6a32))
		plate := inset(r, 3*u, 3*u)
		p.roundedRamp(plate, plate.H/2, brassStops)
		for i := range 4 {
			ring := inset(plate, float32(10+7*i)*u, float32(5+3*i)*u)
			p.StrokeRoundedRect(ring, ring.H/2, alpha(rgb(0x7d6738), .22), u)
		}
		p.StrokeRoundedRect(inset(plate, 3*u, 3*u), (plate.H-6*u)/2, alpha(rgb(0xf6e3ad), .7), u)
	}
	spec := dot(first(streamSpec(card), card.Spec), joinFields(" / ", card.VCodec, card.ACodec), first(card.Color, cinemaDecoder))
	flow := dot(card.Bitrate, cinemaCacheLabel(card), cinemaSyncLabel(card))
	inner := inset(r, 34*u, 0)
	p.write(spec, box(inner.X, r.Y+9*u, inner.W, 24*u), 15, ink, p.skin.display, 600, ui.AlignCenter, false)
	p.write(flow, box(inner.X, r.Y+32*u, inner.W, 20*u), 13, sub, p.skin.body, 600, ui.AlignCenter, false)
}
