<p align="center"><img src="docs/design-system/banner/kirameki-banner.png" alt="Kirameki: CH 01 YouTube to mpv. 720p at 340 MB and 480p under 320 MB of RAM, against 1.2 GB in an Edge tab. For old laptops." width="1280"></p>

# Kirameki

Kirameki (きらめき, Japanese for sparkle) is a YouTube player for Windows 10 and 11, made for older laptops. You browse YouTube in Kirameki's own window, and every video plays inside that window in [mpv](https://mpv.io), a small player that decodes video on the graphics chip. [yt-dlp](https://github.com/yt-dlp/yt-dlp) finds each video's stream.

Kirameki draws its window with Direct2D, so no browser engine runs while you browse or watch. mpv asks for the formats most graphics chips decode in hardware: H.264 first, then VP9, and AV1 only when a video offers nothing else, at 1080p at most. The Light Playback setting caps every video at 480p and gives mpv a quarter of its normal stream buffer.

## Measurements

On the owner's laptop, Kirameki used about 340 MB of memory playing a video at 720p and stayed under 320 MB with Light Playback at 480p. An Edge tab playing the same video used over 1.2 GB. The Edge tab's playback quality was not recorded. These are the figures on the banner.

A second test ran on an i5-10300H laptop with Big Buck Bunny, muted, over 30 seconds of playback:

| | CPU (one core = 100%) | Memory (working set) | Processes |
|---|---|---|---|
| Edge, fresh profile, 480p | 89% | 1,144 MB | 10 |
| Kirameki (mpv), H.264 | 14% | 231 MB | 1 |

Both runs played off-screen, with Edge headless and mpv minimized. Drawing on screen adds some cost to both. Edge chose 480p for its window size, so at equal resolution the gap is wider than the table shows. The Kirameki row counts the mpv process only.

## Download

Version 0.1.0 is tagged in this repository, but no release with a built `Kirameki.exe` has been published yet. Until one is, build Kirameki from source as described under [Build from source](#build-from-source).

## First run

The first time you play a video, Kirameki downloads mpv (about 35 MB) and yt-dlp (about 18 MB) from their official GitHub releases into `%LOCALAPPDATA%\Kirameki\bin`, then plays the video. It checks the yt-dlp download against yt-dlp's published SHA-256 sums. Kirameki updates yt-dlp when the copy is more than a week old, and again when a newly started player cannot open a video, because YouTube changes are the usual cause of playback failures.

## Browsing and watching

The window has Home, Subscriptions, History, Watch Later and Omoi lists, plus search. Press Ctrl+K to search, or paste a video link into the same box to play it. Choose a video and it plays in the window, with play and pause, seek, volume, stop, fullscreen and an Up Next list of related videos. Esc returns to the list while the video keeps playing.

When YouTube returns no Home feed, for example when you are signed out, Home shows your Omoi history instead.

Seven themes are available in Settings (Ctrl+,). Kirameki loads only the theme you choose, and it remembers the theme and the volume between launches.

### Your YouTube account

Sign in from Settings to see your own Home, Subscriptions, History and Watch Later. Sign-in opens a small Google Accounts window that uses the Microsoft Edge WebView2 runtime, and Kirameki closes that window and its runtime when sign-in finishes. Browsing and playback do not use WebView2. The sign-in is Kirameki's own and is separate from your browser's.

Kirameki stores the account's cookies in `%LOCALAPPDATA%\Kirameki\session.bin`, encrypted for your Windows user with DPAPI, so you stay signed in after a restart. These cookies are a full Google account session, and Kirameki sends them only with its requests to YouTube. Sign Out in Settings deletes the file and the sign-in window's profile.

Kirameki sends YouTube the playback and watch-time reports a browser sends, so a video you watch while signed in appears in your YouTube history.

### Other sites

You can paste links from Twitch, Bilibili, Vimeo, Dailymotion, Niconico, SoundCloud, Rumble, Odysee, Streamable, Reddit and Facebook into the search box, and they play the same way. YouTube playlist links work too. Kirameki refuses any other link before mpv sees it.

### Keyboard shortcuts

| Key | Action |
|---|---|
| Ctrl+K | Open the search box |
| Ctrl+, | Open or close Settings |
| F1 | Show or hide the list of shortcuts |
| Space | Play or pause |
| F or F11 | Fullscreen on or off |
| L | Loop on or off |
| S | Share the video |
| Esc | Leave fullscreen, close a panel, or return to the list |
| F5 or Ctrl+R | Reload the list |
| Tab, Shift+Tab | Move focus |
| Arrow keys, Page Up, Page Down, Home, End | Scroll the list, or step a focused seek or volume bar |

## Settings

**Light Playback (480p)** caps every video at 480p and cuts mpv's stream buffer from 64 MiB to 16 MiB. A video that is already playing keeps its stream, and the next video uses the new setting.

**Replays** decides what a loop or a seek back costs. Keep a Copy, the default, keeps what has played in a disk cache under `%LOCALAPPDATA%\Kirameki\cache\mpv`, up to 1 GiB per video, so a loop plays from disk and downloads nothing. mpv deletes the cache files when the video closes. Kirameki skips the cache when the drive has less than about 1.2 GB free. Stream Again keeps only the normal memory buffer and downloads the video again on every loop. On a 10.9 MB test clip looped for 30 seconds, Keep a Copy downloaded it once (10.9 MB) and Stream Again four times (43.8 MB). The setting applies from the next video.

**Thumbnails** is Standard or Max Quality. Max Quality asks YouTube for its 1280 × 720 thumbnail, which was 194 KB for one test video against 16 KB for the standard 480 × 360, and falls back to smaller sizes when a video has none. A decoded Max Quality thumbnail can take up to eight times the memory, so Kirameki keeps half as many of them.

**Share Tag** and **Share From Current Time** change what Share (S) copies. Share copies the video's original link, `youtu.be/…` for YouTube, followed by a line that reads "▶ watching with Kirameki" and a link to this repository. Share Tag turns that line off. Share From Current Time starts a YouTube link at the current position.

**Debug Mode** shows stream details on the watch view, such as resolution, codecs and decoder. Each theme lays them out in its own way.

## Omoi history

If [Omoi](https://github.com/mariyaholic/omoi) is installed, Kirameki reads its watch history through `omoi export --json`. The Omoi list shows the last 48 videos, including those from other sites, and History merges them with your YouTube account's history, newest first and without duplicates. Kirameki writes nothing to Omoi's database. Without Omoi, the Omoi list is empty and everything else works. If Omoi is installed in an unusual place, set `omoi_path` in `%LOCALAPPDATA%\Kirameki\config.json`.

## Discord

Kirameki writes `%LOCALAPPDATA%\Kirameki\now-playing.json` while mpv is open, at least every five seconds, and removes the file when mpv stops, also after the window has closed. Other local tools can read the file, and its format is in [`docs/now-playing.md`](docs/now-playing.md). [Yozora](https://github.com/mariyaholic/yozora) reads it to show the video on Discord with no further setup.

To show a Rich Presence card from Kirameki itself, register an application at <https://discord.com/developers/applications> and put its id in `%LOCALAPPDATA%\Kirameki\config.json`:

```json
{ "discord_app_id": "123456789012345678" }
```

The card reads *Watching*, with the title, the channel when Kirameki knows it or the site name otherwise, and the elapsed time. A paused video shows "Paused" before the channel and drops the elapsed time.

## Links and second launches

Kirameki registers the `kirameki:` link type for the current Windows user only. Starting Kirameki with a link, or with a supported link on the clipboard, plays that video. When Kirameki is already open, a second launch sends its link to the open window, and the video replaces the one playing there. When no window answers, the second launch hands the link to an open mpv or starts a new one. Closing the window ends the video that was playing inside it.

## Limitations

- Age-restricted and members-only videos need a signed-in yt-dlp session. Kirameki does not pass its sign-in to yt-dlp, so these videos do not play, even when you are signed in.
- The yt-dlp build tested here asked for a Vimeo session on every public Vimeo link tried, so Kirameki accepts Vimeo links that may not play.
- Netflix, Prime Video, Disney+ and Crunchyroll use DRM, and Kirameki refuses their links.
- Recent yt-dlp versions warn that they want a JavaScript runtime ([Deno](https://deno.com)) to reach every format. Playback works without one, and Kirameki does not install it.
- The video draws into a native surface inside the window, so the picture keeps square corners in every theme and closes with the window.

## Build from source

Building requires Windows and Go 1.27.1 or newer.

```sh
go test ./...
go build -ldflags="-H=windowsgui -s -w" -o Kirameki.exe .
```

Three tests run only when you set an environment variable:

- `KIRAMEKI_ENGINES=<dir> go test ./internal/engines` downloads the real mpv and yt-dlp into that folder.
- `KIRAMEKI_TEST_NATIVE_UI=1 go test ./internal/ui/...` opens a hidden window and a graphics device.
- `KIRAMEKI_CAPTURE_DIR=<dir> go test ./internal/ui/themes` writes a PNG of each theme into that folder.

`Kirameki.exe --legacy-shell` starts the earlier WebView2 window in place of the native one.

## License

Kirameki is under the MIT License. mpv and yt-dlp are separate programs under their own licenses, and Kirameki downloads them on first use instead of bundling them. The theme fonts embedded in the app are under the SIL Open Font License 1.1, and their copyright lines and the licence text are in [`internal/ui/themes/fonts/OFL.txt`](internal/ui/themes/fonts/OFL.txt). YouTube is a trademark of Google LLC, and Kirameki is not affiliated with Google.
