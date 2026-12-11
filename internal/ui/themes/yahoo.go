package themes

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/mariyaholic/kirameki/internal/ui"
)

type yahoo struct {
	resources
	chrome messengerFrame
}

func (*yahoo) ID() string            { return "yahoo-messenger" }
func (*yahoo) Label() string         { return "Yahoo!" }
func (*yahoo) CycleSeconds() float32 { return 14 }

func (t *yahoo) Init(dev *ui.Device) error {
	return t.init(dev, yahooBricolage, yahooSchibsted)
}

func (t *yahoo) Destroy() {
	t.destroy()
	t.chrome = messengerFrame{}
}

const (
	yahooInk      = 0x111116
	yahooMuted    = 0x4d4759
	yahooChannel  = 0x2a55c8
	yahooURL      = 0x5b3f8c
	yahooBorder   = 0xa3a29e
	yahooPurple   = 0x4f3497
	player        = "mpv"
	resolver      = "yt-dlp"
	decoder       = "auto-safe"
	ladder        = "avc1 <= 1080p"
	demux         = "64 MiB"
	sidecar       = "now-playing.json v2"
	messengerPipe = "pipe/kirameki-mpv"
)

var yahooSkin = skin{
	background: 0xece7f8, panel: 0xf9f9f1, ink: yahooInk, muted: yahooMuted,
	accent: 0x6542be, rim: yahooPurple, radius: 3, button: xp,
	body:    family{name: "Schibsted Grotesk", fallback: "Segoe UI"},
	display: family{name: "Bricolage Grotesque", fallback: "Trebuchet MS"},
}

const yahooShader = `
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
    float x = drift(float3(.12, .84, .38), t);
    float y = drift(float3(.16, .24, .82), t);
    float shift = drift(float3(.84, .20, .66), t);
    float angle = radians(drift(float3(118, 212, 308), t));
    float2 axis = float2(sin(angle), -cos(angle)) * res;
    float s = saturate(.5 + dot(uv - .5, axis) / dot(abs(axis), float2(1, 1)));
    float3 mid = float3(190,174,232);
    float3 col = s < .52 ? lerp(float3(236,231,248), mid, s / .52)
                        : lerp(mid, float3(191,226,247), (s - .52) / .48);
    col = lerp(col, float3(132,92,224), .72 * bloom(uv, float2(shift,.82), float2(.56,.56), .62));
    col = lerp(col, float3(92,198,245), .88 * bloom(uv, float2(x,y), float2(.62,.58), .64));
    col = lerp(col, 255, .36 * saturate(1 - uv.y / .45));
    col = lerp(col, 255, .55 * bloom(uv, float2(shift,y), float2(.62,.52), .68));
    float grain = frac(52.9829189 * frac(dot(floor(pos.xy), float2(.06711056,.00583715)))) - .5;
    return float4(saturate((col + grain * 3) / 255), 1);
}
`

type messengerFrame struct {
	window, title, toolbar, banner, contact, status, tabs, tools ui.Rect
	avatar, telemetry, queue, railFooter, compose, volumeLabel   ui.Rect
	rewind, forward                                              ui.Rect
	rows                                                         []messengerRow
	groups                                                       []yahooGroup
}

type messengerRow struct {
	rect  ui.Rect
	index int
}

type yahooGroup struct {
	rect  ui.Rect
	label string
}

func (t *yahoo) Layout(st *ui.State, w, h, dpi float32) ui.LayoutResult {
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
	f.window = inset(s.full, 12*u, 12*u)
	win := inset(f.window, u, u)
	titleH, toolbarH, tabsH, railW := 34*u, 54*u, 34*u, 274*u
	if watch {
		// Watch has Back and Search in its toolbar, so it has no tab bar.
		titleH, toolbarH, tabsH, railW = 32*u, 44*u, 0, 252*u
	}
	f.title = box(win.X, win.Y, win.W, titleH)
	s.CaptionRect = f.title
	f.toolbar = box(win.X, bottom(f.title), win.W, toolbarH)
	f.tabs = box(win.X, bottom(win)-tabsH, win.W, tabsH)
	s.windowButtons(box(f.title.X, f.title.Y, f.title.W-8*u, f.title.H), 20*u, 18*u, 4*u)
	idx, _ := selected(st)
	x := f.toolbar.X + 10*u
	y := f.toolbar.Y + (toolbarH-28*u)/2
	var contentTop float32
	if watch {
		s.add("watch-back", ui.HitBack, "Back", box(x, y-4*u, 52*u, 36*u), -1)
		s.add("watch-search", ui.HitOmnibox, "Search", box(x+56*u, y-4*u, 52*u, 36*u), -1)
		s.add("settings", ui.HitSettings, "Settings", box(x+112*u, y-4*u, 54*u, 36*u), -1)
		contentTop = bottom(f.toolbar) + 6*u
	} else {
		ty, bh := f.toolbar.Y+4*u, 46*u
		s.play("launch", "Play", box(x, ty, 52*u, bh), idx)
		s.add("settings", ui.HitSettings, "Settings", box(x+56*u, ty, 54*u, bh), -1)
		inputW := min(490*u, max(160*u, win.W-244*u))
		s.query("browse-query", "Search YouTube or paste URL...", box(right(win)-10*u-inputW, y-u, inputW-88*u, 30*u))
		s.add("browse-submit", ui.HitSearchSubmit, messengerSubmitLabel(st), box(right(win)-92*u, y-u, 82*u, 30*u), -1)
		if st.DebugMode {
			f.banner = box(win.X+8*u, bottom(f.toolbar)+4*u, win.W-16*u, 24*u)
			contentTop = bottom(f.banner) + 6*u
		} else {
			contentTop = bottom(f.toolbar) + 6*u
		}
		if st.Playback.Active != nil {
			nowBar := box(win.X+8*u, contentTop, win.W-16*u, 34*u)
			s.returnWatchBar(st, nowBar)
			contentTop = bottom(nowBar) + 4*u
		}
	}
	if st.KeysOpen {
		f.tools = box(win.X+8*u, contentTop, win.W-16*u, 34*u)
		messengerTools(&s, st, f.tools)
		contentTop = bottom(f.tools) + 4*u
	}
	if watch && st.OmniboxOpen {
		s.query("watch-query", "Search YouTube or paste URL...", box(win.X+8*u, contentTop, win.W-16*u, 26*u))
		contentTop = bottom(s.OmniboxRect) + 4*u
	}
	f.contact = box(win.X+12*u, contentTop, win.W-24*u, 24*u)
	bodyY := bottom(f.contact)
	bodyEnd := f.tabs.Y - 6*u
	if watch {
		s.dock = box(win.X+8*u, f.tabs.Y-62*u, win.W-16*u, 54*u)
		bodyEnd = s.dock.Y - 11*u
		messengerTransport(&s, st, &f, s.dock, false)
	}
	railW = messengerRailWidth(win.W-16*u, railW, u)
	s.listing = box(win.X+8*u, bodyY, win.W-16*u-railW, bodyEnd-bodyY)
	s.rail = box(right(s.listing), bodyY, railW, s.listing.H)
	if watch {
		stageBounds := inset(s.listing, 12*u, 8*u)
		stageBounds = inset(stageBounds, max(0, (stageBounds.W-800*u)/2), 0)
		s.StageRect = ui.FitStage16x9(stageBounds)
	} else {
		f.status = box(s.listing.X+13*u, bodyEnd-6*u, s.listing.W-26*u, 0)
		if st.DebugMode {
			f.status = box(s.listing.X+13*u, bodyEnd-32*u, s.listing.W-26*u, 24*u)
		}
		list := box(f.status.X, bodyY+11*u, f.status.W, f.status.Y-bodyY-12*u)
		f.yahooRows(&s, st, list)
	}
	messengerRail(&s, st, &f, 11*u, false)
	yahooTabs(&s, st, f.tabs, idx)
	if watch {
		s.settingsDrawer(st, right(s.rail), s.rail.Y, s.rail.W, s.rail.H)
	} else {
		s.settingsDrawer(st, right(win)-10*u, bottom(f.toolbar)+6*u, 260*u, h-bottom(f.toolbar)-18*u)
	}
	return s.LayoutResult
}

func messengerRailWidth(workspace, requested, u float32) float32 {
	return min(requested, workspace*.33, max(146*u, workspace-656))
}

func messengerSubmitLabel(st *ui.State) string {
	if st.Query != nil {
		query := strings.TrimSpace(st.Query.Text())
		if strings.HasPrefix(query, "https://") || strings.HasPrefix(query, "http://") {
			return "Play"
		}
	}
	return "Search"
}

func messengerTools(s *scene, st *ui.State, r ui.Rect) {
	u := s.u
	kind, label := accountHit(st)
	s.add("account", kind, label, box(right(r)-94*u, r.Y+5*u, 90*u, 24*u), -1)
}

func soundCloud(card ui.MediaCard) bool {
	return strings.EqualFold(card.Platform, "SoundCloud") || strings.Contains(sourceURL(card), "soundcloud.com/")
}

func nextItem(st *ui.State, idx int) int {
	for i := range st.Items {
		if i != idx {
			return i
		}
	}
	return -1
}

func titlePrefix(title string, count int) string {
	for i := range title {
		if count == 0 {
			return title[:i]
		}
		count--
	}
	return title
}

func yahooTabs(s *scene, st *ui.State, r ui.Rect, idx int) {
	u, x, y := s.u, r.X+8*s.u, bottom(r)-27*s.u
	if st.View == ui.ViewWatch {
		return
	}
	navW := min(330*u, max(160*u, r.W-180*u))
	s.nav(box(x, y, navW, 27*u), cinemaNav...)
	s.refresh(st, box(x+navW+6*u, y, 70*u, 27*u))
}

func (f *messengerFrame) yahooRows(s *scene, st *ui.State, area ui.Rect) {
	u := s.u
	const row = 51
	var video, audio []int
	for i, item := range st.Items {
		if soundCloud(item) {
			audio = append(audio, i)
		} else {
			video = append(video, i)
		}
	}
	ordered := append(video, audio...)
	starts := []int{0, len(video)}
	groups := [][]int{video, audio}
	labels := []string{"YouTube Streams", "SoundCloud Audio"}
	// Use the same row step for wheel scrolling and for the final page.
	height, maxStart := float32(0), len(ordered)
	for i := len(groups) - 1; i >= 0; i-- {
		if len(groups[i]) == 0 {
			continue
		}
		height += 26 * u
		if maxStart < len(ordered) {
			height += 6 * u
		}
		for range groups[i] {
			if height+row*u > area.H {
				break
			}
			height += row * u
			maxStart--
		}
		if maxStart > starts[i] {
			break
		}
	}
	maxStart = min(maxStart, max(0, len(ordered)-1))
	s.MaxScrollY = float32(maxStart) * row * u
	s.ScrollStep, s.ScrollPage = row*u, float32(max(1, int(area.H/(row*u))))*row*u
	offset := min(maxStart, scrollIndex(st.ScrollY, row*u, len(ordered)))
	y := area.Y
	remaining := ordered[offset:]
	for i, group := range groups {
		count := len(group)
		firstRow := max(0, offset-starts[i])
		if firstRow >= count || y+26*u+row*u > bottom(area) {
			continue
		}
		f.groups = append(f.groups, yahooGroup{box(area.X, y, area.W, 26*u), fmt.Sprintf("v %s (%d)", labels[i], count)})
		y += 26 * u
		for _, index := range remaining[:count-firstRow] {
			if y+row*u > bottom(area)+0.01 {
				return
			}
			f.addRow(s, st, box(area.X, y, area.W, row*u), index, 48*u)
			y += row * u
		}
		remaining = remaining[count-firstRow:]
		y += 6 * u
	}
}

func (f *messengerFrame) addRow(s *scene, st *ui.State, r ui.Rect, index int, buttonW float32) {
	u := s.u
	f.rows = append(f.rows, messengerRow{r, index})
	s.play(fmt.Sprintf("row-%d", index), st.Items[index].Title, box(r.X, r.Y, r.W-buttonW-14*u, r.H), index)
	s.play(fmt.Sprintf("play-row-%d", index), "Play", box(right(r)-buttonW-8*u, r.Y+(r.H-28*u)/2, buttonW, 28*u), index)
}

func messengerRail(s *scene, st *ui.State, f *messengerFrame, pad float32, pc bool) {
	u := s.u
	watch := st.View == ui.ViewWatch
	r := inset(s.rail, pad, pad)
	f.railFooter = ui.Rect{}
	if st.DebugMode {
		f.railFooter = box(r.X, bottom(r)-42*u, r.W, 42*u)
		if watch {
			f.railFooter = box(r.X, bottom(r)-26*u, r.W, 26*u)
		}
	}
	showFooter := st.DebugMode && r.H >= 235*u
	if !showFooter {
		f.railFooter = ui.Rect{}
	}
	end := bottom(r)
	if showFooter {
		end = f.railFooter.Y - 8*u
	}
	avatarPad, previewGap := 8*u, 10*u
	if pc {
		previewGap = 8 * u
	}
	reserve := float32(60) * u
	if st.DebugMode {
		reserve = 142 * u
	}
	avatarW := min(r.W, max(64*u, (end-r.Y-reserve)*16/9))
	avatarH := (avatarW-2*avatarPad)*9/16 + 2*avatarPad
	f.avatar = box(r.X+(r.W-avatarW)/2, r.Y, avatarW, avatarH)
	y := bottom(f.avatar) + previewGap
	if !watch {
		index, _ := selected(st)
		s.play("avatar", "Open preview in stage", f.avatar, index)
		y = bottom(f.avatar) + 28*u
		button := box(r.X, y, r.W, 28*u)
		if bottom(button) <= end {
			s.play("open-stage", "Play", button, index)
		}
		y += 28*u + previewGap
	}
	if st.DebugMode {
		f.telemetry = box(r.X, y, r.W, max(0, min(end-y, 145*u)))
		if !watch {
			f.telemetry.H = max(0, min(end-y, 160*u))
			return
		}
		y = bottom(f.telemetry) + 7*u
	} else {
		if !watch {
			return
		}
	}
	queueY := y
	f.queue = box(r.X, queueY, r.W, min(20*u, max(0, end-queueY)))
	y = bottom(f.queue)
	maxQ := 2
	if !st.DebugMode {
		maxQ = 5
	}
	for i := range min(maxQ, len(st.UpNext)) {
		item := st.UpNext[i]
		row := box(r.X, y, r.W, 46*u)
		if pc && messengerQueueWrap(row, item, u) {
			row.H += 16 * u
		}
		if bottom(row) > end {
			break
		}
		s.add(fmt.Sprintf("up-next-%d", i), ui.HitUpNext, item.Title, row, i)
		y = bottom(row) + 4*u
	}
}

func messengerTransport(s *scene, st *ui.State, f *messengerFrame, dock ui.Rect, pc bool) {
	u := s.u
	x, y := dock.X+11*u, dock.Y+dock.H/2-14*u
	stopW, rewindW, pauseW, forwardW := 52*u, 58*u, 76*u, 60*u
	if pc {
		stopW, rewindW, pauseW, forwardW = 56*u, 61*u, 78*u, 64*u
	}
	// Stop leads the row, apart from the skip keys, with Fullscreen at the
	// far end.
	s.add("stop", ui.HitStop, "Stop", box(x, y, stopW, 28*u), -1)
	x += stopW + 14*u
	f.rewind = box(x, y, rewindW, 28*u)
	f.forward = box(x+rewindW+pauseW+12*u, y, forwardW, 28*u)
	label := "Pause"
	if !st.Playback.Playing {
		label = "Play"
	}
	s.add("skip-back", ui.HitSkip, "Back 5 seconds", f.rewind, -5)
	s.add("pause", ui.HitPause, label, box(right(f.rewind)+6*u, y, pauseW, 28*u), -1)
	s.add("skip-forward", ui.HitSkip, "Forward 5 seconds", f.forward, 5)
	fsW, volLabelW := 84*u, 52*u
	if pc {
		fsW, volLabelW = 94*u, 60*u
	}
	fsRect := box(right(dock)-fsW-9*u, y-u, fsW, 30*u)
	s.add("dock-fullscreen", ui.HitFullscreen, "Fullscreen", fsRect, -1)
	volAnchor := fsRect.X
	if len(st.UpNext) > 0 {
		next := box(fsRect.X-60*u, y-u, 54*u, 30*u)
		s.add("next", ui.HitUpNext, "Next", next, 0)
		volAnchor = next.X
	}
	// Loop and Share sit left of the volume when the seek bar keeps 160 px.
	volAnchor = s.watchExtras(st, right(f.forward)+12*u+160*u+90*u+volLabelW, volAnchor-6*u, y-u, 30*u) + 6*u
	s.VolumeBar = box(volAnchor-86*u, y+3*u, 78*u, 22*u)
	f.volumeLabel = box(s.VolumeBar.X-volLabelW-4*u, y, volLabelW, 28*u)
	seekX := right(f.forward) + 12*u
	s.SeekBar = box(seekX, y+13*u, max(24*u, f.volumeLabel.X-8*u-seekX), 22*u)
	s.add("seek", ui.HitSeek, "Seek", s.SeekBar, -1)
	s.add("volume", ui.HitVolume, "Volume", s.VolumeBar, -1)
}

func (t *yahoo) Draw(ctx *ui.DrawCtx, st *ui.State, l ui.LayoutResult, phase float32) {
	if st == nil || t.frame.u <= 0 || drawFullscreen(ctx, st) {
		return
	}
	s, f := t.frame, t.chrome
	p := makePainter(ctx, st, &t.resources, yahooSkin)
	u := p.u
	watch := st.View == ui.ViewWatch
	if st.ReducedMotion || watch && st.Playback.Playing {
		phase = 0
	}
	p.backdrop(yahooShader, phase)
	if !st.HighContrast {
		for spread := float32(18); spread >= 2; spread -= 2 {
			shadow := inset(f.window, -spread*u, -spread*u/1.4)
			shadow.Y += 7 * u
			p.FillRoundedRect(shadow, (5+spread/2)*u, alpha(rgb(0x221248), .027))
		}
	}
	p.surface(f.window, 0xf9f9f1, yahooPurple, 5, 1)
	p.PushClip(inset(f.window, u/2, u/2))
	defer p.PopClip()
	p.yTitle(st, f.title, phase)
	p.gradient(f.toolbar, false, 0xfdfdf8, 0xefeee6)
	p.rule(f.toolbar.X, bottom(f.toolbar)-u/2, f.toolbar.W, 0xd6d4cc)
	if f.tabs.H > 0 {
		p.gradient(f.tabs, false, 0x5a3aa6, 0x6d4cc0, 0x7a5bc9)
		p.rule(f.tabs.X, f.tabs.Y, f.tabs.W, yahooPurple)
	}
	if f.tools.W > 0 {
		p.surface(f.tools, 0xfbf9fe, 0xc5b6e8, 3, 1)
	}
	item := active(st)
	if watch {
		if st.DebugMode {
			p.yahooWatchBadges(f.toolbar, item)
			p.segments(f.contact, 13, textPart{item.Channel, yahooInk, 700}, textPart{telemetryLine(item), yahooChannel, 600})
		} else {
			p.segments(f.contact, 13, textPart{item.Channel, yahooInk, 700}, textPart{sourceURL(item), yahooChannel, 600})
		}
		p.surface(s.listing, 0xffffff, yahooBorder, 0, 1)
		p.stage(l)
		p.drawArtwork(l.StageRect, item, true)
		p.surface(s.dock, 0xffffff, yahooBorder, 0, 1)
		p.messengerTransport(st, f, l, false)
	} else {
		_, item = selected(st)
		if f.banner.H > 0 {
			p.surface(f.banner, 0xfffbe4, 0xd8bf78, 2, 1)
			p.split(inset(f.banner, 10*u, 0), dotJoin("Format: "+ladder, "HWDec: "+decoder), dotJoin("Demuxer: "+demux, messengerPipe), 12.5, 0x3a3000, 0x3a3000, 500, 700, .34)
		}
		shelf := "streams"
		if st.Section == ui.NavOmoi {
			shelf = "local history streams"
		}
		rightContact := fmt.Sprintf("%d %s", len(st.Items), shelf)
		p.segments(f.contact, 13, textPart{sectionTitle(st.Section), yahooInk, 700}, textPart{rightContact, yahooChannel, 600})
		p.surface(s.listing, 0xffffff, yahooBorder, 0, 1)
		if f.status.H > 0 {
			p.rule(f.status.X, f.status.Y, f.status.W, 0xd6d4cc)
			p.write(selectionLine(true, item, "Selected: "), box(f.status.X, f.status.Y+5*u, f.status.W, 20*u), 12, yahooChannel, p.skin.body, 600, ui.AlignLeft, false)
		}
		for _, g := range f.groups {
			p.gradient(g.rect, false, 0xf6f2fd, 0xe4dbf7)
			p.surface(g.rect, 0, 0xc5b6e8, 0, 1)
			p.FillRect(box(g.rect.X, g.rect.Y, 3*u, g.rect.H), rgb(0x6b49bc))
			p.write(g.label, inset(g.rect, 9*u, 0), 12, 0x2b165e, p.skin.body, 700, ui.AlignLeft, false)
		}
		for _, row := range f.rows {
			p.messengerRow(st, row, false)
		}
	}
	p.messengerRail(s.rail, f, item, watch, false)
	rightStart := f.tabs.X + f.tabs.W*.58
	for _, hit := range l.Hits {
		p.yahooControl(hit, f, l)
		if hit.Rect.Y >= f.tabs.Y {
			rightStart = max(rightStart, right(hit.Rect)+8*u)
		}
	}
	if st.DebugMode {
		footer := dotJoin(player, first(item.Color, decoder), "Demux "+demux)
		if watch {
			footer = dotJoin(sidecar, item.Speed)
		}
		if f.tabs.H > 0 && rightStart < right(f.tabs)-8*u {
			p.write(footer, box(rightStart, f.tabs.Y+7*u, right(f.tabs)-8*u-rightStart, 22*u), 11.5, 0xffffff, yahooSkin.body, 700, ui.AlignRight, false)
		}
	}
	if st.KeysOpen {
		p.write("Ctrl+K Search   Ctrl+, Settings   F Fullscreen   L Loop   S Share   Tab Focus   PgUp/PgDn Scroll   Enter Activate   Space Play/Pause   Esc Back",
			box(f.tools.X+10*u, f.tools.Y, f.tools.W-110*u, f.tools.H), 11.5, yahooInk, p.skin.body, 600, ui.AlignLeft, false)
	}
	p.drawReturnWatchBar(l)
	p.settingsDrawer(l)
}

func (p painter) yahooWatchBadges(toolbar ui.Rect, item ui.MediaCard) {
	u := p.u
	if toolbar.W < 800*u {
		return
	}
	x, y := right(toolbar)-362*u, toolbar.Y+(toolbar.H-20*u)/2
	p.badge(rateLabel(item), box(x, y, 156*u, 20*u), 0xe0e0e0, 0x292929)
	p.badge(codecLabel(item, " / "), box(x+164*u, y, 114*u, 20*u), 0xe0e0e0, 0x292929)
	p.center(first(item.Color, decoder), box(x+288*u, y, 64*u, 20*u), 12, 0x292929)
}

func (p painter) yTitle(st *ui.State, r ui.Rect, phase float32) {
	u := p.u
	p.vertical(r, 0, []float32{0, .35, .55, .60, .75, 1}, 0x7a62c2, 0x6e55bb, 0x6448b6, 0x5232a8, 0x5636ad, 0x6240b5)
	if !st.HighContrast {
		x := r.X + r.W*(.24+.10*phase)
		p.FillLinearGradient(r, ui.Point{X: x - r.W*.2, Y: r.Y}, ui.Point{X: x + r.W*.2, Y: bottom(r)}, []ui.GradientStop{
			{Position: 0, Color: alpha(rgb(0xffffff), 0)}, {Position: .5, Color: alpha(rgb(0xffffff), .10)}, {Position: 1, Color: alpha(rgb(0xffffff), 0)},
		})
	}
	p.rule(r.X, bottom(r)-u/2, r.W, yahooPurple)
	// The app badge is a mark, not a menu: Settings sits in the toolbar.
	badge := box(r.X+10*u, r.Y+(r.H-20*u)/2, 22*u, 20*u)
	p.surface(badge, 0x3f247d, 0xac96d9, 3, 1)
	p.center("K!", badge, 11.5, 0xffe999)
	title, extra := "Kirameki", float32(0)
	if st.DebugMode && st.View != ui.ViewWatch {
		title = "Kirameki - " + dotJoin(player, decoder, ladder)
		extra = 90 * u
	}
	if st.View == ui.ViewWatch {
		item := active(st)
		title, extra = item.Title, 0
		if item.Channel != "" {
			title += " (" + item.Channel + ")"
		}
		if st.DebugMode {
			title += " - " + player
		}
	} else if st.DebugMode {
		p.badge(resolver, box(right(r)-174*u, r.Y+(r.H-20*u)/2, 90*u, 20*u), 0xe4e3e0, 0x333333)
	}
	text := box(r.X+40*u, r.Y, r.W-120*u-extra, r.H)
	p.heading(title, box(text.X, text.Y+u, text.W, text.H), 14, 0x38216b)
	p.heading(title, text, 14, 0xffffff)
}

func (p painter) yahooControl(hit ui.HitRegion, f messengerFrame, l ui.LayoutResult) {
	if inSettings(l, hit) || inReturnBar(p.res.frame.nowPlaying, hit) {
		return
	}
	r, u := hit.Rect, p.u
	switch {
	case hit.Kind == ui.HitWinMin || hit.Kind == ui.HitWinMax || hit.Kind == ui.HitWinClose:
		fill, edge := uint32(0x5b3ca8), uint32(0xa793d2)
		if hit.Kind == ui.HitWinClose {
			fill, edge = 0xc13a22, 0x8e2b19
		}
		p.surface(r, fill, edge, 2, 1)
		p.drawWindowGlyph(r, hit.Kind, 0xffffff)
	case hit.Kind == ui.HitSeek || hit.Kind == ui.HitVolume || strings.HasPrefix(hit.ID, "row-") || hit.ID == "avatar":
		return
	case strings.HasPrefix(hit.ID, "up-next-"):
		p.messengerQueueRow(hit, false)
	case hit.ID == "launch" || hit.ID == "watch-back" || hit.ID == "browse-search" ||
		hit.ID == "watch-search" || (r.Y >= f.toolbar.Y && r.Y < bottom(f.toolbar) && hit.ID == "settings"):
		p.yahooToolbarIcon(hit, r.H >= 40*u)
	case hit.ID == "browse-submit":
		p.xpButton(r, "   "+hit.Label, false, false, true)
		p.drawVectorIcon("search", box(r.X+7*u, r.Y+6*u, 16*u, 18*u), 0x1e1633, yahooPurple, false)
	case r == l.OmniboxRect:
		p.queryField(r, hit.Label, false)
	case r.Y >= f.tabs.Y:
		fill, edge, ink := uint32(0x6b49bc), uint32(0x3c227a), uint32(0xffffff)
		if hit.Kind == ui.HitNav && hit.ItemIdx == int(p.st.Section) {
			fill, edge, ink = 0xf9f9f1, yahooPurple, yahooInk
		}
		p.surface(box(r.X, r.Y, r.W, r.H+3*u), fill, edge, 4, 1)
		p.center(hit.Label, inset(r, 6*u, 0), 12.5, ink)
	default:
		primary := hit.ID == "pause" || hit.ID == "open-stage" || strings.HasPrefix(hit.ID, "play-row-") && hit.ItemIdx == p.st.SelectedIdx || hit.Kind == ui.HitTheme && hit.ID == p.st.ActiveTheme
		p.xpButton(r, transportLabel(hit), primary, hit.ID == "stop", hit.ID == "next" || hit.ID == "browse-submit")
	}
	if hit.ID == p.st.FocusedHit || hit.ID == p.st.HoveredHit {
		p.controlOutline(hit, yahooPurple, 2)
	}
}

func (p painter) yahooToolbarIcon(hit ui.HitRegion, stacked bool) {
	r, u := hit.Rect, p.u
	selected := hit.Kind == ui.HitNav && hit.ItemIdx == int(p.st.Section) ||
		hit.Kind == ui.HitSettings && p.st.SettingsOpen
	hovered := hit.ID == p.st.HoveredHit
	if selected || hovered {
		p.surface(r, 0xf3eefb, 0x9b86cf, 4, 1)
		p.vertical(inset(r, u, u), 3, []float32{0, .5, 1}, 0xffffff, 0xefeaf9, 0xddd2f3)
	} else {
		p.surface(r, 0xfaf9f3, 0xc8c4b8, 4, 1)
		p.vertical(inset(r, u, u), 3, []float32{0, .6, 1}, 0xffffff, 0xf5f4ed, 0xe4e2d8)
	}
	iconName := "search"
	ink, accent := uint32(yahooPurple), uint32(0x7c5bc9)
	switch hit.ID {
	case "launch":
		iconName = "play"
		ink, accent = 0xffffff, 0x1e7613
	case "watch-back":
		iconName = "home"
	case "settings":
		iconName = "gear"
	}
	if stacked {
		iconBox := box(r.X+(r.W-22*u)/2, r.Y+4*u, 22*u, 22*u)
		if hit.ID == "launch" {
			p.orb(iconBox, 0x1e7613, 0x16590e, 0xa1e58d)
			p.drawVectorIcon("play", inset(iconBox, 5*u, 5*u), 0xffffff, 0xffffff, false)
		} else {
			p.drawVectorIcon(iconName, iconBox, ink, accent, false)
		}
		p.write(hit.Label, box(r.X+2*u, r.Y+27*u, r.W-4*u, 16*u), 11.5, yahooInk, p.skin.body, 700, ui.AlignCenter, false)
		return
	}
	iconBox := box(r.X+4*u, r.Y+3*u, r.W-8*u, 16*u)
	p.drawVectorIcon(iconName, iconBox, ink, accent, false)
	p.write(hit.Label, box(r.X+2*u, r.Y+18*u, r.W-4*u, 16*u), 11.5, yahooInk, p.skin.body, 700, ui.AlignCenter, false)
}

func (p painter) xpButton(r ui.Rect, label string, primary, stop, lavender bool) {
	u := p.u
	top, middle, base, edge, ink := uint32(0xffffff), uint32(0xefeee8), uint32(0xe0ded6), uint32(0x8c8980), uint32(yahooInk)
	switch {
	case primary:
		top, middle, base, edge, ink = 0x8663db, 0x6844be, 0x5332a3, 0x3d217f, 0xffffff
	case stop:
		top, middle, base, edge, ink = 0xfff6f5, 0xfde9e7, 0xf7d6d2, 0xb84a40, 0x781c14
	case lavender:
		top, middle, base, edge, ink = 0xf4effc, 0xe6ddf7, 0xe3daf5, 0x8c78bd, 0x1e1633
	}
	p.FillRoundedRect(box(r.X, r.Y+u, r.W, r.H+u), 3*u, alpha(rgb(0x000000), .12))
	p.surface(r, top, edge, 3, 1)
	if lavender {
		p.vertical(inset(r, u, u), 2, []float32{0, .50, .51, 1}, top, middle, 0xd9cdf1, base)
	} else {
		p.vertical(inset(r, u, u), 2, []float32{0, .52, 1}, top, middle, base)
	}
	p.write(label, inset(r, 4*u, 0), 12.5, ink, p.skin.display, 700, ui.AlignCenter, false)
}

type textPart struct {
	text   string
	color  uint32
	weight uint16
}

func textWidth(text string, size float32) float32 {
	var units float32
	for _, ch := range text {
		switch {
		case strings.ContainsRune(" ilI.,:;!'|", ch):
			units += .29
		case strings.ContainsRune("mwMW%@#&", ch) || ch > 0x2fff:
			units += .86
		case unicode.IsUpper(ch) || unicode.IsDigit(ch):
			units += .63
		default:
			units += .55
		}
	}
	return units * size
}

func (p painter) segments(r ui.Rect, size float32, parts ...textPart) {
	var visible []textPart
	for _, part := range parts {
		if strings.TrimSpace(part.text) != "" {
			visible = append(visible, part)
		}
	}
	x := r.X
	for i, part := range visible {
		w := right(r) - x
		if i+1 < len(visible) {
			w = min(w, min(r.W*.58, textWidth(part.text, size*p.u)+4*p.u))
		}
		if w <= 0 {
			break
		}
		p.write(part.text, box(x, r.Y, w, r.H), size, part.color, p.skin.body, part.weight, ui.AlignLeft, false)
		x += w
		if i+1 < len(visible) && right(r)-x > 10*p.u {
			p.center("·", box(x, r.Y, 10*p.u, r.H), size, p.skin.muted)
			x += 11 * p.u
		}
	}
}

func (p painter) split(r ui.Rect, left, rightText string, size float32, lc, rc uint32, lw, rw uint16, share float32) {
	w := r.W * share
	p.write(left, box(r.X, r.Y, r.W-w-6*p.u, r.H), size, lc, p.skin.body, lw, ui.AlignLeft, false)
	p.write(rightText, box(right(r)-w, r.Y, w, r.H), size, rc, p.skin.body, rw, ui.AlignRight, false)
}

func (p painter) surface(r ui.Rect, fill, edge uint32, radius, stroke float32) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	if p.st.HighContrast {
		if fill != 0 {
			fill = p.skin.panel
		}
		edge = p.skin.rim
	}
	if fill != 0 || stroke == 0 || p.st.HighContrast {
		p.FillRoundedRect(r, radius*p.u, rgb(fill))
	}
	if stroke > 0 {
		d := max(1, stroke*p.u)
		p.StrokeRoundedRect(inset(r, d/2, d/2), radius*p.u, rgb(edge), d)
	}
}

func (p painter) vertical(r ui.Rect, radius float32, positions []float32, colors ...uint32) {
	p.PushClip(r)
	defer p.PopClip()
	if p.st.HighContrast {
		p.FillRoundedRect(r, radius*p.u, rgb(p.skin.panel))
		return
	}
	stops := make([]ui.GradientStop, len(colors))
	for i, color := range colors {
		stops[i] = ui.GradientStop{Position: positions[i], Color: rgb(color)}
	}
	p.FillLinearGradient(r, ui.Point{X: r.X, Y: r.Y}, ui.Point{X: r.X, Y: bottom(r)}, stops)
	if radius > 0 {
		p.StrokeRoundedRect(inset(r, .5*p.u, .5*p.u), radius*p.u, alpha(rgb(colors[0]), .6), p.u)
	}
}

func (p painter) badge(label string, r ui.Rect, fill, ink uint32) {
	if label != "" {
		p.surface(r, fill, fill, r.H/(2*p.u), 0)
		p.write(label, inset(r, 5*p.u, 0), 12, ink, p.skin.body, 500, ui.AlignCenter, false)
	}
}

func (p painter) orb(r ui.Rect, color, edge, highlight uint32) {
	p.surface(r, color, edge, r.W/(2*p.u), 1)
	if !p.st.HighContrast {
		spot := inset(r, r.W*.17, r.H*.17)
		p.FillRadialGradient(spot, ui.Point{X: r.X + r.W*.35, Y: r.Y + r.H*.32}, ui.Point{X: r.W * .52, Y: r.H * .52}, []ui.GradientStop{
			{Position: 0, Color: rgb(highlight)}, {Position: .74, Color: alpha(rgb(highlight), 0)}, {Position: 1, Color: alpha(rgb(highlight), 0)},
		})
	}
}

func (p painter) queryField(r ui.Rect, label string, pc bool) {
	fill, edge, ink, muted, radius, width := uint32(0xffffff), uint32(yahooBorder), uint32(yahooInk), uint32(yahooMuted), float32(2), float32(1)
	if pc {
		fill, edge, ink, muted, radius, width = 0, msnRim, 0xffffff, msnInk, 0, 2
		p.FillRect(r, rgb(fill))
	}
	qtext, activeQ := queryFieldText(p.st, label)
	if activeQ {
		edge, width = p.skin.accent, 2
	} else if p.st.Query == nil || p.st.Query.Text() == "" {
		ink = muted
	}
	p.surface(r, fill, edge, radius, width)
	p.text(qtext, inset(r, 10*p.u, 0), 13, ink)
}

func (p painter) controlOutline(hit ui.HitRegion, edge uint32, radius float32) {
	if p.st.HighContrast {
		edge = p.skin.accent
	}
	if hit.ID == p.st.FocusedHit {
		p.StrokeRoundedRect(inset(hit.Rect, 2*p.u, 2*p.u), radius*p.u, rgb(edge), 1.5*p.u)
	} else {
		p.StrokeRoundedRect(hit.Rect, radius*p.u, rgb(edge), p.u)
	}
}

func dotJoin(values ...string) string {
	return joinMetadata(" · ", values...)
}

func joinMetadata(separator string, values ...string) string {
	var out []string
	for _, value := range values {
		if value != "" {
			out = append(out, value)
		}
	}
	return strings.Join(out, separator)
}

func cacheLabel(item ui.MediaCard) string {
	if item.Cache == "" {
		return ""
	}
	return "Cache " + item.Cache
}

func dropLabel(item ui.MediaCard) string {
	if item.Drops == "" {
		return ""
	}
	return item.Drops + " drops"
}

func syncLabel(item ui.MediaCard) string {
	if item.AVSync == "" {
		return ""
	}
	return "A-V " + item.AVSync
}

func telemetryLine(item ui.MediaCard) string {
	return dotJoin(item.Bitrate, item.Color, cacheLabel(item), dropLabel(item), syncLabel(item))
}

func selectionLine(debug bool, item ui.MediaCard, prefix string) string {
	if !debug {
		return prefix + first(item.Channel, item.Title)
	}
	return prefix + dotJoin(first(item.Channel, item.Title), rateLabel(item), cacheLabel(item))
}

func rateLabel(item ui.MediaCard) string {
	if item.Res != "" && item.FPS != "" {
		return item.Res + " @ " + item.FPS
	}
	return first(item.Res, item.FPS)
}

func durationLabel(item ui.MediaCard) string {
	if item.Duration <= 0 {
		return ""
	}
	return timecode(float64(item.Duration))
}

func transportLabel(hit ui.HitRegion) string {
	if hit.Kind == ui.HitPause && hit.ID == "pause" {
		if hit.Label == "Pause" {
			return "Ⅱ  Pause"
		}
		return "▷  Play"
	}
	return skipFace(hit)
}

// skipFace is the keycap text of a skip key; its Label stays the spoken name.
func skipFace(hit ui.HitRegion) string {
	switch {
	case hit.Kind != ui.HitSkip:
		return hit.Label
	case hit.ItemIdx < 0:
		return "«  " + strconv.Itoa(hit.ItemIdx) + "s"
	default:
		return "+" + strconv.Itoa(hit.ItemIdx) + "s  »"
	}
}

// seekCaption writes the line above a Messenger seek bar. The time always
// shows, shortened to the position when the bar is narrow; the channel and
// link show only when they have room to be read whole enough.
func (p painter) seekCaption(r ui.Rect, item ui.MediaCard, pb ui.PlaybackState, channel, link, ink uint32) {
	u := p.u
	stamp := timecode(pb.PositionSec) + " / " + timecode(pb.DurationSec)
	if textWidth(stamp, 12*u)+4*u > r.W {
		stamp = timecode(pb.PositionSec)
	}
	timeW := min(r.W, max(90*u, textWidth(stamp, 12*u)+4*u))
	meta := box(r.X, r.Y-22*u, r.W-timeW-7*u, 22*u)
	if meta.W >= 140*u {
		p.segments(meta, 12, textPart{item.Channel, channel, 700}, textPart{sourceURL(item), link, 600})
	}
	p.write(stamp, box(right(r)-timeW, meta.Y, timeW, meta.H), 12, ink, p.skin.body, 700, ui.AlignRight, false)
}

func (p painter) messengerTransport(st *ui.State, f messengerFrame, l ui.LayoutResult, pc bool) {
	channel, link, ink, volume := uint32(yahooChannel), uint32(yahooURL), uint32(yahooInk), "Vol"
	if pc {
		channel, link, ink, volume = msnGold, msnMint, 0xffffff, "VOL"
	}
	p.seekCaption(l.SeekBar, active(st), st.Playback, channel, link, ink)
	level := max(0, min(100, st.Playback.VolumePct))
	if st.Playback.Muted {
		level = 0
	}
	p.write(fmt.Sprintf("%s %d%%", volume, level), f.volumeLabel, 11.5, p.skin.muted, p.skin.body, 600, ui.AlignRight, false)
	p.messengerSlider(l.SeekBar, fraction(st.Playback.PositionSec/st.Playback.DurationSec), "seek", pc)
	p.messengerSlider(l.VolumeBar, float32(level)/100, "volume", pc)
}

func (p painter) messengerSlider(r ui.Rect, value float32, id string, pc bool) {
	u := p.u
	y := r.Y + r.H/2
	if r.W <= 0 {
		return
	}
	if pc {
		track := box(r.X, y-5*u, r.W, 10*u)
		p.FillRect(track, rgb(0))
		p.surface(track, 0, msnRim, 0, 2)
		fill := inset(track, 2*u, 2*u)
		fill.W *= value
		p.FillRect(fill, rgb(msnGold))
		x := r.X + 6*u + max(0, r.W-12*u)*value
		thumb := box(x-6*u, y-9*u, 12*u, 18*u)
		p.FillRect(box(thumb.X+2*u, thumb.Y+2*u, thumb.W, thumb.H), rgb(0))
		p.surface(thumb, msnRed, 0xffffff, 0, 2)
	} else {
		track := box(r.X, y-3*u, r.W, 6*u)
		p.surface(track, 0xe6e4dc, 0x8c8980, 2, 1)
		fill := inset(track, u, u)
		fill.W *= value
		p.gradient(fill, true, 0x7a5bc9, 0x5a3aa6)
		x := r.X + 5.5*u + max(0, r.W-11*u)*value
		thumb := box(x-5.5*u, y-9*u, 11*u, 18*u)
		p.FillRoundedRect(box(thumb.X, thumb.Y+u, thumb.W, thumb.H+u), 2*u, alpha(rgb(0), .18))
		p.surface(thumb, 0xdfd6f3, yahooPurple, 2, 1)
		p.vertical(inset(thumb, u, u), 1, []float32{0, .60, 1}, 0xffffff, 0xdfd6f3, 0xb7a4e2)
	}
	if p.st.FocusedHit == id {
		p.StrokeRect(r, rgb(p.skin.accent), u)
	}
}

func (p painter) messengerRow(st *ui.State, row messengerRow, pc bool) {
	r, u := row.rect, p.u
	item := st.Items[row.index]
	selected := row.index == st.SelectedIdx
	hovered := st.HoveredHit == fmt.Sprintf("row-%d", row.index)
	ink, muted, channel, link := uint32(yahooInk), uint32(yahooMuted), uint32(yahooChannel), uint32(yahooURL)
	thumbW, thumbH, edge, buttonW := 64*u, 36*u, uint32(0x8c8980), 48*u
	fill, stripe := uint32(0xffffff), uint32(0x7b3fd0)
	if pc {
		ink, muted, channel, link = 0xffffff, msnInk, msnGold, msnMint
		thumbW, thumbH, edge, buttonW = 72*u, 40*u, msnRim, 52*u
		fill, stripe = 0, msnGold
		if selected {
			fill = 0x191638
		} else if hovered {
			fill = msnPanel
		}
	} else if selected {
		fill = 0xefe6fb
	} else if hovered {
		fill = 0xf4effb
	}
	p.surface(r, fill, fill, 0, 0)
	if pc {
		p.dotted(r.X, bottom(r)-u, r.W, msnBlue, 1)
	} else {
		p.rule(r.X, bottom(r)-u/2, r.W, 0xebe9e2)
	}
	if selected {
		p.FillRect(box(r.X, r.Y, 3*u, r.H), rgb(stripe))
	}
	if pc {
		pip := uint32(msnMint)
		if soundCloud(item) {
			pip = msnGold
		}
		p.surface(box(r.X+8*u, r.Y+(r.H-8*u)/2, 8*u, 8*u), pip, 0, 0, 1)
	} else {
		pip := uint32(0x3fbf2a)
		switch {
		case soundCloud(item):
			pip = 0xe0312a
		case item.Drops != "" && item.Drops != "0":
			pip = 0xf29a17
		}
		p.orb(box(r.X+8*u, r.Y+(r.H-10*u)/2, 10*u, 10*u), pip, 0xa5a5a0, 0xffffff)
	}
	thumb := box(r.X+28*u, r.Y+(r.H-thumbH)/2, thumbW, thumbH)
	p.thumb(thumb, item, edge, pc)
	x := right(thumb) + 12*u
	durationW := 57 * u
	textW := max(0, right(r)-buttonW-durationW-17*u-x)
	p.write(item.Title, box(x, r.Y+4*u, textW, 24*u), 13.5, ink, p.skin.body, 700, ui.AlignLeft, false)
	meta := joinMetadata(" · ", item.Spec, cardFacts(item))
	if p.st.DebugMode && item.Bitrate != "" {
		if meta != "" {
			meta += " (" + item.Bitrate + ")"
		} else {
			meta = item.Bitrate
		}
	}
	p.segments(box(x, r.Y+27*u, textW, 19*u), 11.7, textPart{item.Channel, channel, 700}, textPart{sourceURL(item), link, 600}, textPart{meta, muted, 400})
	duration := durationLabel(item)
	if pc && duration != "" {
		duration = "[" + duration + "]"
	}
	p.write(duration, box(x+textW+u, r.Y, durationW, r.H), 12.5, muted, p.skin.body, 700, ui.AlignRight, false)
	id := fmt.Sprintf("row-%d", row.index)
	if st.FocusedHit == id {
		p.controlOutline(ui.HitRegion{ID: id, Rect: box(r.X, r.Y, r.W-buttonW-14*u, r.H)}, p.skin.rim, 0)
	}
}

func codecLabel(item ui.MediaCard, separator string) string {
	return joinMetadata(separator, item.VCodec, item.ACodec)
}

func (p painter) messengerRail(rail ui.Rect, f messengerFrame, item ui.MediaCard, watch, pc bool) {
	u := p.u
	fill, edge, ink, secondary, titleInk, radius, border := uint32(0xebeae6), uint32(yahooBorder), uint32(yahooInk), uint32(yahooMuted), uint32(0x3f2b63), float32(2), float32(1)
	if pc {
		fill, edge, ink, secondary, titleInk, radius, border = msnPanel, msnRim, 0xffffff, msnMint, msnGold, 0, 2
	}
	p.surface(rail, fill, edge, 0, border)
	p.PushClip(inset(rail, border*u, border*u))
	defer p.PopClip()
	p.avatarFrame(f.avatar, item, 8*u, pc, true)
	if !watch {
		left, rightText := item.Channel, ""
		if p.st.DebugMode {
			rightText = dotJoin(item.VCodec, item.Bitrate)
		}
		leftInk := ink
		if pc {
			leftInk = msnGold
			if p.st.DebugMode {
				rightText = item.FPS
			}
		}
		p.split(box(rail.X+11*u, bottom(f.avatar)+2*u, rail.W-22*u, 22*u), left, rightText, 11.8, leftInk, secondary, 700, 400, .46)
	}
	r := f.telemetry
	if p.st.DebugMode && r.H >= 26*u {
		// Browse lists the player's fixed configuration; Watch lists the
		// live stream.
		title := "Player"
		rows := [][2]string{{"Backend", player}, {"Resolver", resolver}, {"HW Decode", decoder}, {"Ladder", ladder}, {"Demux Max", demux}, {"Sidecar", sidecar}}
		if watch {
			title = "Stream"
			decodeText := first(item.Color, decoder)
			rows = [][2]string{{"Video", dotJoin(item.Res, item.FPS)}, {"Codecs", codecLabel(item, " + ")},
				{"Bitrate", item.Bitrate}, {"Decoder", decodeText}, {"Cache", item.Cache}, {"Drops / A-V", joinMetadata(" / ", item.Drops, item.AVSync)}}
		}
		cardFill := uint32(0xffffff)
		if pc {
			cardFill = msnPlum
		}
		p.surface(r, cardFill, edge, radius, 1)
		p.PushClip(inset(r, u, u))
		if pc && !watch {
			p.dotted(r.X+8*u, r.Y+27*u, r.W-16*u, msnRim, 2)
		} else if !pc && !watch {
			p.surface(box(r.X+u, r.Y+u, r.W-2*u, 25*u), 0xe9e4f6, 0xe9e4f6, 0, 0)
			p.rule(r.X, r.Y+26*u, r.W, 0xc5b6e8)
		}
		titleFont := p.skin.body
		if pc && watch || !pc && !watch {
			titleFont = p.skin.display
		}
		p.write(title, box(r.X+8*u, r.Y+2*u, r.W-16*u, 24*u), 12.3, titleInk, titleFont, 700, ui.AlignLeft, false)
		step := 20 * u
		keyInk, valueInk, keyWeight, valueWeight := ink, secondary, uint16(700), uint16(400)
		if watch {
			step = 18 * u
			keyInk, valueInk, keyWeight, valueWeight = p.skin.muted, ink, 400, 700
		}
		y, share := r.Y+31*u, float32(.64)
		if watch {
			y, share = r.Y+28*u, .68
		}
		for _, pair := range rows {
			if y+step > bottom(r)-u {
				break
			}
			p.split(box(r.X+8*u, y, r.W-16*u, step), pair[0], first(pair[1], "·"), 11.5, keyInk, valueInk, keyWeight, valueWeight, share)
			y += step
		}
		p.PopClip()
	}
	if watch && f.queue.H >= 14*u {
		p.write("Up Next", f.queue, 12, titleInk, p.skin.body, 700, ui.AlignLeft, false)
	}
	r = f.railFooter
	if r.W <= 0 {
		return
	}
	if pc {
		p.dotted(r.X, r.Y, r.W, msnRim, 1)
	} else {
		p.rule(r.X, r.Y, r.W, 0xc5c2ba)
	}
	if watch {
		p.write(messengerPipe, box(r.X, r.Y+4*u, r.W-25*u, 22*u), 11.5, secondary, p.skin.body, 600, ui.AlignLeft, false)
		p.slashKey(box(right(r)-20*u, r.Y+5*u, 20*u, 20*u), pc)
		return
	}
	thumbW := 54 * u
	if pc {
		thumbW = 48 * u
	}
	p.avatarFrame(box(r.X, r.Y+8*u, thumbW, 32*u), item, 4*u, pc, false)
	x := r.X + thumbW + 8*u
	p.write(messengerPipe, box(x, r.Y+5*u, right(r)-x, 19*u), 12, ink, p.skin.body, 700, ui.AlignLeft, false)
	p.text(dotJoin(dropLabel(item), syncLabel(item)), box(x, r.Y+23*u, right(r)-x, 19*u), 11.5, secondary)
}

func (p painter) slashKey(r ui.Rect, pc bool) {
	fill, edge, ink := uint32(0xdcdad6), uint32(yahooPurple), uint32(yahooInk)
	if pc {
		fill, edge, ink = 0x3a385c, msnInk, msnInk
	}
	p.surface(r, fill, fill, 0, 0)
	p.FillRect(box(r.X, bottom(r)-2*p.u, r.W, 2*p.u), rgb(edge))
	p.center("/", r, 13, ink)
}

func (p painter) dotted(x, y, w float32, color uint32, height float32) {
	if p.st.HighContrast {
		color = p.skin.rim
	}
	step := max(2, 2.5*p.u)
	for offset := float32(0); offset < w; offset += step {
		p.FillRect(box(x+offset, y, min(step/2, w-offset), max(1, height*p.u)), rgb(color))
	}
}

func (p painter) avatarFrame(r ui.Rect, item ui.MediaCard, pad float32, pc, duration bool) {
	u := p.u
	if r.W <= 2*pad || r.H <= 2*pad {
		return
	}
	if pc {
		p.FillRect(box(r.X+4*u, r.Y+4*u, r.W, r.H), rgb(0))
		p.surface(r, msnTeal, msnMint, 0, 2)
	} else {
		p.FillRoundedRect(box(r.X, r.Y+2*u, r.W, r.H), 4*u, alpha(rgb(0), .10))
		p.surface(r, 0xffffff, 0x79a74e, 4, 1)
		p.vertical(inset(r, u, u), 3, []float32{0, 1}, 0xffffff, 0xdcefd6)
	}
	art := inset(r, pad, pad)
	p.drawArtwork(art, item, false)
	if duration && durationLabel(item) != "" {
		label := durationLabel(item)
		w := max(46*u, textWidth(label, 12*u)+12*u)
		chip := box(right(art)-w-6*u, bottom(art)-25*u, w, 19*u)
		p.surface(chip, 0x0b0911, 0x37343c, 0, 1)
		p.write(label, chip, 12, 0xf5efe6, p.skin.body, 700, ui.AlignCenter, false)
	}
}

func (p painter) thumb(r ui.Rect, item ui.MediaCard, edge uint32, pc bool) {
	border := p.u
	if pc {
		border *= 2
	}
	p.drawArtwork(inset(r, border, border), item, false)
	p.StrokeRect(inset(r, border/2, border/2), rgb(edge), border)
}

func (p painter) messengerQueueRow(hit ui.HitRegion, pc bool) {
	r, u := hit.Rect, p.u
	item := p.st.UpNext[hit.ItemIdx]
	thumbW, thumbH, fill, edge, thumbEdge, ink, secondary, radius, border := 56*u, 32*u, uint32(0xffffff), uint32(0xb5b3aa), uint32(0x8c8980), uint32(yahooInk), uint32(yahooChannel), float32(2), float32(1)
	if pc {
		thumbW, thumbH, fill, edge, thumbEdge, ink, secondary, radius, border = 60*u, 34*u, 0, msnBlue, msnRim, 0xffffff, msnGold, 0, 2
		p.FillRect(r, rgb(0))
	}
	p.surface(r, fill, edge, radius, border)
	x := r.X + 8*u
	if r.W >= 200*u {
		thumb := box(r.X+7*u, r.Y+(r.H-thumbH)/2, thumbW, thumbH)
		p.thumb(thumb, item, thumbEdge, false)
		x = right(thumb) + 8*u
	}
	width := right(r) - x - 5*u
	p.write(item.Title, box(x, r.Y+5*u, width, 19*u), 12, ink, p.skin.body, 700, ui.AlignLeft, false)
	meta := dotJoin(item.Channel, durationLabel(item))
	if pc && messengerQueueWrap(r, item, u) {
		meta = item.Channel
		p.write(durationLabel(item), box(x, r.Y+39*u, width, 19*u), 11.5, secondary, p.skin.body, 600, ui.AlignLeft, false)
	}
	p.write(meta, box(x, r.Y+23*u, width, 19*u), 11.5, secondary, p.skin.body, 600, ui.AlignLeft, false)
}

func messengerQueueWrap(r ui.Rect, item ui.MediaCard, u float32) bool {
	textW := r.W - 80*u
	if r.W < 200*u {
		textW = r.W - 16*u
	}
	return item.Channel != "" && item.Duration > 0 && textWidth(dotJoin(item.Channel, durationLabel(item)), 11.5*u) > textW
}

func (p painter) drawArtwork(r ui.Rect, item ui.MediaCard, stage bool) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	id := strings.ToLower(item.ID + " " + sourceURL(item))
	cosmos := strings.Contains(id, "f5p2k7q9mlx")
	if stage && !cosmos {
		return
	}
	if p.st.HighContrast {
		p.FillRect(r, rgb(0))
		return
	}
	if !stage {
		if bmp := p.Thumbnail(item.ThumbKey()); bmp != nil {
			p.FillRect(r, rgb(0))
			p.DrawBitmap(bmp, r, 1)
			return
		}
	}
	p.PushClip(r)
	defer p.PopClip()
	switch {
	case cosmos:
		p.messengerCosmos(r, stage)
	case strings.Contains(id, "aqz-ke-bpkq"):
		p.gradient(r, false, 0x274768, 0x7faec2, 0x2a4f38)
		p.artDisc(r, .766, .239, .053, .094, 0xf7e3a8)
		p.artDisc(box(r.X, r.Y, r.W, r.H*1.4), .36, .71, .66, .22, 0x2e5c3e)
		p.artDisc(box(r.X, r.Y, r.W, r.H*1.5), .51, .74, .73, .23, 0x1e422b)
		p.artDisc(r, .352, .617, .072, .144, 0xe9e4da)
		p.artDisc(r, .325, .439, .019, .100, 0xe9e4da)
		p.artDisc(r, .378, .439, .019, .100, 0xe9e4da)
	case strings.Contains(id, "uika-ym2608"):
		p.FillRect(r, rgb(0x140d29))
		p.artDisc(r, .5, .486, .148, .264, 0xd37a62)
		p.FillRect(box(r.X, r.Y+r.H*.544, r.W, r.H*.456), rgb(0x0d081c))
		for _, y := range []float32{.611, .700, .822} {
			p.artLine(r, 0, y, 1, y, 0x116478, 1)
		}
		for _, x := range []float32{.0625, .328, .672, .9375} {
			p.artLine(r, .5, .544, x, 1, 0x116478, 1)
		}
		p.artLine(r, .305, .452, .695, .452, 0x140d29, 5)
		p.artLine(r, .328, .506, .672, .506, 0x140d29, 4)
	case strings.Contains(id, "optics-30fps"):
		p.FillRect(r, rgb(0x0b151e))
		p.artRing(r, .375, .5, .164, .292, 0x6ecbd0, 2, .75)
		p.artRing(r, .375, .5, .106, .189, 0x6ecbd0, 1.5, .75)
		p.artLine(r, .11, .43, .375, .43, 0xe0b758, 2)
		p.artLine(r, .375, .43, .813, .57, 0xe0b758, 2)
		p.artLine(r, .11, .57, .375, .57, 0xe0b758, 2)
		p.artLine(r, .375, .57, .813, .43, 0xe0b758, 2)
		p.artLine(r, .642, .29, .642, .71, 0x8fb0ec, 10)
	case strings.Contains(id, "odakyu-night"):
		p.FillRect(r, rgb(0x090c14))
		p.FillRect(box(r.X, r.Y+r.H*.583, r.W, r.H*.417), rgb(0x111726))
		p.artLine(r, .466, .583, .273, 1, 0xc6a15b, 4)
		p.artLine(r, .534, .583, .727, 1, 0xc6a15b, 4)
		p.artDisc(r, .32, .375, .013, .022, 0xe08d3c)
		p.artDisc(r, .73, .356, .009, .017, 0x6ecbd0)
	case strings.Contains(id, "lagrange-l2"):
		p.FillRect(r, rgb(0x0c1018))
		p.artRing(r, .5, .5, .367, .328, 0x455670, 1.5, .70)
		p.artDisc(r, .5, .5, .05, .089, 0xe0b758)
		p.artDisc(r, .758, .311, .022, .039, 0x6b8cff)
		p.artDisc(r, .867, .5, .009, .017, 0x9cf5d3)
	default:
		p.gradient(r, false, 0x25203a, 0x161026)
		if item.Title != "" {
			icon := "▷"
			if soundCloud(item) {
				icon = "♪"
			}
			p.center(icon, r, min(30, r.H/(2*p.u)), 0xb8add9)
		}
	}
}

func (p painter) messengerCosmos(r ui.Rect, stage bool) {
	u := p.u
	bg := uint32(0x08070f)
	scale, core, rimWidth := float32(.48), float32(.1), float32(4)
	centerY := float32(.52)
	positions := []float32{0, .28, .36, .52, 1}
	colors := []uint32{0x050508, 0x0a0812, 0xf6c778, 0xc4632c, bg}
	outerX, outerY, innerX, innerY := float32(.344), float32(.094), float32(.266), float32(.061)
	haloY := float32(.511)
	if stage {
		bg, scale, core, rimWidth, centerY = 0x05060b, .45, .0922, 2.5, .5
		positions = []float32{0, .27, .32, .44, .68, 1}
		colors = []uint32{0x020204, 0x050408, 0xffdda0, 0xd46b2c, 0x38161a, bg}
		outerX, outerY, innerX, innerY, haloY = .336, .086, .258, .056, .506
	}
	stops := make([]ui.GradientStop, len(colors))
	for i, color := range colors {
		stops[i] = ui.GradientStop{Position: positions[i], Color: alpha(rgb(color), .90)}
	}
	p.FillRect(r, rgb(bg))
	p.FillRadialGradient(r, ui.Point{X: r.X + r.W*.5, Y: r.Y + r.H*centerY}, ui.Point{X: r.W * scale, Y: r.H * scale}, stops)
	p.artRing(r, .5, haloY, outerX, outerY, 0xffe1a3, rimWidth, .82)
	p.artRing(r, .5, haloY, innerX, innerY, 0xf09143, rimWidth/2, .72)
	center, radius := ui.Point{X: r.X + r.W*.5, Y: r.Y + r.H*.5}, r.W*core
	circle := box(center.X-radius, center.Y-radius, radius*2, radius*2)
	p.FillRoundedRect(circle, radius, rgb(0x030306))
	p.StrokeRoundedRect(circle, radius, rgb(0xffd995), max(.28*u, r.W/640))
	stars := [][3]float32{{90. / 640, .15, 1.4}, {145. / 640, .25, 1}, {515. / 640, 70. / 360, 1.6}, {.875, 285. / 360, 1.2}, {.1125, 296. / 360, 1.5}}
	if stage {
		stars = [][3]float32{{.11, .133, 1.5}, {.184, .233, 1.1}, {.852, .164, 1.8}, {.893, .753, 1.4}, {.15, .806, 1.4}, {.741, .847, 1.2}, {.295, .106, 1.2}, {.69, .117, 1.5}}
		p.stageArc(r, .1875, .8125, 205./720, 80./720)
		p.stageArc(r, .140625, .859375, 510./720, -80./720)
	}
	for _, star := range stars {
		scale := r.W / 640
		if stage {
			scale /= 2
		}
		radius := max(.24, star[2]*scale)
		p.FillRoundedRect(box(r.X+r.W*star[0]-radius, r.Y+r.H*star[1]-radius, 2*radius, 2*radius), radius, alpha(rgb(0xe9e4da), .7))
	}
	if stage {
		p.FillRect(box(r.X, r.Y, r.W, r.H*.0611), rgb(0x020304))
		p.FillRect(box(r.X, bottom(r)-r.H*.0611, r.W, r.H*.0611), rgb(0x020304))
	}
}

func (p painter) stageArc(r ui.Rect, x0, x1, y, bend float32) {
	ink := alpha(rgb(0xa497d6), .32)
	point := func(x float32) ui.Point {
		t := (x - x0) / (x1 - x0)
		return ui.Point{X: r.X + r.W*x, Y: r.Y + r.H*(y+2*bend*t*(1-t))}
	}
	for x := x0; x < x1; x += 10. / 1280 {
		p.DrawLine(point(x), point(min(x+4./1280, x1)), ink, r.W/1280)
	}
}

func (p painter) artDisc(r ui.Rect, x, y, rx, ry float32, color uint32) {
	center := ui.Point{X: r.X + x*r.W, Y: r.Y + y*r.H}
	rx, ry = rx*r.W, ry*r.H
	base := rgb(color)
	p.FillRadialGradient(box(center.X-rx, center.Y-ry, 2*rx, 2*ry), center, ui.Point{X: rx, Y: ry}, []ui.GradientStop{
		{Position: 0, Color: base}, {Position: .975, Color: base}, {Position: 1, Color: alpha(base, 0)},
	})
}

func (p painter) artRing(r ui.Rect, x, y, rx, ry float32, color uint32, width, opacity float32) {
	// A line stroke keeps the ellipse rim equally wide at the ends and center.
	center := ui.Point{X: r.X + x*r.W, Y: r.Y + y*r.H}
	steps := max(24, min(128, int(r.W/3)))
	rx, ry = rx*r.W, ry*r.H
	width = max(.4, width*r.W/640)
	last := ui.Point{X: center.X + rx, Y: center.Y}
	ink := alpha(rgb(color), opacity)
	for i := 1; i <= steps; i++ {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(steps))
		next := ui.Point{X: center.X + rx*float32(cos), Y: center.Y + ry*float32(sin)}
		p.DrawLine(last, next, ink, width)
		last = next
	}
}

func (p painter) artLine(r ui.Rect, x0, y0, x1, y1 float32, color uint32, width float32) {
	p.DrawLine(ui.Point{X: r.X + x0*r.W, Y: r.Y + y0*r.H}, ui.Point{X: r.X + x1*r.W, Y: r.Y + y1*r.H}, rgb(color), max(.3, width*r.W/640))
}
