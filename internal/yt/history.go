package yt

import (
	"cmp"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/mariyaholic/kirameki/internal/omoi"
)

// MergeHistory combines account and local plays, newest first, sorted on one
// watch time per video whatever its source:
//
//   - an Omoi play is its exact time;
//   - a YouTube video gets a time inside the day of the History heading it sat
//     under, kept in YouTube's own order (the list is newest first);
//   - a video in both takes the later of the two.
//
// YouTube's times come from YouTube alone, so an old Omoi play of a video
// rewatched yesterday lifts nothing and sinks nothing below it. A YouTube
// video with no heading and no time sorts just after the video above it in
// YouTube's list and shows no date. The order depends only on the two lists,
// not on which arrived first.
func MergeHistory(account []VideoItem, local []omoi.Item) []VideoItem {
	return mergeHistory(account, local, time.Now())
}

func mergeHistory(account []VideoItem, local []omoi.Item, now time.Time) []VideoItem {
	type videoKey struct{ platform, id string }
	index := make(map[videoKey]int, len(account)+len(local))
	items := make([]VideoItem, 0, len(account)+len(local))
	// own is each account video's latest time from YouTube alone, and days
	// its History heading.
	own := make([]int64, 0, len(account))
	days := make([]string, 0, len(account))
	add := func(item VideoItem) {
		item.Platform = normalizedPlatform(item.Platform)
		item.ID = strings.TrimSpace(item.ID)
		key := videoKey{item.Platform, item.ID}
		if i, present := index[key]; present && item.ID != "" {
			existing := &items[i]
			if existing.Origin != item.Origin && !strings.Contains(existing.Origin, item.Origin) {
				existing.Origin = existing.Origin + " + " + item.Origin
			}
			existing.WatchedAt = max(existing.WatchedAt, item.WatchedAt)
			if item.Origin == OriginYouTube && i < len(own) {
				own[i] = max(own[i], item.WatchedAt)
			}
			existing.Title = cmp.Or(existing.Title, item.Title)
			existing.Channel = cmp.Or(existing.Channel, item.Channel)
			existing.ChannelID = cmp.Or(existing.ChannelID, item.ChannelID)
			existing.URL = cmp.Or(existing.URL, item.URL)
			existing.ShortURL = cmp.Or(existing.ShortURL, item.ShortURL)
			existing.Duration = cmp.Or(existing.Duration, item.Duration)
			existing.ThumbURL = cmp.Or(existing.ThumbURL, item.ThumbURL)
			existing.ViewCount = cmp.Or(existing.ViewCount, item.ViewCount)
			existing.Published = cmp.Or(existing.Published, item.Published)
			return
		}
		index[key] = len(items)
		items = append(items, item)
		if item.Origin == OriginYouTube {
			own = append(own, item.WatchedAt)
			days = append(days, item.Day)
		}
	}
	for _, item := range account {
		if item.Platform == "" {
			item.Platform = "youtube"
		}
		item.Origin = OriginYouTube
		add(item)
	}
	accountLen := len(items)
	for _, item := range local {
		add(VideoItem{
			ID: item.ID, Platform: item.Platform, Title: item.Title,
			Channel: item.Channel, WatchedAt: item.Watched, Origin: OriginOmoi,
		})
	}
	for i := range items {
		item := &items[i]
		if item.ID == "" {
			continue
		}
		if item.Platform == "youtube" {
			defaults := youtubeItem(item.ID)
			item.URL = cmp.Or(item.URL, defaults.URL)
			item.ShortURL = cmp.Or(item.ShortURL, defaults.ShortURL)
			item.ThumbURL = cmp.Or(item.ThumbURL, defaults.ThumbURL)
		} else {
			item.URL = cmp.Or(item.URL, localVideoURL(item.Platform, item.ID))
			item.ShortURL = cmp.Or(item.ShortURL, item.URL)
		}
	}
	// Walk YouTube's list newest first. ceiling is the time of the video
	// above, so YouTube's order holds; a heading bounds it to its day.
	keys := make([]int64, len(items))
	ceiling := int64(math.MaxInt64)
	day := ""
	for i := range items {
		keys[i] = items[i].WatchedAt
		if i >= accountLen {
			continue
		}
		day = cmp.Or(days[i], day)
		start, end, dated := dayBounds(day, now)
		youtube := own[i]
		switch {
		case youtube > 0:
		case dated:
			youtube = max(min(ceiling, end-1, now.Unix()), start)
		default:
			youtube = ceiling
		}
		ceiling = min(ceiling, youtube)
		omoiTime := items[i].WatchedAt
		if own[i] == 0 && !dated {
			// No date from YouTube: an Omoi time can only lift the video.
			keys[i] = max(ceiling, omoiTime)
			continue
		}
		keys[i] = max(youtube, omoiTime)
		items[i].WatchedAt = keys[i]
	}
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(keys[b], keys[a]) })
	sorted := make([]VideoItem, len(items))
	for i, j := range order {
		sorted[i] = items[j]
	}
	return sorted
}

func normalizedPlatform(platform string) string {
	platform = strings.ToLower(strings.TrimSpace(platform))
	platform = strings.ReplaceAll(platform, "_", "-")
	switch platform {
	case "yt", "youtube music", "youtube-music", "youtube.com", "youtu.be":
		return "youtube"
	case "sound cloud", "sound-cloud", "soundcloud.com":
		return "soundcloud"
	case "twitch.tv":
		return "twitch"
	case "nico", "nicovideo", "nicovideo.jp":
		return "niconico"
	default:
		return platform
	}
}

func youtubeItem(id string) VideoItem {
	return VideoItem{
		ID: id, Platform: "youtube",
		URL:      youtubeOrigin + "/watch?v=" + url.QueryEscape(id),
		ShortURL: "https://youtu.be/" + url.PathEscape(id),
		ThumbURL: "https://i.ytimg.com/vi/" + url.PathEscape(id) + "/hqdefault.jpg",
	}
}

// Omoi also supplies path IDs for services with no standalone video ID.
func localVideoURL(platform, id string) string {
	if target, err := url.Parse(id); err == nil && validHTTPURL(target) {
		return target.String()
	}
	path := (&url.URL{Path: "/" + strings.Trim(id, "/")}).EscapedPath()
	switch platform {
	case "soundcloud":
		return "https://soundcloud.com" + path
	case "twitch":
		vod := strings.TrimPrefix(id, "v")
		if vod != "" && strings.Trim(vod, "0123456789") == "" {
			return "https://www.twitch.tv/videos/" + vod
		}
		return "https://clips.twitch.tv" + path
	case "bilibili":
		return "https://www.bilibili.com/video" + path
	case "vimeo":
		return "https://vimeo.com" + path
	case "dailymotion":
		return "https://www.dailymotion.com/video" + path
	case "niconico":
		return "https://www.nicovideo.jp/watch" + path
	case "rumble":
		return "https://rumble.com" + path
	case "odysee":
		return "https://odysee.com" + path
	case "streamable":
		return "https://streamable.com" + path
	case "reddit":
		return "https://www.reddit.com/comments" + path + "/"
	case "facebook":
		return "https://www.facebook.com/watch/?v=" + url.QueryEscape(id)
	default:
		return ""
	}
}

// dayBounds resolves a History heading to the local day it names, as Unix
// seconds [start, end). YouTube writes "Today", "Yesterday", a weekday for
// the past week, "Nov 28" for this year and "Nov 28, 2025" before it.
func dayBounds(label string, now time.Time) (start, end int64, ok bool) {
	label = strings.TrimSpace(label)
	if label == "" {
		return 0, 0, false
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var day time.Time
	switch strings.ToLower(label) {
	case "today":
		day = today
	case "yesterday":
		day = today.AddDate(0, 0, -1)
	default:
		for wd := time.Sunday; wd <= time.Saturday; wd++ {
			if strings.EqualFold(label, wd.String()) {
				back := (int(today.Weekday()) - int(wd) + 7) % 7
				if back == 0 {
					back = 7
				}
				day = today.AddDate(0, 0, -back)
			}
		}
		if day.IsZero() {
			if t, err := time.ParseInLocation("Jan 2, 2006", label, now.Location()); err == nil {
				day = t
			} else if t, err := time.ParseInLocation("Jan 2", label, now.Location()); err == nil {
				day = time.Date(now.Year(), t.Month(), t.Day(), 0, 0, 0, 0, now.Location())
				if day.After(today) {
					day = day.AddDate(-1, 0, 0)
				}
			} else {
				return 0, 0, false
			}
		}
	}
	return day.Unix(), day.AddDate(0, 0, 1).Unix(), true
}
