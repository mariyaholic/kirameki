# Kirameki architecture

Updated 2026-12-06 for the playback polish on `feat/in-window-player`.

## 0. The launcher this replaced

Before commit `ac702ad`, `kirameki.exe` was a launcher. A bookmarklet turned the
current YouTube tab into a `kirameki:` URL; the launcher validated it, started
yt-dlp through mpv with an H.264-first format selector, and exited. A second
invocation wrote `loadfile` to the mpv named pipe, so the player window was
reused.

| Cost | Where it showed |
|---|---|
| The browser tab loaded the watch page and could start an AV1 stream before the button was pressed | decode and tab memory were paid first |
| Two surfaces, browser and player | every video was a context switch |
| Kirameki did not know what was playing | no presence, no history shelf |
| YouTube-only link parser | every other site was refused |

Measured on the owner's machine with yt-dlp 2026.11.23: YouTube lists `avc1`
formats up to 1920x1080p60 (`299`, `312`).

## 1. Current design

```
┌──────────────────────────── Kirameki window (WebView2) ────────────────────────────┐
│  shelf: Continue (Omoi) · search (yt-dlp ytsearch) · paste box · "YouTube" button   │
│                                                                                     │
│  watch link (click, middle click, window.open, history)  ──►  #play=<url>  ──►  page │
│  the local page enters the watch view and sends its stage rectangle                 │
│  ┌──────────────────────────── stage ────────────────────────────┐                  │
│  │        mpv draws here, through --wid=<child window>           │                  │
│  └───────────────────────────────────────────────────────────────┘                  │
│  pause · seek · stop (HTML, below the stage)                                        │
│                                                                                     │
│  YouTube pages: browser playback and progressive stream requests blocked             │
└─────────────────────────────────────────────────────────────────────────────────────┘
          │ mpv state, one read per poll                       │ history (omoi export)
          ▼                                                    ▼
   now-playing.json  ──►  Yozora card              %LOCALAPPDATA%\omoi\history.sqlite
   Discord card (only with discord_app_id)
```

1. The injected `watch.js` sends watch links to the local page as
   `#play=<url>` on click, middle click, `window.open`, `pushState`,
   `replaceState` and `popstate`. Clicks resolve SVG anchors through
   `href.baseVal`. A typed or fully loaded watch address follows the same path
   at `DOMContentLoaded`. The local page opens the watch view and places the
   stage before requesting playback.
2. On YouTube pages, `watch.js` suppresses media capability checks and blocks
   playback and progressive stream requests. It intercepts media and source
   URL assignments, `fetch` and `XMLHttpRequest` for `blob:` and
   `googlevideo.com` URLs, including subdomains. It allows the
   `googlevideo.com` path `/generate_204`. See §7 of `docs/state-machines.md`
   for the individual hooks.
3. The shell creates one hidden child window and gives its handle to mpv with
   `--wid`. The page measures the stage in physical pixels and updates its
   placement on stage size or DPI changes, including fractional scaling. The
   page supplies the controls with `force-window` and mpv's on-screen
   controller turned off.
4. A second launch posts its link to the running window. The shell opens the
   watch view for embedded playback, and the page gives it eight seconds to
   open. If the post fails or the window is closing, the second launch hands
   the link to an open mpv or starts one. Without the WebView2 runtime, the
   first run asks before downloading mpv and yt-dlp, then plays with no window.
   The decisions behind this are in `docs/adr-0001-shell-and-presence.md`.
5. Closing the window removes `window.json` immediately and ends embedded
   playback. The shell releases the single-instance slot before the monitor
   checks for another owner. The monitor can continue following standalone
   playback after close.

State machines and their checks: `docs/state-machines.md`.

## 2. Components

| Package | Job |
|---|---|
| `internal/platform` | address → site, id and canonical URL for twelve sites |
| `internal/mpv` | `mpv.conf`, command line, pipe hand-off, one-connection IPC client |
| `internal/host` | the child window mpv draws into, positioned from the page's stage rectangle |
| `internal/omoi` | watch history through `omoi export --json`, in the background |
| `internal/presence` | `now-playing.json` writer and the Discord IPC client |
| `internal/shell` | loopback page, WebView2 window, injected `watch.js`, launch paths, monitor |
| `internal/engines` | download and update mpv and yt-dlp from their GitHub releases |
| `internal/winsys` | `kirameki:` protocol, clipboard, message boxes, single-instance slot |

Dependencies: the standard library, `golang.org/x/sys`, `bodgit/sevenzip` for
mpv's `.7z` release, and `jchv/go-webview2`, which loads `WebView2Loader.dll`
through `go-winloader` without cgo. Omoi is read through its own CLI, so no
SQLite driver is linked.

The mpv pipe client serialises one request and its reply at a time. A Windows
named pipe opened through `os.OpenFile` blocks a write while a read on the same
handle is pending, so a background reader and a writer deadlock. `internal/mpv`
therefore writes a request and reads its own reply in the same goroutine; the
tests in `internal/mpv/conn_test.go` cover a whole state read, an error reply,
a timeout and a stale reply.

### 2.1 Codec ladder

One selector for every site, `avc1` first, capped at 1080p (`mpv.Ladder`):

```
bv*[height<=?1080][vcodec^=avc1]+ba[acodec^=mp4a]/
bv*[height<=?1080][vcodec^=avc1]+ba/
b[height<=?1080][vcodec^=avc1]/
bv*[height<=?1080][vcodec!^=av01]+ba/
b[height<=?1080][vcodec!^=av01]/
b[height<=?1080][ext=mp4]/
b[height<=?1080]/b
```

The `[ext=mp4]` rung is for sites whose formats carry no codec in yt-dlp's
metadata (Internet Archive, Twitch clips, Kick, Odysee, Rumble, Facebook).
Without it Internet Archive gave a Theora `.ogv`, which only the CPU decodes;
ffprobe shows the MP4s on those sites are H.264.

Light Playback (Settings) adds the same ladder capped at 480p plus
`--demuxer-max-bytes=16MiB --demuxer-max-back-bytes=4MiB` after the normal
arguments, and sets the same values as properties on an open mpv, so the next
video uses them.

Replays (Settings) are set per video, before mpv loads it: `loop-file=no`,
and with Keep a Copy `cache-on-disk=yes`, `demuxer-cache-dir` under
`%LOCALAPPDATA%\Kirameki\cache\mpv` and `demuxer-max-back-bytes` up to
1 GiB (`mpv.ReplayProps`). The size leaves 1 GiB free on the drive, and below
128 MiB the cache is not used. Loop sets `loop-file=inf` on the open mpv. A
loop inside the back buffer seeks in the cache instead of fetching again.

`hwdec=auto-safe` in `mpv.conf` lets mpv decode on the graphics chip.

### 2.2 Sites and H.264 availability

The parser accepts links from twelve sites, and every one goes through the
ladder above. Measured on 2026-12-11 with one public sample per site, taken
from yt-dlp's own extractor tests (yt-dlp 2026.08.19 and 2026.12.06; codecs
yt-dlp leaves blank read with ffprobe):

| Site | Accepted links | H.264 | Normal ladder picks | Light ladder picks |
|---|---|---|---|---|
| YouTube, YouTube Music | `/watch`, `/shorts`, `/live`, `/embed`, `/v`, `youtu.be`, playlists | yes (also VP9, AV1) | 720p avc1 (sample's highest H.264) | 480p avc1 |
| Twitch | `/videos/<number>`, clips | yes | 1080p H.264 | 1080p (clip had one rendition) |
| Bilibili | `/video/<id>` | yes (also AV1) | 1080p avc1 | 480p avc1 |
| Vimeo | `/<number>` | yes | 1080p avc1 | 360p avc1 |
| Dailymotion | `/video/<id>` | yes | 1080p avc1 | 480p avc1 |
| Niconico | `/watch/<id>` | yes | 240p avc1 (logged out) | same |
| SoundCloud | track paths (audio only) | not applicable | 96 kbps AAC | same |
| Rumble | one link shape | yes (MP4, codec unlisted) | 1080p MP4 | not measured |
| Odysee | one link shape | yes | 720p H.264 | not measured |
| Streamable | one link shape | yes | 720p h264 | not measured |
| Facebook Watch | one link shape | yes | 400x300 H.264 (logged out) | same |
| Reddit | one link shape | not measured: yt-dlp now asks for a login | | |

Sites outside the parser, probed the same way: TikTok, Instagram, X, Kick,
Bluesky, PeerTube and Internet Archive all serve H.264. The probe script and
its JSON stay outside the repo; one sample per site says what a site offers,
not what every video on it offers.

Limits of the current code:

- `watch.js` intercepts YouTube addresses only. Another site opened inside the
  window plays in WebView2; its links reach mpv through the paste box or a
  `kirameki:` link.
- Search uses `ytsearch`, so search results are YouTube videos.
- Twitch live channels (`twitch.tv/<channel>`) are refused.
- `music.youtube.com` links are named "YouTube", while the site list in the
  window shows "YouTube Music".
- DRM services (Netflix, Prime Video, Disney+, Crunchyroll) are refused before
  mpv sees them, since the parser has no entry for them.

### 2.3 Omoi (history)

Omoi keeps `%LOCALAPPDATA%\omoi\history.sqlite`. Kirameki runs
`omoi.exe export --json` in the background at most once every five minutes,
keeps the newest view per `(platform, external_id)`, and shows the last 24
YouTube videos as **Continue watching**. A state request never waits for the
export. A failed export keeps the earlier rows and is retried after five
minutes. Without Omoi the shelf is empty.

### 2.4 Yozora and Discord

Yozora reads Windows SMTC, and mpv publishes no SMTC session. Two paths carry
mpv playback to Discord:

1. **`%LOCALAPPDATA%\Kirameki\now-playing.json`**, contract version 2, defined
   in `docs/now-playing.md` and pinned by a golden file. Kirameki writes it at
   least every 5 s while mpv is open and removes it when mpv stops, including
   after the window has closed. Yozora's `kirameki` source reads it every 2 s on
   branch `feat/kirameki-sidecar`, whatever Kirameki's own configuration.
2. **Kirameki's own Discord client**, used only when `discord_app_id` is set in
   `config.json`. The card is type Watching with the title, and the channel or
   site name in the state line. A paused card says "Paused" and carries no
   elapsed clock. Failures wait 30 s, doubling to five minutes. An unconfigured
   install runs no connection code.

## 3. Debloat ledger

Measured with `find . -name '*.go' -not -name '*_test.go' | xargs cat | wc -l`
on a `git archive` of each commit. Binary sizes are
`go build -trimpath -ldflags="-H=windowsgui -s -w"` with go1.27.2.

| Commit | Non-test Go | Test Go | html + js | Binary | Modules |
|---|---|---|---|---|---|
| `4bb3f17` launcher baseline | 1,311 | 252 | 61 | 8,545,792 B | 69 |
| `ac702ad` window and presence | 1,893 | 495 | 304 | | |
| `b3845fa` first debloat pass | 1,804 | 427 | 257 | | |
| `033bf21` verification pass | 1,907 | 947 | 279 | | |
| `5a5d7e4` windowless run | 2,016 | 1,058 | 279 | 9,417,728 B | 71 |
| `2d00071` now-playing contract | 2,159 | 1,253 | 281 | | |
| `0b097b3` launch and Discord fixes | 2,235 | 1,389 | 281 | | |
| `4d54f4a` interception | 2,235 | 1,389 | 313 | | |
| `b756c68` shelf off the request path (peak) | 2,247 | 1,515 | 320 | | |
| `7a8c041` route A trim | 2,192 | 1,515 | 320 | 9,439,232 B | 71 |
| `13e77f5` embedded stage and UI pass | 2,298 | 1,557 | 684 | 9,478,144 B | 71 |
| `7c44c34` embedded stage, navigation and desktop fixes | 2,310 | 1,719 | 710 | 9,479,680 B | 71 |

Corrections to earlier records: this ledger previously listed 1,950 lines for
`ac702ad` and 0 test lines at the baseline, and the message of `b3845fa` says
"1,950 -> 1,803". The counts above are re-measured.

The mission asked for a 50% cut after the features landed. On 2026-12-05 the
owner chose route A: keep the window and search, trim the rest. The trim removed
55 lines (2.4% of the 2,247-line peak):

- `winsys.Open` had no caller.
- `presence.Payload`, mpv's package-level `Handoff`, and the shell's `open` and
  `pendingLink` helpers each had one caller and were folded into it.
- `mpv.Conn.State` reads its five properties through one helper and stops after
  the media title when nothing is loaded.
- yt-dlp's update and search use `exec.CommandContext` instead of hand-built
  timers.

`bodgit/sevenzip` stays: Windows 10's bundled `tar.exe` has no LZMA support and
cannot open mpv's `.7z` (this machine's Windows 11 `tar.exe`, bsdtar 3.8.9,
can). The 50% target is not met. Half of the peak is 1,124 lines; reaching it
needs a feature removed, and routes B and C in the ADR describe which.

The owner's next request moved the other way: mpv draws inside the window and
the page was rebuilt to a new interface design. The branch adds
about 120 non-test Go lines and 390 html+js lines, so the cut is further away
than the route A figure. The code it adds is the stage child, its placement, the
seek endpoint, the second-launch post, the serial pipe client, the slot fix and
the waiting handoff; the UI is one page and one stylesheet.

## 4. Verification

Run on this machine, headless, at `7a8c041`, and again on
`feat/in-window-player` on 2026-12-06:

- `go build ./...`, `go vet ./...`, `gofmt -l .` (empty), `go test ./...`
- `go test -race` on `internal/shell`, `internal/presence`, `internal/mpv`,
  `internal/omoi`
- `node --check internal/shell/watch.js` and the Node harness for `watch.js`
- the release build with `-H=windowsgui -s -w`

Earlier revert checks covered heartbeat, mpv-path identity, post-close follow,
second-launch playback, windowless install, Discord retry, the paused card,
`replaceState`, middle click, the original media block, background export and
the failure cache.

### Checked by machine

| Behaviour | Check |
|---|---|
| A watch link becomes one mpv launch with the H.264 ladder after `--` | `TestInterceptedClickLaunchesOnceWithH264Ladder`, `TestFormatPrefersH264AndAvoidsAV1` |
| The injected script redirects watch links from clicks, SVG links, `window.open` and history navigation, including `popstate`. The Node harness also checks repeat clicks, reinjection and `pagehide` | `TestWatchScriptInterception` |
| On YouTube pages the script blocks media capabilities and stream delivery through `src`, attributes, `fetch` and XHR. The harness checks asynchronous XHR failure, allowed requests and local app page exceptions | `TestWatchScriptInterception` |
| A stage enables `--wid`. A standalone launch leaves the watch view closed | `TestLaunchEmbedsWhenStageExists`, `TestLaunchStaysStandaloneWithoutStage` |
| Closing the window quits embedded playback, including a start or repair that finishes launching during close. Standalone playback can continue | `TestWindowCloseEndsEmbeddedPlayback`, `TestWindowCloseLeavesStandalonePlayer`, `TestEmbeddedStartOrRepairQuitsWhenWindowClosesDuringExec` |
| A second launch posts to a running window. A closing window rejects `/api/play` and `Forward` falls back | `TestSecondInstanceForwardsToRunningWindow`, `TestWindowPost`, `TestClosedWindowRejectsPlayAndForwardFallsBack` |
| Served HTML includes the stage binding, transport controls, reduced-motion rule, eight-second `kiramekiWatch` opening state and `watchDPI` listener | `TestPageIsServedWithToken` (source markers) |
| Repeated clicks coalesce, and a later video can use the player that is starting. An invalidated handoff stops waiting, and a timeout falls back to `Play` | `TestRepeatClickWhileLaunchingCoalesces`, `TestSecondClickAfterLaunchIsIgnored`, `TestSecondClickWhileLaunchingHandsOff`, `TestSupersededEmbeddedStartRecordsLaunchForWaitingHandoff`, `TestHandoffSoonAbortsWhenLaunchIsInvalidated`, `TestHandoffTimeoutFallsBackToPlay` |
| Launch cleanup preserves a newer in-flight request for the same URL. A failed start, stop or leave allows immediate replay | `TestEarlierStartCannotClearLaterInflightForSameURL`, `TestStartRetriesImmediatelyAfterPlayError`, `TestStartAfterPlaybackEnds` |
| A newer start, stop, leave or close cancels a repair waiting on the update. Headless follow survives the grace period during the update and allows one retry if it succeeds | `TestRepairAbortsWhenNewVideoStarts`, `TestRepairAbortsAfterStopOrClose`, `TestHeadlessRepairOutlivesGraceAndRetriesAtMostOnce` |
| Stop clears playback state and the sidecar. Pause and seek require mpv, and seek rejects invalid positions | `TestStopClearsPlaybackAndSidecar`, `TestPauseAndSeekRequirePlayer`, `TestSeekRejectsInvalidPositions` |
| Install rejects a concurrent request and starts the queued link once setup finishes | `TestInstallRejectsConcurrentRequestAndLaunchesPending` |
| The mpv pipe client reads a whole state, an error, a timeout and a stale reply | `TestConnReadsAWholeState`, `TestConnReportsAnErrorReply`, `TestConnTimesOutWithoutAReply`, `TestConnSkipsAStaleReply` |
| One Kirameki holds the per-user slot, and a released slot is free again | `TestClaimSlot` |
| Paste box and shelf use the same launch path, with title and channel hints | `TestPasteBoxAndShelfUseTheSameLaunchPath`, `TestPlayHintsFillChannelAndTitle` |
| An open player is reused | `TestHandoffSkipsLaunchWhenAPlayerIsOpen` |
| A second launch with no open player starts one | `TestSecondInstanceStartsPlayerWhenNoneIsOpen` |
| Without WebView2: plays a queued link, asks before installing, reports a run with no link | `TestHeadlessFallbackPlaysWithoutWebView`, `TestHeadlessInstallsMissingEnginesAfterConsent`, `TestHeadlessWithoutLinkReportsMissingWebView` |
| `now-playing.json` bytes, schema, identity, heartbeat while paused, removal after the window closes | `TestSidecarMatchesGolden`, `TestSidecarStampsSchemaAndTime`, `TestIdentityFollowsMpvPath`, `TestPausedVideoKeepsHeartbeat`, `TestWindowCloseFollowsPlayerUntilItStops`, `TestFollowStepsAsideForAnotherInstance`, `TestNowPlayingSidecarTracksState` |
| Discord frames, refusals, the paused card, the app-id gate, retry with back-off | `TestHandshakeAndActivityFrames`, `TestSetReportsDiscordError`, `TestPausedCardSaysPausedAndStopsTheClock`, `TestNoAppIDLeavesDiscordUntouched`, `TestDiscordRetriesWithoutCardChange` |
| One mpv read per poll; one Omoi export per period; failures cached | `TestMonitorReadsOncePerPoll`, `TestRecentNeverWaitsAndExportsOncePerPeriod`, `TestFailedExportIsCachedAndKeepsRows` |
| Unknown links never reach the player | `TestUnknownLinkNeverReachesThePlayer` |

### Manual desktop checklist

`TestWebView2ManualOnly` skips automated execution and points to this checklist.

1. Click a YouTube video, then a different one within 2 s: both play inside the
   Kirameki stage, no watch page, no second top-level window.
2. Resize the window and drag it to a monitor with a different scale: the video
   fills the stage and keeps the video's aspect.
3. Type a `/watch` address into the window; middle-click a video; open a
   channel page with a trailer; hover the home feed. Watch `googlevideo.com`
   traffic in Resource Monitor: no video stream from the window.
4. Pause for longer than the video's remaining time, then resume: the Yozora
   card stays.
5. Close the window while an embedded video plays: the video stops and the card
   clears within a few seconds.
6. With the window open and no player, open a `kirameki:` link: the video plays
   in the window's stage.
7. Run the exe with a video link while the window is open, first with a video
   already playing and then with no player. Check that one player fills the
   stage and the watch view stays open through the 2 s refresh during startup.
   After natural playback end, check that the page returns to browse without
   a startup error.
8. A Twitch VOD and a Vimeo link: plain Yozora cards that link to the video.
9. With `discord_app_id` set, start Discord after the video: the card appears.
10. A Windows user without the WebView2 runtime: the first run asks, installs,
    plays.

### Desktop run, 2026-12-06

This partial run used `7c44c34`, the installed mpv, yt-dlp 2026.11.23 and
`WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9222`.

- A click on a watch link on `https://www.youtube.com/` inside the window
  returned to the local watch view and played `aqz-KE-bpKQ` in the stage. The
  window tree showed one top-level Kirameki window, a `Static` stage of
  711x400, and mpv as its child; no separate mpv top-level window existed.
- A watch URL loaded directly (the typed/full-load route) was replaced by the
  local watch view and played the same video.
- Two plays 400 ms apart ended with one mpv process and the second video.
- Resize from 1120x780 to 900x700: the stage went 711x400 to 569x320 and the
  mpv child followed exactly.
- Pause: `paused:true`, position 1.58 s in the view. Seek to 50%: position
  317.5 s. `now-playing.json` carried both, and the title once mpv loaded.
- A second launch with a link: exit 0, one window, one mpv, the new video in the
  same stage.
- A `kirameki:` link: the same mpv process replaced the video, one window.
- A SoundCloud link: sidecar platform `SoundCloud`, title `Flickermood`,
  position advancing.
- Close: the process exited, `window.json` and `now-playing.json` were removed,
  and mpv was gone.

The playback polish still needs a desktop rerun, including a cold second
launch, natural playback end and a close during startup. Open parts of the
earlier checklist include a mixed-DPI monitor move (one display was available),
middle-click and stream traffic checks for hover previews and channel trailers,
a pause longer than the remaining duration with the Yozora card visible,
opening a `kirameki:` link with no player, a Twitch VOD, Discord, and first run
on a machine without WebView2. The installed Yozora build lacked the `kirameki`
source. The parser accepts Vimeo links, and yt-dlp requested a signed-in Vimeo
session for every public ID tried. Vimeo playback remains unverified.

## 5. Open questions and limitations

- **The stage is a native surface.** The page cannot draw over it, round its
  corners or cast a shadow across it, so the player frame is square and its
  controls sit below the picture. mpv's own fullscreen fills the child
  rectangle, not the monitor. A borderless window owned by Kirameki would lift
  both limits and is the natural next route.
- **A refused `--wid` is not separated from a broken video.** mpv reports both
  through its exit path; the existing repair retries yt-dlp. The manual run in
  §4 is what catches a machine where the child cannot host the video.
- **NavigationStarting.** go-webview2 keeps the `Chromium` object that carries
  WebView2 events in an unexported field, so the hook cannot be reached through
  its API. On 2026-12-05 the owner chose to keep the injected script over
  reflection, a window host of Kirameki's own or a fork (ADR-0001). A typed or
  fully loaded watch address therefore loads before the local page replaces it;
  the media block keeps it from streaming video.
- **Fatal exits inside go-webview2.** Its environment and controller callbacks
  call `log.Fatalf` on failure. The common missing-runtime case is caught first
  by the loader check; other failures still end the process without a message.
- **Vimeo asks for a session.** This yt-dlp build refuses every Vimeo ID tried
  without cookies. The site is accepted by the parser; playback needs a signed-in
  yt-dlp, which the README's limits already cover.
- **Yozora's panel check** (`scripts/check-ui.cjs`) needs Playwright, which is
  not installed here.

## 6. Risks

- **WebView2 runtime.** Present on Windows 10 and 11 through Edge. Without it,
  playback continues with no window.
- YouTube address changes can require updates to `watch.js` and
  `internal/platform`. The media block depends on the playback APIs and stream
  URLs described in §7 of `docs/state-machines.md`.
- **Terms of service.** Streams come through yt-dlp, as before. The window shows
  YouTube's own pages.
- **Discord application identity.** Kirameki's own card needs a registered
  application id; Yozora's card needs none.
