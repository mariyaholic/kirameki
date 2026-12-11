# Plan: loop caching, recommendations, share

Status, 2026-12-11: Share, the Loop key and Replays layer 1 (the in-session disk cache) are built. Replays layer 2 (videos kept across sessions), the cache folder picker, the 403 re-resolve and recommendations are not. Each part lists what exists today, the design, the settings it adds, and what must be measured before a number goes on a brand surface.

## 1. Loop without fetching the video again

### What happens today

mpv plays the stream yt-dlp resolves. The demuxer cache holds 64 MiB ahead and 16 MiB behind (16 and 4 in Light Playback), in memory. A loop seeks to 0, which falls outside the back buffer on anything longer than a short clip, so mpv fetches the video again. A googlevideo stream URL also expires after some hours, so a long loop can end on a 403 that mpv's ytdl hook does not recover from.

### Design

One setting group, Settings → Cache → **Replays**, with two choices:

| Choice | How | Costs |
|---|---|---|
| **Keep a Copy** (default) | The first play also writes the stream to disk. Loops and later plays of the same video read that file. | Disk, up to the cap below. No extra RAM, no extra bandwidth after the first play. |
| **Stream Again** | Today's behaviour, plus `loop-file=inf` and a re-resolve on 403. | Bandwidth on every loop. The least disk and RAM. |

"Keep a Copy" in two layers:

1. **In the session:** mpv's disk cache (`cache-on-disk=yes`, `demuxer-cache-dir` under the Kirameki cache folder) with `demuxer-max-bytes` raised to the whole file. A loop seeks inside the cache, so it is seamless, and the bytes sit on disk, so RAM stays at the Light Playback level. mpv deletes these files when the video closes.
2. **Across sessions:** after a video has played to the end (or looped once), a background yt-dlp download of the same format into `cache\videos\<platform>-<id>.<ext>`. The next play opens the file. Least recently played files are evicted when the folder passes the cap.

Settings → Cache also gets:

- **Keep watched videos:** Off, or up to 1 / 2 / 5 / 10 GB (default 2 GB). Off means layer 2 never runs; layer 1 still makes the current loop seamless.
- **Cache folder:** a folder picker, defaulting to `%LOCALAPPDATA%\Kirameki\cache`. A laptop with a small system drive can move it to another drive.
- **Used:** the current size, with a Clear button.

### Loop control

A loop toggle on the watch view (and `L`), which sets mpv's `loop-file`. Its state is per video, not a global setting.

### Measure before claiming

- RAM during a looped 720p video with layer 1 on, against today's 340 MB.
- Whether a seek to 0 inside the disk cache makes any network request (mpv's `demuxer-cache-state` and a network counter).
- The time from the end of the video to the first frame of the next loop, with each choice.

## 2. Recommendations

### What exists today

- `yt.Client.Home` returns the signed-in account's home feed, which is YouTube's own recommendation for that person.
- `yt.Client.Next` returns the related videos for one video.
- Kirameki sends YouTube's playback and watch-time pings (`ReportPlayback`, `ReportWatchtime`), so watching in Kirameki trains the same account as watching in a browser.
- `yt.MergeHistory` merges the account's history with Omoi's local history, which also holds Twitch and local files.

### Design: re-rank the account's own feed, do not replace it

YouTube's model sees far more than Kirameki can. The plan keeps its candidates and re-orders them by what this person watches, so the result matches what they normally get, sorted by genre.

```
 candidates                     profile                          output
 ─────────────                  ───────                          ──────
 Home feed (signed in)   ─┐     Omoi history (all platforms) ─┐
 Next of last 5 watched   ├──▶  Kirameki watch time          ├─▶ score ─▶ "For you" shelf
 Subscriptions, newest   ─┘     category, channel, keywords  ─┘           + genre chips
```

- **Features per video:** YouTube's `category` and `keywords` from the player response's microformat (Kirameki already fetches the player response for the watch pings; nothing parses these fields yet), the channel, the duration band, and title words.
- **Profile:** weighted counts of each feature over the watch history, weighted by the share of the video watched and decayed with a 30-day half-life. Stored in `%LOCALAPPDATA%\Kirameki\profile.json`. It never leaves the machine.
- **Score:** affinity to the profile, plus freshness, minus a penalty for repeating the same channel (diversity, maximal marginal relevance). Watched videos drop out.
- **Genre chips:** one chip per `category` present in the current candidates (Music, Gaming, Education…), never a fixed list. A chip filters the shelf.
- **Reason line:** each card can say "Because you watched <title>", from the history item that contributed most.

### Other players and sites

Omoi is the shared history: whatever it records (YouTube, Twitch, local files) feeds the profile. Candidates from other platforms come only from accounts that are signed in to Kirameki's web view and from what yt-dlp can list (a followed channel's newest videos). A platform with no signed-in account adds to the profile but gives no candidates. This is stage 2; stage 1 is YouTube only.

### Stages

1. Parse `category` and `keywords`; build the profile from history; re-rank Home. No new network calls beyond today's.
2. Add `Next` of recent videos and subscriptions as candidates; add the genre chips and the reason line.
3. Add other platforms through Omoi and the web view's signed-in sites.

## 3. Share

A Share button on the watch view and in a card's menu. One click copies to the clipboard:

```
https://youtu.be/dQw4w9WgXcQ?t=42
▶ watching with Kirameki · https://github.com/mariyaholic/kirameki
```

- The first line is the original link: `youtu.be/<id>` for YouTube, otherwise the page URL yt-dlp reports (`webpage_url`). `?t=` is added only when **Share from the current time** is on.
- The second line is the tag. Discord, Slack and most chat apps show a preview for both links: the video first, then the repo with its social preview image. The repo's social preview should be set to the README banner.
- The clipboard gets plain text and an HTML version (the tag as a link) so rich editors keep the link.
- A short "Link copied" toast confirms it.
- Settings → Sharing: **Add "watching with Kirameki"** (on by default) and **Share from the current time** (off by default).

The tag link only previews once the repo is public, so Share ships with or after the public release.

## Order

Share first: it is small and needs only the public repo. Then loop caching, because it decides the cache folder that recommendations also use. Then recommendations stage 1.
