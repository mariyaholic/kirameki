package yt

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
)

func object(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func array(value any) []any {
	result, _ := value.([]any)
	return result
}

func stringValue(value any) string {
	result, _ := value.(string)
	return result
}

func at(value any, path ...string) any {
	for _, key := range path {
		value = object(value)[key]
	}
	return value
}

func textValue(value any) string {
	if value, ok := value.(string); ok {
		return value
	}
	for _, key := range []string{"simpleText", "content", "label"} {
		if value := stringValue(at(value, key)); value != "" {
			return value
		}
	}
	var text strings.Builder
	for _, run := range array(at(value, "runs")) {
		text.WriteString(stringValue(at(run, "text")))
	}
	return text.String()
}

func firstText(renderer any, keys ...string) string {
	for _, key := range keys {
		if value := textValue(at(renderer, key)); value != "" {
			return value
		}
	}
	return ""
}

// walk visits object members in a stable order and preserves array order.
func walk(value any, visit func(string, any) bool) {
	walkDepth(value, 0, func(key string, value any, _ int) bool {
		return visit(key, value)
	})
}

func walkDepth(value any, depth int, visit func(string, any, int) bool) {
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			walkDepth(item, depth+1, visit)
		}
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			if visit(key, value[key], depth) {
				walkDepth(value[key], depth+1, visit)
			}
		}
	}
}

func parseFeed(root map[string]any, fallbackTitle string) FeedResult {
	result := collectVideos(root)
	for _, path := range [][]string{
		{"metadata", "channelMetadataRenderer", "title"},
		{"metadata", "playlistMetadataRenderer", "title"},
		{"header", "feedTabbedHeaderRenderer", "title"},
		{"header", "pageHeaderRenderer", "pageTitle"},
		{"header", "c4TabbedHeaderRenderer", "title"},
		{"header", "playlistHeaderRenderer", "title"},
		{"header", "musicHeaderRenderer", "title"},
	} {
		if result.Title = textValue(at(root, path...)); result.Title != "" {
			return result
		}
	}
	result.Title = fallbackTitle
	return result
}

func parseNext(root map[string]any) WatchNextResult {
	watch := at(root, "contents", "twoColumnWatchNextResults")
	title := stringValue(at(root, "videoDetails", "title"))
	channel := stringValue(at(root, "videoDetails", "author"))
	walk(at(watch, "results"), func(key string, value any) bool {
		switch key {
		case "videoPrimaryInfoRenderer":
			if name := textValue(at(value, "title")); name != "" {
				title = name
			}
		case "videoOwnerRenderer":
			if owner := textValue(at(value, "title")); owner != "" {
				channel = owner
			}
		default:
			return true
		}
		return false
	})
	related := at(watch, "secondaryResults")
	if related == nil {
		related = at(root, "onResponseReceivedEndpoints")
	}
	return WatchNextResult{Title: title, Channel: channel, Related: collectVideos(related).Items}
}

func collectVideos(value any) FeedResult {
	var result FeedResult
	seen := make(map[string]bool)
	var continuationDepth int
	// day is the heading of the History section being read; a section
	// without one continues the day before it.
	day := ""
	walkDepth(value, 0, func(key string, renderer any, depth int) bool {
		var item VideoItem
		switch key {
		case "itemSectionRenderer":
			if label := sectionLabel(at(renderer, "header")); label != "" {
				day = label
			}
			return true
		case "videoRenderer", "gridVideoRenderer", "compactVideoRenderer", "playlistVideoRenderer":
			item = parseVideo(renderer)
		case "lockupViewModel":
			item = parseLockup(renderer)
		case "continuationItemRenderer":
			// A shelf can have its own continuation inside the main feed.
			if result.Continuation == "" || depth < continuationDepth {
				if token := continuationToken(renderer); token != "" {
					result.Continuation, continuationDepth = token, depth
				}
			}
			return false
		default:
			// richItemRenderer wraps a renderer in its content member.
			return true
		}
		if item.ID != "" && !seen[item.ID] {
			seen[item.ID] = true
			item.Day = day
			result.Items = append(result.Items, item)
		}
		return false
	})
	return result
}

// sectionLabel reads a section header's title, whichever renderer wraps it.
func sectionLabel(header any) string {
	for _, key := range slices.Sorted(maps.Keys(object(header))) {
		inner := at(header, key)
		if text := firstText(inner, "title", "headline"); text != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func continuationToken(renderer any) string {
	var found string
	walk(renderer, func(key string, value any) bool {
		if found != "" {
			return false
		}
		if key == "continuationCommand" {
			found = stringValue(at(value, "token"))
			return false
		}
		return true
	})
	return found
}

func parseVideo(renderer any) VideoItem {
	id := stringValue(at(renderer, "videoId"))
	if id == "" {
		id = stringValue(at(renderer, "navigationEndpoint", "watchEndpoint", "videoId"))
	}
	if id == "" {
		return VideoItem{}
	}
	item := youtubeItem(id)
	item.Title = textValue(at(renderer, "title"))
	item.Duration = textValue(at(renderer, "lengthText"))
	if item.Duration == "" {
		walk(at(renderer, "thumbnailOverlays"), func(key string, value any) bool {
			if key == "thumbnailOverlayTimeStatusRenderer" {
				item.Duration = textValue(at(value, "text"))
				return false
			}
			return true
		})
	}
	item.ViewCount = firstText(renderer, "viewCountText", "shortViewCountText")
	item.Published = textValue(at(renderer, "publishedTimeText"))
	if thumb := lastThumbnail(at(renderer, "thumbnail", "thumbnails")); thumb != "" {
		item.ThumbURL = thumb
	}
	for _, key := range []string{"ownerText", "longBylineText", "shortBylineText", "videoOwnerText"} {
		byline := at(renderer, key)
		if item.Channel == "" {
			item.Channel = textValue(byline)
		}
		if item.ChannelID == "" {
			item.ChannelID = channelID(byline)
		}
	}
	if stamp, ok := at(renderer, "watchedAt").(json.Number); ok {
		item.WatchedAt, _ = stamp.Int64()
	} else {
		item.WatchedAt, _ = strconv.ParseInt(stringValue(at(renderer, "watchedAt")), 10, 64)
	}
	return item
}

func parseLockup(renderer any) VideoItem {
	kind := stringValue(at(renderer, "contentType"))
	if kind != "" && kind != "LOCKUP_CONTENT_TYPE_VIDEO" && kind != "LOCKUP_CONTENT_TYPE_SHORTS" {
		return VideoItem{}
	}
	id := stringValue(at(renderer, "contentId"))
	if id == "" {
		return VideoItem{}
	}
	item := youtubeItem(id)
	metadata := at(renderer, "metadata", "lockupMetadataViewModel")
	item.Title = textValue(at(metadata, "title"))
	item.ChannelID = channelID(metadata)
	for _, row := range array(at(metadata, "metadata", "contentMetadataViewModel", "metadataRows")) {
		for _, part := range array(at(row, "metadataParts")) {
			text := at(part, "text")
			label := textValue(text)
			if label == "" {
				continue
			}
			switch {
			case channelID(text) != "":
				item.Channel = label
			case strings.Contains(strings.ToLower(label), " views") || label == "1 view":
				item.ViewCount = label
			case strings.HasSuffix(label, " ago"):
				item.Published = label
			case item.Channel == "":
				item.Channel = label
			}
		}
	}
	image := at(renderer, "contentImage", "thumbnailViewModel")
	if thumb := lastThumbnail(at(image, "image", "sources")); thumb != "" {
		item.ThumbURL = thumb
	}
	walk(at(image, "overlays"), func(key string, value any) bool {
		if key == "thumbnailBadgeViewModel" {
			if badge := textValue(at(value, "text")); strings.Contains(badge, ":") || badge == "LIVE" {
				item.Duration = badge
			}
			return false
		}
		return true
	})
	return item
}

func lastThumbnail(value any) string {
	for _, image := range slices.Backward(array(value)) {
		if imageURL := stringValue(at(image, "url")); imageURL != "" {
			if strings.HasPrefix(imageURL, "//") {
				return "https:" + imageURL
			}
			return imageURL
		}
	}
	return ""
}

func channelID(value any) string {
	var id string
	walk(value, func(key string, value any) bool {
		if id != "" {
			return false
		}
		if key == "browseEndpoint" {
			if browseID := stringValue(at(value, "browseId")); strings.HasPrefix(browseID, "UC") {
				id = browseID
			}
			return false
		}
		return true
	})
	return id
}
