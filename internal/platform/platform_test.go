package platform

import "testing"

func TestNormalize(t *testing.T) {
	cases := []struct{ in, url, site, kind string }{
		{"https://www.youtube.com/watch?v=aqz-KE-bpKQ", "https://www.youtube.com/watch?v=aqz-KE-bpKQ", "youtube", "video"},
		{"youtu.be/aqz-KE-bpKQ", "https://www.youtube.com/watch?v=aqz-KE-bpKQ", "youtube", "video"},
		{"https://m.youtube.com/watch?v=aqz-KE-bpKQ&t=90s", "https://www.youtube.com/watch?v=aqz-KE-bpKQ&t=90", "youtube", "video"},
		{"https://youtube.com/shorts/aqz-KE-bpKQ", "https://www.youtube.com/watch?v=aqz-KE-bpKQ", "youtube", "video"},
		{"https://www.youtube.com/playlist?list=PL12345", "https://www.youtube.com/playlist?list=PL12345", "youtube", "playlist"},
		{"kirameki:" + "https%3A%2F%2Fyoutu.be%2Faqz-KE-bpKQ", "https://www.youtube.com/watch?v=aqz-KE-bpKQ", "youtube", "video"},
		{"https://www.twitch.tv/videos/123456789", "https://www.twitch.tv/videos/123456789", "twitch", "video"},
		{"https://clips.twitch.tv/FunnyClip", "https://clips.twitch.tv/FunnyClip", "twitch", "video"},
		{"https://www.bilibili.com/video/BV1xx411c7mD", "https://www.bilibili.com/video/BV1xx411c7mD", "bilibili", "video"},
		{"https://vimeo.com/76979871", "https://vimeo.com/76979871", "vimeo", "video"},
		{"https://www.dailymotion.com/video/x8abcde", "https://www.dailymotion.com/video/x8abcde", "dailymotion", "video"},
		{"https://soundcloud.com/forss/flickermood", "https://soundcloud.com/forss/flickermood", "soundcloud", "audio"},
		{"https://streamable.com/abcd12", "https://streamable.com/abcd12", "streamable", "video"},
		{"https://www.reddit.com/r/videos/comments/abc123/title/", "https://www.reddit.com/r/videos/comments/abc123/title", "reddit", "video"},
	}
	for _, c := range cases {
		got, err := Normalize(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if got.URL != c.url || got.Site != c.site || got.Kind != c.kind {
			t.Fatalf("%s: got %+v", c.in, got)
		}
	}
}

func TestNormalizeRejects(t *testing.T) {
	for _, in := range []string{
		"", "hello", "https://example.com/watch?v=aqz-KE-bpKQ",
		"https://www.youtube.com/watch?v=short", "javascript:alert(1)",
		"file:///C:/secret", "https://www.youtube.com:8443/watch?v=aqz-KE-bpKQ",
		"kirameki:%zz", "https://netflix.com/watch/123",
	} {
		if _, err := Normalize(in); err == nil {
			t.Fatalf("accepted %q", in)
		}
	}
}

func TestFind(t *testing.T) {
	got := Find("look at (https://youtu.be/aqz-KE-bpKQ) now")
	if got != "https://www.youtube.com/watch?v=aqz-KE-bpKQ" {
		t.Fatalf("got %q", got)
	}
	if Find("nothing here") != "" {
		t.Fatal("found a link in plain text")
	}
}
