# Kirameki design system

The brand rules for Kirameki's own surfaces: the README banner, the app and Discord icons, the installer, release pages and docs titles. The seven in-app themes (Uika Velvet, Paper Roll, Aurora, Ember, Yahoo Messenger, MSN 98, MSN Live) keep their own looks and are not covered here. When a value changes, update this file and `docs/design-system/tokens.json` together.

Kirameki is a YouTube and video player for Windows built for older laptops: you browse in its own window and every video plays in mpv as H.264, which most graphics chips decode in hardware. The brand has to say "light" and "friendly" at a glance, and it must read as a sibling of Tachyon without copying it.

## Character

*Kirameki* (きらめき) is Japanese for sparkle or glitter. The brand takes three things from it:

- **One sparkle.** A four-point star marks the single place to look on a surface: the accent of the banner, the glint on the icon, the focus of a page. Never more than one large sparkle per surface, plus at most two small ones beside it.
- **Soft, not sharp.** Rounded corners, rounded type and gentle eases. Tachyon leans forward and cuts hard; Kirameki settles and glows.
- **A friend from the 1990s.** The mascot is a cel-anime chibi in a navy vest and slim tie. Late-80s and 90s anime colours, never neon.

Rounded display type, the sparkle and the mascot belong on brand surfaces only. Inside the app, each theme speaks for itself.

## Voice

- Short action phrases of three or four words, verb first: "Browse YouTube natively", "Drop to 480p instantly".
- Every number on a brand surface is measured, and its source is written next to it in this file (see Claims).
- Sentence case, no exclamation marks, no emoji in brand text.
- Name sites by their plain names in text. Do not use their logos: they are trademarks.

## Claims

| Claim | Source |
|---|---|
| `720p` at `340MB` against `EDGE` at `1.2GB` (about 70% less) | Owner's measurement, 2026-12-11: about 340 MB in Kirameki playing at 720p, against over 1.2 GB in an Edge tab on the same average video with buffer. The Edge tab's playback quality was not recorded. |
| `480p` at `<320MB` | Owner's measurement, 2026-12-11: Light Playback at 480p stays under 320 MB. The setting caps at 480p with a 16 MiB buffer (`internal/mpv`, `mpv.LightArgs`). |
| YouTube and 16 more sites | yt-dlp format probe of 19 sites, 2026-12-11 (`docs/architecture.md` §2.2); every site reached offered H.264, Reddit needs a login. |
| `FOR OLD LAPTOPS` | Positioning, backed by the two RAM rows above. |
| `YOUTUBE ▶ MPV` | What the app does: it browses YouTube natively and plays through mpv (`docs/architecture.md`). |

A claim without a row here does not go on a brand surface.

## Colour

Two faces with the same roles: `dark` (the default, deep navy) and `light` (cream). Both use the same role names, so only the values differ. Build every surface from these roles, never from raw values.

- `ground` is the page. `panel` raises, `input` sinks, `panel-2` marks a selected or hovered item.
- `accent` (lagoon teal) is the one place to look: the focus stroke, the lit text and cells of an OSD block, a link. `accent-bright` is for small highlighted text on dark.
- `secondary` (sparkle gold) is the sparkle and only the sparkle. Never text.
- `lining` is for errors and warnings, always with words.
- `text` for running text, `muted` for captions and metadata, `bright` for the hero and headings.
- Text on an `accent` fill uses `on-accent`.
- `line` is decorative. `line-strong` frames panels and controls and reaches 3:1 on `ground` in both faces.

### Illustration colours

The mascot and icons use their own small palette. These are not roles: they appear only inside artwork, never as text, fills or strokes of the layout.

| Name | Value | Use |
|---|---|---|
| `hair` | `#8a5a3c` | Mascot hair. |
| `skin` | `#fbe9dc` | Mascot skin. |
| `blush` | `#f4b8c4` | Cheeks, and the pastel circle behind the Discord icon. |
| `vest` | `#22335a` | Mascot vest and tie. |
| `cream` | `#f3ead8` | Line-art fill on the banner, the TV body on the app icon. |

## Type

All three families are under the SIL Open Font License, so they can ship with the app or the installer.

- `display`, M PLUS Rounded 1c: weight 800 for `hero` and `title`, 700 for `kicker`. It has full Japanese, so きらめき can sit beside the wordmark.
- `body`, Nunito: running text in `lead` and `body`. M PLUS Rounded 1c fills in Japanese.
- `mono`, JetBrains Mono: numbers, sizes and commands in `data`.
- `osd`, DotGothic16: a bitmap face for OSD blocks only, the old-TV on-screen display that carries the claims on the banner. Uppercase, with a soft glow in the text's own colour.

One `hero` per surface. Never set body text in `display` or `osd`.

### Wordmark

The name "Kirameki" is never typed in a font. It is custom lettering drawn for Kirameki, in two cuts under `docs/design-system/wordmark/`:

| Cut | File | Use |
|---|---|---|
| Display | `kirameki-wordmark.svg` | Banner, installer, site header: 64 px tall and above. Slanted 10°, `bright` letters with an `input` outline and an `accent` hard shadow offset 7 units down and right. |
| Flat | `kirameki-wordmark-flat.svg` | Under 64 px, and anywhere the outline and shadow would turn to mush. Upright `bright` letters, no outline, no shadow. |

- The letters are one monoline stroke with round caps and joins, matching the mascot's line art.
- Both dots of the i are four-point sparkles in `secondary`: kirameki means sparkle.
- The files carry the dark-face hex values. On a light surface, swap each one for the same role's light value from the Colour table.
- Both cuts share the same letter paths; change the letters in one file and copy them to the other.
- The wordmark takes the place of the `hero` style. Everything around it (the OSD block) is set in the families above.

## Edges and motion

- Corners are rounded: `radius-sm` for chips and inputs, `radius-md` for panels and cards, `radius-lg` for large cards and the banner frame.
- The app icon is a rounded square in Windows' own tile; the Discord icon is a circle. Keep everything important inside the centre circle with an 8% margin.
- Motion on brand surfaces (site, installer): `ease-soft` over `duration-normal`. A sparkle may twinkle once on load. No looping motion, and none at all when the system asks for reduced motion.

## Iconography

| Asset | Shape | Where | File |
|---|---|---|---|
| App icon | The cream TV with the mascot on its screen and a play triangle | Windows taskbar, Start, installer, README | `assets/icons/kirameki.ico`, built into the exe by `rsrc_windows_amd64.syso` (`assets/icons/kirameki.rc`) |
| Presence icon | The saluting chibi on a navy circle | The small icon on Yozora's Discord card | `assets/presence/kirameki.png` in Yozora (512 × 512) |
| Sparkle | Four-point star, gold | The single accent on any surface | drawn in code or SVG |

At 16 px the TV becomes a blob; the 16 px size of the app icon is a separate drawing with only the teal screen, her face and the play triangle.

## Tokens

### Colour

| Token | Dark | Light | Use |
|---|---|---|---|
| `ground` | `#0f1a30` | `#f7f2e8` | Page background. |
| `panel` | `#15223d` | `#fffdf8` | Raised surfaces: cards, dialogs. |
| `panel-2` | `#1c2b4b` | `#eee7d8` | Selected or hovered items. |
| `input` | `#0a1222` | `#eae2d1` | Text fields, sunk below ground. |
| `line` | `#26375a` | `#d6ccb8` | Decorative hairlines. Never the only edge of a control. |
| `line-strong` | `#566fa0` | `#8f8670` | Panel and control frames (3.5:1 dark, 3.2:1 light on ground). |
| `accent` | `#4fc8c2` | `#16716d` | Focus, links, lit text in an OSD block (dark 6.9:1, light 4.5:1 or better on every ground). |
| `accent-bright` | `#9be6e1` | `#0f5653` | Small highlighted text. |
| `on-accent` | `#0a1222` | `#fffdf8` | Text on an accent fill (dark 9.2:1, light 5.7:1). |
| `secondary` | `#e6b85c` | `#8a5c0c` | The sparkle and the rule under a hero. |
| `bright` | `#f7efe0` | `#101d36` | Hero, headings, the wordmark. |
| `text` | `#e2dccf` | `#22304b` | Running text. |
| `muted` | `#9ca6bd` | `#57607a` | Captions, metadata, unlit labels in an OSD block. |
| `lining` | `#f2907e` | `#a2392b` | Errors and warnings, always as a sentence. |

Every text role above passes 4.5:1 on `ground`, `panel`, `panel-2` and `input` in its face.

### Type

| Family | Stack |
|---|---|
| `display` | "M PLUS Rounded 1c", "Segoe UI", sans-serif |
| `body` | Nunito, "M PLUS Rounded 1c", "Segoe UI", sans-serif |
| `mono` | "JetBrains Mono", Consolas, monospace |
| `osd` | DotGothic16, "MS Gothic", monospace |

| Style | Family | Size / line | Weight | Use |
|---|---|---|---|---|
| `hero` | `display` | 96px / 0.95 | 800 | Fallback only: wherever the wordmark SVG cannot be used. One per surface. |
| `title` | `display` | 40px / 1.05 | 800 | Page and section titles. |
| `kicker` | `display` | 13px / 16px | 700 | Uppercase run-in above a hero or title, in `accent`, letter spacing 0.12em. |
| `lead` | `body` | 18px / 28px | 600 | First paragraph under a title. |
| `body` | `body` | 15px / 24px | 400 | Running text. |
| `data` | `mono` | 13px / 18px | 500 | Sizes, commands. |
| `osd-channel` | `osd` | 26px / 34px | 400 | The channel line above the wordmark. |
| `osd` | `osd` | 22px / 34px | 400 | Meter lines and the last line of an OSD block. |

### Radius, space and motion

| Token | Value | Use |
|---|---|---|
| `radius-sm` | 6px | Chips, inputs, small buttons. |
| `radius-md` | 12px | Panels and cards. |
| `radius-lg` | 20px | Large cards, the banner frame. |
| `space-1` | 4px | Inside chips. |
| `space-2` | 8px | Between chips and inline items. |
| `space-3` | 16px | Card padding. |
| `space-4` | 32px | Between blocks of a headline. |
| `ease-soft` | `cubic-bezier(0.16, 1, 0.3, 1)` | Every brand transition. |
| `duration-normal` | 300ms | Brand transitions and the sparkle twinkle. |

## Components

### Headline

The title block of the banner, the installer and the site.

- An OSD channel line, then the display cut of the Wordmark, then an OSD meter block.
- Left-aligned, on `ground`, with the mascot to its left on wide surfaces.
- No kicker sentence, no rule, no row of claims split by slashes.

### OSD block

Text drawn like an old TV's on-screen display, in `osd` type. Kirameki's app icon is a TV, so its claims read as the TV's own readout.

- Channel line, `osd-channel`: `CH 01` in `accent`, then `YOUTUBE ▶ MPV` in `bright`.
- Meter lines, `osd`: a label, 16 cells, then the value, one line per measurement. Kirameki's lines come first: `720p` at `340MB`, then `480p` at `<320MB`, with the label and value in `accent`, lit cells in `bright` and unlit cells in `line-strong`. The comparison line comes last: `EDGE` with every cell in `line-strong` and the label and value in `muted`. Lit cells are in proportion to the values against 1.2 GB: 5 of 16 for 720p, 4 of 16 for 480p.
- Last line, `osd`: `FOR OLD LAPTOPS` in `bright`.
- Glow: a 6px text shadow in the text's own colour at 40–55% opacity. Cells in `line-strong` get none.
- Every value has a row in Claims. Text in `line-strong` is never used: it fails 4.5:1.

### Banner

The README banner, 1280 × 520, same structure as Tachyon's.

- Left 40%: the mascot as cream line art with one large gold sparkle behind her head.
- Right 60%: a Headline, set in code by `docs/design-system/banner/banner.html`.
- `ground` dark with a soft radial glow behind the mascot and hairline frame lines in `line` near the top and bottom.
- The artwork is generated without text; the text is set in code from these tokens, so the wording and numbers can change without new art.
