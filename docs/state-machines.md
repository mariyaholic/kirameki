# State machines

Every implicit state machine in Kirameki on branch `feat/in-window-player` (the
sidecar facts are unchanged from `7a8c041`). "Manual" marks a behaviour only a
desktop run can confirm; the checklist is in `docs/architecture.md` §4.

## 1. Launch dispatch

Code: `main.go:35-68`, `main.go:71-91`, `shell.Run` (`internal/shell/shell.go:366`).

| Input | Next state |
|---|---|
| Argument or `kirameki:` link that parses | queued link |
| No argument, clipboard holds a supported link | queued link |
| No argument, nothing usable on the clipboard | no link |
| Argument that does not parse | message box, exit |
| Another Kirameki holds the slot, link queued | second launch (§4) |
| Another Kirameki holds the slot, no link | exit |
| Slot claimed, WebView2 present | window (§6), with an embedded stage |
| Slot claimed, WebView2 missing, link queued | windowless run (§3) |
| Slot claimed, WebView2 missing, no link | `ErrNoWebView` message, exit |
| Another Kirameki holds the slot, window answers | link posted to its `/api/play` (§4) |

A plain launch reads the clipboard, so a copied video link plays without
pasting. A queued link is played by the page once it loads, through the same
`/api/play` path as a click. Checks: `TestHeadlessFallbackPlaysWithoutWebView`,
`TestHeadlessWithoutLinkReportsMissingWebView`.

## 2. Engine install

Code: `Engines.Ready` and `Engines.Install` (`internal/engines/engines.go:53-74`),
the window's install flag (`shell.go:324-361`), the windowless question
(`shell.go:388-396`).

States: `absent` → `asked` (windowless only) → `downloading` → `ready`, or
`failed`.

- In the window, the banner's button starts the install; a second press while
  one runs gets 409. A link queued during the install plays when it finishes.
- Without a window, the first run asks with an OK/Cancel box. Cancel ends the
  run with nothing downloaded.
- yt-dlp is checked against the release's SHA2-256SUMS before it is moved into
  place; mpv is extracted from the release `.7z`.
- `failed` keeps whatever was already installed and shows the error.

Checks: `TestHeadlessInstallsMissingEnginesAfterConsent`, the engines package
tests.

## 3. Windowless run and the follow loop

See `RunHeadless` and `follow` in `internal/shell/shell.go`.

`follow` checks `keep`, `gone` and the player's state on each poll. The window
keeps `keep` true until close releases the instance slot. `RunHeadless` checks
`repairs > 0` under `App.mu` for `keep`, so a yt-dlp update and its retry can
outlast the idle grace. `gone` reports whether another instance has claimed
the slot in window mode and stays false in headless mode.

| Condition, checked in this order | Effect |
|---|---|
| `keep` | continue, idle count reset |
| `gone` | stop; the new instance owns the sidecar |
| player playing | continue, idle count reset |
| player absent | idle count + 1; stop when it reaches `grace / poll + 1` |

The windowless run uses a 20 s default grace to let mpv start. After a repair
finishes, an absent player gets a fresh grace period because `keep` reset the
idle count. After the window closes, the grace is zero and the first idle poll
ends the follow loop.

`TestHeadlessRepairOutlivesGraceAndRetriesAtMostOnce` covers successful and
failed updates beyond the idle grace. `TestWindowCloseFollowsPlayerUntilItStops`
and `TestFollowStepsAsideForAnotherInstance` cover the window follow loop.

## 4. Handoff and Start

See `Start`, `handoffSoon`, `repair`, `stop`, `endEmbedded` and `Forward` in
`internal/shell/shell.go`, and `Player.Handoff` in `internal/mpv/mpv.go`.

The usual path is `idle` → `in flight` → `handed over`. Stop, page leave and
window close invalidate the current launch generation.

- `Start` checks `App.closed` under `App.mu` before checking for duplicates.
  It coalesces a link equal to `inflight` or to `lastURL` within 1.5 s of
  `lastHand`. If the engines are missing, it queues the link and returns an
  error. Each accepted start increments `App.gen` and records its URL and
  time. Only the matching generation can clear its `inflight` marker on
  return. A failed `Player.Play` also clears `lastURL` and `lastHand` for that
  generation, so the same link can be retried immediately.
- An open mpv pipe takes `loadfile replace`; otherwise a new mpv starts with
  the format ladder on its command line.
- With a stage, the launch adds `--wid=<child>`, `--force-window=no` and
  `--osc=no`, and records that the video is embedded. A run without a stage
  keeps the standalone command line.
- With a stage and a `lastStart` less than 5 s ago, `handoffSoon` tries the
  pipe every 100 ms for up to 3 s. It checks `App.closed` and the generation
  before waiting and after each sleep. On timeout, `Start` checks the
  generation again before launching. A successful process start records
  `lastStart` and embedding even if a newer request has taken over, so that
  request can wait for the pipe. Only a current request in an open window
  publishes the target and calls playback callbacks.
- When a newly launched mpv exits with code 2, `repair` checks `App.closed`
  and the generation under `App.mu` before incrementing `repairs`. It releases
  the lock during the yt-dlp update, which has a 90 s timeout. An update error,
  a newer start, Stop, page leave or window close can prevent the retry. After
  a successful update, `repair` checks the generation and `App.closed` again
  before retrying with the same URL and stage arguments. The retry has no
  repair callback. After a successful retry, `repair` takes the lock again
  and records `lastStart` and embedding if the app is still open. If the
  window closed during the launch, it quits the late embedded player.
  `repair` decrements `repairs` under the lock on return.
- Both `stop` and `endEmbedded` increment `App.gen` and clear `inflight`,
  `lastURL`, `lastHand` and `lastStart` under the lock. Stop always clears
  `embedded`, `playing`, `st`, `cur` and `hasCur`, calls `Quit` and removes
  `now-playing.json`. `endEmbedded` clears `embedded` and resets the cached
  playback state and calls `Quit` only when a player was embedded.
- A second launch calls `Forward`: it posts the link to the running window's
  `/api/play`, then hands off to an open mpv, or starts a new one when none is
  open. With engines missing it reports that setup is unfinished.
- The pipe client writes one request and reads its own reply. A background
  reader on the same Windows handle would block every write.

- `TestRepeatClickWhileLaunchingCoalesces`, `TestSecondClickAfterLaunchIsIgnored`,
  `TestEarlierStartCannotClearLaterInflightForSameURL` and
  `TestStartRetriesImmediatelyAfterPlayError` cover duplicate and failed starts.
- `TestHandoffSkipsLaunchWhenAPlayerIsOpen`, `TestSecondClickWhileLaunchingHandsOff`,
  `TestSupersededEmbeddedStartRecordsLaunchForWaitingHandoff`,
  `TestHandoffSoonAbortsWhenLaunchIsInvalidated` and
  `TestHandoffTimeoutFallsBackToPlay` cover pipe handoff and timeout.
- `TestRepairAbortsWhenNewVideoStarts`, `TestRepairAbortsAfterStopOrClose`,
  `TestStartAfterPlaybackEnds` and `TestStopClearsPlaybackAndSidecar` cover
  invalidation and cleanup.
- `TestInterceptedClickLaunchesOnceWithH264Ladder`,
  `TestSecondInstanceStartsPlayerWhenNoneIsOpen`,
  `TestSecondInstanceForwardsToRunningWindow` and `TestWindowPost` cover the
  launch arguments and forwarding routes. `TestConnReadsAWholeState` and
  `TestConnTimesOutWithoutAReply` cover pipe reads.

## 5. Update clock

Code: `refreshEngines` (`main.go:117-127`).

States: `fresh` → `stale` (seven days after `ytdlp_updated` in `config.json`)
→ `updating` → `fresh` on success, `stale` on failure. The time is recorded
only after `yt-dlp -U` succeeds, so a failed update is retried at the next
start. Success means more than exit code 0: `mpv.Player.Update` reads the
"Latest version" line `-U` prints and requires `yt-dlp --version` to match it.
On 2026-12-05 `-U` exited 0 and left 2026.08.19 in place while 2026.11.23 was
out; the time was recorded and the binary stayed stale for weeks. No check covers it; it reads one field and writes one field.

## 6. Window and single-instance slot

See `runWindow` in `internal/shell/shell.go` and `SingleInstance`,
`ReleaseSingleInstance` and `OtherInstance` in `internal/winsys/winsys.go`.

The window claims the slot, serves requests, closes and releases the slot.
The monitor then follows any remaining player until exit.

- The WebView2 runtime is checked through its loader before any window is
  built; a missing runtime returns `ErrNoWebView`.
- The shell creates one hidden stage child and binds `kiramekiStage` and
  `kiramekiLeave` before the page loads. `Start` invokes the `watch` callback
  only when `embedded` is true and the callback is set.
- The loopback address and token are written to
  `%LOCALAPPDATA%\Kirameki\window.json`, so a second launch can post its link.
  `runWindow` removes the file as soon as `w.Run()` returns. It then sets
  `App.closed` and increments `App.gen` under `App.mu`. `Start` returns
  `window closed` even for a duplicate URL, so a rejected `/api/play` post
  sends `Forward` through its mpv fallback.
- `runWindow` calls `endEmbedded` to quit embedded playback, destroys the stage
  and window, then calls `ReleaseSingleInstance`. It calls `closed.Store(true)`
  on the monitor's separate atomic flag after releasing the slot. `follow`
  then exits when the player stops or another Kirameki claims the slot. A
  standalone player can keep playing after close. If `Start` or `repair`
  finishes launching an embedded player after `App.closed` is set, it calls
  `Quit`.
- `CreateMutex` reports an existing slot as `ERROR_ALREADY_EXISTS` with a valid
  handle. `claim` routes that result to the second-launch path.

`TestClaimSlot` covers the mutex result.
`TestClosedWindowRejectsPlayAndForwardFallsBack`,
`TestEmbeddedStartOrRepairQuitsWhenWindowClosesDuringExec`,
`TestWindowCloseEndsEmbeddedPlayback` and `TestWindowCloseLeavesStandalonePlayer`
cover close behavior. `TestLaunchStaysStandaloneWithoutStage` checks that a
standalone launch leaves the watch callback unused.

Desktop, 2026-12-06: the window, a close with cleanup, and a second launch that
posted into the running window all ran on this machine.

## 7. Window navigation

See `internal/shell/watch.js`.

A watch address takes the browser from browsing to the local watch view.

| Route to a watch address | Handling |
|---|---|
| Click, including Ctrl-click | cancelled in the capture phase; the window goes to `HOME#play=<url>` |
| Middle click | cancelled; the window goes to `HOME#play=<url>` |
| `window.open` | the window goes to `HOME#play=<url>`, returns `null` |
| `pushState` or `replaceState` | the window goes to `HOME#play=<url>` |
| `yt-navigate-finish`, `DOMContentLoaded` or `popstate` | the window checks the current address and goes to `HOME#play=<url>` if it is a watch link |
| Address typed into the window, or a full page load | `DOMContentLoaded` checks the address after the document loads |
| The local page reading `#play=` | strips the hash, enters the watch view, posts `/api/play` |
| Any page going away (`pagehide`) | the stage is hidden and an embedded video ends |

`linkHref` reads the string `href` on HTML anchors and `href.baseVal` on SVG
anchors, with an `href` attribute fallback. Both click handlers use it.
`window.__kirameki` runs the script once per document. The per-link `sent`
table drops repeats for 2 s and lets a different link through immediately.
If the home address is missing, the script cancels the click and shows a
restart notice. On `pagehide` it sends a zero stage rectangle and calls
`kiramekiLeave` to end embedded playback.

YouTube previews and trailers can request progressive MP4 (`itag=18`)
directly. On YouTube and YouTube No Cookie hosts, `isVideoStream` matches
`blob:` URLs and requests to `googlevideo.com` or its subdomains, including
`itag=18` and other stream paths. It allows `/generate_204` for connectivity
checks. These overrides apply outside the local app page.

| Browser API | Handling |
|---|---|
| `HTMLMediaElement.play()`, `canPlayType()` and `load()` | `play()` rejects, `canPlayType()` returns an empty string and `load()` does nothing |
| `HTMLMediaElement.src` and `HTMLSourceElement.src` | The setters discard matching stream URLs |
| `Element.setAttribute()` and `setAttributeNS()` | The setters discard matching `src` values on `VIDEO`, `AUDIO` and `SOURCE` elements |
| `fetch()` | Matching requests reject with `TypeError`, including Request-like inputs with a `url` property |
| `XMLHttpRequest` | A matching `open()` marks the request as blocked. Headers are ignored and `send()` emits `error` then `loadend` asynchronously. A later allowed `open()` clears the marker |
| `MediaSource`, `ManagedMediaSource` and `WebKitMediaSource` | `isTypeSupported()` returns false and `addSourceBuffer()` throws where available |

`TestWatchScriptInterception` runs `testdata/watch_harness.mjs`. The harness
checks `popstate`, SVG click and middle-click, the attribute fallback,
the 2 s dedup boundary, reinjection, missing home and `pagehide`. It checks
progressive and blob source assignments, format probing, direct buffer
creation, fetch input variants, and XHR header and event behavior. It also
checks that YouTube browse requests, `/generate_204`, and the local app's
media APIs still work.

The 2026-12-06 desktop run confirmed that a click on `https://www.youtube.com/`
and a directly loaded watch URL both opened the local watch view. Middle-click
and stream traffic from hover previews and channel trailers still need a live
WebView2 check.

## 8. Monitor and now-playing.json

Code: `reader` and `monitor` (`shell.go:526-590`), `playingTarget` and
`syncNow` (`shell.go:608-655`), `presence.Sidecar` (`internal/presence/presence.go:201`).

- One mpv connection is kept across polls and redialled when mpv restarts.
- The connection writes one request and reads its own reply. A background reader
  would block every write on the same Windows handle; this was the first desktop
  defect. A whole read is five short requests (title, path, position, duration,
  pause), one at a time.
- A write happens when the path, title, pause state or five-second position
  block changes, and at least once per 5 s heartbeat. A failed write is retried
  on the next poll.
- Identity comes from mpv's `path`; the last link handed over is used only
  while mpv has reported no path.
- `started_at` is fixed per path and title, so a seek or a pause does not move
  it.
- Rename and removal are retried three times, 50 ms apart.

Checks: `TestNowPlayingSidecarTracksState`, `TestIdentityFollowsMpvPath`,
`TestPausedVideoKeepsHeartbeat`, `TestMonitorReadsOncePerPoll`,
`TestSidecarMatchesGolden`, `TestConnReadsAWholeState`,
`TestConnTimesOutWithoutAReply`, `TestConnSkipsAStaleReply`.

## 9. Discord presence

Code: `presenceSink` and `report` (`shell.go:505-686`), `Client.send`
(`presence.go:114`).

States: `off` (no app id) → `waiting` → `dialling` → `shown`, and back to
`waiting` on failure.

- With no app id, `report` returns after the sidecar write and no connection
  code runs.
- A card counts as shown only after Discord accepts it; an `ERROR` reply is a
  failure.
- Failures wait 30 s, doubling to 5 minutes. A success resets the wait.
- Paused cards say "Paused" in the state line and carry no elapsed clock.

Checks: `TestNoAppIDLeavesDiscordUntouched`, `TestDiscordRetriesWithoutCardChange`,
`TestPausedCardSaysPausedAndStopsTheClock`, `TestSetReportsDiscordError`.

## 10. Continue shelf

Code: `omoi.Recent` and `refresh` (`internal/omoi/omoi.go:84-108`), the page's
`renderHistory`.

States: `never read` → `refreshing` → `fresh` → `due` (five minutes after the
last attempt) → `refreshing`.

- A state request never waits for Omoi; a due shelf starts one background
  export.
- A failed export keeps the earlier rows and is not retried for five minutes.
- The page rebuilds the shelf only when its rows change.

Checks: `TestRecentNeverWaitsAndExportsOncePerPeriod`,
`TestFailedExportIsCachedAndKeepsRows`.

## 11. Measured costs

| Path | Count | Check |
|---|---|---|
| mpv reads per poll, page and presence together | 1 | `TestMonitorReadsOncePerPoll` |
| Pipe requests per read while a video is loaded | 5 (title, path, position, duration, pause) | code: `Conn.State` |
| Pipe requests per read while mpv is idle | 1 | code: `Conn.State` |
| Poll interval | 2 s | code: `App.poll` |
| `omoi export` runs in 200 shelf polls | 1 | `TestRecentNeverWaitsAndExportsOncePerPeriod` |
| `omoi export` runs in 200 polls against a failing Omoi | 1 retry | `TestFailedExportIsCachedAndKeepsRows` |
| Discord dial attempts while Discord is down | at most one per wait, wait 30 s to 5 min | `TestDiscordRetriesWithoutCardChange` |
| Registry writes per launch | 0 when the protocol command is unchanged | code: `RegisterProtocol` |

Memory, CPU and cold start of the window have not been measured; they need a
desktop run.

## 12. Embedded stage

See `host.New` and `host.Place` in `internal/host/host.go`, `stageArgs` in
`internal/shell/shell.go`, and `stagePlace`, `syncStage`, `setView`,
`kiramekiWatch`, `refresh` and `watchDPI` in `internal/shell/ui.html`.

The stage follows `browse` → `watch view` → `stage placed` → `video` → `hidden`.

- The watch view is entered before the play request is sent, so mpv opens at
  the measured stage size. The shell also calls `kiramekiWatch` for embedded
  playback, including a link forwarded by another process. The callback clears
  `now`, sets `openingUntil` to 8 s from the current time, shows `Opening`
  and syncs the stage. A page-initiated `play` also starts the 8 s grace.
  A watch link arriving as `#play=<url>` uses that same play path after the
  local page strips the hash.
- `refresh` increments `refreshGen` and captures the value before requesting
  `/api/state`. It applies the reply only if the value still matches. A newer
  refresh, `play`, `stopPlayback` or `kiramekiWatch` advances the sequence and
  invalidates an older poll reply.
- A poll with no playback state keeps the view in `Opening` during the grace
  and reports a startup error if the grace expires. When playback has already
  been observed, a poll with no playback state clears `now` and `openingUntil`
  and returns to browse without a startup error. This is the natural playback
  end path.
- The page measures the stage on show, on resize and when a `ResizeObserver`
  fires, multiplies by `devicePixelRatio`, and sends physical pixels through
  `kiramekiStage`. For a move between monitors with different scale, `watchDPI`
  uses a one-shot resolution media query at the current ratio. On change it
  calls `syncStage` and registers a query for the new ratio. `syncStage`
  records `lastDPR`, and each accepted refresh also resyncs the stage if the
  current ratio differs from `lastDPR`.
- A zero rectangle hides the child. Leaving the watch view, pressing Stop, a
  failed launch that times out, and `pagehide` all send it.
- The child is created once at startup and reused; mpv paints into it on every
  launch. Its style is a black `STATIC` rectangle, so the first frame has a
  black backing.
- The frame is square because a native child cannot follow the page's rounded
  corners.

`TestLaunchEmbedsWhenStageExists` and `TestWindowCloseEndsEmbeddedPlayback`
cover the shell's stage lifecycle. `TestPageIsServedWithToken` checks the
`kiramekiWatch` opening grace and `watchDPI` registration in the served HTML.
The 2026-12-06 desktop run covered a YouTube-page click, resize from 1120x780
to 900x700 (stage 711x400 to 569x320), pause, seek to 50% and a SoundCloud
track. A cold second launch, natural playback end, close during startup,
a mixed-DPI move and keyboard input after clicking the mpv stage still need
desktop checks.

## 13. Native shell (ADR-0002)

The sections above describe the WebView2 shell. The native shell
(`internal/nativeapp`, `internal/ui`) carries the machines below. Its launch
generation, handoff wait and repair follow §4.

### 13.1 Launch and embedding

See `startWithCard`, `repair` and `embeddedArgs` in
`internal/nativeapp/nativeapp.go`.

A launch counts as embedded only when its mpv arguments carry `--wid=`. Every
launch also carries `--volume=N`, so the number of arguments says nothing
about embedding. A repair retry of a standalone player leaves `embedded`
false, and a window close then leaves that player running.
Check: `TestRepairOfStandalonePlayerStaysStandalone`.

### 13.2 Feed and section

See `LoadSection`, `Search`, `applyFeed`, `Navigate`, `Back` and
`ReturnToWatch`.

Each load takes a new `feedGen`; only the newest load may write `Section` and
`Items`. Entering Watch records `ReturnSection`. A feed that lands while
Watch is showing also sets `ReturnSection`, so Back, Stop and playback end
return to the list on screen. Check:
`TestBackAfterLateFeedShowsTheFeedsSection`,
`TestControllerNavInWatchStopsPlaybackAndDiscardsStaleFeed`.

### 13.3 Overlays, fullscreen and focus

See `keyDown`, `activate`, `stepBar` and `moveFocus` in
`internal/ui/interaction_windows.go`.

| Overlay | Opening it closes |
|---|---|
| Settings drawer | shortcut strip, search box |
| Shortcut strip | Settings drawer |
| Search box | Settings drawer |

- Fullscreen exists only in Watch; the paint step drops it elsewhere.
- Focus is a hit ID. Every hit ID in a layout is unique, or Tab traversal
  loops back to the first copy and never reaches the controls after the
  second.
- A focused seek or volume bar moves with Left and Right (5 s or 5 points).
  Enter does nothing on it and Space keeps play/pause.

Checks: `TestOverlayMachineInvariantsUnderRandomInput` (5,000 random keys and
clicks), `TestFocusedSlidersStepWithArrowsAndIgnoreEnter`, and the unique-ID
rule in `TestThemeMatrixLayoutAndDrawStream`.

### 13.4 Theme matrix

`internal/ui/theme_matrix_test.go` and `theme_render_windows_test.go` run every
theme through 22 states (Browse, Search with IME composition, Settings, Keys,
scrolled and overscrolled lists, long and CJK text, Watch playing, paused,
live, overrun, opening, transition, debug, fullscreen, high contrast with
reduced motion) at sizes from 740x500 to 3840x2160 and two stress sizes. The
first file uses the window's own `frameLayout` and a recording draw backend;
the second renders through Direct2D offscreen (WARP when no GPU is present).

| Rule | Where |
|---|---|
| Hit IDs unique, labelled, of a known kind, centred inside the client area | layout |
| Watch keeps a stage of at least 320x180 at every usable size | layout |
| A hit reaching into the open Settings drawer belongs to it | layout |
| Clips balanced, numbers finite, colours in range | draw stream |
| Text uses the theme's fonts, at least 9 px per DPI unit (7.5 px at 740x500) | draw stream |
| Text contrast against its fill: 4.5:1 in high contrast, 3:1 otherwise | draw stream |
| Every control has a drawing of its own and nothing opaque over its centre | draw stream |
| A repaint draws the same calls; Layout and Draw leave State unchanged | draw stream |
| Frames are deterministic and survive a round trip through every theme | pixels |
| Reduced motion freezes the backdrop; an animated theme moves without it | pixels |

`KIRAMEKI_MATRIX_DIR=<dir>` keeps every rendered frame as a PNG.
