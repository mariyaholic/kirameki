# ADR-0001: keep the WebView2 window, carry presence through now-playing.json

Date: 2026-12-05
Status: accepted; amended the same day after an adversarial review; amended again
on 2026-12-06 for the embedded player (see the last section)

## Question

Does the window plus the direct Discord client justify the code they add, and
is there a smaller way to keep the H.264 hand-off?

## Measurements

`git archive` of each commit, go1.27.2, `-trimpath -ldflags="-H=windowsgui -s -w"`.

| Measure | `4bb3f17` launcher | `5a5d7e4` window | `7a8c041` after the review fixes |
|---|---|---|---|
| Executable | 8,545,792 B | 9,417,728 B | 9,439,232 B (+10.5% over the launcher) |
| Go modules | 69 | 71 | 71 (`go-webview2`, `go-winloader` added) |
| Non-test Go lines | 1,311 | 2,016 | 2,192 |
| Test Go lines | 252 | 1,058 | 1,515 |

At `7a8c041`: `internal/shell/shell.go` is 719 lines, `ui.html` and `watch.js`
together 320, `internal/presence/presence.go` 246.

## Benefits of the window

The window provides the only in-app surface: search, the Continue shelf and the
paste box. Watch links clicked inside it go to mpv before the watch page loads,
and on YouTube pages the browser engine is denied every stream format, so it
decodes no video.

## Costs of the window

A second browser engine in the process, about 3 MB of runtime files, two
modules, 10.5% of binary size and a dependency on the WebView2 runtime. Memory
and cold start are unmeasured; measuring them needs the window open.

go-webview2 keeps the `Chromium` object that carries WebView2 events in an
unexported field. `NavigationStarting` and `WebResourceRequested` are therefore
out of reach through its API, and a watch address typed into the window loads
before it is stepped back.

## Decision

1. **The window stays.** A userscript in the user's own browser could intercept
   watch clicks, but it moves browsing back to that browser, which is the
   surface Kirameki replaces.
2. **Playback works without the window.** When WebView2 is absent, `Run` falls
   back to a windowless run: the first run asks before installing mpv and
   yt-dlp, the link reaches mpv with the same format ladder, and the monitor
   follows the player until it stops. A run with no link reports the missing
   runtime. When the window closes while mpv plays, the process keeps following
   the player, so `now-playing.json` is removed when mpv stops.
3. **`now-playing.json` is the presence integration.** It is written on every
   state change and at least every 5 s, whatever the configuration, and its
   contract is `docs/now-playing.md`. Yozora reads it. Kirameki's own Discord
   client runs only when `discord_app_id` is set.
4. **Debloat route A (owner's choice, 2026-12-05).** Keep the window and search
   and trim the rest. The trim removed 55 lines, 2.4% of the peak; the 50%
   target is not met.

## Routes not taken

| Route | Effect | Loses |
|---|---|---|
| B: drop the window | about 900 lines and two modules removed; a ~40-line userscript fires `kirameki:` links; meets 50% | in-app browsing, search, the Continue shelf; needs a userscript manager |
| C: keep the window and search, drop the shelf and Kirameki's Discord client | under 50% | the shelf; presence without Yozora |

## Watch-page interception stays in the injected script (owner's choice, 2026-12-05)

Three ways to reach the hook were offered: reflection on go-webview2's
unexported field (fragile across module updates), a window host built on
`pkg/edge` (about 120 lines, against the debloat), or a fork. The owner chose
none of them. `watch.js` remains the only interception: a watch address typed
into the window, or reached by a full page load, is replaced by the local page
after `DOMContentLoaded`, and the media block keeps the loading page from
streaming video.

## mpv draws inside the Kirameki window (owner's request, 2026-12-05; accepted 2026-12-06)

The first desktop run of `435c6a6` ended with a video in a second top-level
window. The owner asked for the video to play in the Kirameki window instead.

**Decision.** mpv is embedded rather than given its own window.

1. At startup the shell creates one hidden child window of the Kirameki window.
   It is the drawing surface; mpv is started with `--wid=<that window>` and
   `force-window` and the on-screen controller turned off.
2. The page owns the geometry. The watch view reserves a stage, and the page
   sends the stage's rectangle in physical pixels over the `kiramekiStage`
   binding. The shell moves and shows the child to match, and hides it when the
   page leaves the watch view.
3. A watch link clicked on a YouTube page is cancelled and sent back to the
   local page as `#play=<url>`. The local page opens the watch view and starts
   the player. The player therefore starts only from a page that shows a stage;
   starting it from a YouTube page would draw into a hidden surface.
4. The page's controls (pause, seek, stop) are HTML below the stage, so they
   never sit under the native surface. Clicking the video gives mpv its keyboard
   (space, arrows, volume and mute); the page keeps focus everywhere else.
5. Closing the Kirameki window ends an embedded video, because the drawing
   surface it renders into is gone. A standalone mpv (windowless run, or a
   second launch when no window is running) still outlives the window, and the
   monitor follows it as before.
6. A second launch forwards its link to the running window through the window's
   loopback API, recorded in `%LOCALAPPDATA%\Kirameki\window.json`. The video
   therefore lands in the embedded player. When no window is running, the
   second launch falls back to a standalone mpv with the same ladder.
7. A `kirameki:` link, a copied link or a command-line link opened with a fresh
   window is played by the page after it loads, so it takes the same embedded
   path.

**What the separate window cost.** Two surfaces put the video somewhere other
than the window that found it. The change costs one child window, one binding
and the stage maths; it removes the second window from every normal launch.

**What this loses.** The video cannot outlive the Kirameki window, and mpv's own
fullscreen has nowhere to go beyond the embedded rectangle. The windowless run
keeps the old behaviour for machines without WebView2.

**What the desktop run found.** The first run on 2026-12-06 exposed three
defects that the unit tests could not see. The mpv pipe client ran a background
reader and a writer on one Windows handle; a pending read blocked every write,
so the monitor never read a player. The single-instance mutex treated
`ERROR_ALREADY_EXISTS` as a failure, so a second launch opened a second window
and crashed in WebView2. A second video clicked while the first was still
starting began a second mpv. The pipe is now one request and one reply in the
same goroutine, the slot is claimed on an existing mutex, and a recent launch
waits for its pipe before handing off. Checks:
`TestConnReadsAWholeState`, `TestConnTimesOutWithoutAReply`, `TestClaimSlot`,
`TestSecondClickWhileLaunchingHandsOff`.

**Checks.** `TestLaunchEmbedsWhenStageExists`,
`TestLaunchStaysStandaloneWithoutStage`,
`TestWindowCloseEndsEmbeddedPlayback`,
`TestWindowCloseLeavesStandalonePlayer`,
`TestSecondInstanceForwardsToRunningWindow`, `TestWindowPost`,
`TestWatchScriptInterception`, and the desktop run in `docs/architecture.md`
§4.

## Consequences

- `shell.Options` carries seams (`Open`, `Dial`, `Read`, `Ask`, `Install`,
  `Quit`, `Poll`, `Grace`, `Heartbeat`), so every launch path runs in tests
  without a window, without mpv and without Discord.
- `shell.Run` is the entry point; a second launch goes through `shell.Forward`.

## Checks

`TestHeadlessFallbackPlaysWithoutWebView`,
`TestHeadlessWithoutLinkReportsMissingWebView`,
`TestHeadlessInstallsMissingEnginesAfterConsent`,
`TestWindowCloseFollowsPlayerUntilItStops`, `TestNoAppIDLeavesDiscordUntouched`,
`TestSidecarMatchesGolden`, and the rest listed in `docs/architecture.md` §4.
