package themes

import (
	"fmt"
	"strings"

	"github.com/mariyaholic/kirameki/internal/ui"
)

type ember struct {
	resources
}

func (*ember) ID() string            { return "ember-hifi" }
func (*ember) Label() string         { return "Ember" }
func (*ember) CycleSeconds() float32 { return 14 }

func (t *ember) Init(dev *ui.Device) error {
	return t.init(dev, emberArchivoBlack, emberInstrumentSans)
}

func (t *ember) Destroy() { t.destroy() }

var emberSkin = skin{
	background: 0x150e0c,
	panel:      0x1f1411,
	ink:        0xfbf3eb,
	muted:      0xdfcbbd,
	accent:     0xffad60,
	rim:        0x8c4c36,
	body:       family{name: "Instrument Sans", fallback: "Segoe UI"},
	display:    family{name: "Archivo Black", fallback: "Arial Black"},
	radius:     4,
	button:     copper,
}

const emberShader = ambientShader + `
float4 main(float4 pos : SV_Position) : SV_Target {
    float2 uv = pos.xy / max(data.xy, float2(1, 1));
    float2 light = drift(data.z);
    float pivot = lerp(.16, .86, 1 - abs(1 - 2 * data.z));
    float sweep = saturate(.843 * uv.x + .157 * uv.y);
    float3 col = lerp(float3(21,14,12), float3(90,34,20), saturate(sweep / pivot));
    col = lerp(col, float3(28,16,13), saturate((sweep - pivot) / (1 - pivot)));
    col = lerp(col, float3(242,155,75), .34 * radial(uv, float2(light.x+.02,.28), float2(.358,.333)));
    col = lerp(col, float3(255,255,255), .036 * step(2, fmod(floor(pos.y), 3)));
    return float4(saturate((col + 1.6 * grain(pos.xy)) / 255.0), 1);
}
`

func (t *ember) Layout(st *ui.State, w, h, dpi float32) ui.LayoutResult {
	if l, ok := fullscreenLayout(st, w, h); ok {
		return l
	}
	s := cinemaScene(w, h, dpi)
	t.frame = s
	if st == nil || w <= 0 || h <= 0 {
		return s.LayoutResult
	}
	u := s.u
	if st.View == ui.ViewWatch {
		pad := 22 * u
		s.top = box(pad, 14*u, w-2*pad, 42*u)
		s.CaptionRect = box(0, 0, w, bottom(s.top))
		s.cinemaHeader("Back", 76, 0, 32)
		end := s.windowButtons(box(s.top.X, s.top.Y, s.top.W, 32*u), 24*u, 24*u, 4*u) - 8*u
		s.add("settings", ui.HitSettings, "Settings", box(end-68*u, s.top.Y+4*u, 68*u, 24*u), -1)
		s.headerEnd = end - 76*u
		dockH := 102 * u
		s.dock = box(pad, h-dockH-14*u, s.top.W, dockH)
		availW := s.top.W
		if st.SettingsOpen {
			availW = max(0, s.top.W-262*u-14*u)
		}
		stageTop := bottom(s.top) + 10*u
		s.StageRect = ui.FitStage16x9(box(pad, stageTop, availW, max(0, s.dock.Y-10*u-stageTop)))
		s.cinemaTransport(st, emberFinish)
		s.settingsDrawer(st, right(s.top), bottom(s.top)+10*u, 262*u, s.dock.Y-bottom(s.top)-20*u)
		t.frame = s
		return s.LayoutResult
	}

	s.CaptionRect = box(0, 0, w, 54*u)
	s.feature = box(0, 0, max(280*u, min(420*u, w*.32)), h)
	x := 18 * u
	leftW := s.feature.W - 2*x
	s.top = box(x, 60*u, leftW, 98*u)
	s.query("search", "Search YouTube or paste URL...", box(x+13*u, s.top.Y+10*u, leftW-26*u, 38*u))
	s.add("search-submit", ui.HitSearchSubmit, "Search", box(x+13*u, s.top.Y+56*u, leftW-26*u, 32*u), -1)

	idx, item := selected(st)
	s.play("hero-preview", item.Title, emberPreview(s), idx)
	kind, label := accountHit(st)
	s.nav(box(x, h-58*u, leftW, 24*u), cinemaNav...)
	s.add("account", kind, label, box(x, h-30*u, 86*u, 24*u), -1)
	s.refresh(st, box(x+92*u, h-30*u, 78*u, 24*u))

	listX := right(s.feature) + 22*u
	listW := w - listX - 22*u
	end := s.windowButtons(box(listX, 14*u, listW, 32*u), 24*u, 24*u, 4*u) - 8*u
	s.add("settings", ui.HitSettings, "Settings", box(end-68*u, 18*u, 68*u, 24*u), -1)
	s.headerEnd = end - 76*u
	// The shortcut strip takes its own row under the header, so it never
	// covers the window buttons or the list.
	top := 62 * u
	if st.KeysOpen {
		s.keysStrip = box(listX, 58*u, listW, 28*u)
		top = bottom(s.keysStrip) + 8*u
	}
	listTop := top + 2*u
	if st.Playback.Active != nil {
		nowBar := box(listX, top, listW, 38*u)
		s.returnWatchBar(st, nowBar)
		listTop = bottom(nowBar) + 10*u
	}
	s.listing = box(listX, listTop, listW, h-listTop-16*u)
	rowH := 91 * u
	indices := make([]int, len(st.Items))
	for i := range indices {
		indices[i] = i
	}
	// The shared row helper uses a three-pixel gap. Reserve the extra gap
	// inside each row so the final visible card still fits at max scroll.
	start := s.rowStart(st, s.listing, len(indices), rowH)
	s.rows(st, s.listing, indices[start:], 0, rowH)
	for i := range s.Hits {
		if strings.HasPrefix(s.Hits[i].ID, "row-") {
			s.Hits[i].Rect.H -= 7 * u
		}
	}
	s.settingsDrawer(st, w-22*u, 54*u, 260*u, h-68*u)
	t.frame = s
	return s.LayoutResult
}

func emberPreview(s scene) ui.Rect {
	u := s.u
	x, y := 18*u, bottom(s.top)+40*u
	return previewRect(box(x, y, s.feature.W-2*x, min((s.feature.W-2*x)*9/16, max(110*u, s.full.H-y-166*u))))
}

func (t *ember) Draw(ctx *ui.DrawCtx, st *ui.State, l ui.LayoutResult, phase float32) {
	if st == nil || drawFullscreen(ctx, st) {
		return
	}
	p := makePainter(ctx, st, &t.resources, emberSkin)
	u, s := p.u, t.frame
	p.backdrop(emberShader, cinemaPhase(st, phase))
	if st.View == ui.ViewWatch {
		p.cinemaStage(l, emberFinish)
		p.FillRect(s.top, rgb(p.skin.background))
		p.DrawLine(ui.Point{X: s.top.X, Y: bottom(s.top) - u}, ui.Point{X: right(s.top), Y: bottom(s.top) - u}, rgb(p.skin.rim), 2*u)
		p.emberChassis(s.dock)
		card := active(st)
		p.cinemaHeader(l, card, 18)
		p.cinemaControls(l, emberFinish)
		well := inset(s.footer, 7*u, -6*u)
		p.panel(well, 0x0c0706, 2)
		var info string
		if st.DebugMode {
			info = dot(card.Bitrate, first(card.Color, cinemaDecoder), cinemaCacheLabel(card), cinemaSyncLabel(card))
		}
		p.readout(card, s.footer, p.skin.accent, p.skin.ink, p.skin.muted, info)
		p.settingsDrawer(l)
		return
	}

	if !st.HighContrast {
		p.gradient(s.feature, false, 0x241612, 0x1b100d, 0x140c0a)
		for y := s.feature.Y + 3*u; y < bottom(s.feature)-2*u; y += 3 * u {
			p.FillRect(box(s.feature.X, y, s.feature.W-3*u, u), alpha(rgb(0xffffff), .02))
		}
		p.FillRect(box(right(s.feature)-5*u, 0, 2*u, s.feature.H), rgb(0x0c0706))
	} else {
		p.FillRect(s.feature, rgb(p.skin.panel))
	}
	p.FillRect(box(right(s.feature)-3*u, 0, 3*u, s.feature.H), rgb(p.skin.accent))
	x := 18 * u
	w := s.feature.W - 2*x
	p.heading("KIRAMEKI", box(x, 14*u, w, 36*u), 23, p.skin.accent)
	if st.DebugMode {
		p.text(dot("mpv", cinemaDecoder, "avc1 ≤ 1080p"), box(x, 44*u, w, 16*u), 12, p.skin.muted)
	}
	p.emberChassis(s.top)
	_, item := selected(st)
	previewEyebrow := first(item.Channel, item.Platform)
	if st.DebugMode {
		previewEyebrow = dot(streamSpec(item), item.Bitrate)
	}
	p.write(previewEyebrow, box(x, bottom(s.top)+14*u, w, 24*u), 14, p.skin.accent, p.skin.body, 700, ui.AlignLeft, false)
	art := emberPreview(s)
	p.preview(item, art, 0, true)
	p.StrokeRect(art, rgb(p.skin.rim), u)
	p.titleLines(item.Title, box(x, bottom(art)+7*u, w, 50*u), 18)
	p.write(dot(item.Channel, cardFacts(item), sourceURL(item)), box(x, bottom(art)+58*u, w, 22*u), 14, p.skin.accent, p.skin.body, 600, ui.AlignLeft, false)
	if st.DebugMode {
		p.text(dot(joinFields(" + ", item.VCodec, item.ACodec), cinemaCacheLabel(item)), box(x, bottom(art)+82*u, w, 23*u), 14, p.skin.muted)
	}

	r := s.listing
	availW := max(0, s.headerEnd-r.X-8*u)
	listTitle := sectionTitle(st.Section)
	listCount := fmt.Sprintf("%d videos", len(st.Items))
	p.heading(listTitle, box(r.X, 14*u, availW*.56, 36*u), 20, p.skin.ink)
	p.write(listCount,
		box(r.X+availW*.54, 15*u, availW*.46, 31*u), 14, p.skin.accent, p.skin.body, 700, ui.AlignRight, false)
	p.rule(r.X, 54*u, r.W, p.skin.rim)
	p.rule(x, s.full.H-64*u, w, p.skin.rim)
	for _, hit := range l.Hits {
		if inSettings(l, hit) || inReturnBar(s.nowPlaying, hit) {
			continue
		}
		switch {
		case strings.HasPrefix(hit.ID, "row-"):
			p.emberRow(hit)
		case hit.ID == "hero-preview":
			p.previewFocus(hit)
		case hit.ID == "search-submit":
			p.solidButton(hit, p.skin.accent, p.skin.background, 4)
			p.drawVectorIcon("search", box(hit.Rect.X+10*u, hit.Rect.Y+7*u, 18*u, 18*u), p.skin.background, p.skin.background, false)
		case hit.ID == "search":
			p.panel(hit.Rect, 0x0c0706, 2)
			p.rule(hit.Rect.X+2*u, hit.Rect.Y+u, hit.Rect.W-4*u, 0x050302)
			qtext, activeQ := queryFieldText(st, hit.Label)
			ink := p.skin.muted
			if activeQ || (st.Query != nil && st.Query.Text() != "") {
				ink = p.skin.ink
			}
			p.text(qtext, inset(hit.Rect, 10*u, 0), 15, ink)
			if activeQ {
				p.StrokeRect(hit.Rect, rgb(p.skin.accent), 2*u)
			} else {
				p.previewFocus(hit)
			}
		default:
			p.editorialButton(hit)
		}
	}
	p.drawReturnWatchBar(l)
	p.keys(s.keysStrip)
	p.settingsDrawer(l)
}

func (p painter) emberChassis(r ui.Rect) {
	u := p.u
	if p.st.HighContrast {
		p.panel(r, p.skin.panel, 4)
		return
	}
	p.FillRoundedRect(r, 4*u, rgb(0x19100e))
	p.gradient(inset(r, 2*u, 2*u), false, 0x281915, 0x19100e)
	for y := r.Y + 3*u; y < bottom(r)-2*u; y += 3 * u {
		p.FillRect(box(r.X+3*u, y, r.W-6*u, u), alpha(rgb(0xffffff), .025))
	}
	p.StrokeRoundedRect(r, 4*u, rgb(0x8c4c36), 2*u)
	p.DrawLine(ui.Point{X: r.X + 4*u, Y: r.Y + 2*u}, ui.Point{X: right(r) - 4*u, Y: r.Y + 2*u}, alpha(rgb(0xffad60), .25), u)
}

func (p painter) emberRow(hit ui.HitRegion) {
	u, r := p.u, hit.Rect
	card := p.st.Items[hit.ItemIdx]
	if !p.st.HighContrast {
		p.gradient(r, false, 0x261814, 0x1e1310, 0x160e0b)
		p.StrokeRoundedRect(r, 2*u, rgb(p.skin.rim), u)
		p.rule(r.X+2*u, r.Y+u, r.W-4*u, 0xffad60)
		p.rule(r.X+2*u, bottom(r)-2*u, r.W-4*u, 0x0c0706)
	} else {
		p.panel(r, p.skin.panel, 0)
	}
	artW := min(110*u, r.W*.18)
	art := previewRect(box(r.X+14*u, r.Y+8*u, artW, r.H-16*u))
	p.preview(card, art, hit.ItemIdx+1, false)
	x := right(art) + 14*u
	durW := 64 * u
	end := right(r) - durW - 14*u
	if p.st.DebugMode {
		specW := min(180*u, r.W*.25)
		end = right(r) - durW - specW - 14*u
		p.DrawLine(ui.Point{X: end - 6*u, Y: r.Y + 12*u}, ui.Point{X: end - 6*u, Y: bottom(r) - 12*u}, alpha(rgb(p.skin.rim), .55), u)
		p.write(dot(first(card.Spec, streamSpec(card)), card.Bitrate), box(end, r.Y, specW, r.H), 14, p.skin.muted, p.skin.body, 700, ui.AlignLeft, false)
	}
	p.DrawLine(ui.Point{X: right(r) - durW - 4*u, Y: r.Y + 12*u}, ui.Point{X: right(r) - durW - 4*u, Y: bottom(r) - 12*u}, alpha(rgb(p.skin.rim), .55), u)
	mid := r.Y + r.H/2
	p.write(card.Title, box(x, mid-21*u, end-x-10*u, 22*u), 15, p.skin.ink, p.skin.body, 700, ui.AlignLeft, false)
	p.write(dot(card.Channel, cardFacts(card), sourceURL(card)), box(x, mid+2*u, end-x-10*u, 21*u), 14, p.skin.accent, p.skin.body, 600, ui.AlignLeft, false)
	p.write(timecode(float64(card.Duration)), box(right(r)-durW, r.Y, durW-14*u, r.H), 15, p.skin.ink, p.skin.body, 700, ui.AlignRight, false)
	p.previewFocus(hit)
}
