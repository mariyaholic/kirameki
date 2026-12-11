package yt

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const browseFixture = `{
  "header":{"pageHeaderRenderer":{"pageTitle":"Fixture Feed"}},
  "contents":{"richGridRenderer":{"contents":[
    {"richItemRenderer":{"content":{"videoRenderer":{
      "videoId":"video1","title":{"runs":[{"text":"First "},{"text":"video"}]},
      "ownerText":{"runs":[{"text":"Creator","navigationEndpoint":{"browseEndpoint":{"browseId":"UCfixture"}}}]},
      "thumbnail":{"thumbnails":[null,{"url":"//i.ytimg.com/fixture.jpg"}]},
      "lengthText":{"simpleText":"4:20"},"viewCountText":{"simpleText":"20 views"},
      "publishedTimeText":{"simpleText":"2 days ago"},"watchedAt":1700000000
    }}}},
    {"gridVideoRenderer":{"videoId":"grid","title":{"simpleText":"Grid"}}},
    {"playlistVideoRenderer":{"navigationEndpoint":{"watchEndpoint":{"videoId":"playlist"}},"title":"Playlist"}},
    {"videoRenderer":{"videoId":"video1"}},
    {"videoRenderer":42},
    {"shelfRenderer":{"content":{"horizontalListRenderer":{"items":[
      {"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"shelf-only"}}}}
    ]}}}},
    {"continuationItemRenderer":{"continuationEndpoint":{"commandExecutorCommand":{"commands":[
       {"continuationCommand":{"token":"next-page"}}
    ]}}}}
  ]}}
}`

const nextFixture = `{"contents":{"twoColumnWatchNextResults":{
  "results":{"results":{"contents":[
    {"videoPrimaryInfoRenderer":{"title":{"runs":[{"text":"Now Playing"}]}}},
    {"videoSecondaryInfoRenderer":{"owner":{"videoOwnerRenderer":{"title":{"simpleText":"Current Channel"}}}}}
  ]}},
  "secondaryResults":{"secondaryResults":{"results":[
    {"compactVideoRenderer":{"videoId":"compact","title":{"simpleText":"Compact"}}},
    {"lockupViewModel":{
      "contentId":"lockup","contentType":"LOCKUP_CONTENT_TYPE_VIDEO",
      "contentImage":{"thumbnailViewModel":{
        "image":{"sources":[{"url":"//i.ytimg.com/lockup.jpg"}]},
        "overlays":[{"thumbnailBottomOverlayViewModel":{"badges":[{"thumbnailBadgeViewModel":{"text":"3:24"}}]}}]
      }},
      "metadata":{"lockupMetadataViewModel":{
        "title":{"content":"Lockup"},"metadata":{"contentMetadataViewModel":{"metadataRows":[
          {"metadataParts":[{"text":{"content":"Lockup Creator","commandRuns":[{"onTap":{"innertubeCommand":{"browseEndpoint":{"browseId":"UClockup"}}}}]}}]},
          {"metadataParts":[{"text":{"content":"12 views"}},{"text":{"content":"3 weeks ago"}}]}
        ]}}
      }}
    }},
    {"lockupViewModel":{"contentId":"mix","contentType":"LOCKUP_CONTENT_TYPE_PLAYLIST"}},
    {"lockupViewModel":{"contentId":false}}
  ]}}
}}}`

func verifyYouTubeHeaders(t *testing.T, r *http.Request) {
	t.Helper()
	for key, want := range map[string]string{
		"Origin": youtubeOrigin, "Referer": youtubeOrigin + "/", "X-Origin": youtubeOrigin,
	} {
		if r.Header.Get(key) != want {
			t.Errorf("incorrect %s header", key)
		}
	}
	cookie, err := r.Cookie("SAPISID")
	if err != nil || cookie.Value != "fixture" {
		t.Error("missing session cookie")
	}
	prefix, remainder, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	stamp, signature, _ := strings.Cut(remainder, "_")
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	hash := fmt.Sprintf("%x", sha1.Sum([]byte(stamp+" fixture "+youtubeOrigin)))
	if prefix != "SAPISIDHASH" || err != nil || time.Since(time.Unix(seconds, 0)).Abs() > time.Minute || signature != hash {
		t.Error("invalid SAPISIDHASH authorization")
	}
}

func TestInnerTubeBrowseSearchNextPlayerAndPings(t *testing.T) {
	dir := t.TempDir()
	store := testStore(t, dir, Cookie{Name: "SAPISID", Value: "fixture", Domain: ".youtube.com", Path: "/"})
	var playbackCount, watchtimeCount atomic.Int32
	var checkNonce atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyYouTubeHeaders(t, r)
		if r.URL.Path == "/api/playback" || r.URL.Path == "/api/watchtime" {
			query := r.URL.Query()
			if r.Method != http.MethodGet || query.Get("cpn") != checkNonce.Load() ||
				query.Get("el") != "detailpage" || query.Get("ns") != "yt" || query.Get("keep") != "1" {
				t.Error("playback tracking request lost GET parameters")
			}
			if r.URL.Path == "/api/watchtime" {
				watchtimeCount.Add(1)
				if query.Get("st") != "0.5" || query.Get("et") != "19.25" || query.Get("len") != "60" {
					t.Errorf("wrong watchtime query: %v", query)
				}
			} else {
				playbackCount.Add(1)
			}
			http.SetCookie(w, &http.Cookie{Name: "PING", Value: "recorded", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost || r.Header.Get("X-YouTube-Client-Name") != "1" ||
			r.Header.Get("X-YouTube-Client-Version") != defaultClientVersion ||
			r.Header.Get("X-Goog-Visitor-Id") != "visitor" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("incomplete InnerTube request headers")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		settings := object(at(body, "context", "client"))
		for key, want := range map[string]string{
			"clientName": "WEB", "clientVersion": defaultClientVersion, "visitorData": "visitor", "hl": "en", "gl": "US",
		} {
			if settings[key] != want {
				t.Errorf("invalid client context field %s", key)
			}
		}
		http.SetCookie(w, &http.Cookie{Name: "CAPTURED", Value: "yes", Domain: ".youtube.com", Path: "/"})
		switch r.URL.Path {
		case "/youtubei/v1/browse":
			if token := stringValue(body["continuation"]); token != "" {
				if token != "next-page" || body["browseId"] != nil {
					t.Error("browse continuation request included the wrong parameters")
				}
				_, _ = fmt.Fprint(w, `{"onResponseReceivedActions":[{"appendContinuationItemsAction":{"continuationItems":[{"gridVideoRenderer":{"videoId":"page2"}}]}}]}`)
				return
			}
			browseID := stringValue(body["browseId"])
			switch browseID {
			case "FEwhat_to_watch", "FEsubscriptions", "FEhistory", "VLWL", "UCfixture", "VLPLfixture":
			default:
				t.Errorf("unexpected browseId %q", browseID)
			}
			// Echo the browse ID to prove each client method chose the right feed.
			_, _ = fmt.Fprint(w, strings.Replace(browseFixture, "Fixture Feed", browseID, 1))
		case "/youtubei/v1/search":
			if body["query"] != "fixture query" {
				t.Error("incorrect search query")
			}
			_, _ = fmt.Fprint(w, `{"contents":[null,{"videoRenderer":{"videoId":"search","title":{"simpleText":"Search hit"}}}]}`)
		case "/youtubei/v1/next":
			if body["videoId"] != "video1" {
				t.Error("incorrect next video ID")
			}
			_, _ = fmt.Fprint(w, nextFixture)
		case "/youtubei/v1/player":
			if body["videoId"] != "video1" {
				t.Error("incorrect player video ID")
			}
			_, _ = fmt.Fprintf(w, `{"playbackTracking":{"videostatsPlaybackUrl":{"baseUrl":%q},"videostatsWatchtimeUrl":{"baseUrl":%q}}}`,
				"http://"+r.Host+"/api/playback?keep=1", "http://"+r.Host+"/api/watchtime?keep=1")
		default:
			t.Errorf("unexpected endpoint %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, HTTPClient: server.Client(), Store: store, VisitorData: "visitor"}
	ctx := t.Context()
	for _, test := range []struct {
		title string
		call  func(context.Context, string) (FeedResult, error)
	}{
		{"FEwhat_to_watch", client.Home}, {"FEsubscriptions", client.Subscriptions}, {"FEhistory", client.History},
		{"VLWL", client.WatchLater},
		{"UCfixture", func(ctx context.Context, token string) (FeedResult, error) {
			return client.Channel(ctx, "UCfixture", token)
		}},
		{"VLPLfixture", func(ctx context.Context, token string) (FeedResult, error) {
			return client.Playlist(ctx, "PLfixture", token)
		}},
	} {
		t.Run(test.title, func(t *testing.T) {
			feed, err := test.call(ctx, "")
			if err != nil || feed.Title != test.title || len(feed.Items) != 3 || feed.Continuation != "next-page" {
				t.Fatalf("feed = %+v, error = %v", feed, err)
			}
			item := feed.Items[0]
			if item.ID != "video1" || item.Platform != "youtube" || item.Title != "First video" ||
				item.Channel != "Creator" || item.ChannelID != "UCfixture" || item.Duration != "4:20" ||
				item.ViewCount != "20 views" || item.Published != "2 days ago" || item.WatchedAt != 1700000000 ||
				item.ThumbURL != "https://i.ytimg.com/fixture.jpg" || item.URL != youtubeOrigin+"/watch?v=video1" ||
				item.ShortURL != "https://youtu.be/video1" || feed.Items[1].ID != "grid" || feed.Items[2].ID != "playlist" {
				t.Errorf("wrong first-page items: %+v", feed.Items)
			}
		})
	}
	page, err := client.Home(ctx, "next-page")
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "page2" || page.Continuation != "" {
		t.Fatalf("continued page = %+v, error = %v", page, err)
	}
	search, err := client.Search(ctx, "fixture query", "")
	if err != nil || search.Title != "fixture query" || len(search.Items) != 1 || search.Items[0].ID != "search" {
		t.Fatalf("search = %+v, error = %v", search, err)
	}
	next, err := client.Next(ctx, "video1")
	if err != nil || next.Title != "Now Playing" || next.Channel != "Current Channel" || len(next.Related) != 2 {
		t.Fatalf("next = %+v, error = %v", next, err)
	}
	lockup := next.Related[1]
	if next.Related[0].ID != "compact" || lockup.ID != "lockup" || lockup.Title != "Lockup" ||
		lockup.Channel != "Lockup Creator" || lockup.ChannelID != "UClockup" || lockup.ThumbURL != "https://i.ytimg.com/lockup.jpg" ||
		lockup.ViewCount != "12 views" || lockup.Published != "3 weeks ago" || lockup.Duration != "3:24" {
		t.Errorf("related = %+v", next.Related)
	}
	pings, err := client.PlayerPings(ctx, "video1")
	if err != nil || len(pings.CPN) != 16 || pings.PlaybackURL != server.URL+"/api/playback?keep=1" ||
		pings.WatchtimeURL != server.URL+"/api/watchtime?keep=1" {
		t.Fatalf("pings = %+v, error = %v", pings, err)
	}
	checkNonce.Store(pings.CPN)
	if err := client.ReportPlayback(ctx, pings); err != nil {
		t.Fatal(err)
	}
	if err := client.ReportWatchtime(ctx, pings, .5, 19.25, 60); err != nil {
		t.Fatal(err)
	}
	if playbackCount.Load() != 1 || watchtimeCount.Load() != 1 {
		t.Fatal("expected one request per ping")
	}
	reopened := testStore(t, dir)
	for _, marker := range []string{"CAPTURED=yes", "PING=recorded"} {
		if !slices.Contains(strings.Split(reopened.CookieHeader(), "; "), marker) {
			t.Errorf("missing persisted %s cookie", marker)
		}
	}
}

func TestYouTubeResponseRedirectKeepsCredentialsOnOrigin(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("a request followed the redirect to a different origin")
	}))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "REDIRECT", Value: "captured", Path: "/"})
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	store := testStore(t, t.TempDir(), Cookie{Name: "SAPISID", Value: "fixture"})
	client := &Client{BaseURL: server.URL, Store: store}
	if _, err := client.Home(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("expected redirect status, got %v", err)
	}
	if !strings.Contains(store.CookieHeader(), "REDIRECT=captured") {
		t.Fatal("the redirect response cookie was not persisted")
	}
	err := client.ReportPlayback(t.Context(), PlaybackPings{PlaybackURL: other.URL, CPN: "1234567890abcdef"})
	if err == nil {
		t.Fatal("an unrelated tracking URL was accepted")
	}
}
