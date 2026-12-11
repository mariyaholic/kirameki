package ui

import (
	"strings"
	"testing"
)

func TestShareTextUsesTheOriginalLinkAndTheTag(t *testing.T) {
	yt := MediaCard{Platform: "youtube", ID: "dQw4w9WgXcQ", URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=x"}
	cases := []struct {
		name     string
		card     MediaCard
		pos      float64
		tag      bool
		fromTime bool
		want     string
	}{
		{"youtube, tag", yt, 42.7, true, false, "https://youtu.be/dQw4w9WgXcQ\r\n" + ShareTagText + " · " + RepoURL},
		{"youtube from time", yt, 42.7, false, true, "https://youtu.be/dQw4w9WgXcQ?t=42"},
		{"youtube at the start", yt, 0.4, false, true, "https://youtu.be/dQw4w9WgXcQ"},
		{"other site keeps its page", MediaCard{Platform: "twitch", ID: "v1", URL: "https://www.twitch.tv/videos/1"}, 90, false, true, "https://www.twitch.tv/videos/1"},
	}
	for _, c := range cases {
		got, fragment := ShareText(c.card, c.pos, c.tag, c.fromTime)
		if got != c.want {
			t.Errorf("%s: text %q, want %q", c.name, got, c.want)
		}
		if !strings.Contains(fragment, `href="`+strings.SplitN(c.want, "\r\n", 2)[0]+`"`) {
			t.Errorf("%s: fragment %q has no link to the video", c.name, fragment)
		}
		if c.tag != strings.Contains(fragment, RepoURL) {
			t.Errorf("%s: fragment %q, tag %v", c.name, fragment, c.tag)
		}
	}
	if text, _ := ShareText(MediaCard{Platform: "local"}, 0, true, false); text != "" {
		t.Errorf("a card with no link shares %q", text)
	}
}

func TestClipboardHTMLOffsetsPointAtTheFragment(t *testing.T) {
	fragment := `<a href="https://youtu.be/x">https://youtu.be/x</a>`
	doc := string(clipboardHTML(fragment))
	field := func(name string) int {
		i := strings.Index(doc, name+":")
		if i < 0 {
			t.Fatalf("no %s in %q", name, doc)
		}
		n := 0
		for _, r := range doc[i+len(name)+1 : i+len(name)+11] {
			n = n*10 + int(r-'0')
		}
		return n
	}
	if got := doc[field("StartFragment"):field("EndFragment")]; got != fragment {
		t.Fatalf("fragment offsets select %q", got)
	}
	if !strings.HasPrefix(doc[field("StartHTML"):], "<html>") || field("EndHTML") != len(doc) {
		t.Fatalf("HTML offsets wrong in %q", doc)
	}
}
