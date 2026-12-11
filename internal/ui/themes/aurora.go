package themes

import (
	"strconv"
	"strings"

	"github.com/mariyaholic/kirameki/internal/ui"
)

type aurora struct {
	resources
}

func (*aurora) ID() string            { return "ava-aurora" }
func (*aurora) Label() string         { return "Aurora" }
func (*aurora) CycleSeconds() float32 { return 12 }

func (t *aurora) Init(dev *ui.Device) error {
	return t.init(dev, auroraUnbounded, auroraChakra500, auroraChakra600)
}

func (t *aurora) Destroy() { t.destroy() }

var auroraSkin = skin{
	background: 0x060e18,
	panel:      0x0b1420,
	ink:        0xeef4f8,
	muted:      0xb4cad8,
	accent:     0x5ff0cf,
	rim:        0x245759,
	body:       family{name: "Chakra Petch", fallback: "Segoe UI"},
	display:    family{name: "Unbounded", fallback: "Segoe UI"},
	radius:     12,
	button:     glass,
}

const auroraShader = ambientShader + `
float4 main(float4 pos : SV_Position) : SV_Target {
    float2 uv = pos.xy / max(data.xy, float2(1, 1));
    float2 light = drift(data.z);
    float sweep = saturate(.45 * uv.x + .72 * uv.y);
    float3 col = lerp(float3(6,14,24), float3(11,36,54), saturate(sweep / .52));
    col = lerp(col, float3(7,18,34), saturate((sweep - .52) / .48));
    col = lerp(col, float3(56,201,232), .42 * radial(uv, float2(1-light.x,.82), float2(.371,.371)));
    col = lerp(col, float3(46,230,184), .50 * radial(uv, light, float2(.436,.356)));
    col = lerp(col, float3(95,240,207), .24 * radial(uv, float2(.5,light.y), float2(.312,.273)));
    col = lerp(col, float3(116,94,235), .44 * radial(uv, float2(1-light.x,light.y), float2(.435,.394)));
    col = lerp(col, float3(168,255,236), .06 * saturate(1 - uv.y / .45));
    col = lerp(col, float3(6,14,24), .34 * saturate((uv.y - .45) / .55));
    return float4(saturate((col + 1.5 * grain(pos.xy)) / 255.0), 1);
}
`

func (t *aurora) Layout(st *ui.State, w, h, dpi float32) ui.LayoutResult {
	if l, ok := fullscreenLayout(st, w, h); ok {
		return l
	}
	s := cinemaScene(w, h, dpi)
	t.frame = s
	if st == nil || w <= 0 || h <= 0 {
		return s.LayoutResult
	}
	u := s.u
	pad := 22 * u
	s.top = box(pad, 14*u, w-2*pad, 50*u)
	s.CaptionRect = box(0, 0, w, bottom(s.top))

	if st.View == ui.ViewWatch {
		s.cinemaHeader("Back", 76, 14, 50)
		end := s.windowButtons(box(s.top.X, s.top.Y, s.top.W-14*u, s.top.H), 24*u, 24*u, 4*u) - 8*u
		s.add("settings", ui.HitSettings, "Settings", box(end-68*u, s.top.Y+13*u, 68*u, 24*u), -1)
		s.headerEnd = end - 76*u
		s.dock = box(pad, h-102*u, s.top.W, 88*u)
		y := bottom(s.top) + 12*u
		height := s.dock.Y - y - 12*u
		s.rail = box(right(s.top)-262*u, y, 262*u, height)
		s.StageRect = ui.FitStage16x9(box(pad, y, s.rail.X-pad-14*u, height))
		const row = 46
		if st.DebugMode {
			n := min(2, len(st.UpNext))
			nextY := bottom(s.rail) - (12+float32(n)*(row+6)-6)*u
			for i := range n {
				r := box(s.rail.X+14*u, nextY+float32(i)*(row+6)*u, s.rail.W-28*u, row*u)
				s.add("up-next-"+strconv.Itoa(i), ui.HitUpNext, st.UpNext[i].Title, r, i)
			}
		} else {
			startY := s.rail.Y + 42*u
			maxRows := max(0, int((bottom(s.rail)-startY-8*u)/(52*u)))
			n := min(len(st.UpNext), min(6, maxRows))
			for i := range n {
				r := box(s.rail.X+14*u, startY+float32(i)*52*u, s.rail.W-28*u, row*u)
				s.add("up-next-"+strconv.Itoa(i), ui.HitUpNext, st.UpNext[i].Title, r, i)
			}
		}
		s.cinemaTransport(st, auroraFinish)
		s.settingsDrawer(st, right(s.rail), s.rail.Y, s.rail.W, s.rail.H)
		t.frame = s
		return s.LayoutResult
	}

	y, bh := s.top.Y+9*u, 30*u
	x, end := s.top.X+14*u, right(s.top)-14*u
	end = s.windowButtons(box(x, y, end-x, bh), 24*u, 24*u, 4*u) - 8*u
	s.add("settings", ui.HitSettings, "Settings", box(end-68*u, y, 68*u, bh), -1)
	end -= 76 * u
	kind, label := accountHit(st)
	s.add("account", kind, label, box(end-72*u, y, 72*u, bh), -1)
	end -= 80 * u
	s.refresh(st, box(end-70*u, y, 70*u, bh))
	end -= 78 * u
	s.nav(box(end-242*u, y, 242*u, bh), cinemaNav...)
	end -= 250 * u
	searchW := max(0, end-(x+112*u)-38*u)
	s.query("search", "Search YouTube or paste URL...", box(x+112*u, y, searchW, bh))
	s.add("search-submit", ui.HitSearchSubmit, "Search", box(x+112*u+searchW+4*u, y, 34*u, bh), -1)

	contentTop := bottom(s.top) + 12*u
	if st.Playback.Active != nil {
		nowBar := box(pad, bottom(s.top)+8*u, s.top.W, 38*u)
		s.returnWatchBar(st, nowBar)
		contentTop = bottom(nowBar) + 10*u
	}
	shelfH := min(220*u, max(165*u, (h-120*u)*.30))
	s.listing = box(pad, h-14*u-shelfH, s.top.W, shelfH)
	s.feature = box(pad, contentTop, s.top.W, max(0, s.listing.Y-contentTop-12*u))
	idx, item := selected(st)
	preview, copy := splitFeature(s.feature, u, 18, 22, 1.45)
	s.play("hero-preview", item.Title, preview, idx)
	s.play("feature-play", "▶  Play", box(copy.X, copy.Y+copy.H/2+61*u, 108*u, 36*u), idx)
	s.cinemaShelf(st, idx, 5, 12*u)
	s.settingsDrawer(st, right(s.top), bottom(s.top)+8*u, 260*u, h-bottom(s.top)-16*u)
	t.frame = s
	return s.LayoutResult
}

func (t *aurora) Draw(ctx *ui.DrawCtx, st *ui.State, l ui.LayoutResult, phase float32) {
	if st == nil || drawFullscreen(ctx, st) {
		return
	}
	p := makePainter(ctx, st, &t.resources, auroraSkin)
	u, s := p.u, t.frame
	p.backdrop(auroraShader, cinemaPhase(st, phase))
	p.auroraGlass(s.top, .56, 12)

	if st.View == ui.ViewWatch {
		p.cinemaStage(l, auroraFinish)
		p.auroraGlass(s.rail, .80, 14)
		p.auroraGlass(s.dock, .82, 14)
		card := active(st)
		p.cinemaHeader(l, card, 14.4)
		p.auroraWing(l, card)
		p.cinemaControls(l, auroraFinish)
		var info string
		if st.DebugMode {
			info = dot(card.Bitrate, streamSpec(card), cinemaSyncLabel(card))
		}
		p.readout(card, s.footer, p.skin.accent, 0xeef4f8, p.skin.muted, info)
		p.settingsDrawer(l)
		return
	}

	p.heading("Kirameki", box(s.top.X+14*u, s.top.Y, 106*u, s.top.H), 16, p.skin.ink)
	p.auroraGlass(s.feature, .56, 14)
	_, item := selected(st)
	art, copy := splitFeature(s.feature, u, 18, 22, 1.45)
	p.preview(item, art, 0, true)
	p.StrokeRoundedRect(art, 8*u, alpha(rgb(0xbee8f0), .20), u)
	mid := copy.Y + copy.H/2
	eyebrow := sectionTitle(st.Section)
	sub := dot(item.Channel, cardFacts(item), sourceURL(item))
	if st.DebugMode {
		eyebrow = dot(item.Platform, streamSpec(item), item.Bitrate)
		sub = dot(item.Channel, sourceURL(item), cinemaCacheLabel(item))
	}
	p.write(eyebrow, box(copy.X, mid-102*u, copy.W, 26*u), 13, p.skin.muted, p.skin.body, 600, ui.AlignLeft, false)
	p.titleLines(item.Title, box(copy.X, mid-69*u, copy.W, 70*u), 25)
	p.twoLines(sub, box(copy.X, mid+4*u, copy.W, 44*u), 14, false)
	for _, hit := range l.Hits {
		if inSettings(l, hit) || inReturnBar(s.nowPlaying, hit) {
			continue
		}
		switch {
		case strings.HasPrefix(hit.ID, "tile-"):
			p.auroraTile(hit)
		case hit.ID == "hero-preview":
			p.previewFocus(hit)
		case hit.ID == "feature-play":
			p.solidButton(hit, p.skin.accent, 0x071018, 18)
		case hit.ID == "search":
			p.FillRoundedRect(hit.Rect, hit.Rect.H/2, alpha(rgb(0x070d16), .72))
			strokeCol, strokeW := alpha(rgb(0xa8ffec), .24), u
			qtext, activeQ := queryFieldText(st, hit.Label)
			ink := p.skin.muted
			if activeQ {
				strokeCol, strokeW, ink = rgb(p.skin.accent), 2*u, p.skin.ink
			} else if st.Query != nil && st.Query.Text() != "" {
				ink = p.skin.ink
			}
			p.StrokeRoundedRect(hit.Rect, hit.Rect.H/2, strokeCol, strokeW)
			p.text(qtext, inset(hit.Rect, 11*u, 0), 13, ink)
			if !activeQ {
				p.previewFocus(hit)
			}
		default:
			p.editorialButton(hit)
		}
	}
	p.drawReturnWatchBar(l)
	p.keys(box(s.top.X, bottom(s.top)+6*u, s.top.W, 28*u))
	p.settingsDrawer(l)
}

func (p painter) auroraGlass(r ui.Rect, opacity, radius float32) {
	if p.st.HighContrast {
		p.panel(r, p.skin.panel, radius)
		return
	}
	u := p.u
	_ = p.DrawBlurRect(r, 14*u)
	p.FillRoundedRect(r, radius*u, alpha(rgb(0x0a1624), opacity))
	p.PushClip(r)
	p.FillLinearGradient(r, ui.Point{X: r.X, Y: r.Y}, ui.Point{X: right(r), Y: bottom(r)}, []ui.GradientStop{
		{Position: 0, Color: alpha(rgb(0x5ff0cf), .07)},
		{Position: .55, Color: alpha(rgb(0x0a1624), 0)},
		{Position: 1, Color: alpha(rgb(0x6b45c3), .09)},
	})
	p.PopClip()
	p.StrokeRoundedRect(r, radius*u, alpha(rgb(0xa8ffec), .24), u)
	p.DrawLine(ui.Point{X: r.X + radius*u, Y: r.Y + u},
		ui.Point{X: right(r) - radius*u, Y: r.Y + u}, alpha(rgb(0xa8ffec), .26), u)
}

func (p painter) auroraWing(l ui.LayoutResult, card ui.MediaCard) {
	u, r := p.u, p.res.frame.rail
	x, w := r.X+14*u, r.W-28*u
	if p.st.DebugMode {
		p.heading("Aurora Telemetry", box(x, r.Y+10*u, w-60*u, 25*u), 13, p.skin.accent)
		p.write(card.Platform, box(right(r)-78*u, r.Y+10*u, 64*u, 25*u), 12, p.skin.ink, p.skin.body, 600, ui.AlignRight, false)
		p.text("Demux Cache", box(x, r.Y+39*u, 90*u, 20*u), 12, p.skin.muted)
		p.write(card.Cache, box(x+91*u, r.Y+39*u, w-91*u, 20*u), 12, p.skin.ink, p.skin.body, 700, ui.AlignRight, false)

		track := box(x, r.Y+63*u, w, 7*u)
		p.FillRoundedRect(track, 4*u, rgb(0x0b1826))
		var used, capacity float64
		_, sizes, _ := strings.Cut(card.Cache, "(")
		usedPart, capacityPart, _ := strings.Cut(sizes, "/")
		used, _ = strconv.ParseFloat(strings.TrimSpace(usedPart), 64)
		units := strings.Fields(capacityPart)
		if len(units) > 0 {
			capacity, _ = strconv.ParseFloat(units[0], 64)
		}
		if capacity > 0 {
			progress := box(track.X+u, track.Y+u, (track.W-2*u)*fraction(used/capacity), track.H-2*u)
			p.gradient(progress, true, 0x2ee6b8, 0x5ff0cf, 0x9b84ff)
			if p.st.HighContrast {
				p.FillRect(progress, rgb(p.skin.accent))
			}
		}
		p.StrokeRoundedRect(track, 4*u, rgb(p.skin.rim), u)

		table := box(x, r.Y+79*u, w, 118*u)
		p.panel(table, 0x0a1624, 8)
		for i, row := range [][2]string{
			{"Stream", dot(first(card.Res, card.Spec), card.FPS)},
			{"Codecs", joinFields(" + ", card.VCodec, card.ACodec)},
			{"Bitrate", card.Bitrate},
			{"Decoder", first(card.Color, cinemaDecoder)},
			{"Sync", cinemaSyncLabel(card)},
		} {
			y := table.Y + 6*u + float32(i)*21*u
			p.text(row[0], box(x+10*u, y, 62*u, 20*u), 12, p.skin.muted)
			p.write(row[1], box(x+74*u, y, w-84*u, 20*u), 12, p.skin.ink, p.skin.body, 700, ui.AlignRight, false)
		}
	} else {
		p.heading("Up Next", box(x, r.Y+12*u, w, 25*u), 13, p.skin.accent)
		if len(p.st.UpNext) == 0 {
			p.text("No queued streams", box(x, r.Y+44*u, w, 22*u), 12, p.skin.muted)
		}
	}

	for _, hit := range l.Hits {
		if !strings.HasPrefix(hit.ID, "up-next-") || hit.ItemIdx < 0 || hit.ItemIdx >= len(p.st.UpNext) {
			continue
		}
		if p.st.DebugMode && hit.ItemIdx == 0 {
			p.heading("Up Next", box(x, hit.Rect.Y-28*u, w, 25*u), 13, p.skin.accent)
		}
		item, tile := p.st.UpNext[hit.ItemIdx], hit.Rect
		p.panel(tile, 0x0a1624, 8)
		art := previewRect(box(tile.X+8*u, tile.Y+6*u, 56*u, tile.H-12*u))
		p.preview(item, art, 0, false)
		p.StrokeRoundedRect(art, 4*u, rgb(p.skin.rim), u)
		p.write(item.Title, box(tile.X+72*u, tile.Y+4*u, tile.W-80*u, 20*u), 12, p.skin.ink, p.skin.body, 600, ui.AlignLeft, false)
		p.text(dot(item.Channel, timecode(float64(item.Duration))), box(tile.X+72*u, tile.Y+24*u, tile.W-80*u, 17*u), 11, p.skin.accent)
		p.previewFocus(hit)
	}
}

func (p painter) auroraTile(hit ui.HitRegion) {
	u, r := p.u, hit.Rect
	p.auroraGlass(r, .56, 12)
	card := p.st.Items[hit.ItemIdx]
	h := min((r.W-20*u)*9/16, r.H-57*u)
	art := previewRect(box(r.X+10*u, r.Y+10*u, r.W-20*u, h))
	p.preview(card, art, 0, true)
	p.heading(card.Title, box(r.X+10*u, bottom(r)-51*u, r.W-20*u, 25*u), 13, p.skin.ink)
	tileMeta := dot(card.Channel, cardFacts(card))
	if p.st.DebugMode {
		tileMeta = dot(card.Channel, card.Bitrate)
	}
	p.text(tileMeta, box(r.X+10*u, bottom(r)-25*u, r.W-20*u, 20*u), 11, p.skin.muted)
	p.previewFocus(hit)
}
