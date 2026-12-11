# Kirameki UI Redesign Architecture

Status: refined to 5 distinct proposals (`2026-12-07`, removing retired `confluence-press` and `mariyaholic-riso`). Supersedes the plain wireframe experiments rendered in v1/v2.

## 1. Postmortem of v1 and v2 Renders

Visual inspection and owner review of the first two render passes identified four concrete failures that future prototypes must eliminate:

1. **Recycled skeleton**: Changing headers or splitting one side rail left the same `masthead -> search bar -> card grid -> transport bar` layout plastered across all six themes.
2. **Interchangeable sans-serif typography**: Swapping polite geometric/neo-grotesque body fonts (`Epilogue`, `Albert Sans`, `Onest`, `Instrument Sans`, `Schibsted Grotesk`) at uniform `14-15px` sizes flattened hierarchy and made distinct themes read alike.
3. **Flat two-color surfaces**: Solid backgrounds (`#0b0913`, `#f3efe4`, `#070a14`, `#07100d`) had no multi-stop gradients, depth cues, or tactile surface layers, looking like a starter stylesheet compared with `mh-ticker` (`D:\Desktop_Moved\mariyaholic\mh-ticker\THEMES.md`).
4. **Zero motion or atmospheric life**: No animated backgrounds, no surface breathing, and no state transition choreography between Browse and Watch modes.

## 2. Rendering Tiers and Motion System (Adapted from `mh-ticker` for WebView2)

Following `mh-ticker`'s `theme::Kind` + `cycle` architecture, every theme declares both a surface rendering rule (`data-surface-kind`) and an optional animation cycle duration (`--cycle: 8s..24s`):

| Tier (`data-surface-kind`) | Surface Recipe | Animated Behavior (`--cycle`) | Texture Recipe (Zero External Assets) |
|---|---|---|---|
| `still-tactile` | Matte paper, anodized metal, or dark velvet ground with hairline inlays and recessed wells | Subtle 3-stop brightness breath on ground (`oklab`), foreground cards fixed | Inline SVG `feTurbulence` procedural paper/anodized grain (`mix-blend-mode: soft-light`) |
| `atmospheric-ramp` | Multi-stop `oklab` gradient fields (`aurora`, `dusk`, `ocean`, `ember`, `sunset` ramps) with rim-lit glass panels | Continuous GPU-composited `@property` gradient angle/stop drift across `--cycle` | Layered radial aurora blooms + hairline specular top borders (`inset 0 1px 0`) |
| `animated-ambient` | Translucent frosted deck plates floating over deep orbital/nebula mesh layers | Slow multi-node transform drift (`12s-24s`), zero layout thrash, auto-paused on `prefers-reduced-motion: reduce` and option to pause during active `mpv` decode | Soft translucent frost (`backdrop-filter`) + fine ambient noise overlay |
| `graphic-tactile` | High-contrast poster/print or phosphor hardware surface with solid dual-ink shadows | Stepped scanband roll or halftone phase shift (`6s-10s`) while holding contrast steady | CSS repeating halftone dot screens (`radial-gradient`), offset print shadows, machined grooves |

Contrast invariant (inherited from `mh-ticker`): animation moves only background stops and ambient glows. Foreground card fills, primary copy, borders, and status indicators stay fixed so WCAG 2.2 AA (`4.5:1` text, `3:1` UI) holds across every animation phase.

## 3. Five Refined Spatial Topologies (True Structural Divergence)

Each theme owns a genuinely different window geometry inside `1120x780`, instead of sharing one stacked grid:

1. **Velvet Case (`uika-velvet`, redesigned 2026-12-10)**: Browse sets each video in a recessed velvet well with a brass plate (title, channel, running time), six to a page in feed order, the first two in the larger wells; the last page ends on the last video so every page fills the case, and three or fewer videos sit in one centred row of 16:9 wells. The section tabs, account, Settings and window buttons sit on a brass lip along the top of the case, and the search row closes it along the bottom. Watch frames the stage in a gold bezel with an Up Next rail of wells the height of the bezel, a toothed brass seek rail, and one row of keys (Stop first, Fullscreen last) with the channel and link between the transport and the volume. Debug adds a hallmark plate stating format, codecs, decoder and account. Design record: `docs/velvet-redesign/`.
1. **Paper Roll (`uika-paper-roll`, added 2026-12-10)**: The feed runs along a seismograph paper roll between brass rails. Each video is a taped specimen with a handwritten title, and an inked spike in the gap beside it as tall as its running time, with the time written last. A brass needle marks the selected video; scrolling winds the roll. Watch turns the roll into the seek bar: the needle inks a trace up to the playback position. Same fonts and palette as uika-velvet.
2. **Polar Boreal Frosted Cinema (`ava-aurora`)**: Smoked frosted-glass top capsule + panoramic Feature Stage + 5-tile bottom cinema shelf over emerald-cyan-violet northern-lights sky curtains (`rgba(46, 230, 184, 0.50)`, `rgba(56, 201, 232, 0.42)`, `rgba(116, 94, 235, 0.44)`). Watch places an open-sky top bar and `798x449` square `#stage` beside a translucent frosted-glass vertical **Aurora Telemetry & Up Next** wing (demux cache bar graph, hardware decoder stats, and 2 thumbnail Up Next cards) over a bottom emerald-to-violet wave dock with Channel Name + Original Link centered.
3. **Tactile Hi-Fi Chassis (`ember-hifi`)**: Brushed copper-anodized metal faceplates with recessed search trough, engraved hairline seams, split Browse (`395px` left active deck + URL loader, `1fr` right `Omoi Shelf Telemetry` rows showing Channel + Original Link), and machined copper Watch hardware with calibrated `00%..100%` linear fader track, knurled metal fader cap, mechanical bevelled keycaps, and sunken amber Channel Name + Original Link readout well.
4. **Yahoo! Messenger Popout Client (`yahoo-messenger` / `Yahoo! Popout`, adapted from `mariyaholic/msn-popout`)**: Framed light-mode desktop messenger shell floating over a `14s` Aero lilac-sky atmospheric desktop border, purple split-gloss titlebar (`#b1a3dc -> #6542be -> #8459cc`) with moving diagonal sheen, round green Call-style launch pill (`Play Stream` / `Omoi Library`), yellow extractor banner, collapsible Yahoo! Messenger buddy-group stream rows (`YouTube Streams`, `SoundCloud Audio`) with `64x36` framed thumbnails, Channel + Original Link, specs, and native XP/YM bevel `Play` buttons, right putty-grey green-framed WLM avatar + `Stream Telemetry` panel, and signature bottom purple tabs. Watch docks `800x450` `#stage` left of the thumbnail-equipped `Up Next` buddy rail with Channel Name + Original Link centered above the purple seek well.
5. **PC-98 x MSN 7.5 Hybrid (`msn-98`, meshing `mariyaholic/msn-popout` with `mariyaholic.github.io` Study E `mariyaholic-98`)**: Animated `10s` Bayer 2x2 dither desktop (`#120c24`/`#22204a` + stepped crimson/teal horizon sweep + CRT scanlines) under a `#cfd6f4` PC-98 menubar that holds the brand, Settings and the window buttons; there is no bottom taskbar, so the crimson Kirameki window runs to the bottom margin. Messenger Plus! gold hot-track tabs, hard `0px` PC-98 keycap buttons, black CRT rows with `72x40` thumbnails, channel, link, duration and a Play key, a mint-framed preview rail, and the search bar along the bottom of the window. Watch frames the 16:9 stage beside the Up Next rail, with the channel and link above the seek fader.

## 4. Unmistakable Typographic Divergence (Zero Monospace Ban)

**Hard rule**: Zero monospace fonts anywhere (`monospace`, `ui-monospace`, `JetBrains Mono`, `IBM Plex Mono`, `Departure Mono`, `Consolas`, `Courier`, `Cascadia` are banned). Override Astryx `--font-family-code: var(--font-family-body)` and render every timer, duration, and index with `font-variant-numeric: tabular-nums lining-nums`.

Do NOT swap near-identical `14px` sans body faces across themes. Separate themes by **structural voice and display-to-body contrast ratio**:

- **Sculptural + Chamfered Technical (`ava-aurora`)**: Extra-wide sculptural display (`Unbounded Variable`) paired with angular chamfered proportional UI (`Chakra Petch` 500/600).
- **Theatrical Optical + Expressive Grotesk (`uika-velvet`)**: High-softness optical serif (`Fraunces Variable` with expressive `SOFT` / `WONK` axes) paired with `Cormorant Garamond` italic and crisp `Epilogue Variable` at `2.4:1`+ heading-to-body scale ratio.
- **Industrial Hardware (`ember-hifi`)**: Heavy geometric display headings (`Archivo Black` restricted strictly to `>= 1.1rem` titles) paired with clean highly legible `Instrument Sans Variable` across controls, library rows, and telemetry readouts.
- **2000s Desktop IM Chrome (`yahoo-messenger`, from `mariyaholic/msn-popout`)**: Expressive display (`Bricolage Grotesque Variable`) for window chrome, action pills, and pinned stream headlines paired with crisp humanist UI legibility (`Schibsted Grotesk Variable` with `tabular-nums lining-nums`), zero monospace.
- **PC-98 x MSN Bitmap Hybrid (`msn-98`, from `mariyaholic-98` + `msn-popout`)**: Proportional bitmap display (`Pixelify Sans Variable`) paired with tight humanist geometric body (`Archivo Variable` with `tabular-nums lining-nums`), preserving crisp stepped PC-98 window headers with zero monospace.

## 5. Motion, Astryx, and Modern Web Guidance Stack

- **Astryx Foundation (`@astryxdesign/core` + `@layer`)**: Declare cascade layers `@layer reset, astryx-base, astryx-theme, kirameki-tokens, kirameki-textures, kirameki-layout, kirameki-components;`. Map Yozora / `mh-ticker` tokens onto Astryx semantic properties (`--color-accent`, `--color-background-*`, `--color-text-*`, `--font-family-*`, `--radius-*`).
- **Transitions & Native Primitives**:
  - `document.startViewTransition` morphing clicked Browse card thumbnails cleanly into the `#stage` bounds on Watch entry (no fade-pop cuts).
  - `@starting-style` entrance choreography for native `<dialog>` omnibox (`/`) and `popover="auto"` shortcut/extractor trays.
  - Scroll-driven animations (`animation-timeline: scroll()`) for subtle Browse depth parallax where vertical overflow exists.
- **Safety & Media Modes**:
  - `color-scheme: only dark` on `.stage-shell` across all light and dark themes.
  - `accent-color` for native range inputs plus `color-mix(in oklab, ...)` hover states.
  - Strictly obey `@media (prefers-reduced-motion: reduce)` (freezes ambient `--cycle` at phase 0 and disables transitions) and `@media (forced-colors: active)`.

## 6. Hard Invariants and Next-Session Verification Gate

1. **Win32 `--wid` constraint**: `.stage-shell` and `#stage` MUST remain `border-radius: 0px`, `aspect-ratio: 16 / 9`, and 100% free of overlapping HTML/CSS (`overlapCount: 0`). Side-rail Watch layouts (`ava-aurora`, `yahoo-messenger`, `msn-98`) compute stage dimensions from both available width and `100dvb` so the video never shrinks below comfortable 16:9 viewing.
2. **Next-session Playwright audit**:
   - Capture multi-phase renders (`t = 0`, `t = cycle/3`, `t = 2*cycle/3`) for animated themes (matching `mh-ticker`'s `shots` pattern) so drift and gradient sweeps are visually proven.
   - Generate `200%` zoomed texture/typography detail crops alongside full `1120x780` contact sheets.
   - Assert `monoAudit.count === 0`, `statusDotAudit.count === 0`, `customRangeAudit.defaultCount === 0`, `watchSourceAudit.ok === true` (Watch center-bottom telemetry displays active `channel` and `shortUrl`), `astryxAudit.count >= 18`, `overlapCount === 0`, `overflowX === false`, `overflowY === false`, and WCAG contrast >= `4.5:1` / `3:1` at every captured animation phase.
3. **Delivery decision (open)**: Compile a single-file React 19 + `@astryxdesign/core` bundle embedded into Go, or port the winning layered CSS/textures/animations/WOFF2 fonts into Kirameki's zero-build [internal/shell/ui.html](internal/shell/ui.html).
