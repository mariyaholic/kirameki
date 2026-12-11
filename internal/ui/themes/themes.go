package themes

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/mariyaholic/kirameki/internal/ui"
)

var catalog = [...]struct {
	id, name  string
	makeTheme func() ui.Theme
}{
	{"uika-velvet", "Uika Velvet", func() ui.Theme { return &velvet{} }},
	{"uika-paper-roll", "Uika Paper Roll", func() ui.Theme { return &paperRoll{} }},
	{"ava-aurora", "Ava Aurora", func() ui.Theme { return &aurora{} }},
	{"ember-hifi", "Ember Hi-Fi", func() ui.Theme { return &ember{} }},
	{"yahoo-messenger", "Yahoo! Messenger", func() ui.Theme { return &yahoo{} }},
	{"msn-98", "MSN-98", func() ui.Theme { return &msn98{} }},
	{"msn-live", "MSN Live", func() ui.Theme { return &msnLive{} }},
}

// IDs returns the theme IDs in switcher order.
func IDs() []string {
	ids := make([]string, 0, len(catalog))
	for _, entry := range catalog {
		ids = append(ids, entry.id)
	}
	return ids
}

// RegisterAll installs the native theme catalog and leaves activation to Switch.
func RegisterAll(tm *ui.ThemeManager) {
	factories := make(map[string]func() ui.Theme, len(catalog))
	for _, entry := range catalog {
		factories[entry.id] = entry.makeTheme
	}
	tm.Destroy()
	*tm = *ui.NewThemeManager(factories)
}

type resources struct {
	fonts       *ui.FontSet
	customFonts bool
	frame       scene
}

func (r *resources) fontSet() *ui.FontSet { return r.fonts }

func (r *resources) init(dev *ui.Device, files ...[]byte) error {
	r.destroy()
	fonts, err := dev.NewFontSet(files...)
	r.customFonts = dev != nil && len(files) != 0 && err == nil
	if err != nil {
		fonts, err = dev.NewFontSet()
	}
	r.fonts = fonts
	return err
}

func (r *resources) destroy() {
	r.fonts.Release()
	*r = resources{}
}

// The window lays out and draws each frame on its UI thread.
type scene struct {
	full, top, feature, listing, rail, dock, footer, nowPlaying ui.Rect
	keysStrip                                                   ui.Rect
	headerEnd                                                   float32
	u                                                           float32
	ui.LayoutResult
}

func fullscreenLayout(st *ui.State, w, h float32) (ui.LayoutResult, bool) {
	if st != nil && st.Fullscreen && st.View == ui.ViewWatch && w > 0 && h > 0 {
		return ui.LayoutResult{StageRect: box(0, 0, w, h)}, true
	}
	return ui.LayoutResult{}, false
}

func drawFullscreen(ctx *ui.DrawCtx, st *ui.State) bool {
	if st != nil && st.Fullscreen && st.View == ui.ViewWatch {
		ctx.Clear(rgb(0x000000))
		return true
	}
	return false
}

func newScene(w, h, dpi float32) scene {
	if dpi <= 0 {
		dpi = 1
	}
	return scene{
		full: box(0, 0, w, h),
		u:    min(dpi, max(0, min(w/740, h/500))),
	}
}

func box(x, y, w, h float32) ui.Rect { return ui.Rect{X: x, Y: y, W: w, H: h} }
func right(r ui.Rect) float32        { return r.X + r.W }
func bottom(r ui.Rect) float32       { return r.Y + r.H }

func inset(r ui.Rect, dx, dy float32) ui.Rect {
	return box(r.X+dx, r.Y+dy, r.W-2*dx, r.H-2*dy)
}

func (s *scene) add(id, kind, label string, r ui.Rect, index int) {
	if r.X >= 0 && r.Y >= 0 && r.W > 0 && r.H > 0 && right(r) <= s.full.W+0.01 && bottom(r) <= s.full.H+0.01 {
		s.Hits = append(s.Hits, ui.HitRegion{ID: id, Kind: kind, Label: label, Rect: r, ItemIdx: index})
	}
}

func (s *scene) query(id, label string, r ui.Rect) {
	s.OmniboxRect = r
	s.add(id, ui.HitOmnibox, label, r, -1)
}

func (s *scene) windowButtons(r ui.Rect, btnW, btnH, gap float32) float32 {
	total := 3*btnW + 2*gap
	x := right(r) - total
	y := r.Y + (r.H-btnH)/2
	s.add("win-min", ui.HitWinMin, "−", box(x, y, btnW, btnH), -1)
	s.add("win-max", ui.HitWinMax, "□", box(x+btnW+gap, y, btnW, btnH), -1)
	s.add("win-close", ui.HitWinClose, "×", box(x+2*(btnW+gap), y, btnW, btnH), -1)
	return x
}

// centeredRun returns the widest part of the run from left to right that is
// centred on cx, so a readout in it lines up with the window's centre instead
// of the gap's. When that part is narrower than minW it returns the whole run.
func centeredRun(left, right, cx, minW float32) (x, w float32) {
	half := min(cx-left, right-cx)
	if 2*half < minW {
		return left, max(0, right-left)
	}
	return cx - half, 2 * half
}

// watchExtras puts Loop and Share at the right end of the free run of a
// Watch dock, from leftLimit to rightEnd, and returns where that run now
// ends. It adds nothing, and returns rightEnd, when they do not fit.
func (s *scene) watchExtras(st *ui.State, leftLimit, rightEnd, y, h float32) float32 {
	if st == nil || st.Playback.Active == nil {
		return rightEnd
	}
	u := s.u
	shareW, loopW, gap := 68*u, 84*u, 6*u
	if rightEnd-leftLimit < shareW+gap+loopW {
		return rightEnd
	}
	share := box(rightEnd-shareW, y, shareW, h)
	loop := box(share.X-gap-loopW, y, loopW, h)
	loopLabel, shareLabel := "Loop: Off", "Share"
	if st.Playback.Loop {
		loopLabel = "Loop: On"
	}
	if st.ShareCopied {
		shareLabel = "Copied"
	}
	s.add("loop", ui.HitLoop, loopLabel, loop, -1)
	s.add("share", ui.HitShare, shareLabel, share, -1)
	return loop.X - gap
}

func (s *scene) settingsDrawer(st *ui.State, rightX, topY, width, maxH float32) {
	if st == nil || !st.SettingsOpen {
		return
	}
	u := s.u
	pad := 10 * u
	rowH := 23 * u
	gap := 3 * u
	headerH := 25 * u
	secH := 16 * u
	// sp is the unit for the fixed spacing between sections; it shrinks with
	// the rows when the drawer has to fit a short window.
	sp := u
	rows, gaps := float32(len(catalog)+8), float32(len(catalog)+6)
	needed := 2*pad + headerH + 6*sp + 2*(secH+4*sp) + rows*rowH + gaps*gap + 8*sp
	if maxH > 0 && needed > maxH {
		scale := max(float32(0.56), maxH/needed)
		pad *= scale
		rowH *= scale
		gap *= scale
		headerH *= scale
		secH *= scale
		sp *= scale
		needed = 2*pad + headerH + 6*sp + 2*(secH+4*sp) + rows*rowH + gaps*gap + 8*sp
	}
	dw := min(width, max(160*u, s.full.W-16*u))
	dx := min(max(8*u, rightX-dw), s.full.W-dw-8*u)
	dy := max(8*u, min(topY, s.full.H-needed-8*u))
	dr := box(dx, dy, dw, needed)
	s.SettingsRect = dr
	kept := s.Hits[:0]
	for _, h := range s.Hits {
		if !rectsOverlap(h.Rect, dr) {
			kept = append(kept, h)
		}
	}
	s.Hits = kept
	cw := min(24*u, headerH)
	s.add("settings-close", ui.HitSettings, "×", box(right(dr)-pad-cw, dr.Y+pad, cw, cw), -1)
	y := dr.Y + pad + headerH + 6*sp + secH + 4*sp
	for _, entry := range catalog {
		s.add(entry.id, ui.HitTheme, entry.name, box(dr.X+pad, y, dw-2*pad, rowH), -1)
		y += rowH + gap
	}
	y += 8*sp + secH + 4*sp
	kind, label := ui.HitSignIn, "Sign in"
	if st.SignedIn {
		kind, label = ui.HitSignOut, "Sign out"
	}
	s.add("settings-account", kind, label, box(dr.X+pad, y, dw-2*pad, rowH), -1)
	y += rowH + gap
	debugLabel := "Debug Mode: Off"
	if st.DebugMode {
		debugLabel = "Debug Mode: On"
	}
	s.add("settings-debug", ui.HitDebug, debugLabel, box(dr.X+pad, y, dw-2*pad, rowH), -1)
	y += rowH + gap
	lightLabel := "Light Playback (480p): Off"
	if st.LightMode {
		lightLabel = "Light Playback (480p): On"
	}
	s.add("settings-light", ui.HitLight, lightLabel, box(dr.X+pad, y, dw-2*pad, rowH), -1)
	y += rowH + gap
	replaysLabel := "Replays: Stream Again"
	if st.KeepReplays {
		replaysLabel = "Replays: Keep a Copy"
	}
	s.add("settings-replays", ui.HitReplays, replaysLabel, box(dr.X+pad, y, dw-2*pad, rowH), -1)
	y += rowH + gap
	thumbsLabel := "Thumbnails: Standard"
	if st.ThumbsMax {
		thumbsLabel = "Thumbnails: Max Quality"
	}
	s.add("settings-thumbs", ui.HitThumbs, thumbsLabel, box(dr.X+pad, y, dw-2*pad, rowH), -1)
	y += rowH + gap
	tagLabel := "Share Tag: Off"
	if st.ShareTag {
		tagLabel = "Share Tag: On"
	}
	s.add("settings-share-tag", ui.HitShareTag, tagLabel, box(dr.X+pad, y, dw-2*pad, rowH), -1)
	y += rowH + gap
	timeLabel := "Share From Current Time: Off"
	if st.ShareFromTime {
		timeLabel = "Share From Current Time: On"
	}
	s.add("settings-share-time", ui.HitShareTime, timeLabel, box(dr.X+pad, y, dw-2*pad, rowH), -1)
	y += rowH + gap
	s.add("settings-keys", ui.HitKeys, "Keyboard Shortcuts (F1)", box(dr.X+pad, y, dw-2*pad, rowH), -1)
}

func rectsOverlap(a, b ui.Rect) bool {
	return a.W > 0 && a.H > 0 && b.W > 0 && b.H > 0 &&
		a.X < right(b) && right(a) > b.X &&
		a.Y < bottom(b) && bottom(a) > b.Y
}

func inSettings(l ui.LayoutResult, hit ui.HitRegion) bool {
	if l.SettingsRect.W <= 0 {
		return false
	}
	return hit.Kind == ui.HitTheme || hit.ID == "settings-close" || hit.ID == "settings-account" || hit.ID == "settings-debug" || hit.ID == "settings-light" || hit.ID == "settings-keys" ||
		hit.Kind == ui.HitReplays || hit.Kind == ui.HitShareTag || hit.Kind == ui.HitShareTime || hit.Kind == ui.HitThumbs
}

func sectionTitle(sec ui.NavSection) string {
	switch sec {
	case ui.NavSubscriptions:
		return "Subscriptions"
	case ui.NavHistory:
		return "History"
	case ui.NavWatchLater:
		return "Watch Later"
	case ui.NavSearch:
		return "Search Results"
	case ui.NavOmoi:
		return "Omoi Library"
	default:
		return "Home"
	}
}

func queryFieldText(st *ui.State, placeholder string) (string, bool) {
	if st == nil || st.Query == nil {
		return placeholder, false
	}
	text := st.Query.DisplayText()
	if st.OmniboxOpen {
		runes := []rune(text)
		pos := max(0, min(st.Query.DisplayCaret(), len(runes)))
		out := make([]rune, 0, len(runes)+1)
		out = append(out, runes[:pos]...)
		out = append(out, '|')
		out = append(out, runes[pos:]...)
		return string(out), true
	}
	return first(text, placeholder), false
}

func (s *scene) returnWatchBar(st *ui.State, r ui.Rect) {
	if st == nil || st.View != ui.ViewBrowse || st.Playback.Active == nil || r.W <= 0 || r.H <= 0 {
		s.nowPlaying = ui.Rect{}
		return
	}
	s.nowPlaying = r
	u := s.u
	pad := 8 * u
	bh := min(26*u, r.H-6*u)
	y := r.Y + (r.H-bh)/2
	end := right(r) - pad
	stopW := 52 * u
	pauseW := 58 * u
	retW := 128 * u
	s.add("now-stop", ui.HitStop, "Stop", box(end-stopW, y, stopW, bh), -1)
	end -= stopW + 6*u
	pauseLabel := "Play"
	if st.Playback.Playing {
		pauseLabel = "Pause"
	}
	s.add("now-pause", ui.HitPause, pauseLabel, box(end-pauseW, y, pauseW, bh), -1)
	end -= pauseW + 6*u
	s.add("now-return", ui.HitReturnWatch, "Return to Watch", box(end-retW, y, retW, bh), -1)
}

func inReturnBar(nowPlaying ui.Rect, hit ui.HitRegion) bool {
	return nowPlaying.W > 0 && (hit.ID == "now-return" || hit.ID == "now-pause" || hit.ID == "now-stop")
}

type navLink struct {
	section ui.NavSection
	label   string
}

func (s *scene) nav(r ui.Rect, links ...navLink) {
	gap := 4 * s.u
	width := (r.W - float32(len(links)-1)*gap) / float32(len(links))
	for i, link := range links {
		s.add("nav-"+strconv.Itoa(int(link.section)), ui.HitNav, link.label,
			box(r.X+float32(i)*(width+gap), r.Y, width, r.H), int(link.section))
	}
}

// refresh adds the button that reloads the Browse list. Its label says when
// a list is already loading.
func (s *scene) refresh(st *ui.State, r ui.Rect) {
	label := "Refresh"
	if st.Loading {
		label = "Loading"
	}
	s.add("refresh", ui.HitRefresh, label, r, -1)
}

func selected(st *ui.State) (int, ui.MediaCard) {
	if len(st.Items) == 0 {
		return -1, ui.MediaCard{Title: "No streams"}
	}
	idx := min(max(0, st.SelectedIdx), len(st.Items)-1)
	return idx, st.Items[idx]
}

func active(st *ui.State) ui.MediaCard {
	if st.Playback.Active != nil {
		return *st.Playback.Active
	}
	return ui.MediaCard{Title: "Stage"}
}

func (s *scene) play(id, label string, r ui.Rect, idx int) {
	if idx >= 0 {
		s.add(id, ui.HitCard, label, r, idx)
	}
}

func (s *scene) horizontalShelf(st *ui.State, count int, r ui.Rect) {
	gap := 8 * s.u
	width := (r.W - float32(count-1)*gap) / float32(count)
	maxStart := max(0, len(st.Items)-count)
	s.MaxScrollY = float32(maxStart) * 120 * s.u
	s.ScrollStep, s.ScrollPage = 120*s.u, float32(count)*120*s.u
	start := min(scrollIndex(st.ScrollY, 120*s.u, len(st.Items)), maxStart)
	for slot := 0; slot < count && start+slot < len(st.Items); slot++ {
		i := start + slot
		s.play("tile-"+strconv.Itoa(i), st.Items[i].Title, box(r.X+float32(slot)*(width+gap), r.Y, width, r.H), i)
	}
}

func (s *scene) rowStart(st *ui.State, area ui.Rect, count int, rowH float32) int {
	visible := 1
	if rowH > 0 && area.H > 0 {
		visible = max(1, int((area.H+3*s.u)/rowH))
	}
	maxStart := max(0, count-visible)
	s.MaxScrollY = float32(maxStart) * rowH
	s.ScrollStep, s.ScrollPage = rowH, float32(visible)*rowH
	return min(scrollIndex(st.ScrollY, rowH, count), maxStart)
}

func scrollIndex(offset, step float32, count int) int {
	if count <= 0 || offset <= 0 || step <= 0 || math.IsNaN(float64(offset)) {
		return 0
	}
	return int(min(float32(count-1), offset/step))
}

func (s *scene) rows(st *ui.State, area ui.Rect, indices []int, offset int, rowH float32) {
	for j, i := range indices {
		r := box(area.X, area.Y+float32(j+offset)*rowH, area.W, rowH-3*s.u)
		if bottom(r) > bottom(area)+0.01 {
			break
		}
		s.play("row-"+strconv.Itoa(i), st.Items[i].Title, r, i)
	}
}

func (s *scene) upNext(st *ui.State, r ui.Rect) {
	height := 46 * s.u
	for i := range min(2, len(st.UpNext)) {
		row := box(r.X, r.Y+float32(i)*(height+4*s.u), r.W, height)
		if bottom(row) > bottom(r)+0.01 {
			break
		}
		s.add("up-next-"+strconv.Itoa(i), ui.HitUpNext, st.UpNext[i].Title, row, i)
	}
}

func (s *scene) watchOmnibox(st *ui.State) {
	if st.OmniboxOpen {
		u := s.u
		s.query("watch-query", "Search YouTube or paste URL...", box(s.dock.X+10*u, s.dock.Y+4*u, s.dock.W-20*u, 38*u))
	}
}

func rgb(v uint32) ui.Color {
	return ui.Color{R: float32(v>>16&255) / 255, G: float32(v>>8&255) / 255, B: float32(v&255) / 255, A: 1}
}

func alpha(c ui.Color, a float32) ui.Color {
	c.A = a
	return c
}

type family struct{ name, fallback string }
type skin struct {
	background, panel, ink, muted, accent, rim uint32
	body, display                              family
	radius                                     float32
	button                                     buttonStyle
}

type buttonStyle uint8

const (
	glass buttonStyle = iota
	copper
	xp
	pc98
)

type painter struct {
	*ui.DrawCtx
	st   *ui.State
	res  *resources
	skin skin
	u    float32
}

func makePainter(ctx *ui.DrawCtx, st *ui.State, r *resources, skin skin) painter {
	if st.HighContrast {
		skin.background, skin.panel, skin.ink, skin.muted, skin.accent, skin.rim = 0x000000, 0x000000, 0xffffff, 0xffffff, 0xfef48c, 0xffffff
	}
	return painter{ctx, st, r, skin, r.frame.u}
}

func (p painter) backdrop(shader string, phase float32) {
	p.Clear(rgb(p.skin.background))
	if p.st.HighContrast {
		return
	}
	if p.st.ReducedMotion {
		phase = 0
	}
	_ = p.DrawShaderBackground(shader, p.res.frame.full, phase)
}

func (p painter) text(s string, r ui.Rect, size float32, color uint32) {
	p.write(s, r, size, color, p.skin.body, 400, ui.AlignLeft, false)
}

func (p painter) center(s string, r ui.Rect, size float32, color uint32) {
	p.write(s, r, size, color, p.skin.body, 600, ui.AlignCenter, false)
}

func (p painter) heading(s string, r ui.Rect, size float32, color uint32) {
	p.write(s, r, size, color, p.skin.display, 700, ui.AlignLeft, false)
}

func (p painter) write(s string, r ui.Rect, size float32, color uint32, font family, weight uint16, align ui.TextAlign, italic bool) {
	if p.st.HighContrast {
		color = p.skin.ink
	}
	name := font.fallback
	if p.res.customFonts {
		name = nativeFontFamily(font.name)
	}
	p.DrawText(s, r, rgb(color), ui.TextStyle{Family: name, Fonts: p.res.fonts, Size: min(size*p.u, r.H*0.74),
		Weight: weight, Align: align, Italic: italic, TabularNums: true, Ellipsis: true})
}

func (p painter) gradient(r ui.Rect, horizontal bool, colors ...uint32) {
	if p.st.HighContrast {
		p.FillRect(r, rgb(p.skin.panel))
		return
	}
	stops := make([]ui.GradientStop, 0, len(colors))
	for i, c := range colors {
		stops = append(stops, ui.GradientStop{Position: float32(i) / float32(len(colors)-1), Color: rgb(c)})
	}
	end := ui.Point{X: r.X, Y: bottom(r)}
	if horizontal {
		end = ui.Point{X: right(r), Y: r.Y}
	}
	p.FillLinearGradient(r, ui.Point{X: r.X, Y: r.Y}, end, stops)
}

func (p painter) panel(r ui.Rect, color uint32, radius float32) {
	if p.st.HighContrast {
		color = p.skin.panel
	}
	p.FillRoundedRect(r, radius*p.u, rgb(color))
	p.StrokeRoundedRect(r, radius*p.u, rgb(p.skin.rim), max(1, p.u))
}

func (p painter) frost(r ui.Rect, tint uint32, opacity, radius float32) {
	if p.st.HighContrast {
		p.panel(r, p.skin.panel, radius)
		return
	}
	_ = p.DrawBlurRect(r, 10*p.u)
	p.FillRoundedRect(r, radius*p.u, alpha(rgb(tint), opacity))
	p.StrokeRoundedRect(r, radius*p.u, alpha(rgb(p.skin.rim), 0.75), max(1, p.u))
}

func (p painter) rule(x, y, w float32, color uint32) {
	if w > 0 {
		p.DrawLine(ui.Point{X: x, Y: y}, ui.Point{X: x + w, Y: y}, rgb(color), max(1, p.u))
	}
}

func (p painter) buttons(l ui.LayoutResult) {
	for _, hit := range l.Hits {
		switch {
		case hit.Kind == ui.HitSeek || hit.Kind == ui.HitVolume:
			continue
		case strings.HasPrefix(hit.ID, "row-") || strings.HasPrefix(hit.ID, "tile-") || strings.HasPrefix(hit.ID, "up-next-"):
			continue
		}
		p.buttonFace(hit)
	}
}

func (p painter) buttonFace(hit ui.HitRegion) {
	r, u := hit.Rect, p.u
	selected := hit.ID == p.st.ActiveTheme ||
		hit.Kind == ui.HitNav && hit.ItemIdx == int(p.st.Section) ||
		hit.Kind == ui.HitSettings && hit.ID != "settings-close" && p.st.SettingsOpen
	hover := hit.ID == p.st.HoveredHit
	closeBtn := hit.Kind == ui.HitWinClose || hit.ID == "settings-close"
	fill := p.skin.panel
	switch p.skin.button {
	case xp:
		special := hit.ID == "launch" || hit.ID == "watch-library"
		switch {
		case special && !p.st.HighContrast:
			p.FillRoundedRect(r, r.H/2, rgb(0x286b27))
			p.StrokeRoundedRect(r, r.H/2, rgb(0x8ed650), u)
		case closeBtn && !p.st.HighContrast:
			p.FillRoundedRect(r, 3*u, rgb(0xc13a22))
			p.StrokeRoundedRect(r, 3*u, rgb(0x8e2b19), u)
		case selected && !p.st.HighContrast:
			p.gradient(r, false, 0x8663db, 0x6844be, 0x5332a3)
			p.StrokeRoundedRect(r, 3*u, rgb(0x3d217f), u)
		default:
			p.gradient(r, false, 0xffffff, 0xfcf9ef, 0xd8d2c1)
			p.StrokeRoundedRect(r, 3*u, rgb(p.skin.rim), u)
		}
	case copper:
		if closeBtn && hover && !p.st.HighContrast {
			p.gradient(r, false, 0x8a3629, 0x521d16, 0x2e110d)
			p.StrokeRoundedRect(r, 3*u, rgb(0xe07058), u)
		} else {
			p.gradient(r, false, 0x784c33, 0x3d271c, 0x281b15)
			p.StrokeRoundedRect(r, 3*u, rgb(p.skin.rim), u)
			p.rule(r.X+3*u, r.Y+2*u, r.W-6*u, p.skin.rim)
		}
	case pc98:
		p.FillRect(box(r.X+2*u, r.Y+2*u, r.W, r.H), rgb(0x080611))
		if closeBtn {
			fill = 0x7a2348
		} else if selected || hover {
			fill = 0x56361e
		}
		p.panel(r, fill, 0)
		p.rule(r.X+u, r.Y+u, r.W-2*u, p.skin.rim)
	default:
		if closeBtn && hover && !p.st.HighContrast {
			fill = 0x5c1830
		} else if selected || hover {
			fill = p.skin.background
		}
		p.panel(r, fill, p.skin.radius)
	}
	if selected || hover || hit.ID == p.st.FocusedHit {
		color := p.skin.accent
		if p.skin.button == xp {
			color = p.skin.rim
		}
		p.StrokeRoundedRect(inset(r, u, u), p.skin.radius*u, rgb(color), 1.5*u)
	}
	label, color := hit.Label, p.skin.ink
	if p.skin.button == xp && (hit.ID == "launch" || hit.ID == "watch-library" || closeBtn || selected) {
		color = 0xffffff
	}
	if hit.Kind == ui.HitWinMin || hit.Kind == ui.HitWinMax || hit.Kind == ui.HitWinClose || hit.ID == "settings-close" {
		kind := hit.Kind
		if hit.ID == "settings-close" {
			kind = ui.HitWinClose
		}
		p.drawWindowGlyph(r, kind, color)
		return
	}
	if hit.Kind == ui.HitSearchSubmit && r.W < 46*u {
		p.drawVectorIcon("search", inset(r, 5*u, 5*u), color, p.skin.accent, p.skin.button == pc98)
		return
	}
	if hit.Kind == ui.HitOmnibox {
		active := false
		label, active = queryFieldText(p.st, hit.Label)
		if active {
			p.StrokeRoundedRect(inset(r, u, u), p.skin.radius*u, rgb(p.skin.accent), 2*u)
			p.write(label, inset(r, 8*u, 0), 12, p.skin.ink, p.skin.body, 600, ui.AlignLeft, false)
			return
		}
	}
	p.center(label, inset(r, 3*u, 0), 12, color)
}

func (p painter) drawWindowGlyph(r ui.Rect, kind string, color uint32) {
	u := p.u
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	s := min(r.W, r.H) * 0.24
	stroke := max(1, 1.4*u)
	c := rgb(color)
	switch kind {
	case ui.HitWinMin:
		p.DrawLine(ui.Point{X: cx - s, Y: cy + s*0.35}, ui.Point{X: cx + s, Y: cy + s*0.35}, c, stroke)
	case ui.HitWinMax:
		p.StrokeRect(box(cx-s, cy-s, 2*s, 2*s), c, stroke)
	case ui.HitWinClose:
		p.DrawLine(ui.Point{X: cx - s, Y: cy - s}, ui.Point{X: cx + s, Y: cy + s}, c, stroke)
		p.DrawLine(ui.Point{X: cx + s, Y: cy - s}, ui.Point{X: cx - s, Y: cy + s}, c, stroke)
	}
}

func (p painter) drawVectorIcon(name string, r ui.Rect, ink, accent uint32, pc bool) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	u := p.u
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	sz := min(r.W, r.H) * 0.72
	stroke := max(1, 1.4*u)
	radiusMul := float32(1)
	if pc {
		radiusMul = 0
	}
	switch name {
	case "play":
		leftX, width := cx-sz*0.32, sz*0.76
		steps := max(6, int(width))
		for i := 0; i < steps; i++ {
			t := (float32(i) + 0.5) / float32(steps)
			barH := max(1, sz*0.86*(1-t))
			p.FillRect(box(leftX+t*width, cy-barH/2, max(1, width/float32(steps)+0.6), barH), rgb(ink))
		}
	case "home":
		c := rgb(ink)
		p.DrawLine(ui.Point{X: cx - sz*0.44, Y: cy - sz*0.02}, ui.Point{X: cx, Y: cy - sz*0.44}, c, stroke)
		p.DrawLine(ui.Point{X: cx, Y: cy - sz*0.44}, ui.Point{X: cx + sz*0.44, Y: cy - sz*0.02}, c, stroke)
		p.StrokeRect(box(cx-sz*0.30, cy-sz*0.02, sz*0.60, sz*0.46), c, stroke)
		p.FillRect(box(cx-sz*0.09, cy+sz*0.16, sz*0.18, sz*0.28), rgb(accent))
	case "history":
		ring := box(cx-sz*0.42, cy-sz*0.42, sz*0.84, sz*0.84)
		p.StrokeRoundedRect(ring, sz*0.42*radiusMul, rgb(ink), stroke)
		p.DrawLine(ui.Point{X: cx, Y: cy}, ui.Point{X: cx, Y: cy - sz*0.26}, rgb(accent), stroke)
		p.DrawLine(ui.Point{X: cx, Y: cy}, ui.Point{X: cx + sz*0.22, Y: cy + sz*0.06}, rgb(accent), stroke)
	case "search":
		lens := box(cx-sz*0.42, cy-sz*0.42, sz*0.60, sz*0.60)
		p.StrokeRoundedRect(lens, sz*0.30*radiusMul, rgb(ink), stroke)
		p.DrawLine(ui.Point{X: cx + sz*0.08, Y: cy + sz*0.08}, ui.Point{X: cx + sz*0.44, Y: cy + sz*0.44}, rgb(ink), stroke*1.25)
	case "gear":
		for i := 0; i < 8; i++ {
			angle := float64(i) * math.Pi / 4
			sin, cos := math.Sincos(angle)
			p.DrawLine(
				ui.Point{X: cx + sz*0.26*float32(cos), Y: cy + sz*0.26*float32(sin)},
				ui.Point{X: cx + sz*0.44*float32(cos), Y: cy + sz*0.44*float32(sin)},
				rgb(ink), stroke*1.1,
			)
		}
		p.StrokeRoundedRect(box(cx-sz*0.28, cy-sz*0.28, sz*0.56, sz*0.56), sz*0.28*radiusMul, rgb(ink), stroke)
		p.FillRoundedRect(box(cx-sz*0.10, cy-sz*0.10, sz*0.20, sz*0.20), sz*0.10*radiusMul, rgb(accent))
	case "keys":
		p.StrokeRoundedRect(box(cx-sz*0.46, cy-sz*0.30, sz*0.92, sz*0.60), sz*0.08*radiusMul, rgb(ink), stroke)
		for row := 0; row < 2; row++ {
			y := cy - sz*0.16 + float32(row)*sz*0.20
			for col := 0; col < 4; col++ {
				x := cx - sz*0.34 + float32(col)*sz*0.18 + float32(row)*sz*0.04
				p.FillRect(box(x, y, sz*0.11, sz*0.11), rgb(accent))
			}
		}
	case "stop":
		p.FillRect(box(cx-sz*0.30, cy-sz*0.30, sz*0.60, sz*0.60), rgb(ink))
	case "folder":
		p.FillRect(box(cx-sz*0.44, cy-sz*0.36, sz*0.36, sz*0.15), rgb(accent))
		p.FillRect(box(cx-sz*0.44, cy-sz*0.22, sz*0.88, sz*0.58), rgb(ink))
		p.StrokeRect(box(cx-sz*0.44, cy-sz*0.22, sz*0.88, sz*0.58), rgb(accent), max(1, stroke*0.7))
	case "fullscreen":
		arm := sz * 0.28
		l, t, r2, b := cx-sz*0.44, cy-sz*0.36, cx+sz*0.44, cy+sz*0.36
		c := rgb(ink)
		p.DrawLine(ui.Point{X: l, Y: t}, ui.Point{X: l + arm, Y: t}, c, stroke)
		p.DrawLine(ui.Point{X: l, Y: t}, ui.Point{X: l, Y: t + arm}, c, stroke)
		p.DrawLine(ui.Point{X: r2, Y: t}, ui.Point{X: r2 - arm, Y: t}, c, stroke)
		p.DrawLine(ui.Point{X: r2, Y: t}, ui.Point{X: r2, Y: t + arm}, c, stroke)
		p.DrawLine(ui.Point{X: l, Y: b}, ui.Point{X: l + arm, Y: b}, c, stroke)
		p.DrawLine(ui.Point{X: l, Y: b}, ui.Point{X: l, Y: b - arm}, c, stroke)
		p.DrawLine(ui.Point{X: r2, Y: b}, ui.Point{X: r2 - arm, Y: b}, c, stroke)
		p.DrawLine(ui.Point{X: r2, Y: b}, ui.Point{X: r2, Y: b - arm}, c, stroke)
	}
}

func (p painter) highlight(hit ui.HitRegion) {
	if hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit ||
		hit.Kind == ui.HitCard && hit.ItemIdx == p.st.SelectedIdx {
		p.StrokeRect(hit.Rect, rgb(p.skin.accent), 2*p.u)
	}
}

func (p painter) stage(l ui.LayoutResult) {
	r := l.StageRect
	p.FillRect(r, rgb(0x000000))
	p.StrokeRect(inset(r, -p.u, -p.u), rgb(p.skin.rim), p.u)
	if p.st.Transition != nil && !p.st.ReducedMotion && r.W > 0 {
		moving, done := p.st.Transition.Current(p.Now, false)
		if !done {
			p.FillRect(moving, rgb(p.skin.panel))
			p.StrokeRect(moving, rgb(p.skin.accent), 2*p.u)
		}
	}
}

func (p painter) keys(r ui.Rect) {
	if p.st.KeysOpen {
		p.panel(r, p.skin.panel, p.skin.radius)
		p.center("Ctrl+K  Search     Ctrl+,  Settings     F  Fullscreen     L  Loop     S  Share     Tab  Focus     PgUp/PgDn  Scroll     Enter  Activate     Space  Play/Pause     Esc  Back", r, 12, p.skin.ink)
	}
}

func (p painter) drawReturnWatchBar(l ui.LayoutResult) {
	r := p.res.frame.nowPlaying
	if r.W <= 0 || r.H <= 0 || p.st.Playback.Active == nil {
		return
	}
	u := p.u
	switch p.skin.button {
	case xp:
		p.surface(r, p.skin.panel, p.skin.rim, 4, 1)
		p.vertical(inset(r, u, u), 3, []float32{0, .55, 1}, 0xffffff, p.skin.panel, p.skin.background)
	case pc98:
		p.surface(r, 0x1b0e24, msnGold, 0, 2)
	case copper:
		p.gradient(r, false, 0x2a1813, 0x180e0b)
		p.StrokeRoundedRect(r, 4*u, rgb(p.skin.rim), u)
		p.rule(r.X+4*u, r.Y+u, r.W-8*u, p.skin.accent)
	default:
		p.frost(r, p.skin.panel, 0.72, p.skin.radius)
	}
	dotR := box(r.X+10*u, r.Y+(r.H-8*u)/2, 8*u, 8*u)
	p.FillRoundedRect(dotR, 4*u, rgb(p.skin.accent))
	endX := right(r)
	for _, hit := range l.Hits {
		if inReturnBar(r, hit) {
			endX = min(endX, hit.Rect.X-8*u)
			switch {
			case hit.Kind == ui.HitReturnWatch && p.skin.button == xp:
				p.gradient(hit.Rect, false, p.skin.accent, p.skin.rim)
				p.StrokeRoundedRect(hit.Rect, 3*u, rgb(p.skin.rim), u)
				p.center(hit.Label, inset(hit.Rect, 4*u, 0), 12, 0xffffff)
			case hit.Kind == ui.HitReturnWatch && p.skin.button == pc98:
				p.FillRect(box(hit.Rect.X+2*u, hit.Rect.Y+2*u, hit.Rect.W, hit.Rect.H), rgb(0))
				p.surface(hit.Rect, msnGold, msnMint, 0, 2)
				p.write(hit.Label, inset(hit.Rect, 4*u, 0), 12, msnPlum, p.skin.display, 700, ui.AlignCenter, false)
			case hit.Kind == ui.HitReturnWatch && p.st.HighContrast:
				// write draws high-contrast text in skin.ink, so the pill
				// keeps the panel fill and carries the accent as its rim.
				radius := min(8*u, hit.Rect.H/2)
				p.FillRoundedRect(hit.Rect, radius, rgb(p.skin.panel))
				p.StrokeRoundedRect(hit.Rect, radius, rgb(p.skin.accent), 2*u)
				p.center(hit.Label, inset(hit.Rect, 4*u, 0), 12, p.skin.ink)
			case hit.Kind == ui.HitReturnWatch:
				fill := rgb(p.skin.accent)
				p.FillRoundedRect(hit.Rect, min(8*u, hit.Rect.H/2), fill)
				ink := uint32(0x0b0710)
				p.center(hit.Label, inset(hit.Rect, 4*u, 0), 12, ink)
			default:
				p.buttonFace(hit)
			}
			if hit.ID == p.st.HoveredHit || hit.ID == p.st.FocusedHit {
				p.StrokeRoundedRect(hit.Rect, p.skin.radius*u, rgb(p.skin.accent), 1.5*u)
			}
		}
	}
	title := "Now Playing: " + first(p.st.Playback.Active.Title, "Active Stream")
	if endX > r.X+26*u {
		p.write(title, box(r.X+24*u, r.Y, endX-(r.X+24*u), r.H), 12.5, p.skin.ink, p.skin.body, 700, ui.AlignLeft, false)
	}
}

func (p painter) settingsDrawer(l ui.LayoutResult) {
	r := l.SettingsRect
	if !p.st.SettingsOpen || r.W <= 0 || r.H <= 0 {
		return
	}
	u := p.u
	pad := 12 * u
	switch p.skin.button {
	case xp:
		p.FillRoundedRect(box(r.X+3*u, r.Y+3*u, r.W, r.H), 4*u, alpha(rgb(0x221248), .22))
		p.panel(r, 0xfaf9f2, 4)
	case pc98:
		p.FillRect(box(r.X+4*u, r.Y+4*u, r.W, r.H), rgb(0))
		p.panel(r, 0x1b0e24, 0)
	case copper:
		p.panel(r, 0x19100e, 4)
		p.rule(r.X+4*u, r.Y+2*u, r.W-8*u, p.skin.accent)
	default:
		p.frost(r, p.skin.panel, 0.94, p.skin.radius)
	}
	p.heading("Settings", box(r.X+pad, r.Y+pad, r.W-2*pad-28*u, 24*u), 15, p.skin.ink)
	var firstTheme, accountBtn ui.HitRegion
	for _, hit := range l.Hits {
		if !inSettings(l, hit) {
			continue
		}
		if hit.Kind == ui.HitTheme && firstTheme.ID == "" {
			firstTheme = hit
		}
		if (hit.Kind == ui.HitSignIn || hit.Kind == ui.HitSignOut) && accountBtn.ID == "" {
			accountBtn = hit
		}
		p.buttonFace(hit)
	}
	if firstTheme.ID != "" {
		p.write("Theme", box(r.X+pad, firstTheme.Rect.Y-18*u, r.W-2*pad, 15*u), 11, p.skin.muted, p.skin.body, 700, ui.AlignLeft, false)
	}
	if accountBtn.ID != "" {
		label := "Account"
		if p.st.SignedIn && p.st.AccountName != "" {
			label = "Account (" + p.st.AccountName + ")"
		}
		p.write(label, box(r.X+pad, accountBtn.Rect.Y-18*u, r.W-2*pad, 15*u), 11, p.skin.muted, p.skin.body, 700, ui.AlignLeft, false)
	}
	for _, hit := range l.Hits {
		if hit.ID == "settings-debug" && p.st.DebugMode || hit.ID == "settings-light" && p.st.LightMode {
			p.StrokeRoundedRect(inset(hit.Rect, u, u), p.skin.radius*u, rgb(p.skin.accent), 1.5*u)
		}
	}
}

func (p painter) titleAndBadges(item ui.MediaCard, r ui.Rect, titleSize float32) {
	u := p.u
	badgeW := min(240*u, r.W*0.36)
	p.heading(item.Title, box(r.X, r.Y, r.W-badgeW-10*u, r.H), titleSize, p.skin.ink)
	p.center(details("mpv", first(item.Res, item.Spec), item.VCodec, item.Bitrate), box(right(r)-badgeW, r.Y, badgeW, r.H), 12, p.skin.accent)
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func details(values ...string) string {
	var available []string
	for _, value := range values {
		if value != "" {
			available = append(available, value)
		}
	}
	return strings.Join(available, "  /  ")
}

func sourceURL(item ui.MediaCard) string { return first(item.ShortURL, item.URL) }

// whenLabel is the upload or stream date as YouTube words it, or for a video
// only a history knows, the day it was last watched.
func whenLabel(item ui.MediaCard) string {
	if item.Published != "" {
		return item.Published
	}
	if item.WatchedAt > 0 {
		return "Watched " + time.Unix(item.WatchedAt, 0).Format("2 Jan 2006")
	}
	return ""
}

// cardFacts is a card's date and where it came from (YouTube, Omoi or both).
func cardFacts(item ui.MediaCard) string { return dot(whenLabel(item), item.Origin) }

func (p painter) source(item ui.MediaCard, r ui.Rect, channel, url uint32) {
	p.center(item.Channel, box(r.X, r.Y, r.W, r.H/2), 14, channel)
	p.center(sourceURL(item), box(r.X, r.Y+r.H/2, r.W, r.H/2), 12, url)
}

func timecode(seconds float64) string {
	total := int(max(0, seconds))
	if total >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", total/3600, total/60%60, total%60)
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

func fraction(value float64) float32 {
	if math.IsNaN(value) {
		return 0
	}
	return float32(max(0, min(1, value)))
}

func (p painter) sliders(l ui.LayoutResult, track uint32, colors ...uint32) {
	u := p.u
	for _, slider := range []struct {
		rect   ui.Rect
		value  float32
		volume bool
	}{
		{l.SeekBar, fraction(p.st.Playback.PositionSec / p.st.Playback.DurationSec), false},
		{l.VolumeBar, fraction(float64(p.st.Playback.VolumePct) / 100), true},
	} {
		r := slider.rect
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		if slider.volume && p.st.Playback.Muted {
			slider.value = 0
		}
		y := r.Y + r.H/2
		if p.st.HighContrast {
			track = p.skin.rim
		}
		p.FillRoundedRect(box(r.X, y-2*u, r.W, 4*u), p.skin.radius*u, rgb(track))
		progress := box(r.X, y-3*u, r.W*slider.value, 6*u)
		p.gradient(progress, true, colors...)
		if p.st.HighContrast {
			p.FillRect(progress, rgb(p.skin.accent))
		}
		knobW, knobH := 10*u, 12*u
		if p.skin.button == copper {
			knobW, knobH = 14*u, 17*u
		}
		x := r.X + r.W*slider.value
		knob := box(x-knobW/2, y-knobH/2, knobW, knobH)
		p.FillRoundedRect(knob, p.skin.radius*u/2, rgb(p.skin.accent))
		p.StrokeRoundedRect(knob, p.skin.radius*u/2, rgb(p.skin.rim), u)
		if slider.volume {
			p.text("Vol "+strconv.Itoa(int(slider.value*100+0.5))+"%", box(r.X-61*u, r.Y, 53*u, r.H), 11, p.skin.muted)
		} else {
			p.center(timecode(p.st.Playback.PositionSec), box(r.X-43*u, r.Y, 38*u, r.H), 10, p.skin.ink)
			p.center(timecode(p.st.Playback.DurationSec), box(right(r)+5*u, r.Y, 38*u, r.H), 10, p.skin.ink)
		}
		id := "seek"
		if slider.volume {
			id = "volume"
		}
		if p.st.FocusedHit == id {
			p.StrokeRect(r, rgb(p.skin.accent), u)
		}
	}
}
