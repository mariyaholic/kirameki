package themes

import (
	"fmt"
	"strings"

	"github.com/mariyaholic/kirameki/internal/ui"
)

type msn98 struct {
	resources
	chrome messengerFrame
}

func (*msn98) ID() string            { return "msn-98" }
func (*msn98) Label() string         { return "MSN-98" }
func (*msn98) CycleSeconds() float32 { return 10 }

func (t *msn98) Init(dev *ui.Device) error {
	return t.init(dev, msn98Pixelify, msn98Archivo)
}

func (t *msn98) Destroy() {
	t.destroy()
	t.chrome = messengerFrame{}
}

const (
	msnPlum  = 0x120c24
	msnPanel = 0x22204a
	msnBlue  = 0x33407a
	msnRim   = 0x5a6ab0
	msnInk   = 0xcfd6f4
	msnRed   = 0xb8374d
	msnGold  = 0xf4cf8a
	msnMint  = 0xa6dcc4
	msnTeal  = 0x1d4a52
)

var msn98Skin = skin{
	background: msnPlum, panel: msnPanel, ink: msnInk, muted: msnInk,
	accent: msnGold, rim: msnInk, button: pc98,
	body:    family{name: "Archivo", fallback: "Segoe UI"},
	display: family{name: "Pixelify Sans", fallback: "Tahoma"},
}

const msn98Shader = `
cbuffer Params : register(b0) { float4 data; };
float4 main(float4 pos : SV_Position) : SV_Target {
    float y = pos.y / max(data.y, 1);
    float t = frac(data.z);
    float scale = clamp(min(data.x / 1120, data.y / 780), 1, 2.5);
    float2 texel = pos.xy / scale;
    float roll = floor(t * 40);
    int2 cell = int2(floor((texel + roll) / 2.0)) & 1;
    // A 50 percent threshold on the 2 by 2 Bayer matrix yields the checker.
    float bayer = cell.y == 0 ? cell.x * 2 : 3 - cell.x * 2;
    float3 col = bayer >= 2 ? float3(34,32,74) : float3(18,12,36);
    float horizon = t < .33 ? lerp(.18, .56, t / .33)
        : t < .67 ? lerp(.56, .84, (t - .33) / .34)
                  : lerp(.84, .18, (t - .67) / .33);
    horizon = floor(horizon * 72) / 72;
    float band = y - horizon;
    float4 red = float4(184,55,77,.42);
    float4 teal = float4(79,148,136,.30);
    float4 tint = band < 0 ? red * float4(1,1,1,saturate(1 + band / .16))
        : band < .10 ? lerp(red, teal, band / .10)
                     : teal * float4(1,1,1,saturate(1 - (band - .10) / .12));
    float scan = fmod((data.y - pos.y) / scale, 3) < 1 ? .78 : 1;
    float grain = frac(52.9829189 * frac(dot(floor(pos.xy), float2(.06711056,.00583715)))) - .5;
    return float4(saturate((lerp(col, tint.rgb, tint.a) * scan + 1 + grain * 2) / 255), 1);
}
`

func (t *msn98) Layout(st *ui.State, w, h, dpi float32) ui.LayoutResult {
	if l, ok := fullscreenLayout(st, w, h); ok {
		return l
	}
	s := newScene(w, h, dpi)
	f := messengerFrame{}
	defer func() { t.frame, t.chrome = s, f }()
	if st == nil || s.u <= 0 {
		return s.LayoutResult
	}
	u := s.u
	watch := st.View == ui.ViewWatch
	s.top = box(0, 0, w, 30*u)
	s.CaptionRect = s.top
	left, top := 14*u, bottom(s.top)+12*u
	bottomPad, toolbarH := 14*u, 44*u
	if watch {
		left, top = 14*u, bottom(s.top)+10*u
		bottomPad, toolbarH = 12*u, 42*u
	}
	f.window = box(left, top, w-left-14*u, h-top-bottomPad)
	win := inset(f.window, 2*u, 2*u)
	f.title = box(win.X, win.Y, win.W, 26*u)
	if watch {
		f.title = box(win.X, win.Y, win.W, 24*u)
	}
	f.toolbar = box(win.X, bottom(f.title), win.W, toolbarH)
	contentTop := bottom(f.toolbar)
	if watch {
		s.dock = box(win.X, bottom(win)-68*u, win.W, 68*u)
		messengerTransport(&s, st, &f, s.dock, true)
	} else {
		if st.DebugMode {
			f.banner = box(win.X, contentTop, win.W, 24*u)
			contentTop = bottom(f.banner)
		}
		f.compose = box(win.X, bottom(win)-44*u, win.W, 44*u)
		s.query("browse-query", "Search YouTube or paste URL...", box(win.X+12*u, f.compose.Y+8*u, win.W-114*u, 30*u))
		s.add("browse-submit", ui.HitSearchSubmit, messengerSubmitLabel(st), box(right(win)-94*u, f.compose.Y+8*u, 82*u, 30*u), -1)
	}
	msnDesktop(&s)
	x, y := f.toolbar.X+10*u, f.toolbar.Y+7*u
	if watch {
		s.add("watch-back", ui.HitBack, "Back", box(x, y, 74*u, 28*u), -1)
		s.add("watch-search", ui.HitOmnibox, "Search", box(x+80*u, y, 76*u, 28*u), -1)
	} else {
		s.nav(box(x, y, 268*u, 28*u), cinemaNav...)
		s.refresh(st, box(x+274*u, y, 74*u, 28*u))
		if st.Playback.Active != nil {
			nowBar := box(win.X+10*u, contentTop+6*u, win.W-20*u, 34*u)
			s.returnWatchBar(st, nowBar)
			contentTop = bottom(nowBar)
		}
	}
	if st.KeysOpen {
		f.tools = box(win.X+10*u, contentTop+4*u, win.W-20*u, 34*u)
		messengerTools(&s, st, f.tools)
		contentTop = bottom(f.tools) + 4*u
	}
	if watch && st.OmniboxOpen {
		s.query("watch-query", "Search YouTube or paste URL...", box(win.X+10*u, contentTop+4*u, win.W-20*u, 26*u))
		contentTop = bottom(s.OmniboxRect) + 4*u
	}
	bodyY := contentTop + 8*u
	end := f.compose.Y - 8*u
	if watch {
		end = s.dock.Y - 8*u
	}
	railW := messengerRailWidth(win.W-30*u, 236*u, u)
	s.listing = box(win.X+10*u, bodyY, win.W-30*u-railW, end-bodyY)
	s.rail = box(right(s.listing)+10*u, bodyY, railW, s.listing.H)
	if watch {
		stageBounds := inset(s.listing, 10*u, 8*u)
		s.StageRect = ui.FitStage16x9(stageBounds)
	} else {
		list := inset(s.listing, 2*u, 2*u)
		f.contact = box(list.X, list.Y, list.W, 27*u)
		f.status = box(list.X, bottom(list), list.W, 0)
		if st.DebugMode {
			f.status = box(list.X, bottom(list)-54*u, list.W, 54*u)
		}
		area := box(list.X, bottom(f.contact), list.W, f.status.Y-bottom(f.contact))
		rowH := 53 * u
		count := len(st.Items)
		start := s.rowStart(st, box(area.X, area.Y, area.W, max(0, area.H-3*u)), count, rowH)
		for i := start; i < count; i++ {
			r := box(area.X, area.Y+float32(i-start)*rowH, area.W, rowH)
			if bottom(r) > bottom(area)+0.01 {
				break
			}
			f.addRow(&s, st, r, i, 52*u)
		}
	}
	messengerRail(&s, st, &f, 10*u, true)
	if watch {
		s.settingsDrawer(st, right(s.rail), s.rail.Y, s.rail.W, s.rail.H)
	} else {
		s.settingsDrawer(st, w-14*u, bottom(s.top)+6*u, 260*u, h-bottom(s.top)-18*u)
	}
	return s.LayoutResult
}

func msnDesktop(s *scene) {
	u := s.u
	end := s.windowButtons(box(0, 0, s.full.W-8*u, s.top.H), 20*u, 20*u, 4*u) - 6*u
	s.add("settings", ui.HitSettings, "Settings", box(end-96*u, 3*u, 96*u, 24*u), -1)
	s.headerEnd = end - 104*u
}

func (t *msn98) Draw(ctx *ui.DrawCtx, st *ui.State, l ui.LayoutResult, phase float32) {
	if st == nil || t.frame.u <= 0 || drawFullscreen(ctx, st) {
		return
	}
	s, f := t.frame, t.chrome
	p := makePainter(ctx, st, &t.resources, msn98Skin)
	u := p.u
	watch := st.View == ui.ViewWatch
	if watch && st.Playback.Playing {
		phase = 0
	}
	p.backdrop(msn98Shader, phase)
	p.FillRect(box(f.window.X+6*u, f.window.Y+6*u, f.window.W, f.window.H), rgb(0))
	p.surface(f.window, msnPlum, msnInk, 0, 2)
	p.surface(s.top, msnInk, msnInk, 0, 0)
	p.FillRect(box(0, bottom(s.top)-2*u, s.full.W, 2*u), rgb(0))
	p.surface(f.title, msnRed, msnRed, 0, 0)
	p.FillRect(box(f.title.X, bottom(f.title)-2*u, f.title.W, 2*u), rgb(msnInk))
	p.surface(f.toolbar, msnPanel, msnPanel, 0, 0)
	p.FillRect(box(f.toolbar.X, bottom(f.toolbar)-2*u, f.toolbar.W, 2*u), rgb(msnBlue))
	cur := active(st)
	title := cur.Title
	var topLine string
	if st.DebugMode {
		topLine = dotJoin(player, rateLabel(cur), first(cur.Color, decoder), sidecar, cur.Bitrate, dropLabel(cur))
	}
	if watch {
		if st.DebugMode {
			p.msnWatchBadges(f.toolbar, cur)
		}
		p.FillRect(s.listing, rgb(0))
		p.surface(s.listing, 0, msnRim, 0, 2)
		p.stage(l)
		p.drawArtwork(l.StageRect, cur, true)
		if l.StageRect.W > 0 {
			p.StrokeRect(inset(l.StageRect, -u, -u), rgb(msnInk), 2*u)
		}
		p.surface(s.dock, msnPanel, msnPanel, 0, 0)
		p.FillRect(box(s.dock.X, s.dock.Y, s.dock.W, 2*u), rgb(msnRim))
		p.messengerTransport(st, f, l, true)
	} else {
		_, cur = selected(st)
		title = "Kirameki"
		if st.DebugMode {
			topLine = dotJoin(player, decoder, "Demux "+demux, fmt.Sprintf("%d streams", len(st.Items)))
			p.badge(resolver, box(right(f.title)-113*u, f.title.Y+3*u, 105*u, 20*u), 0x333333, 0xd6d6d6)
			p.surface(f.banner, 0x3a1230, 0x3a1230, 0, 0)
			p.rule(f.banner.X, bottom(f.banner)-u/2, f.banner.W, msnGold)
			p.split(inset(f.banner, 10*u, 0), "Format: "+ladder, "IPC: "+messengerPipe, 11.5, msnGold, msnGold, 600, 600, .26)
		}
		p.msnBrowse(s, f, st, cur)
	}
	brandRect := box(12*u, 3*u, 128*u, 24*u)
	p.surface(brandRect, msnPlum, 0, 0, 1)
	p.write("mariyaholic-98", brandRect, 13, msnGold, msn98Skin.display, 700, ui.AlignCenter, false)
	titleW := f.title.W - 18*u
	if !watch && st.DebugMode {
		titleW -= 115 * u
	}
	p.heading(title, box(f.title.X+8*u, f.title.Y, titleW, f.title.H-2*u), 13.5, 0xffffff)
	if topLine != "" {
		p.write(topLine, box(148*u, 0, max(0, s.headerEnd-148*u), s.top.H-2*u), 12.5, msnPlum, msn98Skin.display, 700, ui.AlignRight, false)
	}
	if f.tools.W > 0 {
		p.surface(f.tools, msnPanel, msnRim, 0, 1)
		p.write("Ctrl+K Search   Ctrl+, Settings   F Fullscreen   L Loop   S Share   Tab Focus   PgUp/PgDn Scroll   Enter Activate   Space Play/Pause   Esc Back",
			box(f.tools.X+10*u, f.tools.Y, f.tools.W-110*u, f.tools.H), 11, msnInk, msn98Skin.body, 600, ui.AlignLeft, false)
	}
	p.messengerRail(s.rail, f, cur, watch, true)
	for _, hit := range l.Hits {
		p.msnControl(hit, s, f, l)
	}
	p.drawReturnWatchBar(l)
	p.settingsDrawer(l)
}

func (p painter) msnBrowse(s scene, f messengerFrame, st *ui.State, item ui.MediaCard) {
	u := p.u
	p.FillRect(s.listing, rgb(0))
	p.surface(s.listing, 0, msnRim, 0, 2)
	p.surface(f.contact, msnPanel, msnPanel, 0, 0)
	p.FillRect(box(f.contact.X, bottom(f.contact)-2*u, f.contact.W, 2*u), rgb(msnRim))
	header := inset(f.contact, 8*u, 0)
	p.heading(strings.ToUpper(sectionTitle(st.Section)), box(header.X, header.Y, header.W*.5, header.H), 12, msnGold)
	rightHeader := fmt.Sprintf("%d FILES", len(st.Items))
	p.write(rightHeader, box(header.X+header.W*.5, header.Y, header.W*.5, header.H), 12, msnMint, msn98Skin.display, 700, ui.AlignRight, false)
	for _, row := range f.rows {
		p.messengerRow(st, row, true)
	}
	if st.DebugMode {
		p.surface(f.status, 0x0a0716, 0x0a0716, 0, 0)
		p.dotted(f.status.X, f.status.Y, f.status.W, msnBlue, 1)
		p.write(dotJoin(player, decoder, item.Color), box(f.status.X+10*u, f.status.Y+7*u, f.status.W-20*u, 20*u), 11.5, msnMint, msn98Skin.body, 400, ui.AlignLeft, false)
		p.write(selectionLine(true, item, "SELECTED: "), box(f.status.X+10*u, f.status.Y+27*u, f.status.W-20*u, 20*u), 11.5, msnInk, msn98Skin.body, 400, ui.AlignLeft, false)
	}
	p.surface(f.compose, msnPanel, msnPanel, 0, 0)
	p.FillRect(box(f.compose.X, f.compose.Y, f.compose.W, 2*u), rgb(msnRim))
	toolbar := f.toolbar
	if st.DebugMode && toolbar.W > 790*u {
		p.badge("Demux "+demux, box(right(toolbar)-266*u, toolbar.Y+11*u, 95*u, 20*u), 0x333333, 0xd6d6d6)
		p.badge(sidecar, box(right(toolbar)-163*u, toolbar.Y+11*u, 126*u, 20*u), 0x333333, 0xd6d6d6)
		p.slashKey(box(right(toolbar)-30*u, toolbar.Y+11*u, 20*u, 20*u), true)
	}
}

func (p painter) msnWatchBadges(toolbar ui.Rect, item ui.MediaCard) {
	u := p.u
	if toolbar.W < 720*u {
		return
	}
	x, y := right(toolbar)-319*u, toolbar.Y+10*u
	p.badge(codecLabel(item, " / "), box(x, y, 107*u, 20*u), 0x333333, 0xd6d6d6)
	p.badge(item.Bitrate, box(x+115*u, y, 75*u, 20*u), 0x333333, 0xd6d6d6)
	p.center(dotJoin(first(item.Color, decoder), dropLabel(item)), box(x+194*u, y, 116*u, 20*u), 12, msnInk)
}

func (p painter) msnTitleControl(label string, r ui.Rect) {
	p.surface(r, 0x7a2348, 0xffffff, 0, 2)
	p.write(label, r, 11, 0xffffff, msn98Skin.display, 700, ui.AlignCenter, false)
}

func (p painter) msnControl(hit ui.HitRegion, s scene, f messengerFrame, l ui.LayoutResult) {
	if inSettings(l, hit) || inReturnBar(s.nowPlaying, hit) {
		return
	}
	r, u := hit.Rect, p.u
	switch {
	case hit.Kind == ui.HitSeek || hit.Kind == ui.HitVolume || strings.HasPrefix(hit.ID, "row-") || hit.ID == "avatar":
		return
	case hit.Kind == ui.HitWinMin || hit.Kind == ui.HitWinMax || hit.Kind == ui.HitWinClose:
		p.surface(r, 0x7a2348, 0xffffff, 0, 2)
		p.drawWindowGlyph(r, hit.Kind, 0xffffff)
	case hit.Kind == ui.HitSettings:
		fill, ink := uint32(msnInk), uint32(msnPlum)
		if hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit || p.st.SettingsOpen {
			fill, ink = msnPlum, msnGold
		}
		p.surface(r, fill, fill, 0, 0)
		p.drawVectorIcon("gear", box(r.X+4*u, r.Y+4*u, 15*u, 16*u), ink, ink, true)
		p.write(hit.Label, box(r.X+19*u, r.Y, r.W-21*u, r.H), 12.5, ink, msn98Skin.display, 700, ui.AlignCenter, false)
	case hit.Kind == ui.HitNav:
		fill, ink, shadow := uint32(msnPanel), uint32(0xffffff), uint32(0)
		if hit.ItemIdx == int(p.st.Section) {
			fill, ink = msnGold, msnPlum
		}
		p.msnKey(r, hit.Label, fill, ink, shadow)
	case r == l.OmniboxRect:
		p.queryField(r, hit.Label, true)
	default:
		label := transportLabel(hit)
		fill, ink, shadow := uint32(msnPanel), uint32(0xffffff), uint32(0)
		switch {
		case strings.HasPrefix(hit.ID, "play-row-"):
			label = "Play"
			fill, shadow = msnRed, msnGold
		case hit.ID == "pause":
			fill, shadow = msnRed, msnGold
		case hit.ID == "stop":
			// Dark with a red shadow, so it cannot pass for the red Pause key.
			fill, shadow = msnPlum, msnRed
		case hit.ID == "next" || hit.ID == "browse-submit" || hit.Kind == ui.HitTheme && hit.ID == p.st.ActiveTheme:
			fill, ink = msnGold, msnPlum
		}
		iconName := msnToolbarIcon(hit.ID)
		if iconName != "" && r.W >= 54*u {
			p.msnKey(r, "", fill, ink, shadow)
			iconInk := ink
			if hit.ID == "stop" {
				iconInk = msnRed
			}
			p.drawVectorIcon(iconName, box(r.X+5*u, r.Y+6*u, 15*u, 16*u), iconInk, msnGold, true)
			p.write(label, box(r.X+21*u, r.Y, r.W-24*u, r.H), 12, ink, msn98Skin.display, 700, ui.AlignCenter, false)
		} else {
			p.msnKey(r, label, fill, ink, shadow)
		}
	}
	if hit.ID == p.st.FocusedHit || hit.ID == p.st.HoveredHit {
		p.controlOutline(hit, msnMint, 0)
	}
}

func msnToolbarIcon(id string) string {
	switch id {
	case "watch-search", "browse-search", "browse-submit":
		return "search"
	case "fullscreen", "dock-fullscreen":
		return "fullscreen"
	case "stop":
		return "stop"
	}
	return ""
}

func (p painter) msnKey(r ui.Rect, label string, fill, ink, shadow uint32) {
	u := p.u
	p.FillRect(box(r.X+2*u, r.Y+2*u, r.W, r.H), rgb(shadow))
	p.surface(r, fill, 0, 0, 2)
	p.write(label, inset(r, 4*u, 0), 12.5, ink, msn98Skin.display, 700, ui.AlignCenter, false)
}
