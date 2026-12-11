// Package platform turns a pasted or clicked address into one canonical link,
// and names the site it belongs to. Every host here has a yt-dlp extractor.
package platform

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// ErrUnsupported means no extractor in this build handles the address.
var ErrUnsupported = errors.New("that address is not a video link Kirameki can play")

// Target is one validated video, audio item or playlist.
type Target struct {
	Site  string // youtube, vimeo, …
	Name  string // YouTube, Vimeo, …
	ID    string
	Kind  string // video, audio, playlist
	URL   string // canonical, safe to hand to mpv
	Start string // seconds, when the link carried a timestamp
}

var (
	ytID   = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	listID = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)
	start  = regexp.MustCompile(`^(t=)?([0-9]{1,6})s?$|^([0-9]{1,2}h)?([0-9]{1,3}m)?([0-9]{1,3}s)?$`)
	dotted = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)
)

// Sites lists the hosts Kirameki understands, in the order the UI shows them.
var Sites = []string{
	"YouTube", "YouTube Music", "Twitch", "Bilibili", "Vimeo", "Dailymotion",
	"Niconico", "SoundCloud", "Rumble", "Odysee", "Streamable", "Reddit", "Facebook",
}

func normalizeHost(s string) string {
	h := strings.ToLower(s)
	for _, p := range []string{"www.", "m.", "mobile.", "music."} {
		h = strings.TrimPrefix(h, p)
	}
	return h
}

// Normalize returns the canonical target for raw, which may be a bare host, a
// full URL, or a kirameki: link from the browser button.
func Normalize(raw string) (Target, error) {
	s := strings.TrimSpace(raw)
	if rest, ok := cutFold(s, "kirameki:"); ok {
		rest = strings.TrimPrefix(rest, "//")
		dec, err := url.QueryUnescape(rest)
		if err != nil {
			return Target{}, ErrUnsupported
		}
		s = strings.TrimSpace(dec)
	}
	if !strings.Contains(s, "://") && looksLikeHost(s) {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" {
		return Target{}, ErrUnsupported
	}
	return fromURL(u)
}

func fromURL(u *url.URL) (Target, error) {
	host := normalizeHost(u.Hostname())
	path := strings.Trim(u.Path, "/")
	q := u.Query()

	switch host {
	case "youtu.be":
		return youtubeVideo("YouTube", path, q, "")
	case "youtube.com", "youtube-nocookie.com":
		switch {
		case path == "watch":
			return youtubeVideo("YouTube", q.Get("v"), q, "")
		case path == "playlist":
			return youtubePlaylist("YouTube", q.Get("list"))
		}
		if p := strings.Split(path, "/"); len(p) == 2 && (p[0] == "shorts" || p[0] == "live" || p[0] == "embed" || p[0] == "v") {
			return youtubeVideo("YouTube", p[1], q, "")
		}
	case "twitch.tv":
		if p := strings.Split(path, "/"); len(p) == 2 && p[0] == "videos" && dotted.MatchString(p[1]) {
			return Target{Site: "twitch", Name: "Twitch", ID: p[1], Kind: "video", URL: "https://www.twitch.tv/videos/" + p[1]}, nil
		}
	case "clips.twitch.tv":
		if dotted.MatchString(path) {
			return Target{Site: "twitch", Name: "Twitch", ID: path, Kind: "video", URL: "https://clips.twitch.tv/" + path}, nil
		}
	case "bilibili.com":
		if p := strings.Split(path, "/"); len(p) == 2 && p[0] == "video" && dotted.MatchString(p[1]) {
			return Target{Site: "bilibili", Name: "Bilibili", ID: p[1], Kind: "video", URL: "https://www.bilibili.com/video/" + p[1]}, nil
		}
	case "vimeo.com":
		if dotted.MatchString(path) && !strings.Contains(path, "/") {
			return Target{Site: "vimeo", Name: "Vimeo", ID: path, Kind: "video", URL: "https://vimeo.com/" + path}, nil
		}
	case "dailymotion.com":
		if p := strings.Split(path, "/"); len(p) == 2 && p[0] == "video" && dotted.MatchString(p[1]) {
			return Target{Site: "dailymotion", Name: "Dailymotion", ID: p[1], Kind: "video", URL: "https://www.dailymotion.com/video/" + p[1]}, nil
		}
	case "nicovideo.jp":
		if p := strings.Split(path, "/"); len(p) == 2 && p[0] == "watch" && dotted.MatchString(p[1]) {
			return Target{Site: "niconico", Name: "Niconico", ID: p[1], Kind: "video", URL: "https://www.nicovideo.jp/watch/" + p[1]}, nil
		}
	case "soundcloud.com":
		if path != "" && !strings.HasPrefix(path, "discover") {
			return Target{Site: "soundcloud", Name: "SoundCloud", ID: path, Kind: "audio", URL: "https://soundcloud.com/" + path}, nil
		}
	case "rumble.com":
		if strings.HasSuffix(path, ".html") && dotted.MatchString(strings.TrimSuffix(path, ".html")) {
			return Target{Site: "rumble", Name: "Rumble", ID: path, Kind: "video", URL: "https://rumble.com/" + path}, nil
		}
	case "odysee.com":
		if strings.Contains(path, "/") && strings.HasPrefix(path, "@") {
			return Target{Site: "odysee", Name: "Odysee", ID: path, Kind: "video", URL: "https://odysee.com/" + path}, nil
		}
	case "streamable.com":
		if dotted.MatchString(path) && !strings.Contains(path, "/") {
			return Target{Site: "streamable", Name: "Streamable", ID: path, Kind: "video", URL: "https://streamable.com/" + path}, nil
		}
	case "reddit.com":
		if p := strings.Split(path, "/"); len(p) >= 4 && p[0] == "r" && p[2] == "comments" {
			return Target{Site: "reddit", Name: "Reddit", ID: p[3], Kind: "video", URL: "https://www.reddit.com/" + path}, nil
		}
	case "facebook.com":
		if path == "watch" && q.Get("v") != "" {
			return Target{Site: "facebook", Name: "Facebook", ID: q.Get("v"), Kind: "video", URL: "https://www.facebook.com/watch/?v=" + q.Get("v")}, nil
		}
	}
	return Target{}, ErrUnsupported
}

func youtubeVideo(name, id string, q url.Values, extra string) (Target, error) {
	if !ytID.MatchString(id) {
		return Target{}, ErrUnsupported
	}
	t := Target{Site: "youtube", Name: name, ID: id, Kind: "video", URL: "https://www.youtube.com/watch?v=" + id}
	if list := q.Get("list"); list != "" && listID.MatchString(list) {
		t.URL += "&list=" + list
	}
	for _, k := range []string{"t", "start"} {
		if v := q.Get(k); v != "" && start.MatchString(v) {
			t.Start = strings.TrimSuffix(strings.TrimPrefix(v, "t="), "s")
			break
		}
	}
	if t.Start != "" {
		t.URL += "&t=" + t.Start
	}
	return t, nil
}

func youtubePlaylist(name, id string) (Target, error) {
	if !listID.MatchString(id) {
		return Target{}, ErrUnsupported
	}
	return Target{Site: "youtube", Name: name, ID: id, Kind: "playlist", URL: "https://www.youtube.com/playlist?list=" + id}, nil
}

// Find returns the first supported link in a block of text, or "".
func Find(text string) string {
	for _, f := range strings.Fields(text) {
		f = strings.Trim(f, `"'<>()[]{},.;`)
		if t, err := Normalize(f); err == nil {
			return t.URL
		}
	}
	return ""
}

func looksLikeHost(s string) bool {
	l := strings.ToLower(s)
	for _, h := range []string{
		"youtube.com/", "youtu.be/", "youtube-nocookie.com/", "twitch.tv/", "clips.twitch.tv/",
		"bilibili.com/", "vimeo.com/", "dailymotion.com/", "nicovideo.jp/", "soundcloud.com/",
		"rumble.com/", "odysee.com/", "streamable.com/", "reddit.com/", "facebook.com/",
	} {
		if strings.HasPrefix(l, h) {
			return true
		}
	}
	return false
}

func cutFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return s, false
}
