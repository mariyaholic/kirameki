//go:build windows

package presence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSidecarLifecycle(t *testing.T) {
	dir := t.TempDir()
	a := &Activity{Platform: "YouTube", ID: "x", Title: "A video", URL: "https://www.youtube.com/watch?v=x", Start: 10}
	if err := Sidecar(dir, a); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "now-playing.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got Activity
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Title != "A video" || got.Platform != "YouTube" {
		t.Fatalf("round trip lost fields: %+v", got)
	}
	if err := Sidecar(dir, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "now-playing.json")); !os.IsNotExist(err) {
		t.Fatal("sidecar survived a stop")
	}
}

// The golden file is the now-playing.json contract that Yozora reads. Any
// change to the field names, their order or their units shows up here.
func TestSidecarMatchesGolden(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("testdata", "now-playing.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := record(&Activity{
		Platform: "YouTube", ID: "aqz-KE-bpKQ", Title: "Big Buck Bunny", Channel: "Blender",
		URL: "https://www.youtube.com/watch?v=aqz-KE-bpKQ", Start: 1760000000,
		Paused: true, Position: 30.5, Duration: 596,
	}, time.Unix(1760000030, 0))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Fatalf("now-playing.json drifted from the contract:\n%s\nwant:\n%s", got, want)
	}
}

func TestSidecarStampsSchemaAndTime(t *testing.T) {
	dir := t.TempDir()
	before := time.Now().Unix()
	if err := Sidecar(dir, &Activity{Title: "A video"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "now-playing.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got Activity
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Schema != Schema || got.Updated < before {
		t.Fatalf("schema %d, updated_at %d (wrote at or after %d)", got.Schema, got.Updated, before)
	}
}

func TestTruncate(t *testing.T) {
	long := ""
	for i := 0; i < 200; i++ {
		long += "a"
	}
	if got := []rune(truncate(long, 128)); len(got) != 128 {
		t.Fatalf("got %d runes", len(got))
	}
	if truncate("short", 10) != "short" {
		t.Fatal("short text changed")
	}
}
