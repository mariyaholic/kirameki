# now-playing.json contract

Kirameki writes `%LOCALAPPDATA%\Kirameki\now-playing.json` while mpv is open
and removes it when mpv stops. Yozora reads it to show Kirameki playback on
Discord. The exact bytes of one write are pinned by
`internal/presence/testdata/now-playing.golden.json` and
`TestSidecarMatchesGolden`; Yozora keeps a copy of the same file for its reader
test.

## Fields

| Field | Type | Meaning |
|---|---|---|
| `schema` | int | Contract version. This document describes `2`. Version 1 files have no `schema` and no `updated_at`. |
| `updated_at` | Unix seconds | Time of this write. Rewritten at least every 5 s while mpv is open, paused or playing. |
| `platform` | string | Site name (`YouTube`, `Twitch`, `Vimeo`, …), or `Kirameki` when mpv plays something that is not a supported link. |
| `id` | string | The site's id for the item: an 11-character YouTube video id, a Twitch VOD number or clip slug, a Vimeo number, and so on. Empty for `Kirameki`. It is never a Twitch channel login. |
| `title` | string | mpv's media title, or the title the Kirameki page showed while mpv still reports the address. Always present. |
| `channel` | string, optional | Channel name, written only when the page that started the video knew it (search results and the Continue shelf). |
| `url` | string | Canonical link for the item. Empty for `Kirameki`. |
| `started_at` | Unix seconds | Wall-clock start of the watch, set once per video as first-seen time minus position. Pauses and seeks do not move it. |
| `paused` | bool | mpv's pause state. |
| `position` | seconds, float, optional | Playback position. Omitted at zero. |
| `duration` | seconds, float, optional | Length of the item. Omitted when mpv does not know it, as on live streams. |

Identity comes from mpv's own `path` property, so a playlist advance, a second
launch handing a link straight to mpv, or a file dropped onto mpv is reported as
what mpv actually plays.

## Rules for readers

- Treat the file as stale when `now - updated_at > 15 s`. For a version 1 file,
  use the file's modified time while `paused` is false.
- A missing file means nothing is playing. Other read or parse errors are
  transient: the writer replaces the file by rename, and Windows briefly refuses
  reads during the replace.
- Do not read `id` as a Twitch login.
