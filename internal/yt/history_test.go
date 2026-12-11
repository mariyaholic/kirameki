package yt

import (
	"slices"
	"testing"
	"time"

	"github.com/mariyaholic/kirameki/internal/omoi"
)

func TestMergeHistoryWithOmoi(t *testing.T) {
	account := []VideoItem{
		{ID: "no-time-1", Title: "Account first"},
		{ID: "shared", Platform: "YouTube", Title: "Account title", WatchedAt: 10},
		{ID: "no-time-2", Platform: "youtube", Title: "Account second"},
		{ID: "known", Platform: "youtube", Channel: "Account channel", WatchedAt: 40},
		{ID: "shared", Platform: "youtube", ThumbURL: "https://i.ytimg.com/shared.jpg", WatchedAt: 15},
	}
	local := []omoi.Item{
		{ID: "shared", Platform: " YouTube_Music ", Channel: "Local channel", Watched: 30},
		{ID: "artist/song", Platform: "SoundCloud", Title: "Track", Watched: 50},
		{ID: "v123", Platform: "Twitch", Channel: "Streamer", Watched: 20},
		{ID: "known", Platform: "yt", Title: "Local title", Watched: 35},
		{ID: "shared", Platform: "vimeo", Watched: 12},
	}
	items := MergeHistory(account, local)
	gotIDs := make([]string, 0, len(items))
	for _, item := range items {
		gotIDs = append(gotIDs, item.Platform+":"+item.ID)
	}
	// "no-time-1" sits above every timed video in the account list, so it
	// is newest. "no-time-2" follows "shared", whose YouTube time is 15: Omoi's
	// later play of "shared" (30) lifts "shared" alone, so "no-time-2" sorts
	// at 15, below the Twitch play at 20.
	wantIDs := []string{"youtube:no-time-1", "soundcloud:artist/song", "youtube:known", "youtube:shared", "twitch:v123", "youtube:no-time-2", "vimeo:shared"}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("merged IDs = %v, want %v", gotIDs, wantIDs)
	}
	byID := map[string]VideoItem{}
	for _, item := range items {
		byID[item.Platform+":"+item.ID] = item
	}
	if track := byID["soundcloud:artist/song"]; track.URL != "https://soundcloud.com/artist/song" || track.ShortURL != track.URL || track.Title != "Track" || track.Origin != OriginOmoi {
		t.Errorf("wrong SoundCloud item: %+v", track)
	}
	if known := byID["youtube:known"]; known.WatchedAt != 40 || known.Title != "Local title" ||
		known.Channel != "Account channel" || known.ThumbURL != "https://i.ytimg.com/vi/known/hqdefault.jpg" ||
		known.Origin != OriginYouTube+" + "+OriginOmoi {
		t.Errorf("account history enrichment failed: %+v", known)
	}
	if shared := byID["youtube:shared"]; shared.WatchedAt != 30 || shared.Title != "Account title" || shared.Channel != "Local channel" ||
		shared.ThumbURL != "https://i.ytimg.com/shared.jpg" || shared.URL != youtubeOrigin+"/watch?v=shared" ||
		shared.ShortURL != "https://youtu.be/shared" {
		t.Errorf("duplicate history enrichment failed: %+v", shared)
	}
	if stream := byID["twitch:v123"]; stream.URL != "https://www.twitch.tv/videos/123" || stream.ShortURL != stream.URL || stream.Channel != "Streamer" {
		t.Errorf("wrong Twitch item: %+v", stream)
	}
	if first := byID["youtube:no-time-1"]; first.WatchedAt != 0 || first.Origin != OriginYouTube {
		t.Errorf("an account video without a time must keep none: %+v", first)
	}
	if account[1].Channel != "" || account[1].WatchedAt != 10 || local[0].Platform != " YouTube_Music " {
		t.Fatal("merge modified its inputs")
	}
}

// The merge must not depend on which list arrived first or on the order of
// Omoi's rows with equal times.
func TestMergeHistoryIsStable(t *testing.T) {
	account := []VideoItem{{ID: "a"}, {ID: "b", WatchedAt: 300}, {ID: "c"}, {ID: "d", WatchedAt: 100}}
	local := []omoi.Item{{ID: "x", Platform: "youtube", Watched: 200}, {ID: "b", Platform: "youtube", Watched: 250}}
	ids := func(items []VideoItem) []string {
		out := make([]string, len(items))
		for i, item := range items {
			out[i] = item.ID
		}
		return out
	}
	want := []string{"a", "b", "c", "x", "d"}
	for range 3 {
		if got := ids(MergeHistory(account, local)); !slices.Equal(got, want) {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
	if got := ids(MergeHistory(nil, local)); !slices.Equal(got, []string{"b", "x"}) {
		t.Fatalf("Omoi only = %v", got)
	}
}

// The owner's case: YouTube lists a video under Yesterday that Omoi last saw on
// 1 November. That old Omoi play must not sink it, or the videos below it,
// under Omoi plays from late November.
func TestMergeHistoryOldOmoiPlayKeepsYesterdayOnTop(t *testing.T) {
	loc := time.FixedZone("PHT", 8*3600)
	now := time.Date(2026, 12, 12, 1, 0, 0, 0, loc)
	at := func(m time.Month, d, h int) int64 { return time.Date(2026, m, d, h, 0, 0, 0, loc).Unix() }
	account := []VideoItem{
		{ID: "today", Day: "Today"},
		{ID: "rewatched", Day: "Yesterday"},
		{ID: "after-it", Day: "Yesterday"},
		{ID: "older", Day: "Dec 2"},
	}
	local := []omoi.Item{
		{ID: "rewatched", Platform: "youtube", Watched: at(time.November, 1, 20)},
		{ID: "omoi-late-nov", Platform: "youtube", Watched: at(time.November, 28, 21)},
		{ID: "omoi-yesterday", Platform: "soundcloud", Watched: at(time.December, 11, 9)},
	}
	items := mergeHistory(account, local, now)
	var got []string
	for _, item := range items {
		got = append(got, item.ID)
	}
	want := []string{"today", "rewatched", "after-it", "omoi-yesterday", "older", "omoi-late-nov"}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	for _, item := range items {
		if item.ID == "rewatched" {
			if d := time.Unix(item.WatchedAt, 0).In(loc); d.Day() != 11 || d.Month() != time.December {
				t.Fatalf("rewatched shows %v, want 11 Dec", d)
			}
		}
	}
}

func TestDayBoundsReadsHistoryHeadings(t *testing.T) {
	loc := time.FixedZone("PHT", 8*3600)
	now := time.Date(2026, 12, 12, 1, 0, 0, 0, loc) // a Saturday
	cases := map[string]time.Time{
		"Today":        time.Date(2026, 12, 12, 0, 0, 0, 0, loc),
		"yesterday":    time.Date(2026, 12, 11, 0, 0, 0, 0, loc),
		"Monday":       time.Date(2026, 12, 7, 0, 0, 0, 0, loc),
		"Saturday":     time.Date(2026, 12, 5, 0, 0, 0, 0, loc),
		"Nov 28":       time.Date(2026, 11, 28, 0, 0, 0, 0, loc),
		"Dec 25":       time.Date(2025, 12, 25, 0, 0, 0, 0, loc),
		"Nov 28, 2024": time.Date(2024, 11, 28, 0, 0, 0, 0, loc),
	}
	for label, want := range cases {
		start, end, ok := dayBounds(label, now)
		if !ok || start != want.Unix() || end != want.AddDate(0, 0, 1).Unix() {
			t.Errorf("%q = %v (ok %v), want %v", label, time.Unix(start, 0).In(loc), ok, want)
		}
	}
	for _, label := range []string{"", "This week", "Shorts"} {
		if _, _, ok := dayBounds(label, now); ok {
			t.Errorf("%q resolved to a day", label)
		}
	}
}

func TestCollectVideosTagsHistoryHeadings(t *testing.T) {
	section := func(header string, ids ...string) map[string]any {
		var contents []any
		for _, id := range ids {
			contents = append(contents, map[string]any{"videoRenderer": map[string]any{"videoId": id, "title": map[string]any{"simpleText": id}}})
		}
		s := map[string]any{"contents": contents}
		if header != "" {
			s["header"] = map[string]any{"itemSectionHeaderRenderer": map[string]any{"title": map[string]any{"runs": []any{map[string]any{"text": header}}}}}
		}
		return map[string]any{"itemSectionRenderer": s}
	}
	root := map[string]any{"contents": []any{
		section("Today", "a1", "a2"),
		section("Yesterday", "b1"),
		section("", "b2"), // a continuation page goes on with the same day
		section("Nov 28", "c1"),
	}}
	got := map[string]string{}
	for _, item := range collectVideos(root).Items {
		got[item.ID] = item.Day
	}
	want := map[string]string{"a1": "Today", "a2": "Today", "b1": "Yesterday", "b2": "Yesterday", "c1": "Nov 28"}
	for id, day := range want {
		if got[id] != day {
			t.Errorf("%s heading = %q, want %q", id, got[id], day)
		}
	}
}
