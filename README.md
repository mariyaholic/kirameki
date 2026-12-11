<p align="center"><img src="docs/design-system/banner/kirameki-banner.png" alt="Kirameki: CH 01 YouTube to mpv. 720p at 340 MB and 480p under 320 MB of RAM, against 1.2 GB in an Edge tab. For old laptops." width="1280"></p>

# Kirameki

煌めき, *sparkle*: the video itself, without everything around it.

Watch YouTube in a small window, with the video playing inside it instead of a
browser tab.

Kirameki has its own window. You search, open a channel or click a video there,
and the video draws into a stage in that window, decoded by
[mpv](https://mpv.io) with [yt-dlp](https://github.com/yt-dlp/yt-dlp) finding
the stream. A clicked video skips the watch page, and YouTube pages in the
window are given no video format to stream, so the window decodes no video. mpv
asks for formats your graphics chip decodes in hardware: H.264 first, then VP9,
AV1 only when nothing else exists, and at most 1080p. Light Playback in
Settings caps it at 480p with a quarter of the stream buffer.

Measured on an i5-10300H laptop with Big Buck Bunny, muted, over 30 seconds of playback:

| | CPU (one core = 100%) | Memory (working set) | Processes |
|---|---|---|---|
| Edge, fresh profile, 480p | 89% | 1,144 MB | 10 |
| Kirameki (mpv), H.264 | 14% | 231 MB | 1 |

Both runs played off-screen: Edge headless, mpv minimized. On-screen drawing adds some cost to both. Edge picked 480p for its window size, so the gap at equal resolution is wider than shown.

## Use

Download `Kirameki.exe` and run it. The window shows a search box, the videos
you watched recently, and a **YouTube** button that loads youtube.com inside the
window. Click any video: it plays in the window's stage, with pause, seek and
stop below the picture. A video clicked on a YouTube page inside the window
comes back to that watch view, so the picture never disappears behind the page
that found it.

**Loop** (or `L`) replays the video from the start when it ends. **Replays** in
Settings decides what a loop or a seek back costs. Keep a Copy, the default,
keeps what has played in a disk cache under `%LOCALAPPDATA%\Kirameki\cache`,
so a loop plays from disk and fetches nothing; mpv deletes the files when the
video closes, and the cache is skipped when the drive has less than about
1.1 GB free. Stream Again keeps only the normal memory buffer and fetches the
video again on every loop. On a 10.9 MB test clip looped for 30 seconds, Keep a
Copy fetched it once (10.9 MB) and Stream Again four times (43.8 MB).

**Share** (or `S`) copies the video's original link, `youtu.be/…` for YouTube,
with a line under it: "▶ watching with Kirameki" and a link to this repository.
Settings turns the line off (Share Tag) or starts a YouTube link at the current
time (Share From Current Time).

**Thumbnails** in Settings is Standard or Max Quality. Max Quality asks YouTube
for its 1280 × 720 thumbnail (for one video, 194 KB against 16 KB for the
standard 480 × 360) and falls back through smaller sizes when a video lacks
it. Each decoded thumbnail can take up to eight times the memory, so the window
keeps half as many.

Other links work too. Paste a Twitch, Bilibili, Vimeo, Dailymotion, Niconico,
SoundCloud, Rumble, Odysee, Streamable, Reddit or Facebook address into the box.
`kirameki:` links and a copied address still open the video directly.

On first use the window asks before downloading mpv (about 35 MB) and yt-dlp
(about 18 MB) from their official GitHub releases into
`%LOCALAPPDATA%\Kirameki\bin`. yt-dlp's download is checked against its published
SHA-256 sums. yt-dlp updates itself weekly, and again when a newly started
player cannot open a video, because YouTube changes are the usual cause of
failures.

Opening a link while Kirameki is already open posts it to the open window, so it
replaces the video in the stage. A second launch with no window running starts a
standalone player. Without the WebView2 runtime Kirameki still plays links: the
first run asks before downloading mpv and yt-dlp, then plays with no window.
Closing the window ends the video that was playing inside it.

Kirameki registers the `kirameki:` link type for the current user only. Anything
that does not parse as a supported video link is refused before mpv sees it.

## Recent videos

If [Omoi](https://github.com/mariyaholic/omoi) is installed, Kirameki reads its
watch history through `omoi export --json` and lists the last 24 videos as
**Continue watching**. Nothing is written to Omoi's database. Without Omoi the
shelf is empty and everything else works.

## Discord

Kirameki writes `%LOCALAPPDATA%\Kirameki\now-playing.json` while mpv is open,
at least every five seconds, and removes it when mpv stops, also after the
window has been closed. Other local tools can read that file; its format is in
`docs/now-playing.md`. [Yozora](https://github.com/mariyaholic/yozora) reads it
to show the video on Discord with no further setup.

To show a Rich Presence card, register an application at
<https://discord.com/developers/applications>, then put its id in
`%LOCALAPPDATA%\Kirameki\config.json`:

```json
{ "discord_app_id": "123456789012345678" }
```

The card uses *Watching* with the title, the channel (when the video was started
from search or the Continue shelf) or the site, and the elapsed time. A paused
video shows "Paused" in place of the elapsed time.
`config.json` also accepts `omoi_path` when Omoi is installed somewhere unusual.

## Notes

- The video draws into a native surface in the Kirameki window, so it cannot be
  rounded like the rest of the page and cannot outlive the window. Click the
  picture for mpv's own keys: space pauses, arrows seek, `m` mutes. YouTube
  pages inside the Kirameki window are YouTube's own, with its recommendations
  and ads. The window keeps its own sign-in, separate from your browser.
- Some videos (age-restricted, members-only) need a signed-in session and will not play. This yt-dlp build also asks for a Vimeo session on every public Vimeo link tried here, so those links are accepted but may not play.
- Netflix, Prime Video, Disney+ and Crunchyroll are DRM-protected and refused.
- Recent yt-dlp versions warn that they want a JavaScript runtime ([Deno](https://deno.com)) to reach every format. Playback works without one today; Kirameki does not install it.
- The window needs the Microsoft Edge WebView2 runtime, which ships with Windows 10 and 11.

## Build

Requires Windows and Go 1.27.1 or newer.

```sh
go test ./...
go build -ldflags="-H=windowsgui -s -w" -o Kirameki.exe .
```

`KIRAMEKI_ENGINES=<dir> go test ./internal/engines` downloads the real engines into that folder.

## License

MIT. mpv and yt-dlp are separate programs under their own licenses, downloaded at first run and not bundled.
The theme fonts embedded in the app are under the SIL Open Font License 1.1; their copyright lines and the licence are in [`internal/ui/themes/fonts/OFL.txt`](internal/ui/themes/fonts/OFL.txt).
