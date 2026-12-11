package themes

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mariyaholic/kirameki/internal/ui"
)

type msnLive struct {
	resources
	chrome msnLiveFrame
}

type msnLiveFrame struct {
	window, title, toolbar, banner, contact, status, tools ui.Rect
	sidebar, avatar, telemetry, queue, railFooter          ui.Rect
	rewind, forward, volumeLabel                           ui.Rect
	rows                                                   []messengerRow
	groups                                                 []yahooGroup
}

func (*msnLive) ID() string            { return "msn-live" }
func (*msnLive) Label() string         { return "MSN Live" }
func (*msnLive) CycleSeconds() float32 { return 14 }

func (t *msnLive) Init(dev *ui.Device) error {
	return t.init(dev, yahooBricolage, yahooSchibsted)
}

func (t *msnLive) Destroy() {
	t.destroy()
	t.chrome = msnLiveFrame{}
}

const (
	wlmBg        = 0x0b131c
	wlmPanel     = 0x121e2b
	wlmSurface   = 0x162534
	wlmRowHover  = 0x1c3145
	wlmRowSelect = 0x1d3b4d
	wlmRim       = 0x2b4a66
	wlmGlowRim   = 0x3b6e94
	wlmInk       = 0xeaf4fb
	wlmMuted     = 0x8ea9be
	wlmAqua      = 0x3ec5ff
	wlmTeal      = 0x17628a
	wlmDeepTeal  = 0x0d2b40
	wlmEmerald   = 0x36d67c
	wlmEmeraldDk = 0x157d47
	wlmAmber     = 0xf5ad42
	wlmDanger    = 0xd94b5b
)

var msnLiveSkin = skin{
	background: wlmBg, panel: wlmPanel, ink: wlmInk, muted: wlmMuted,
	accent: wlmEmerald, rim: wlmRim, radius: 6, button: glass,
	body:    family{name: "Schibsted Grotesk", fallback: "Segoe UI"},
	display: family{name: "Bricolage Grotesque", fallback: "Segoe UI"},
}

const msnLiveShader = `
cbuffer Params : register(b0) { float4 data; };
float drift(float3 points, float t) {
    if (t < 0.33) return lerp(points.x, points.y, t / 0.33);
    if (t < 0.67) return lerp(points.y, points.z, (t - 0.33) / 0.34);
    return lerp(points.z, points.x, (t - 0.67) / 0.33);
}
float bloom(float2 uv, float2 at, float2 size, float end) {
    return saturate(1.0 - length((uv - at) / size) / end);
}
float4 main(float4 pos : SV_Position) : SV_Target {
    float2 res = max(data.xy, 1.0);
    float2 uv = pos.xy / res;
    float t = frac(data.z);
    float x1 = drift(float3(.16, .82, .44), t);
    float y1 = drift(float3(.18, .30, .78), t);
    float x2 = drift(float3(.84, .22, .62), t);
    float3 topCol = float3(11, 24, 38);
    float3 botCol = float3(8, 13, 20);
    float3 col = lerp(topCol, botCol, saturate(uv.y * 1.1));
    col = lerp(col, float3(24, 96, 148), .52 * bloom(uv, float2(x1, y1), float2(.55, .48), .66));
    col = lerp(col, float3(26, 138, 108), .34 * bloom(uv, float2(x2, .80), float2(.52, .48), .62));
    col = lerp(col, float3(62, 197, 255), .12 * saturate(1.0 - uv.y / .30));
    float grain = frac(52.9829189 * frac(dot(floor(pos.xy), float2(.06711056,.00583715)))) - .5;
    return float4(saturate((col + grain * 1.6) / 255.0), 1);
}
`

func (t *msnLive) Layout(st *ui.State, w, h, dpi float32) ui.LayoutResult {
	if l, ok := fullscreenLayout(st, w, h); ok {
		return l
	}
	s := newScene(w, h, dpi)
	f := msnLiveFrame{}
	defer func() { t.frame, t.chrome = s, f }()
	if st == nil || s.u <= 0 {
		return s.LayoutResult
	}
	u := s.u
	watch := st.View == ui.ViewWatch
	f.window = inset(s.full, 10*u, 10*u)
	win := inset(f.window, u, u)
	titleH, toolbarH := 34*u, 44*u
	f.title = box(win.X, win.Y, win.W, titleH)
	s.CaptionRect = f.title
	f.toolbar = box(win.X, bottom(f.title), win.W, toolbarH)
	s.windowButtons(box(f.title.X, f.title.Y, f.title.W-8*u, f.title.H), 20*u, 18*u, 4*u)

	idx, _ := selected(st)
	x := f.toolbar.X + 10*u
	ty, bh := f.toolbar.Y+6*u, 32*u
	var contentTop float32
	if watch {
		s.add("watch-back", ui.HitBack, "Back", box(x, ty, 64*u, bh), -1)
		s.add("watch-search", ui.HitOmnibox, "Search", box(x+70*u, ty, 70*u, bh), -1)
		s.add("settings", ui.HitSettings, "Settings", box(x+146*u, ty, 72*u, bh), -1)
		contentTop = bottom(f.toolbar) + 8*u
	} else {
		s.play("launch", "Play", box(x, ty, 64*u, bh), idx)
		s.add("settings", ui.HitSettings, "Settings", box(x+70*u, ty, 72*u, bh), -1)
		s.refresh(st, box(x+146*u, ty, 72*u, bh))
		inputW := min(490*u, max(160*u, win.W-310*u))
		s.query("browse-query", "Search YouTube or paste URL...", box(right(win)-10*u-inputW, ty+u, inputW-88*u, 30*u))
		s.add("browse-submit", ui.HitSearchSubmit, messengerSubmitLabel(st), box(right(win)-92*u, ty+u, 82*u, 30*u), -1)
		contentTop = bottom(f.toolbar) + 8*u
		if st.DebugMode {
			f.banner = box(win.X+8*u, contentTop, win.W-16*u, 24*u)
			contentTop = bottom(f.banner) + 6*u
		}
		if st.Playback.Active != nil {
			nowBar := box(win.X+8*u, contentTop, win.W-16*u, 36*u)
			s.returnWatchBar(st, nowBar)
			contentTop = bottom(nowBar) + 6*u
		}
	}
	if st.KeysOpen {
		f.tools = box(win.X+8*u, contentTop, win.W-16*u, 34*u)
		messengerTools(&s, st, f.tools)
		contentTop = bottom(f.tools) + 6*u
	}
	if watch && st.OmniboxOpen {
		s.query("watch-query", "Search YouTube or paste URL...", box(win.X+8*u, contentTop, win.W-16*u, 28*u))
		contentTop = bottom(s.OmniboxRect) + 6*u
	}

	bodyEnd := bottom(win) - 10*u
	if watch {
		s.dock = box(win.X+8*u, bottom(win)-72*u, win.W-16*u, 64*u)
		bodyEnd = s.dock.Y - 10*u
		f.wlmTransport(&s, st, s.dock)
		railW := messengerRailWidth(win.W-16*u, 260*u, u)
		s.listing = box(win.X+8*u, contentTop, win.W-24*u-railW, bodyEnd-contentTop)
		s.rail = box(right(s.listing)+8*u, contentTop, railW, s.listing.H)
		stageBounds := inset(s.listing, 10*u, 8*u)
		s.StageRect = ui.FitStage16x9(stageBounds)
		f.layoutWatchRail(&s, st)
		s.settingsDrawer(st, right(s.rail), s.rail.Y, s.rail.W, s.rail.H)
		return s.LayoutResult
	}

	sideW := max(210*u, min(264*u, (win.W-16*u)*0.27))
	f.sidebar = box(win.X+8*u, contentTop, sideW, bodyEnd-contentTop)
	f.layoutSidebar(&s, st, idx)

	listX := right(f.sidebar) + 8*u
	listW := right(win) - 8*u - listX
	s.listing = box(listX, contentTop, listW, bodyEnd-contentTop)
	f.contact = box(s.listing.X+12*u, s.listing.Y+8*u, s.listing.W-24*u, 24*u)
	f.status = box(s.listing.X+12*u, bottom(s.listing)-6*u, s.listing.W-24*u, 0)
	if st.DebugMode {
		f.status = box(s.listing.X+12*u, bottom(s.listing)-28*u, s.listing.W-24*u, 22*u)
	}
	area := box(f.contact.X, bottom(f.contact)+6*u, f.contact.W, max(0, f.status.Y-bottom(f.contact)-10*u))
	var mf messengerFrame
	mf.yahooRows(&s, st, area)
	f.rows = mf.rows
	f.groups = mf.groups
	s.settingsDrawer(st, right(win)-10*u, bottom(f.toolbar)+6*u, 260*u, h-bottom(f.toolbar)-18*u)
	return s.LayoutResult
}

func (f *msnLiveFrame) layoutSidebar(s *scene, st *ui.State, idx int) {
	u := s.u
	r := inset(f.sidebar, 10*u, 10*u)
	artW := min(r.W, max(120*u, r.W))
	artH := artW*9/16 + 12*u
	if artH > r.H*0.32 {
		artH = max(72*u, r.H*0.32)
	}
	f.avatar = box(r.X, r.Y, r.W, artH)
	s.play("avatar", "Play selected", f.avatar, idx)
	y := bottom(f.avatar) + 28*u
	if y+32*u <= bottom(r) {
		s.play("open-stage", "Play", box(r.X, y, r.W, 30*u), idx)
		y += 38 * u
	}
	y += 6 * u
	navH := 30 * u
	navGap := 4 * u
	for _, link := range cinemaNav {
		if y+navH > bottom(r) {
			break
		}
		s.add("nav-"+strconv.Itoa(int(link.section)), ui.HitNav, link.label, box(r.X, y, r.W, navH), int(link.section))
		y += navH + navGap
	}
	if st.DebugMode && bottom(r)-y >= 92*u {
		telY := max(y+8*u, bottom(r)-138*u)
		f.telemetry = box(r.X, telY, r.W, bottom(r)-telY)
	}
}

func (f *msnLiveFrame) layoutWatchRail(s *scene, st *ui.State) {
	u := s.u
	r := inset(s.rail, 10*u, 10*u)
	end := bottom(r)
	if st.DebugMode && r.H >= 235*u {
		f.railFooter = box(r.X, bottom(r)-24*u, r.W, 24*u)
		end = f.railFooter.Y - 8*u
	}
	reserve := float32(48) * u
	if st.DebugMode {
		reserve = 148 * u
	}
	avatarW := min(r.W, max(64*u, (end-r.Y-reserve)*16/9))
	avatarH := (avatarW-12*u)*9/16 + 12*u
	f.avatar = box(r.X+(r.W-avatarW)/2, r.Y, avatarW, avatarH)
	y := bottom(f.avatar) + 10*u
	if st.DebugMode {
		f.telemetry = box(r.X, y, r.W, max(0, min(end-y, 146*u)))
		y = bottom(f.telemetry) + 8*u
	}
	f.queue = box(r.X, y, r.W, min(20*u, max(0, end-y)))
	y = bottom(f.queue)
	maxQ := 5
	if st.DebugMode {
		maxQ = 2
	}
	for i := range min(maxQ, len(st.UpNext)) {
		row := box(r.X, y, r.W, 46*u)
		if bottom(row) > end {
			break
		}
		s.add(fmt.Sprintf("up-next-%d", i), ui.HitUpNext, st.UpNext[i].Title, row, i)
		y = bottom(row) + 4*u
	}
}

func (f *msnLiveFrame) wlmTransport(s *scene, st *ui.State, dock ui.Rect) {
	u := s.u
	x, y := dock.X+12*u, dock.Y+dock.H/2-14*u
	// Stop leads the row, apart from the skip keys, with Fullscreen at the
	// far end.
	s.add("stop", ui.HitStop, "Stop", box(x, y, 56*u, 28*u), -1)
	x += 70 * u
	f.rewind = box(x, y, 60*u, 28*u)
	pauseW := 78 * u
	f.forward = box(right(f.rewind)+pauseW+12*u, y, 60*u, 28*u)
	label := "Pause"
	if !st.Playback.Playing {
		label = "Play"
	}
	s.add("skip-back", ui.HitSkip, "Back 5 seconds", f.rewind, -5)
	s.add("pause", ui.HitPause, label, box(right(f.rewind)+6*u, y, pauseW, 28*u), -1)
	s.add("skip-forward", ui.HitSkip, "Forward 5 seconds", f.forward, 5)
	fsW := 86 * u
	fsRect := box(right(dock)-fsW-10*u, y-u, fsW, 30*u)
	s.add("dock-fullscreen", ui.HitFullscreen, "Fullscreen", fsRect, -1)
	volAnchor := fsRect.X
	if len(st.UpNext) > 0 {
		next := box(fsRect.X-62*u, y-u, 56*u, 30*u)
		s.add("next", ui.HitUpNext, "Next", next, 0)
		volAnchor = next.X
	}
	// Loop and Share sit left of the volume when the seek bar keeps 160 px.
	volAnchor = s.watchExtras(st, right(f.forward)+14*u+160*u+148*u, volAnchor-6*u, y-u, 30*u) + 6*u
	s.VolumeBar = box(volAnchor-88*u, y+3*u, 80*u, 22*u)
	f.volumeLabel = box(s.VolumeBar.X-60*u, y, 56*u, 28*u)
	seekX := right(f.forward) + 14*u
	s.SeekBar = box(seekX, y+13*u, max(24*u, f.volumeLabel.X-10*u-seekX), 22*u)
	s.add("seek", ui.HitSeek, "Seek", s.SeekBar, -1)
	s.add("volume", ui.HitVolume, "Volume", s.VolumeBar, -1)
}

func (t *msnLive) Draw(ctx *ui.DrawCtx, st *ui.State, l ui.LayoutResult, phase float32) {
	if st == nil || t.frame.u <= 0 || drawFullscreen(ctx, st) {
		return
	}
	s, f := t.frame, t.chrome
	p := makePainter(ctx, st, &t.resources, msnLiveSkin)
	u := p.u
	watch := st.View == ui.ViewWatch
	if st.ReducedMotion || watch && st.Playback.Playing {
		phase = 0
	}
	p.backdrop(msnLiveShader, phase)
	p.surface(f.window, wlmBg, wlmGlowRim, 8, 1)
	p.PushClip(inset(f.window, u/2, u/2))
	defer p.PopClip()

	p.wlmTitleBar(st, f.title, phase)
	p.vertical(f.toolbar, 0, []float32{0, .5, 1}, 0x162b3f, 0x112232, 0x0d1a27)
	p.rule(f.toolbar.X, bottom(f.toolbar)-u, f.toolbar.W, wlmRim)
	if f.tools.W > 0 {
		p.surface(f.tools, wlmSurface, wlmRim, 4, 1)
	}

	item := active(st)
	if watch {
		if st.DebugMode {
			p.wlmWatchBadges(f.toolbar, item)
		}
		p.surface(s.listing, 0x070d14, wlmRim, 6, 1)
		p.stage(l)
		p.drawArtwork(l.StageRect, item, true)
		if l.StageRect.W > 0 {
			p.StrokeRect(inset(l.StageRect, -u, -u), rgb(wlmGlowRim), u)
		}
		p.surface(s.dock, wlmPanel, wlmRim, 6, 1)
		p.wlmDrawTransport(st, f, l)
		p.wlmDrawWatchRail(s.rail, f, item)
	} else {
		_, item = selected(st)
		if f.banner.H > 0 {
			p.surface(f.banner, 0x0f2a38, wlmRim, 4, 1)
			p.split(inset(f.banner, 10*u, 0), dotJoin("Format: "+ladder, "HWDec: "+decoder), dotJoin("Demuxer: "+demux, messengerPipe), 12, wlmAqua, wlmEmerald, 600, 700, .34)
		}
		p.surface(f.sidebar, wlmPanel, wlmRim, 6, 1)
		p.wlmAvatarFrame(f.avatar, item, 6*u, true)
		p.write(item.Channel, box(f.avatar.X, bottom(f.avatar)+4*u, f.avatar.W, 20*u), 12, wlmAqua, p.skin.body, 700, ui.AlignLeft, false)
		if f.telemetry.H > 0 && st.DebugMode {
			p.wlmDrawTelemetryCard(f.telemetry, item, false)
		}

		p.surface(s.listing, wlmPanel, wlmRim, 6, 1)
		countText := fmt.Sprintf("%d streams", len(st.Items))
		p.segments(f.contact, 13, textPart{sectionTitle(st.Section), wlmInk, 700}, textPart{countText, wlmAqua, 600})
		p.rule(f.contact.X, bottom(f.contact)+2*u, f.contact.W, wlmRim)
		if f.status.H > 0 {
			p.rule(f.status.X, f.status.Y-2*u, f.status.W, wlmRim)
			p.write(selectionLine(true, item, "Selected: "), f.status, 11.8, wlmMuted, p.skin.body, 600, ui.AlignLeft, false)
		}
		for _, g := range f.groups {
			p.vertical(g.rect, 3, []float32{0, 1}, 0x183147, 0x132638)
			p.FillRect(box(g.rect.X, g.rect.Y, 3*u, g.rect.H), rgb(wlmEmerald))
			p.write(g.label, inset(g.rect, 9*u, 0), 12, wlmInk, p.skin.body, 700, ui.AlignLeft, false)
		}
		for _, row := range f.rows {
			p.wlmDrawRow(st, row)
		}
	}

	for _, hit := range l.Hits {
		p.wlmControl(hit, f, l)
	}
	if st.KeysOpen {
		p.write("Ctrl+K Search   Ctrl+, Settings   F Fullscreen   L Loop   S Share   Tab Focus   PgUp/PgDn Scroll   Enter Activate   Space Play/Pause   Esc Back",
			box(f.tools.X+10*u, f.tools.Y, f.tools.W-110*u, f.tools.H), 11.5, wlmInk, p.skin.body, 600, ui.AlignLeft, false)
	}
	p.drawReturnWatchBar(l)
	p.settingsDrawer(l)
}

func (p painter) wlmTitleBar(st *ui.State, r ui.Rect, phase float32) {
	u := p.u
	p.vertical(r, 0, []float32{0, .48, .52, 1}, 0x19577d, 0x113d5b, 0x0d3048, 0x144b6d)
	if !st.HighContrast {
		x := r.X + r.W*(.25+.10*phase)
		p.FillLinearGradient(r, ui.Point{X: x - r.W*.2, Y: r.Y}, ui.Point{X: x + r.W*.2, Y: bottom(r)}, []ui.GradientStop{
			{Position: 0, Color: alpha(rgb(0x3ec5ff), 0)}, {Position: .5, Color: alpha(rgb(0x3ec5ff), .18)}, {Position: 1, Color: alpha(rgb(0x3ec5ff), 0)},
		})
	}
	p.rule(r.X, bottom(r)-u, r.W, wlmGlowRim)
	p.orb(box(r.X+11*u, r.Y+(r.H-13*u)/2, 13*u, 13*u), wlmEmerald, 0x0e4f2d, 0x9ef7c4)
	title := "Kirameki · MSN Live"
	extra := float32(0)
	if st.View == ui.ViewWatch {
		item := active(st)
		title = item.Title
		if item.Channel != "" {
			title += " (" + item.Channel + ")"
		}
	} else if st.DebugMode {
		title = "Kirameki · MSN Live - " + dotJoin(player, decoder, ladder)
		extra = 92 * u
		p.badge(resolver, box(right(r)-174*u, r.Y+(r.H-20*u)/2, 90*u, 20*u), wlmSurface, wlmAqua)
	}
	p.heading(title, box(r.X+31*u, r.Y, r.W-113*u-extra, r.H), 13.5, 0xffffff)
}

func (p painter) wlmWatchBadges(toolbar ui.Rect, item ui.MediaCard) {
	u := p.u
	if toolbar.W < 820*u {
		return
	}
	x, y := right(toolbar)-362*u, toolbar.Y+(toolbar.H-20*u)/2
	p.badge(rateLabel(item), box(x, y, 156*u, 20*u), wlmSurface, wlmAqua)
	p.badge(codecLabel(item, " / "), box(x+164*u, y, 114*u, 20*u), wlmSurface, wlmEmerald)
	p.center(first(item.Color, decoder), box(x+288*u, y, 64*u, 20*u), 12, wlmInk)
}

func (p painter) wlmAvatarFrame(r ui.Rect, item ui.MediaCard, pad float32, duration bool) {
	u := p.u
	if r.W <= 2*pad || r.H <= 2*pad {
		return
	}
	p.surface(r, 0x0d1822, wlmEmerald, 6, 1.5)
	art := inset(r, pad, pad)
	p.drawArtwork(art, item, false)
	if duration && durationLabel(item) != "" {
		label := durationLabel(item)
		w := max(46*u, textWidth(label, 12*u)+12*u)
		chip := box(right(art)-w-6*u, bottom(art)-24*u, w, 19*u)
		p.surface(chip, 0x081018, wlmRim, 3, 1)
		p.write(label, chip, 11.5, wlmAmber, p.skin.body, 700, ui.AlignCenter, false)
	}
}

func (p painter) wlmDrawTelemetryCard(r ui.Rect, item ui.MediaCard, watch bool) {
	u := p.u
	p.surface(r, wlmBg, wlmRim, 5, 1)
	p.PushClip(inset(r, u, u))
	defer p.PopClip()
	title := "Stream Telemetry"
	rows := [][2]string{{"Backend", player}, {"Resolver", resolver}, {"HWDec", decoder}, {"Ladder", ladder}, {"Demux", demux}}
	if watch {
		title = "mpv / Sidecar Telemetry"
		rows = [][2]string{
			{"Video", dotJoin(item.Res, item.FPS)},
			{"Codecs", codecLabel(item, " + ")},
			{"Bitrate", item.Bitrate},
			{"Decoder", first(item.Color, decoder)},
			{"Cache", item.Cache},
			{"Drops / A-V", joinMetadata(" / ", item.Drops, item.AVSync)},
		}
	}
	p.surface(box(r.X+u, r.Y+u, r.W-2*u, 23*u), 0x16293a, wlmRim, 0, 0)
	p.write(title, box(r.X+8*u, r.Y+2*u, r.W-16*u, 21*u), 11.5, wlmAqua, p.skin.display, 700, ui.AlignLeft, false)
	y := r.Y + 26*u
	step := 18 * u
	for _, pair := range rows {
		if y+step > bottom(r)-2*u {
			break
		}
		p.split(box(r.X+8*u, y, r.W-16*u, step), pair[0], first(pair[1], "-"), 11, wlmMuted, wlmInk, 500, 700, .62)
		y += step
	}
}

func (p painter) wlmDrawWatchRail(rail ui.Rect, f msnLiveFrame, item ui.MediaCard) {
	u := p.u
	p.surface(rail, wlmPanel, wlmRim, 6, 1)
	p.PushClip(inset(rail, u, u))
	defer p.PopClip()
	p.wlmAvatarFrame(f.avatar, item, 6*u, true)
	if p.st.DebugMode && f.telemetry.H >= 26*u {
		p.wlmDrawTelemetryCard(f.telemetry, item, true)
	}
	if f.queue.H >= 14*u {
		label := "Up Next"
		if len(p.st.UpNext) == 0 {
			label = "Up Next (empty)"
		}
		p.write(label, f.queue, 12, wlmAqua, p.skin.display, 700, ui.AlignLeft, false)
	}
	if f.railFooter.W > 0 && p.st.DebugMode {
		p.rule(f.railFooter.X, f.railFooter.Y, f.railFooter.W, wlmRim)
		p.write(messengerPipe, box(f.railFooter.X, f.railFooter.Y+3*u, f.railFooter.W, 20*u), 11, wlmMuted, p.skin.body, 600, ui.AlignLeft, false)
	}
}

func (p painter) wlmDrawRow(st *ui.State, row messengerRow) {
	r, u := row.rect, p.u
	item := st.Items[row.index]
	selected := row.index == st.SelectedIdx
	hovered := st.HoveredHit == fmt.Sprintf("row-%d", row.index)
	fill := uint32(wlmSurface)
	if selected {
		fill = wlmRowSelect
	} else if hovered {
		fill = wlmRowHover
	}
	p.surface(r, fill, wlmRim, 4, 0.8)
	if selected {
		p.FillRect(box(r.X, r.Y+2*u, 3.5*u, r.H-4*u), rgb(wlmEmerald))
	}
	pip := uint32(wlmEmerald)
	if soundCloud(item) {
		pip = wlmAmber
	}
	p.orb(box(r.X+8*u, r.Y+(r.H-10*u)/2, 10*u, 10*u), pip, 0x0a2e1d, 0xbcf7d6)
	thumb := box(r.X+26*u, r.Y+(r.H-36*u)/2, 64*u, 36*u)
	p.thumb(thumb, item, wlmGlowRim, false)
	x := right(thumb) + 12*u
	durationW := 56 * u
	buttonW := 48 * u
	textW := max(0, right(r)-buttonW-durationW-18*u-x)
	p.write(item.Title, box(x, r.Y+4*u, textW, 23*u), 13.5, wlmInk, p.skin.body, 700, ui.AlignLeft, false)
	meta := joinMetadata(" · ", item.Spec, cardFacts(item))
	if st.DebugMode && item.Bitrate != "" {
		meta = joinMetadata(" · ", meta, item.Bitrate)
	}
	p.segments(box(x, r.Y+27*u, textW, 18*u), 11.5, textPart{item.Channel, wlmAqua, 700}, textPart{sourceURL(item), wlmEmerald, 600}, textPart{meta, wlmMuted, 400})
	p.write(durationLabel(item), box(x+textW+u, r.Y, durationW, r.H), 12, wlmAmber, p.skin.body, 700, ui.AlignRight, false)
}

func (p painter) wlmDrawTransport(st *ui.State, f msnLiveFrame, l ui.LayoutResult) {
	p.seekCaption(l.SeekBar, active(st), st.Playback, wlmAqua, wlmEmerald, wlmInk)
	level := max(0, min(100, st.Playback.VolumePct))
	if st.Playback.Muted {
		level = 0
	}
	p.write(fmt.Sprintf("Vol %d%%", level), f.volumeLabel, 11.5, wlmMuted, p.skin.body, 600, ui.AlignRight, false)
	p.wlmSlider(l.SeekBar, fraction(st.Playback.PositionSec/st.Playback.DurationSec), "seek")
	p.wlmSlider(l.VolumeBar, float32(level)/100, "volume")
}

func (p painter) wlmSlider(r ui.Rect, value float32, id string) {
	u := p.u
	if r.W <= 0 {
		return
	}
	y := r.Y + r.H/2
	track := box(r.X, y-3*u, r.W, 6*u)
	p.surface(track, 0x091119, wlmRim, 3, 1)
	fill := inset(track, u, u)
	fill.W *= value
	p.gradient(fill, true, wlmAqua, wlmEmerald)
	x := r.X + 6*u + max(0, r.W-12*u)*value
	knob := box(x-6*u, y-6*u, 12*u, 12*u)
	p.orb(knob, wlmAqua, wlmInk, 0xffffff)
	if p.st.FocusedHit == id {
		p.StrokeRoundedRect(r, 3*u, rgb(wlmEmerald), u)
	}
}

func (p painter) wlmPillButton(r ui.Rect, label string, primary, stop bool) {
	u := p.u
	topCol, botCol, edge, ink := uint32(0x1e3347), uint32(0x132231), uint32(wlmGlowRim), uint32(wlmInk)
	switch {
	case primary:
		topCol, botCol, edge, ink = 0x35cf7e, wlmEmeraldDk, wlmEmerald, 0x071a10
	case stop:
		topCol, botCol, edge, ink = 0xd94b5b, 0x8f2230, 0xf27987, 0xffffff
	}
	p.vertical(r, 4, []float32{0, 1}, topCol, botCol)
	p.StrokeRoundedRect(r, 4*u, rgb(edge), u)
	p.write(label, inset(r, 4*u, 0), 12, ink, p.skin.body, 700, ui.AlignCenter, false)
}

func (p painter) wlmControl(hit ui.HitRegion, f msnLiveFrame, l ui.LayoutResult) {
	if inSettings(l, hit) || inReturnBar(p.res.frame.nowPlaying, hit) {
		return
	}
	r, u := hit.Rect, p.u
	switch {
	case hit.Kind == ui.HitSeek || hit.Kind == ui.HitVolume || strings.HasPrefix(hit.ID, "row-") || hit.ID == "avatar":
		return
	case hit.Kind == ui.HitWinMin || hit.Kind == ui.HitWinMax || hit.Kind == ui.HitWinClose:
		fill, edge := uint32(0x17486a), uint32(wlmGlowRim)
		if hit.Kind == ui.HitWinClose {
			fill, edge = wlmDanger, 0x8f2230
		}
		p.surface(r, fill, edge, 3, 1)
		p.drawWindowGlyph(r, hit.Kind, 0xffffff)
	case strings.HasPrefix(hit.ID, "up-next-"):
		item := p.st.UpNext[hit.ItemIdx]
		p.surface(r, wlmSurface, wlmRim, 5, 1)
		tx := r.X + 8*u
		if r.W >= 200*u {
			thumb := box(r.X+7*u, r.Y+(r.H-32*u)/2, 56*u, 32*u)
			p.thumb(thumb, item, wlmGlowRim, false)
			tx = right(thumb) + 8*u
		}
		tw := right(r) - tx - 5*u
		p.write(item.Title, box(tx, r.Y+5*u, tw, 19*u), 11.8, wlmInk, p.skin.body, 700, ui.AlignLeft, false)
		p.write(dotJoin(item.Channel, durationLabel(item)), box(tx, r.Y+23*u, tw, 18*u), 11.2, wlmAqua, p.skin.body, 600, ui.AlignLeft, false)
	case hit.Kind == ui.HitNav:
		active := hit.ItemIdx == int(p.st.Section)
		fill, edge, ink := uint32(wlmSurface), uint32(wlmRim), uint32(wlmMuted)
		if active {
			fill, edge, ink = wlmRowSelect, wlmEmerald, wlmInk
		}
		p.surface(r, fill, edge, 5, 1)
		if active {
			p.FillRect(box(r.X+2*u, r.Y+4*u, 3*u, r.H-8*u), rgb(wlmEmerald))
		}
		p.write(hit.Label, box(r.X+12*u, r.Y, r.W-18*u, r.H), 12.5, ink, p.skin.body, 700, ui.AlignLeft, false)
	case r == l.OmniboxRect:
		fill, edge, ink := uint32(0x0a131c), uint32(wlmRim), uint32(wlmMuted)
		width := float32(1)
		qtext, activeQ := queryFieldText(p.st, hit.Label)
		if activeQ {
			edge, ink, width = wlmAqua, wlmInk, 2
		} else if p.st.Query != nil && p.st.Query.Text() != "" {
			ink = wlmInk
		}
		p.surface(r, fill, edge, 4, width)
		p.text(qtext, inset(r, 10*u, 0), 12.5, ink)
	case hit.ID == "browse-submit":
		p.vertical(r, 4, []float32{0, 1}, wlmAqua, wlmTeal)
		p.StrokeRoundedRect(r, 4*u, rgb(wlmAqua), u)
		p.drawVectorIcon("search", box(r.X+7*u, r.Y+6*u, 15*u, 17*u), 0x071a26, 0x071a26, false)
		p.write(hit.Label, box(r.X+22*u, r.Y, r.W-25*u, r.H), 12, 0x071a26, p.skin.body, 700, ui.AlignCenter, false)
	case hit.ID == "launch" || hit.ID == "open-stage" || hit.ID == "pause" || strings.HasPrefix(hit.ID, "play-row-") && hit.ItemIdx == p.st.SelectedIdx:
		p.wlmPillButton(r, transportLabel(hit), true, false)
	case hit.ID == "stop":
		p.wlmPillButton(r, hit.Label, false, true)
	default:
		p.wlmPillButton(r, transportLabel(hit), false, false)
	}
	if hit.ID == p.st.FocusedHit || hit.ID == p.st.HoveredHit {
		p.controlOutline(hit, wlmAqua, 4)
	}
}
