package themes

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/mariyaholic/kirameki/internal/ui"
)

type velvet struct {
	resources
}

func (*velvet) ID() string            { return "uika-velvet" }
func (*velvet) Label() string         { return "Velvet" }
func (*velvet) CycleSeconds() float32 { return 18 }

func (t *velvet) Init(dev *ui.Device) error {
	return t.init(dev, velvetFraunces, velvetCormorant, velvetEpilogue)
}

func (t *velvet) Destroy() { t.destroy() }

var velvetSkin = skin{
	background: 0x0a070f,
	panel:      0x160c22,
	ink:        0xf2ece1,
	muted:      0xbfb4c6,
	accent:     0xd9b66c,
	rim:        0x594638,
	body:       family{name: "Epilogue", fallback: "Segoe UI"},
	display:    family{name: "Fraunces", fallback: "Georgia"},
	radius:     10,
	button:     glass,
}

var velvetItalic = family{name: "Cormorant Garamond", fallback: "Georgia"}

const ambientShader = `
cbuffer Params : register(b0) { float4 data; };
float radial(float2 uv, float2 center, float2 radius) {
    return saturate(1.0 - length((uv - center) / radius));
}
float grain(float2 p) {
    p = frac(p * float2(123.34, 456.21));
    p += dot(p, p + 45.32);
    return frac(p.x * p.y) - 0.5;
}
float hash21(float2 p) {
    return frac(sin(dot(p, float2(127.1, 311.7))) * 43758.5453);
}
float vnoise(float2 p) {
    float2 i = floor(p), f = frac(p);
    f = f * f * (3.0 - 2.0 * f);
    return lerp(lerp(hash21(i), hash21(i + float2(1, 0)), f.x),
                lerp(hash21(i + float2(0, 1)), hash21(i + float2(1, 1)), f.x), f.y);
}
float2 drift(float phase) {
    float2 positions[4] = {float2(.12,.14), float2(.84,.22), float2(.38,.86), float2(.12,.14)};
    float i = min(phase * 3.0, 2.999);
    return lerp(positions[(int)i], positions[(int)i + 1], frac(i));
}
`

const velvetShader = ambientShader + `
float4 main(float4 pos : SV_Position) : SV_Target {
    float2 uv = pos.xy / max(data.xy, float2(1, 1));
    float2 light = drift(data.z);
    float sweep = saturate(.48 * uv.x + .70 * uv.y);
    float3 col = lerp(float3(10,7,15), float3(36,18,54), saturate(sweep / .52));
    col = lerp(col, float3(14,7,22), saturate((sweep - .52) / .48));
    col = lerp(col, float3(217,182,108), .36 * radial(uv, float2(1-light.x,.82), float2(.32,.32)));
    col = lerp(col, float3(168,26,86), .72 * radial(uv, light, float2(.42,.378)));
    col = lerp(col, float3(136,17,68), .44 * radial(uv, float2(1-light.x,light.y), float2(.448,.364)));
    // Crushed velvet: the pile catches the light in soft irregular patches.
    float2 q = pos.xy * (1120.0 / max(data.x, 1.0));
    float nap = .55 * vnoise(q / 92.0) + .30 * vnoise(q / 37.0 + 7.1) + .15 * vnoise(q / 13.0 + 3.7);
    col *= .74 + .52 * nap;
    return float4(saturate((col + 2.6 * grain(pos.xy)) / 255.0), 1);
}
`

func accountHit(st *ui.State) (string, string) {
	if st.SignedIn {
		return ui.HitSignOut, first(st.AccountName, "Sign out")
	}
	return ui.HitSignIn, "Sign in"
}

func cinemaScene(w, h, dpi float32) scene {
	s := newScene(w, h, dpi)
	s.u = min(s.u, w/1020, h/710)
	return s
}

var cinemaNav = []navLink{
	{ui.NavHome, "Home"}, {ui.NavSubscriptions, "Subs"}, {ui.NavHistory, "History"},
	{ui.NavWatchLater, "Later"}, {ui.NavOmoi, "Omoi"},
}

func splitFeature(r ui.Rect, u, pad, gap, ratio float32) (ui.Rect, ui.Rect) {
	inner := inset(r, pad*u, pad*u)
	artW := (inner.W - gap*u) * ratio / (1 + ratio)
	preview := previewRect(box(inner.X, inner.Y, artW, inner.H))
	return preview, box(inner.X+artW+gap*u, inner.Y, inner.W-artW-gap*u, inner.H)
}

func previewRect(r ui.Rect) ui.Rect {
	w := max(0, min(r.W, r.H*16/9))
	h := w * 9 / 16
	return box(r.X+(r.W-w)/2, r.Y+(r.H-h)/2, w, h)
}

func (s *scene) cinemaShelf(st *ui.State, featured, count int, gap float32) {
	r := s.listing
	n := len(st.Items)
	if featured >= 0 {
		n--
	}
	maxStart := max(0, n-count)
	step := 120 * s.u
	s.MaxScrollY = float32(maxStart) * step
	s.ScrollStep, s.ScrollPage = step, float32(count)*step
	start := min(scrollIndex(st.ScrollY, step, n), maxStart)
	width := (r.W - float32(count-1)*gap) / float32(count)
	for slot := 0; slot < count && start+slot < n; slot++ {
		i := start + slot
		if featured >= 0 && i >= featured {
			i++
		}
		s.play("tile-"+strconv.Itoa(i), st.Items[i].Title, box(r.X+float32(slot)*(width+gap), r.Y, width, r.H), i)
	}
}

func cinemaPhase(st *ui.State, phase float32) float32 {
	if st.ReducedMotion || st.View == ui.ViewWatch && st.Playback.Playing {
		return 0
	}
	return phase
}

func (p painter) editorialButton(hit ui.HitRegion) {
	if hit.Kind == ui.HitNav || hit.Kind == ui.HitTheme {
		ink := p.skin.muted
		if hit.ID == p.st.ActiveTheme || hit.Kind == ui.HitNav && hit.ItemIdx == int(p.st.Section) {
			ink = p.skin.accent
		}
		p.center(hit.Label, hit.Rect, 12, ink)
		p.previewFocus(hit)
		return
	}
	p.buttonFace(hit)
}

func (p painter) solidButton(hit ui.HitRegion, fill, ink uint32, radius float32) {
	if p.st.HighContrast {
		p.panel(hit.Rect, p.skin.panel, radius)
	} else {
		p.FillRoundedRect(hit.Rect, radius*p.u, rgb(fill))
	}
	p.center(hit.Label, inset(hit.Rect, 4*p.u, 0), 14, ink)
	p.previewFocus(hit)
}

func (p painter) previewFocus(hit ui.HitRegion) {
	if hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit {
		p.StrokeRect(hit.Rect, rgb(p.skin.accent), p.u)
	}
}

// The three themes use the same transport geometry, with room for a live
// source readout between the playback controls and the volume controls.
func (s *scene) cinemaHeader(label string, width, pad, height float32) {
	u := s.u
	s.add("watch-back", ui.HitBack, label, box(s.top.X+pad*u, s.top.Y+(height-32)*u/2, width*u, 32*u), -1)
}

// cinemaPlaybackKeys places Stop first, apart from the skip and pause keys
// by a gap, so it sits away from Fullscreen at the other end of the row.
func cinemaPlaybackKeys(r ui.Rect, u float32, finish cinemaFinish) (stop, back, pause, forward ui.Rect) {
	x, y, pauseW := r.X+18*u, r.Y+44*u, float32(80)
	switch finish {
	case auroraFinish:
		pauseW = 78
	case emberFinish:
		x, y, pauseW = r.X+20*u, r.Y+56*u, 80
	}
	stop = box(x, y, 56*u, 32*u)
	back = box(right(stop)+16*u, y, 56*u, 32*u)
	pause = box(right(back)+6*u, y, pauseW*u, 32*u)
	forward = box(right(pause)+6*u, y, 56*u, 32*u)
	return stop, back, pause, forward
}

func (s *scene) cinemaTransport(st *ui.State, finish cinemaFinish) {
	u, r := s.u, s.dock
	stop, back, pause, forward := cinemaPlaybackKeys(r, u, finish)
	x, y := stop.X, pause.Y
	end := right(r) - (x - r.X)
	seekInset, seekTop := float32(60), float32(10)
	if finish == emberFinish {
		seekInset, seekTop = 66, 10
	}
	if st.OmniboxOpen {
		s.watchOmnibox(st)
	} else {
		s.SeekBar = box(x+seekInset*u, r.Y+seekTop*u, end-x-2*seekInset*u, 22*u)
		s.add("seek", ui.HitSeek, "Seek", s.SeekBar, -1)
	}
	label := "Play"
	if st.Playback.Playing {
		label = "Pause"
	}
	s.add("stop", ui.HitStop, "Stop", stop, -1)
	s.add("skip-back", ui.HitSkip, "Back 5 seconds", back, -5)
	s.add("pause", ui.HitPause, label, pause, -1)
	s.add("skip-forward", ui.HitSkip, "Forward 5 seconds", forward, 5)
	leftEnd := right(forward) + 8*u
	if len(st.UpNext) > 0 {
		s.add("next", ui.HitUpNext, "Next", box(right(forward)+6*u, y, 52*u, 32*u), 0)
		leftEnd = right(forward) + 64*u
	}
	fsRect := box(end-86*u, y, 86*u, 32*u)
	s.VolumeBar = box(fsRect.X-84*u, y+4*u, 78*u, 24*u)
	s.add("volume", ui.HitVolume, "Volume", s.VolumeBar, -1)
	s.add("fullscreen", ui.HitFullscreen, "Fullscreen", fsRect, -1)
	rightStart := s.watchExtras(st, leftEnd+160*u, s.VolumeBar.X-28*u, y, 32*u)
	fx, fw := centeredRun(leftEnd+8*u, rightStart-8*u, r.X+r.W/2, 260*u)
	s.footer = box(fx, y-5*u, fw, 42*u)
}

func streamSpec(card ui.MediaCard) string {
	if card.Res != "" && card.FPS != "" {
		return card.Res + " @ " + card.FPS
	}
	return first(card.Res, card.Spec, card.FPS)
}

func cinemaCacheLabel(card ui.MediaCard) string {
	if card.Cache == "" {
		return ""
	}
	return "Cache " + card.Cache
}

func cinemaSyncLabel(card ui.MediaCard) string {
	drops, sync := card.Drops, card.AVSync
	if drops != "" {
		drops += " drops"
	}
	if sync != "" {
		sync = "A-V " + sync
	}
	return dot(drops, sync)
}

func joinFields(sep string, values ...string) string {
	var present []string
	for _, v := range values {
		if v != "" {
			present = append(present, v)
		}
	}
	return strings.Join(present, sep)
}

func dot(values ...string) string { return joinFields(" · ", values...) }

func (p painter) cinemaHeader(l ui.LayoutResult, card ui.MediaCard, size float32) {
	u, top := p.u, p.res.frame.top
	x, end := top.X+14*u, right(top)-14*u
	if p.skin.button == copper {
		top.H = 32 * u
		end = right(top)
	}
	if p.res.frame.headerEnd > 0 {
		end = min(end, p.res.frame.headerEnd)
	}
	for _, hit := range l.Hits {
		if hit.ID == "watch-back" {
			x = right(hit.Rect) + 12*u
			break
		}
	}
	badges := []string{streamSpec(card), joinFields(" / ", card.VCodec, card.ACodec), first(card.Color, cinemaDecoder)}
	if p.st.DebugMode {
		for i := len(badges) - 1; i >= 0; i-- {
			label := badges[i]
			if label == "" {
				continue
			}
			w := max(42, cinemaTextWidth(label, 12)+16) * u
			if end-w < x+80*u {
				continue
			}
			r := box(end-w, top.Y+(top.H-20*u)/2, w, 20*u)
			fill := rgb(0x303031)
			if p.st.HighContrast {
				fill = rgb(p.skin.panel)
			}
			p.FillRoundedRect(r, 10*u, fill)
			p.center(label, r, 12, 0xd3d3d3)
			end = r.X - 8*u
		}
	}
	p.heading(card.Title, box(x, top.Y, end-x, top.H), size, p.skin.ink)
}

// This estimate reserves space for adjacent runs. DirectWrite trims each run
// against its actual bounding rectangle.
func cinemaTextWidth(text string, size float32) float32 {
	var width float32
	for _, r := range text {
		switch {
		case strings.ContainsRune("ilIjtfr1 .:/'", r):
			width += 0.33
		case strings.ContainsRune("MW@mw%&", r) || r >= 0x2e80:
			width += 0.84
		default:
			width += 0.57
		}
	}
	return width * size
}

func (p painter) titleLines(title string, r ui.Rect, size float32) {
	p.twoLines(title, r, size, true)
}

func (p painter) twoLines(value string, r ui.Rect, size float32, heading bool) {
	draw, factor := p.text, float32(1.08)
	color := p.skin.muted
	if heading {
		draw, color = p.heading, p.skin.ink
		switch p.skin.display.name {
		case "Unbounded":
			factor = 1.30
		case "Archivo Black":
			factor = 1.12
		default:
			factor = 1
		}
	}
	words := strings.Fields(value)
	width := r.W / (p.u * factor)
	if cinemaTextWidth(value, size) <= width || len(words) < 2 {
		draw(value, r, size, color)
		return
	}
	breakAt := 1
	for breakAt+1 < len(words) && cinemaTextWidth(strings.Join(words[:breakAt+1], " "), size) < width {
		breakAt++
	}
	lineH := max(r.H/2, size*p.u/.74)
	advance := min(r.H/2, size*1.16*p.u)
	y := r.Y + (r.H-advance-lineH)/2
	draw(strings.Join(words[:breakAt], " "), box(r.X, y, r.W, lineH), size, color)
	draw(strings.Join(words[breakAt:], " "), box(r.X, y+advance, r.W, lineH), size, color)
}

func (p painter) readout(card ui.MediaCard, r ui.Rect, channelInk, url, telemetry uint32, info string) {
	u := p.u
	channel, link := card.Channel, sourceURL(card)
	const size = 13
	lineY := r.Y + 2*u
	if info == "" {
		lineY = r.Y + (r.H-19*u)/2
	}
	line := box(r.X, lineY, r.W, 19*u)
	if channel == "" || link == "" {
		p.center(first(channel, link), line, size, url)
	} else {
		channelW := min((cinemaTextWidth(channel, size)*1.13+8)*u, line.W*0.42)
		linkW := min((cinemaTextWidth(link, size)*1.13+8)*u, line.W-channelW-16*u)
		x := line.X + (line.W-channelW-linkW-16*u)/2
		p.write(channel, box(x, line.Y, channelW, line.H), size, channelInk, p.skin.body, 700, ui.AlignLeft, false)
		p.center("·", box(x+channelW, line.Y, 16*u, line.H), size, p.skin.muted)
		p.write(link, box(x+channelW+16*u, line.Y, linkW, line.H), size, url, p.skin.body, 600, ui.AlignLeft, false)
	}
	if info != "" {
		p.center(info, box(r.X, r.Y+21*u, r.W, 18*u), 12, telemetry)
	}
}

type cinemaFinish uint8

const (
	velvetFinish cinemaFinish = iota
	auroraFinish
	emberFinish
	cinemaDecoder = "d3d11va"
)

func (p painter) cinemaStage(l ui.LayoutResult, finish cinemaFinish) {
	p.stage(l)
	r, u := l.StageRect, p.u
	if r.W <= 0 || r.H <= 0 {
		return
	}
	showPoster := true
	if transition := p.st.Transition; transition != nil {
		_, showPoster = transition.Current(p.Now, p.st.ReducedMotion)
	}
	if showPoster && !p.st.HighContrast && cinemaBlackHole(active(p.st)) {
		p.cinemaCosmos(r, true)
	}
	rim, width := alpha(rgb(0xffe8be), .28), u
	switch finish {
	case auroraFinish:
		rim = alpha(rgb(0x5ff0cf), .45)
	case emberFinish:
		rim, width = rgb(0x8c4c36), 2*u
	}
	if !p.st.HighContrast {
		p.StrokeRect(inset(r, -width/2, -width/2), rim, width)
	}
}

func (p painter) cinemaControls(l ui.LayoutResult, finish cinemaFinish) {
	u, r := p.u, p.res.frame.dock
	for _, hit := range l.Hits {
		if inSettings(l, hit) {
			continue
		}
		// Up Next rows draw with their rail. The transport's "next" key is a
		// HitUpNext too, so it is matched by ID and drawn as a button.
		switch {
		case hit.Kind == ui.HitSeek || hit.Kind == ui.HitVolume:
			continue
		case hit.Kind == ui.HitUpNext && hit.ID != "next":
			continue
		case hit.Kind == ui.HitOmnibox:
			p.buttonFace(hit)
		default:
			p.cinemaButton(hit, finish)
		}
	}
	if l.SeekBar.W > 0 {
		seek := l.SeekBar
		p.cinemaRange(seek, fraction(p.st.Playback.PositionSec/p.st.Playback.DurationSec), finish, "seek")
		currentInk, durationInk := p.skin.ink, p.skin.accent
		if finish == emberFinish {
			currentInk, durationInk = durationInk, currentInk
		}
		p.write(timecode(p.st.Playback.PositionSec), box(seek.X-62*u, seek.Y, 53*u, seek.H), 12, currentInk, p.skin.body, 700, ui.AlignLeft, false)
		p.write(timecode(p.st.Playback.DurationSec), box(right(seek)+9*u, seek.Y, 53*u, seek.H), 12, durationInk, p.skin.body, 700, ui.AlignRight, false)
	}
	volume := l.VolumeBar
	value := fraction(float64(p.st.Playback.VolumePct) / 100)
	if p.st.Playback.Muted {
		value = 0
	}
	p.cinemaRange(volume, value, finish, "volume")
	p.speaker(ui.Point{X: volume.X - 18*u, Y: volume.Y + volume.H/2}, p.st.Playback.Muted)

	p.keys(box(r.X+16*u, r.Y-30*u, r.W-32*u, 26*u))
}

func (p painter) speaker(at ui.Point, muted bool) {
	u, c := p.u, rgb(p.skin.ink)
	p.FillRect(box(at.X-4*u, at.Y-2*u, 3*u, 4*u), c)
	p.DrawLine(ui.Point{X: at.X - u, Y: at.Y - 2*u}, ui.Point{X: at.X + 2*u, Y: at.Y - 4*u}, c, u)
	p.DrawLine(ui.Point{X: at.X + 2*u, Y: at.Y - 4*u}, ui.Point{X: at.X + 2*u, Y: at.Y + 4*u}, c, 1.5*u)
	p.DrawLine(ui.Point{X: at.X + 2*u, Y: at.Y + 4*u}, ui.Point{X: at.X - u, Y: at.Y + 2*u}, c, u)
	for _, n := range []float32{3, 6} {
		x := at.X + n*u
		if muted {
			p.DrawLine(ui.Point{X: x, Y: at.Y - 2*u}, ui.Point{X: x + 3*u, Y: at.Y + 2*u}, c, u)
			continue
		}
		p.DrawLine(ui.Point{X: x, Y: at.Y - n*.65*u}, ui.Point{X: x + 1.5*u, Y: at.Y}, c, u)
		p.DrawLine(ui.Point{X: x + 1.5*u, Y: at.Y}, ui.Point{X: x, Y: at.Y + n*.65*u}, c, u)
	}
}

func (p painter) cinemaButton(hit ui.HitRegion, finish cinemaFinish) {
	u, r := p.u, hit.Rect
	label, ink := skipFace(hit), p.skin.ink
	radius, fill, rim := r.H/2, uint32(0x2b183d), uint32(0xffecc4)
	var stops []ui.GradientStop
	switch finish {
	case velvetFinish:
		stops = glassSheen(.16, .22)
		if hit.Kind == ui.HitPause {
			fill, rim, ink = 0xd9b66c, 0xf7e4b8, 0x140b1d
			stops = []ui.GradientStop{
				{Position: 0, Color: rgb(0xf2da9d)}, {Position: .50, Color: rgb(0xd9b66c)},
				{Position: .51, Color: rgb(0xb58d3e)}, {Position: 1, Color: rgb(0xcaa355)},
			}
			p.halo(r, 0xd9b66c, .28)
		} else if hit.ID == "stop" || hit.Kind == ui.HitWinClose {
			fill, rim, ink = 0x6b1635, 0xffa8be, 0xffedf1
		} else if hit.Kind == ui.HitSettings && p.st.SettingsOpen {
			rim = p.skin.accent
		}
	case auroraFinish:
		fill, rim = 0x132234, 0xbee8f0
		if hit.Kind == ui.HitPause {
			fill, rim, ink = 0x5ff0cf, 0xb8f2e6, 0x071018
		} else if hit.ID == "stop" || hit.Kind == ui.HitWinClose {
			fill, rim, ink = 0x381922, 0xf08ca0, 0xffdbe2
		} else if hit.Kind == ui.HitSettings && p.st.SettingsOpen {
			rim = p.skin.accent
		}
	case emberFinish:
		radius, fill, rim = 3*u, 0x241713, 0x8c4c36
		top, bevel := uint32(0x3c2821), uint32(0x120b09)
		if hit.Kind == ui.HitPause {
			top, fill, rim, ink, bevel = 0xffc184, 0xf09038, 0xffd9b3, 0x150e0c, 0x75390d
		} else if hit.ID == "stop" || hit.Kind == ui.HitWinClose {
			rim, ink, bevel = 0xe07058, 0xffd7cf, 0xe07058
		} else if hit.Kind == ui.HitSettings && p.st.SettingsOpen {
			rim = p.skin.accent
		}
		stops = []ui.GradientStop{
			{Position: 0, Color: rgb(top)}, {Position: .91, Color: rgb(fill)},
			{Position: .92, Color: rgb(bevel)}, {Position: 1, Color: rgb(bevel)},
		}
	}
	if p.st.HighContrast {
		fill, rim, ink, stops = p.skin.panel, p.skin.rim, p.skin.ink, nil
	}
	p.FillRoundedRect(r, radius, rgb(fill))
	p.roundedRamp(r, radius, stops)
	opacity := float32(.32)
	if hit.Kind == ui.HitPause || finish == emberFinish || p.st.HighContrast {
		opacity = 1
	}
	if hit.ID != "" && (hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit) {
		rim, opacity = p.skin.accent, 1
	}
	p.StrokeRoundedRect(r, radius, alpha(rgb(rim), opacity), u)
	if hit.ID == "" {
		ink = p.skin.muted
	}
	if hit.Kind == ui.HitWinMin || hit.Kind == ui.HitWinMax || hit.Kind == ui.HitWinClose {
		p.drawWindowGlyph(r, hit.Kind, ink)
		return
	}
	switch hit.ID {
	case "pause":
		if p.st.Playback.Playing {
			label = "Ⅱ  " + label
		} else {
			label = "▶  " + label
		}
	case "stop":
		label = "▪  " + label
	case "watch-back":
		label = "←  " + label
	}
	p.center(label, inset(r, 3*u, 0), 13, ink)
}

func glassSheen(top, shade float32) []ui.GradientStop {
	return []ui.GradientStop{
		{Position: 0, Color: alpha(rgb(0xffffff), top)},
		{Position: .49, Color: alpha(rgb(0xffffff), .03)},
		{Position: .50, Color: alpha(rgb(0x080410), shade)},
		{Position: 1, Color: alpha(rgb(0x080410), shade)},
	}
}

// Draw the ramp in horizontal strips with rounded edges. DrawCtx gradients
// only fill rectangles, so the strips keep the ramp inside the pill.
func (p painter) roundedRamp(r ui.Rect, radius float32, stops []ui.GradientStop) {
	if len(stops) < 2 || r.W <= 0 || r.H <= 0 {
		return
	}
	j := 1
	for y := float32(math.Ceil(float64(r.Y))); y+1 <= bottom(r); y++ {
		mid := y - r.Y + .5
		edge := max(0, radius-min(mid, r.H-mid))
		dx := radius - float32(math.Sqrt(float64(max(0, radius*radius-edge*edge))))
		pos := mid / r.H
		for j < len(stops)-1 && pos > stops[j].Position {
			j++
		}
		from, to := stops[j-1], stops[j]
		k := max(0, min(1, (pos-from.Position)/(to.Position-from.Position)))
		c, d := from.Color, to.Color
		p.FillRect(box(r.X+dx, y, r.W-2*dx, 1), ui.Color{
			R: c.R + (d.R-c.R)*k, G: c.G + (d.G-c.G)*k, B: c.B + (d.B-c.B)*k, A: c.A + (d.A-c.A)*k,
		})
	}
}

func (p painter) halo(r ui.Rect, color uint32, opacity float32) {
	if p.st.HighContrast {
		return
	}
	outer := inset(r, -9*p.u, -8*p.u)
	p.FillRadialGradient(outer, ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, ui.Point{X: outer.W / 2, Y: outer.H / 2},
		[]ui.GradientStop{{Position: 0, Color: alpha(rgb(color), opacity)}, {Position: 1, Color: alpha(rgb(color), 0)}})
}

func (p painter) cinemaRange(r ui.Rect, value float32, finish cinemaFinish, id string) {
	u, y := p.u, r.Y+r.H/2
	height, radius := 6*u, 3*u
	trough, rim, fill := uint32(0x483d4d), uint32(0x85735f), []uint32{0xa81a56, 0xd9b66c}
	switch finish {
	case auroraFinish:
		trough, rim, fill = 0x0b1826, 0x28665f, []uint32{0x2ee6b8, 0x5ff0cf, 0x9b84ff}
	case emberFinish:
		height, radius = 8*u, 2*u
		trough, rim, fill = 0x0a0605, 0x593529, []uint32{0xb85d33, 0xf29b4b}
	}
	if p.st.HighContrast {
		trough, rim = p.skin.panel, p.skin.rim
	}
	track := box(r.X, y-height/2, r.W, height)
	p.FillRoundedRect(track, radius, rgb(trough))
	progress := box(track.X, track.Y+u, track.W*value, track.H-2*u)
	if p.st.HighContrast {
		p.FillRect(progress, rgb(p.skin.accent))
	} else {
		p.gradient(progress, true, fill...)
	}
	p.StrokeRoundedRect(track, radius, rgb(rim), u)
	x := r.X + r.W*value
	knob := box(x-7*u, y-7*u, 14*u, 14*u)
	switch {
	case p.st.HighContrast:
		p.FillRoundedRect(knob, 7*u, rgb(p.skin.accent))
	case finish == emberFinish:
		knob = box(x-6*u, y-11*u, 12*u, 22*u)
		p.gradient(knob, true, 0x8c6a58, 0xf6ece4, 0xf6ece4, 0x8c6a58)
		p.StrokeRoundedRect(knob, 2*u, rgb(0x120b09), u)
	case finish == auroraFinish:
		p.halo(knob, 0x5ff0cf, .85)
		p.FillRoundedRect(knob, 7*u, rgb(0xeef9f6))
		p.StrokeRoundedRect(knob, 7*u, rgb(0x061018), 1.5*u)
	default:
		p.halo(knob, 0xd9b66c, .68)
		p.FillRoundedRect(knob, 7*u, rgb(0xd9b66c))
		p.FillRoundedRect(box(x-4*u, y-5*u, 6*u, 6*u), 3*u, rgb(0xffedc0))
		p.StrokeRoundedRect(knob, 7*u, rgb(0xfff3d6), 2*u)
	}
	if p.st.FocusedHit == id {
		p.StrokeRect(r, rgb(p.skin.accent), u)
	}
}

func (p painter) preview(card ui.MediaCard, r ui.Rect, index int, duration bool) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	p.FillRect(r, rgb(p.skin.panel))
	if !p.st.HighContrast {
		if bmp := p.Thumbnail(card.ThumbKey()); bmp != nil {
			p.FillRect(r, rgb(0x000000))
			p.DrawBitmap(bmp, r, 1)
		} else {
			p.cinemaArtwork(r, card)
		}
	}
	u := p.u
	if index > 0 {
		chip := box(r.X+6*u, r.Y+6*u, 27*u, 19*u)
		p.FillRect(chip, alpha(rgb(0x08070e), .88))
		p.StrokeRect(chip, alpha(rgb(0xffffff), .16), u)
		p.center(fmt.Sprintf("%02d", index), chip, 12, p.skin.accent)
	}
	if duration && card.Duration > 0 {
		chip := box(right(r)-50*u, bottom(r)-26*u, 44*u, 20*u)
		p.FillRect(chip, alpha(rgb(0x08070e), .86))
		p.StrokeRect(chip, alpha(rgb(0xffffff), .16), u)
		p.center(timecode(float64(card.Duration)), chip, 12, p.skin.ink)
	}
}

func cinemaBlackHole(card ui.MediaCard) bool {
	return strings.Contains(strings.ToLower(card.ID+" "+sourceURL(card)), "f5p2k7q9mlx") ||
		strings.Contains(strings.ToLower(card.Title), "black holes warp time")
}

func (p painter) cinemaArtwork(r ui.Rect, card ui.MediaCard) {
	if cinemaBlackHole(card) {
		p.cinemaCosmos(r, false)
		return
	}
	key := strings.ToLower(card.ID + " " + sourceURL(card) + " " + card.Title)
	f := artworkFrame{p, r}
	switch {
	case strings.Contains(key, "aqz-ke-bpkq") || strings.Contains(key, "big buck bunny"):
		p.gradient(r, false, 0x274768, 0x7faec2, 0x2a4f38)
		f.oval(490, 86, 34, 34, 0xf7e3a8)
		f.oval(190, 410, 390, 191, 0x2e5c3e)
		f.oval(480, 510, 520, 237, 0x1e422b)
		f.oval(208, 158, 12, 36, 0xe9e4da)
		f.oval(242, 158, 12, 36, 0xe9e4da)
		f.oval(225, 222, 46, 52, 0xe9e4da)
	case strings.Contains(key, "uika-ym2608") || strings.Contains(key, "korobeiniki"):
		p.FillRect(r, rgb(0x140d29))
		f.oval(320, 175, 95, 95, 0xd77d67)
		f.fill(0, 196, 640, 164, 0x0d081c)
		for _, y := range []float32{220, 252, 296} {
			f.line(0, y, 640, y, 1.2, 0x0095a9)
		}
		for _, x := range []float32{40, 210, 430, 600} {
			f.line(320, 196, x, 360, 1.2, 0x0095a9)
		}
		f.fill(195, 158, 250, 10, 0x140d29)
		f.fill(210, 178, 220, 8, 0x140d29)
	case strings.Contains(key, "optics-30fps") || strings.Contains(key, "phase-contrast microscopy"):
		p.FillRect(r, rgb(0x0b151e))
		f.oval(240, 180, 68, 68, 0x172a34)
		f.ring(240, 180, 105, 105, 2, alpha(rgb(0x6ecbd0), .75))
		f.ring(240, 180, 68, 68, 1.5, rgb(0x6ecbd0))
		f.line(70, 155, 240, 155, 2, 0xe0b758)
		f.line(70, 205, 240, 205, 2, 0xe0b758)
		f.line(240, 155, 520, 205, 2, 0xe0b758)
		f.line(240, 205, 520, 155, 2, 0xe0b758)
		f.fill(405, 105, 12, 150, 0x4d6285)
	case strings.Contains(key, "odakyu-night") || strings.Contains(key, "midnight cab ride"):
		p.FillRect(r, rgb(0x090c14))
		f.fill(0, 210, 640, 150, 0x111726)
		f.line(320, 210, 320, 360, 50, 0x1a2238)
		for y := float32(math.Ceil(float64(f.point(0, 210).Y))); y < bottom(r); y++ {
			scale := (y - f.point(0, 210).Y) / (r.H * 150 / 360)
			w := (50 + 370*scale) * r.W / 640
			p.FillRect(box(r.X+(r.W-w)/2, y, w, min(1, bottom(r)-y)), rgb(0x1a2238))
		}
		f.line(298, 210, 175, 360, 4, 0xc6a15b)
		f.line(342, 210, 465, 360, 4, 0xc6a15b)
		f.oval(205, 135, 8, 8, 0xe08d3c)
		f.oval(465, 128, 6, 6, 0x6ecbd0)
		f.oval(320, 192, 4, 4, 0xd8b878)
	case strings.Contains(key, "lagrange-l2") || strings.Contains(key, "lagrange point station"):
		p.FillRect(r, rgb(0x0c1018))
		f.ring(320, 180, 235, 118, 1.5, rgb(0x455670))
		f.oval(320, 180, 32, 32, 0xe0b758)
		f.oval(485, 112, 14, 14, 0x6b8cff)
		f.oval(555, 180, 6, 6, 0x9cf5d3)
	default:
		p.gradient(r, false, p.skin.background, p.skin.panel)
		p.center("▶", r, 19, p.skin.accent)
	}
}

type artworkFrame struct {
	p painter
	r ui.Rect
}

func (f artworkFrame) point(x, y float32) ui.Point {
	return ui.Point{X: f.r.X + f.r.W*x/640, Y: f.r.Y + f.r.H*y/360}
}

func (f artworkFrame) fill(x, y, w, h float32, color uint32) {
	at := f.point(x, y)
	f.p.FillRect(box(at.X, at.Y, f.r.W*w/640, f.r.H*h/360), rgb(color))
}

func (f artworkFrame) oval(x, y, rx, ry float32, color uint32) {
	if rx == ry {
		at := f.point(x-rx, y-ry)
		radius := f.r.W * rx / 640
		f.p.FillRoundedRect(box(at.X, at.Y, 2*radius, 2*radius), radius, rgb(color))
		return
	}
	center := f.point(x, y)
	radii := ui.Point{X: f.r.W * rx / 640, Y: f.r.H * ry / 360}
	bounds := box(center.X-radii.X, center.Y-radii.Y, 2*radii.X, 2*radii.Y)
	f.p.PushClip(f.r)
	f.p.FillRadialGradient(bounds, center, radii, []ui.GradientStop{
		{Position: 0, Color: rgb(color)},
		{Position: 1 - min(.07, 1/min(radii.X, radii.Y)), Color: rgb(color)},
		{Position: 1, Color: alpha(rgb(color), 0)},
	})
	f.p.PopClip()
}

func (f artworkFrame) line(x1, y1, x2, y2, width float32, color uint32) {
	f.p.DrawLine(f.point(x1, y1), f.point(x2, y2), rgb(color), width*f.r.W/640)
}

func (f artworkFrame) ring(x, y, rx, ry, width float32, color ui.Color) {
	previous := f.point(x+rx, y)
	for i := 1; i <= 96; i++ {
		angle := 2 * math.Pi * float64(i) / 96
		at := f.point(x+rx*float32(math.Cos(angle)), y+ry*float32(math.Sin(angle)))
		f.p.DrawLine(previous, at, color, width*f.r.W/640)
		previous = at
	}
}

func (p painter) cinemaCosmos(r ui.Rect, stage bool) {
	f := artworkFrame{p, r}
	stops := []ui.GradientStop{
		{Position: 0, Color: rgb(0x050508)}, {Position: .28, Color: rgb(0x0a0812)},
		{Position: .36, Color: rgb(0xe0b374)}, {Position: .52, Color: rgb(0xa8542a)},
		{Position: 1, Color: rgb(0x08070f)},
	}
	center, radius := f.point(320, 187.2), float32(.48)
	if stage {
		center, radius = f.point(320, 180), .45
		stops = []ui.GradientStop{
			{Position: 0, Color: rgb(0x020204)}, {Position: .27, Color: rgb(0x050408)},
			{Position: .32, Color: rgb(0xf0cf95)}, {Position: .44, Color: rgb(0xc9642a)},
			{Position: .68, Color: rgb(0x341519)}, {Position: 1, Color: rgb(0x05060b)},
		}
	}
	p.FillRadialGradient(r, center, ui.Point{X: r.W * radius, Y: r.H * radius}, stops)
	if stage {
		f.ring(320, 182, 215, 31, 2.5, alpha(rgb(0xffe1a3), .82))
		f.ring(320, 182, 165, 20, 1.25, alpha(rgb(0xf09143), .72))
		f.oval(320, 180, 59, 59, 0x020204)
		circle := f.point(261, 121)
		diameter := r.W * 118 / 640
		p.StrokeRoundedRect(box(circle.X, circle.Y, diameter, diameter), diameter/2, rgb(0xffd995), 1.1*r.W/640)
		f.orbit(90, 550, 255, -40)
		f.orbit(120, 520, 102.5, 40)
		f.fill(0, 0, 640, 22, 0x020304)
		f.fill(0, 338, 640, 22, 0x020304)
		for _, star := range [][3]float32{{71, 48, .75}, {117.5, 84, .55}, {545, 59, .9}, {571, 271, .7}, {96, 290, .7}, {474, 305, .6}, {189, 38, .6}, {442, 42, .75}} {
			f.oval(star[0], star[1], star[2], star[2], 0xb2aca4)
		}
		return
	} else {
		f.ring(320, 184, 220, 34, 4, alpha(rgb(0xffd88a), .75))
		f.ring(320, 184, 170, 22, 2, alpha(rgb(0xff9f4d), .60))
		f.oval(320, 180, 64, 64, 0x030306)
		f.ring(320, 180, 64, 64, 1.5, rgb(0xf5cb82))
	}
	for _, star := range [][3]float32{{90, 54, 1.4}, {145, 90, 1}, {515, 70, 1.6}, {560, 285, 1.2}, {72, 296, 1.5}} {
		f.oval(star[0], star[1], star[2], star[2], 0xb2aca4)
	}
}

func (f artworkFrame) orbit(left, right, y, bend float32) {
	const steps = 88
	at := func(progress float32) ui.Point {
		return f.point(left+(right-left)*progress, y+2*bend*progress*(1-progress))
	}
	for i := 0; i < steps; i++ {
		t := float32(i) / steps
		f.p.DrawLine(at(t), at(t+.4/steps), alpha(rgb(0xa497d6), .32), f.r.W/1280)
	}
}
