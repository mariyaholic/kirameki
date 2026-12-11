package themes

import (
	"math"
	"strconv"
	"strings"

	"github.com/mariyaholic/kirameki/internal/ui"
)

// uika-paper-roll lays the feed on a seismograph drum. Browse runs the
// videos along one paper roll under a brass needle; each video is a pasted
// specimen with an inked spike as tall as its running time, and the running
// time is the last thing written for each entry. In Watch the paper roll is
// the seek bar: the needle inks a trace up to the playback position.

type paperRoll struct {
	resources
}

func (*paperRoll) ID() string            { return "uika-paper-roll" }
func (*paperRoll) Label() string         { return "Paper Roll" }
func (*paperRoll) CycleSeconds() float32 { return 18 }

func (t *paperRoll) Init(dev *ui.Device) error {
	return t.init(dev, velvetFraunces, velvetCormorant, velvetEpilogue)
}

func (t *paperRoll) Destroy() { t.destroy() }

var paperSkin = velvetSkin

const (
	paperInk     = 0x2b1730
	paperRed     = 0x7a2433
	paperFaint   = 0x5a4552
	paperCream   = 0xf0e7d3
	paperSpikeTo = 45 * 60
)

const paperShader = ambientShader + `
float4 main(float4 pos : SV_Position) : SV_Target {
    float2 uv = pos.xy / max(data.xy, float2(1, 1));
    float3 col = lerp(float3(244,236,216), float3(232,221,196), uv.y);
    float fibre = .6 * vnoise(pos.xy * float2(.9, .07)) + .4 * vnoise(pos.xy / 6.0);
    col -= 12.0 * (fibre - .5);
    float edge = min(uv.y, 1.0 - uv.y);
    col *= lerp(.78, 1.0, saturate(edge * 7.0));
    return float4(saturate((col + 1.6 * grain(pos.xy)) / 255.0), 1);
}
`

func (t *paperRoll) Layout(st *ui.State, w, h, dpi float32) ui.LayoutResult {
	if l, ok := fullscreenLayout(st, w, h); ok {
		return l
	}
	s := cinemaScene(w, h, dpi)
	t.frame = s
	if st == nil || w <= 0 || h <= 0 {
		return s.LayoutResult
	}
	u := s.u
	s.top = box(24*u, 14*u, w-48*u, 40*u)
	s.CaptionRect = box(0, 0, w, bottom(s.top))
	if st.View == ui.ViewWatch {
		s.paperWatch(st)
	} else {
		s.paperBrowse(st)
	}
	t.frame = s
	return s.LayoutResult
}

func (s *scene) paperTopRight(st *ui.State) float32 {
	u := s.u
	y, bh := s.top.Y+5*u, 30*u
	end := s.windowButtons(s.top, 30*u, 30*u, 6*u) - 10*u
	s.add("settings", ui.HitSettings, "Settings", box(end-78*u, y, 78*u, bh), -1)
	end -= 86 * u
	if st.View == ui.ViewBrowse {
		kind, label := accountHit(st)
		s.add("account", kind, label, box(end-84*u, y, 84*u, bh), -1)
		end -= 92 * u
		s.refresh(st, box(end-78*u, y, 78*u, bh))
		end -= 86 * u
	}
	return end
}

// paperEntries is how many specimens fit across the roll.
func paperEntries(paper ui.Rect, u float32) (int, float32) {
	area := paper.W - 48*u
	count := max(1, int(area/(230*u)))
	return count, area / float32(count)
}

func (s *scene) paperBrowse(st *ui.State) {
	u, w, h := s.u, s.full.W, s.full.H
	y, bh := s.top.Y+5*u, 30*u
	end := s.paperTopRight(st)
	s.feature = box(s.top.X, s.top.Y, min(330*u, max(0, (end-s.top.X)*.48)), s.top.H)
	s.nav(inset(s.feature, 6*u, 5*u), cinemaNav...)
	searchX := right(s.feature) + 16*u
	s.query("search", "Search YouTube or paste a link...", box(searchX, y, max(0, end-searchX-92*u), bh))
	s.add("search-submit", ui.HitSearchSubmit, "Search", box(end-84*u, y, 84*u, bh), -1)

	infoY := bottom(s.top) + 16*u
	s.listing = box(s.top.X, infoY, w*.5-s.top.X, 84*u)
	idx, _ := selected(st)
	play := box(right(s.listing)+16*u, infoY+30*u, 96*u, 32*u)
	s.play("spotlight-play", "Play", play, idx)
	if st.Playback.Active != nil {
		x := right(play) + 16*u
		s.returnWatchBar(st, box(x, infoY+29*u, right(s.top)-x, 34*u))
	}

	end = h - 14*u
	if st.KeysOpen {
		s.keysStrip = box(s.top.X, end-28*u, s.top.W, 28*u)
		end -= 36 * u
	}
	drumTop := bottom(s.listing) + 28*u
	s.dock = box(0, drumTop, w, max(0, end-10*u-drumTop))

	n := len(st.Items)
	count, slotW := paperEntries(s.dock, u)
	step := 120 * u
	maxStart := max(0, n-count)
	s.MaxScrollY = float32(maxStart) * step
	s.ScrollStep, s.ScrollPage = step, float32(max(1, count))*step
	start := min(scrollIndex(st.ScrollY, step, n), maxStart)
	specW := max(0, min(slotW-44*u, 240*u))
	specH := specW*9/16 + 80*u
	for k := range count {
		i := start + k
		if i >= n {
			break
		}
		x := s.dock.X + 24*u + float32(k)*slotW + (slotW-specW)/2 + 10*u
		r := box(x, s.dock.Y+22*u, specW, min(specH, s.dock.H-60*u))
		s.play("tile-"+strconv.Itoa(i), st.Items[i].Title, r, i)
	}
	s.settingsDrawer(st, right(s.top), bottom(s.top)+8*u, 260*u, h-bottom(s.top)-16*u)
}

func (s *scene) paperWatch(st *ui.State) {
	u, w, h := s.u, s.full.W, s.full.H
	y, bh := s.top.Y+5*u, 30*u
	s.add("watch-back", ui.HitBack, "Back", box(s.top.X, y, 84*u, bh), -1)
	s.headerEnd = s.paperTopRight(st)
	contentTop := bottom(s.top) + 14*u
	if st.KeysOpen {
		s.keysStrip = box(s.top.X, contentTop, s.top.W, 28*u)
		contentTop += 36 * u
	}
	transportY := h - 14*u - 32*u
	drum := box(0, transportY-20*u-64*u, w, 64*u)
	s.rail = drum
	s.dock = box(s.top.X, drum.Y+9*u, s.top.W, 46*u)
	if st.OmniboxOpen {
		s.watchOmnibox(st)
	} else {
		s.SeekBar = box(s.top.X, drum.Y, s.top.W, drum.H)
		s.add("seek", ui.HitSeek, "Seek", s.SeekBar, -1)
	}
	stageBottom := drum.Y - 8*u - 14*u
	railW := float32(0)
	if len(st.UpNext) > 0 && !st.SettingsOpen {
		railW = max(170*u, s.top.W*.19)
	}
	availW := s.top.W
	switch {
	case st.SettingsOpen:
		availW = max(0, s.top.W-262*u-14*u)
	case railW > 0:
		availW = s.top.W - railW - 18*u
	}
	area := box(s.top.X, contentTop, availW, max(0, stageBottom-contentTop))
	s.StageRect = ui.FitStage16x9(inset(area, 4*u, 0))
	if railW > 0 {
		cardH := min(150*u, (area.H-20*u)/3)
		for i := range min(3, len(st.UpNext)) {
			r := box(right(s.top)-railW, area.Y+float32(i)*(cardH+10*u), railW, cardH)
			if bottom(r) > bottom(area)+0.01 {
				break
			}
			s.add("up-next-"+strconv.Itoa(i), ui.HitUpNext, st.UpNext[i].Title, r, i)
		}
	}

	stop := box(s.top.X, transportY, 66*u, 32*u)
	back := box(right(stop)+16*u, transportY, 60*u, 32*u)
	pause := box(right(back)+6*u, transportY, 86*u, 32*u)
	forward := box(right(pause)+6*u, transportY, 60*u, 32*u)
	label := "Play"
	if st.Playback.Playing {
		label = "Pause"
	}
	s.add("stop", ui.HitStop, "Stop", stop, -1)
	s.add("skip-back", ui.HitSkip, "Back 5 seconds", back, -5)
	s.add("pause", ui.HitPause, label, pause, -1)
	s.add("skip-forward", ui.HitSkip, "Forward 5 seconds", forward, 5)
	leftEnd := right(forward)
	if len(st.UpNext) > 0 {
		next := box(right(forward)+6*u, transportY, 56*u, 32*u)
		s.add("next", ui.HitUpNext, "Next", next, 0)
		leftEnd = right(next)
	}
	fs := box(right(s.top)-92*u, transportY, 92*u, 32*u)
	s.VolumeBar = box(fs.X-96*u, transportY+4*u, 84*u, 24*u)
	s.add("volume", ui.HitVolume, "Volume", s.VolumeBar, -1)
	s.add("fullscreen", ui.HitFullscreen, "Fullscreen", fs, -1)
	rightStart := s.watchExtras(st, leftEnd+160*u, s.VolumeBar.X-28*u, transportY, 32*u)
	fx, fw := centeredRun(leftEnd+16*u, rightStart-16*u, s.top.X+s.top.W/2, 260*u)
	s.footer = box(fx, transportY-5*u, fw, 42*u)
	s.settingsDrawer(st, right(s.top), contentTop, 262*u, stageBottom-contentTop)
}

func (t *paperRoll) Draw(ctx *ui.DrawCtx, st *ui.State, l ui.LayoutResult, phase float32) {
	if st == nil || drawFullscreen(ctx, st) {
		return
	}
	p := makePainter(ctx, st, &t.resources, paperSkin)
	ph := cinemaPhase(st, phase)
	p.backdrop(velvetShader, ph)
	if st.View == ui.ViewWatch {
		p.paperWatch(l, ph)
	} else {
		p.paperBrowse(l, ph)
	}
	p.keys(t.frame.keysStrip)
	p.settingsDrawer(l)
}

// drum draws the brass rails and the paper between them, ruled in red.
func (p painter) drum(paper ui.Rect, creep float32) {
	if paper.W <= 0 || paper.H <= 0 {
		return
	}
	u := p.u
	p.brass(box(paper.X, paper.Y-8*u, paper.W, 8*u), 0)
	p.brass(box(paper.X, bottom(paper), paper.W, 8*u), 0)
	if p.st.HighContrast {
		p.FillRect(paper, rgb(p.skin.panel))
		p.StrokeRect(paper, rgb(p.skin.rim), u)
		return
	}
	p.FillRect(paper, rgb(paperCream))
	_ = p.DrawShaderBackground(paperShader, paper, 0)
	grid := 24 * u
	line := alpha(rgb(0xa2434d), .16)
	offset := float32(math.Mod(float64(creep*grid), float64(grid)))
	for x := paper.X + offset; x < right(paper); x += grid {
		p.DrawLine(ui.Point{X: x, Y: paper.Y}, ui.Point{X: x, Y: bottom(paper)}, line, u)
	}
	for y := paper.Y + grid; y < bottom(paper); y += grid {
		p.DrawLine(ui.Point{X: paper.X, Y: y}, ui.Point{X: right(paper), Y: y}, line, u)
	}
}

// trace inks a seismograph line from x0 to x1 around baseline. The wobble is
// a fixed function of the position on the paper, so a frame repaints the
// same way.
func (p painter) trace(x0, x1, baseline, amp, shift float32, color ui.Color, width float32) {
	u := p.u
	stepW := 4 * u
	at := func(x float32) float32 {
		k := float64((x - shift) / stepW)
		v := math.Sin(k*12.9898) * 43758.5453
		v -= math.Floor(v)
		burst := .35 + .65*math.Abs(math.Sin(k*.071))
		return baseline + amp*float32((v-.5)*burst)
	}
	prev := ui.Point{X: x0, Y: at(x0)}
	for x := x0 + stepW; x <= x1; x += stepW {
		next := ui.Point{X: x, Y: at(x)}
		p.DrawLine(prev, next, color, width)
		prev = next
	}
}

// needle hangs from a brass block at top down to tip, ending in a red point.
func (p painter) needle(x, top, tip float32) {
	u := p.u
	if p.st.HighContrast {
		p.DrawLine(ui.Point{X: x, Y: top}, ui.Point{X: x, Y: tip}, rgb(p.skin.accent), 3*u)
		return
	}
	p.FillLinearGradient(box(x-4*u, top, 8*u, tip-top-8*u), ui.Point{X: x - 4*u, Y: 0}, ui.Point{X: x + 4*u, Y: 0}, []ui.GradientStop{
		{Position: 0, Color: rgb(0x8a6a32)}, {Position: .5, Color: rgb(0xf1d99c)}, {Position: 1, Color: rgb(0x8a6a32)},
	})
	for i, wd := range []float32{9, 6, 3} {
		y := tip - 8*u + float32(i)*3*u
		p.DrawLine(ui.Point{X: x - wd/2*u, Y: y}, ui.Point{X: x + wd/2*u, Y: y}, rgb(0xa2434d), 3*u)
	}
	p.brass(box(x-16*u, top-12*u, 32*u, 14*u), 3)
}

func (p painter) paperBrowse(l ui.LayoutResult, ph float32) {
	u, s := p.u, p.res.frame
	p.brass(s.feature, 6)
	paper := s.dock
	p.drum(paper, ph)
	_, item := selected(p.st)
	baseline := bottom(paper) - 34*u
	if paper.H > 0 {
		p.trace(paper.X, right(paper), baseline, 7*u, ph*24*u, alpha(rgb(paperInk), .85), 1.3*u)
	}
	// The needle marks the selected specimen when it is on the roll.
	var specimens []ui.HitRegion
	for _, hit := range l.Hits {
		if hit.Kind == ui.HitCard && strings.HasPrefix(hit.ID, "tile-") {
			specimens = append(specimens, hit)
		}
	}
	for _, hit := range specimens {
		card := p.st.Items[hit.ItemIdx]
		// Spike and needle run in the gap left of the specimen.
		x := hit.Rect.X - 16*u
		top := bottom(hit.Rect) + 12*u
		height := max(10*u, (baseline-top)*min(1, float32(card.Duration)/paperSpikeTo))
		ink := rgb(paperInk)
		if p.st.HighContrast {
			ink = rgb(p.skin.ink)
		}
		p.DrawLine(ui.Point{X: x, Y: baseline}, ui.Point{X: x, Y: baseline - height}, ink, 3*u)
		if t := durationLabel(card); t != "" {
			p.write(t, box(x+8*u, baseline-24*u, 70*u, 22*u), 15, paperRed, p.skin.display, 600, ui.AlignLeft, false)
		}
		if hit.ItemIdx == p.st.SelectedIdx {
			p.needle(x, paper.Y-6*u, baseline)
		}
	}

	r := s.listing
	if p.st.DebugMode {
		spec := dot(streamSpec(item), joinFields(" + ", item.VCodec, item.ACodec), item.Bitrate)
		p.write(spec, box(r.X, r.Y, r.W, 22*u), 12, 0xd8b878, p.skin.body, 600, ui.AlignLeft, false)
	}
	p.write(item.Title, box(r.X, r.Y+20*u, r.W, 44*u), 32, p.skin.ink, p.skin.display, 600, ui.AlignLeft, false)
	p.write(dot(item.Channel, cardFacts(item), sourceURL(item), durationLabel(item)), box(r.X, r.Y+64*u, r.W, 20*u), 13, 0xd2c6d9, p.skin.body, 400, ui.AlignLeft, false)

	for _, hit := range l.Hits {
		if inSettings(l, hit) || inReturnBar(s.nowPlaying, hit) {
			continue
		}
		switch {
		case hit.Kind == ui.HitCard && strings.HasPrefix(hit.ID, "tile-"):
			p.specimen(hit, p.st.Items[hit.ItemIdx])
		case hit.ID == "spotlight-play" || hit.ID == "search-submit":
			p.goldKey(hit)
		case hit.ID == "search":
			p.paperSlip(hit)
		case hit.Kind == ui.HitNav:
			p.brassTab(hit)
		default:
			p.cinemaButton(hit, velvetFinish)
		}
	}
	p.drawReturnWatchBar(l)
}

// specimen is a video pasted onto the roll: taped artwork with the title
// written under it.
func (p painter) specimen(hit ui.HitRegion, card ui.MediaCard) {
	u, r := p.u, hit.Rect
	thumb := box(r.X, r.Y, r.W, min(r.W*9/16, r.H-30*u))
	if thumb.H <= 0 {
		p.panel(r, p.skin.panel, 4)
		p.text(card.Title, inset(r, 4*u, 0), 12, p.skin.ink)
		return
	}
	if !p.st.HighContrast {
		p.FillRect(box(thumb.X+3*u, thumb.Y+4*u, thumb.W, thumb.H), alpha(rgb(0x3c1e14), .35))
	}
	p.PushClip(thumb)
	p.preview(card, coverRect(thumb), 0, false)
	p.PopClip()
	ink, faint := uint32(paperInk), uint32(paperFaint)
	if p.st.HighContrast {
		ink, faint = p.skin.ink, p.skin.ink
	} else {
		tape := alpha(rgb(0xf4e6bc), .78)
		p.DrawLine(ui.Point{X: thumb.X - 8*u, Y: thumb.Y + 9*u}, ui.Point{X: thumb.X + 22*u, Y: thumb.Y - 9*u}, tape, 13*u)
		p.DrawLine(ui.Point{X: right(thumb) - 22*u, Y: thumb.Y - 9*u}, ui.Point{X: right(thumb) + 8*u, Y: thumb.Y + 9*u}, tape, 13*u)
	}
	if hit.ItemIdx == p.st.SelectedIdx {
		p.StrokeRect(inset(thumb, -4*u, -4*u), rgb(0xa2434d), 3*u)
	}
	text := box(r.X, bottom(thumb)+6*u, r.W, bottom(r)-bottom(thumb)-6*u)
	p.handwritten(card.Title, box(text.X, text.Y, text.W, max(0, text.H-18*u)), 19, ink)
	p.write(dot(card.Channel, cardFacts(card)), box(text.X, bottom(text)-18*u, text.W, 18*u), 11.5, faint, p.skin.body, 500, ui.AlignLeft, false)
	if hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit {
		p.StrokeRect(inset(r, -7*u, -7*u), rgb(paperRed), 1.5*u)
	}
}

// handwritten writes up to two lines of italic script.
func (p painter) handwritten(value string, r ui.Rect, size float32, color uint32) {
	if r.H <= 0 {
		return
	}
	u := p.u
	words := strings.Fields(value)
	if len(words) < 2 || cinemaTextWidth(value, size)*.86 <= r.W/u || r.H < 2*size*u {
		p.write(value, r, size, color, velvetItalic, 600, ui.AlignLeft, true)
		return
	}
	cut := 1
	for cut+1 < len(words) && cinemaTextWidth(strings.Join(words[:cut+1], " "), size)*.86 <= r.W/u {
		cut++
	}
	lineH := r.H / 2
	p.write(strings.Join(words[:cut], " "), box(r.X, r.Y, r.W, lineH), size, color, velvetItalic, 600, ui.AlignLeft, true)
	p.write(strings.Join(words[cut:], " "), box(r.X, r.Y+lineH-2*u, r.W, lineH), size, color, velvetItalic, 600, ui.AlignLeft, true)
}

// paperSlip is the search field: a slip of the same paper as the roll.
func (p painter) paperSlip(hit ui.HitRegion) {
	u, r := p.u, hit.Rect
	text, activeQ := queryFieldText(p.st, hit.Label)
	if p.st.HighContrast {
		p.panel(r, p.skin.panel, 3)
	} else {
		p.FillRect(box(r.X+2*u, r.Y+3*u, r.W, r.H), alpha(rgb(0x000000), .45))
		p.FillRect(r, rgb(paperCream))
	}
	ink := uint32(paperFaint)
	if activeQ || p.st.Query != nil && p.st.Query.Text() != "" {
		ink = paperInk
	}
	if activeQ || p.st.Query != nil && p.st.Query.Text() != "" {
		p.write(text, inset(r, 12*u, 0), 13, ink, p.skin.body, 500, ui.AlignLeft, false)
	} else {
		p.write(text, inset(r, 12*u, 0), 16, ink, velvetItalic, 600, ui.AlignLeft, true)
	}
	if activeQ || hit.ID == p.st.FocusedHit || hit.ID == p.st.HoveredHit {
		p.StrokeRect(r, rgb(0xa2434d), 2*u)
	}
}

func (p painter) paperWatch(l ui.LayoutResult, ph float32) {
	u, s := p.u, p.res.frame
	card := active(p.st)
	p.cinemaStage(l, velvetFinish)
	if r := l.StageRect; r.W > 0 && !p.st.HighContrast {
		p.StrokeRect(inset(r, -2*u, -2*u), rgb(0x8a6a32), 3*u)
	}
	x := s.top.X + 96*u
	if end := s.headerEnd; end > x {
		titleW := min((end-x)*.62, (cinemaTextWidth(card.Title, 18)*1.05+12)*u)
		p.write(card.Title, box(x, s.top.Y, titleW, s.top.H), 18, p.skin.ink, p.skin.display, 600, ui.AlignLeft, false)
		p.write(dot(card.Channel, sourceURL(card)), box(x+titleW+8*u, s.top.Y, end-x-titleW-8*u, s.top.H), 13, 0xd2c6d9, p.skin.body, 400, ui.AlignLeft, false)
	}

	drum := s.rail
	p.drum(drum, 0)
	pb := p.st.Playback
	pos := fraction(pb.PositionSec / pb.DurationSec)
	seek := l.SeekBar
	if seek.W > 0 {
		mid := drum.Y + drum.H/2
		at := seek.X + seek.W*pos
		ink := rgb(paperInk)
		if p.st.HighContrast {
			ink = rgb(p.skin.ink)
		}
		p.trace(seek.X, at, mid, 18*u, 0, ink, 1.6*u)
		for x := at + 4*u; x < right(seek); x += 9 * u {
			p.DrawLine(ui.Point{X: x, Y: mid}, ui.Point{X: min(x+4*u, right(seek)), Y: mid}, alpha(ink, .3), u)
		}
		p.needle(at, drum.Y-6*u, mid+6*u)
		// The position rides beside the needle along the top of the paper;
		// the duration sits in the lower right corner, so the two never meet.
		posBox := box(at+12*u, drum.Y+6*u, 80*u, 20*u)
		align := ui.AlignLeft
		if right(posBox) > right(seek) {
			posBox.X, align = at-92*u, ui.AlignRight
		}
		p.write(timecode(pb.PositionSec), posBox, 15, paperRed, p.skin.display, 600, align, false)
		p.write(timecode(pb.DurationSec), box(right(seek)-90*u, bottom(drum)-26*u, 84*u, 20*u), 15, paperRed, p.skin.display, 600, ui.AlignRight, false)
		if p.st.FocusedHit == "seek" || p.st.HoveredHit == "seek" {
			p.StrokeRect(inset(seek, 2*u, 2*u), rgb(0xa2434d), 2*u)
		}
	}
	for _, hit := range l.Hits {
		if inSettings(l, hit) {
			continue
		}
		switch {
		case hit.Kind == ui.HitSeek || hit.Kind == ui.HitVolume:
			continue
		case hit.Kind == ui.HitUpNext && hit.ID != "next":
			p.specimenCard(hit, p.st.UpNext[hit.ItemIdx])
		case hit.Kind == ui.HitOmnibox:
			p.buttonFace(hit)
		default:
			p.cinemaButton(hit, velvetFinish)
		}
	}
	volume := l.VolumeBar
	value := fraction(float64(pb.VolumePct) / 100)
	if pb.Muted {
		value = 0
	}
	p.cinemaRange(volume, value, velvetFinish, "volume")
	p.speaker(ui.Point{X: volume.X - 18*u, Y: volume.Y + volume.H/2}, pb.Muted)
	var info string
	if p.st.DebugMode {
		info = dot(card.Bitrate, cinemaCacheLabel(card), cinemaSyncLabel(card))
	}
	p.readout(card, s.footer, 0xf4d898, 0xe6dfd3, 0xd2c6d9, info)
}

// specimenCard is an Up Next entry on a card of roll paper.
func (p painter) specimenCard(hit ui.HitRegion, card ui.MediaCard) {
	u, r := p.u, hit.Rect
	if p.st.HighContrast {
		p.panel(r, p.skin.panel, 2)
	} else {
		p.FillRect(box(r.X+3*u, r.Y+4*u, r.W, r.H), alpha(rgb(0x000000), .5))
		p.FillRect(r, rgb(paperCream))
	}
	in := inset(r, 8*u, 8*u)
	thumb := box(in.X, in.Y, in.W, max(0, min(in.W*9/16, in.H-38*u)))
	if thumb.H > 0 {
		p.PushClip(thumb)
		p.preview(card, coverRect(thumb), 0, false)
		p.PopClip()
	}
	ink, faint := uint32(paperInk), uint32(paperFaint)
	if p.st.HighContrast {
		ink, faint = p.skin.ink, p.skin.ink
	}
	text := box(in.X, bottom(thumb)+4*u, in.W, bottom(in)-bottom(thumb)-4*u)
	p.write(card.Title, box(text.X, text.Y, text.W, 22*u), 16, ink, velvetItalic, 600, ui.AlignLeft, true)
	t := durationLabel(card)
	tw := (cinemaTextWidth(t, 12) + 8) * u
	p.write(dot(card.Channel, cardFacts(card)), box(text.X, text.Y+20*u, text.W-tw, 17*u), 11.5, faint, p.skin.body, 500, ui.AlignLeft, false)
	p.write(t, box(right(text)-tw, text.Y+20*u, tw, 17*u), 12, paperRed, p.skin.display, 600, ui.AlignRight, false)
	if hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit {
		p.StrokeRect(inset(r, -3*u, -3*u), rgb(p.skin.accent), 2*u)
	}
}
