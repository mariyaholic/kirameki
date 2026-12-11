# ADR-0002: replace the WebView2 window with a native Direct2D shell and a built-in YouTube client

Date: 2026-12-07
Status: accepted (2026-12-07). Supersedes the window half of ADR-0001; the `now-playing.json` presence contract in ADR-0001 stays.

## Question

The v3 UI prototypes (`docs/ui-architecture.md`) settled on five themes. Can Kirameki draw them natively in Go, keep only the chosen theme in memory, and browse YouTube signed in without carrying a browser engine for the whole session?

## Owner picks

1. Renderer: Go on Win32 with Direct2D, DirectWrite and D3D11. No Rust, no WebView2 for drawing.
2. YouTube browsing is part of the app: search, home, subscriptions, channels, playlists, related videos and watch history, drawn by Kirameki in the active theme.
3. The account stays signed in across launches, and the account's history is linked to Omoi automatically.

## Decision

### Process layout

- One `kirameki.exe`. The UI thread owns a top-level window, a D3D11 device, a DXGI flip-model swap chain and a Direct2D device context drawn through DirectComposition.
- `mpv` keeps its own child `HWND` through `--wid`. The stage rectangle comes from Go layout code in physical pixels, so the DPI conversion that `ui.html` does today in JavaScript moves into the layout pass.
- The existing packages stay: `internal/mpv`, `internal/omoi`, `internal/presence`, `internal/host`, `internal/winsys`. `internal/shell` is replaced by `internal/ui` (renderer, layout, input) and `internal/yt` (YouTube client).

### Themes load one at a time

- A `Theme` interface: `Init(dev)`, `Layout(state, size)`, `Draw(ctx, state, t)`, `Destroy()`.
- Only the saved theme compiles its pixel shaders, allocates its blur and grain surfaces and loads its font files into a DirectWrite custom font collection. The other four exist only as code and embedded font bytes (about 100 KB each, Latin subsets).
- A theme switch calls `Destroy()` on the old theme before `Init()` on the new one. Expected pause: 15 to 40 ms. Memory does not grow with the number of themes visited.

### How each prototype effect is drawn

| Prototype effect | Native implementation |
|---|---|
| Animated aurora, velvet, copper and Aero gradients (`@property` drift) | One HLSL pixel shader per theme, driven by a phase uniform; the same `cycle` lengths as the prototypes |
| `feTurbulence` grain, scanlines, Bayer 2x2 dither | Noise and dither in the same shader pass |
| `backdrop-filter` frosted glass | `D2D1_GAUSSIANBLUR` plus saturation on a copy of the background layer, only under glass panels |
| Variable fonts and tabular numerals | DirectWrite custom font collection, `IDWriteFontFace5` axis values, `tnum` and `lnum` features |
| Custom scrubbers, keycaps, XP bevels, PC-98 0px buttons | Direct2D geometry per theme |
| Card-to-stage view transition | Rectangle interpolation with a cubic-bezier easing over 240 ms; `mpv` is shown after the stage reaches its final rectangle |
| `prefers-reduced-motion` and forced colours | `SPI_GETCLIENTAREAANIMATION` and `SPI_GETHIGHCONTRAST`, read at start and on `WM_SETTINGCHANGE` |
| Ambient motion during playback | Paused while `mpv` plays, so the shader costs nothing during decode |
| Ambient motion while idle (amended 2026-12-11) | Redrawn every 66 ms (about 15 frames a second) and held while another window is in front (`WM_ACTIVATE`); only the card-to-stage transition redraws every 16 ms. Text layouts carry over from one frame to the next, so a redraw of an unchanged screen does not shape every string again. A full redraw every 16 ms with new layouts kept an idle window at about 60% of one core; measured on Intel UHD after the change: 0% in the background, 33% in front with no input |

### Built-in YouTube client (`internal/yt`)

- Data comes from YouTube's InnerTube JSON endpoints (`/youtubei/v1/browse`, `search`, `next`, `player`), the same API yt-dlp uses. Playback still goes through `mpv` and yt-dlp with the H.264 format ladder.
- Thumbnails are fetched over HTTP, decoded with WIC into GPU bitmaps, and kept in a size-capped LRU cache (target 48 MB of VRAM, 200 MB on disk).
- Supported surfaces: Home, Subscriptions, Search, Channel, Playlist, Watch Later, History, and related videos on the watch view. Comments and live chat are out of scope for the first version.

### Persistent sign-in

Google refuses OAuth sign-in inside embedded browsers, and the official YouTube Data API exposes neither the home feed nor watch history and allows about 100 searches a day. The plan therefore keeps Kirameki's own browser session:

1. A sign-in window opens WebView2 on `accounts.google.com` only when no valid session exists. This is the only remaining use of WebView2, and the runtime is unloaded when the window closes.
2. Kirameki reads its own cookies through `ICoreWebView2CookieManager` (its own profile, never a browser's cookie files on disk) and encrypts them with DPAPI for the current Windows user in `%LOCALAPPDATA%\Kirameki\session.bin`.
3. InnerTube requests carry the cookies plus a `SAPISIDHASH` authorisation header. Rotated cookies from `Set-Cookie` and the `RotateCookies` endpoint are written back, so the session survives restarts.
4. An expired or revoked session shows the sign-in window again. "Sign out" deletes `session.bin` and the WebView2 profile.
5. The existing WebView2 profile is probably signed in already; first launch after the change imports it without a prompt.

Risks to accept explicitly: these cookies are a full Google account session, not a YouTube-only token; they are never logged, never written to `now-playing.json`, and never leave the machine. InnerTube is undocumented and changes without notice, the same exposure yt-dlp has.

### Omoi link

- Every play started in Kirameki is reported to YouTube through the `videostatsPlaybackUrl` and `videostatsWatchtimeUrl` pings from the player response, so the account history matches what was watched in `mpv`.
- The Browse home merges the account's History feed with Omoi's local history (`omoi.Recent`), deduplicated by platform and video id, newest first. Non-YouTube plays (SoundCloud, Twitch, others) come only from Omoi.
- Open: whether Omoi should also store account-history rows. That needs an import command in Omoi; until one exists, the merge happens in Kirameki at read time.

## Memory targets (to be measured, not yet measured)

| State | Target |
|---|---|
| Browse, `ember-hifi` / `yahoo-messenger` / `msn-98` active | 25 to 40 MB including thumbnail cache |
| Browse, `uika-velvet` / `ava-aurora` active (blur passes) | 30 to 50 MB |
| Watch, any theme, `mpv` with the 64 MiB demuxer cap | 160 to 300 MB across both processes |
| Sign-in window open | plus 110 to 180 MB until it closes |

ADR-0001 left the WebView2 shell's memory unmeasured. The first native build must measure both shells on the same video with the same `mpv` options.

## Costs

- Text input: the omnibox needs IME composition (`WM_IME_*` / TSF), caret, selection and clipboard.
- Accessibility: WebView2 supplied UI Automation for free; the native shell must expose a UIA tree for buttons, lists and the scrubbers.
- Scrolling with momentum, focus order and keyboard navigation are written by hand.
- Code size grows; ADR-0001's 2,192 non-test Go lines are no longer the comparison point for the UI.

## Build order

1. `internal/ui` core: window, D3D11 / Direct2D / DirectComposition, DPI, input, text input with IME, UIA skeleton. One flat placeholder theme.
2. `mpv` stage on the native layout; the eight-step desktop checklist from `docs/architecture.md` §4 passes again.
3. `internal/yt` signed-out: search, channel, related, thumbnails.
4. Sign-in window, DPAPI session store, cookie rotation, signed-in feeds, playback pings, Omoi merge.
5. Port the owner's first-choice theme with its shader, glass and fonts; then the other four behind the lazy loader.
6. Delete `internal/shell`, `ui.html`, `watch.js` and the go-webview2 drawing path.

## Verification

- `go build ./... && go vet ./... && gofmt -l . && go test ./...`, plus `-race` on `internal/{ui,yt,mpv,omoi,presence,host,winsys}`.
- Golden-image tests: each theme rendered offscreen at 1120x780 and 1.5x, compared against the Playwright v3 renders with a per-pixel tolerance.
- Memory: private working set of every Kirameki process at Browse idle, during 1080p60 playback, and after five theme switches; the last must stay within 2 MB of the first.
- Session: sign in, restart three times, wait for one cookie rotation, restart again; the home feed loads without a prompt each time.
