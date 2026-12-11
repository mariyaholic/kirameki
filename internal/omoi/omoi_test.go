package omoi

import (
	"context"
	"errors"
	"testing"
	"time"
)

const sample = `[
 {"view_id":1,"item_id":1,"platform":"youtube","external_id":"aaa","title":"First - YouTube","started_at":100},
 {"view_id":2,"item_id":2,"platform":"youtube","external_id":"bbb","channel":"Chan","title":null,"started_at":200},
 {"view_id":3,"item_id":1,"platform":"youtube","external_id":"aaa","title":"First again - YouTube","started_at":300},
 {"view_id":4,"item_id":3,"platform":"local","external_id":"c:/x.mkv","title":"Local","started_at":400},
 {"view_id":5,"item_id":4,"platform":"twitch","external_id":"v123","title":"Stream | Twitch","started_at":150}
]`

func TestParseKeepsNewestPerVideo(t *testing.T) {
	items, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("want 3 items, got %d: %+v", len(items), items)
	}
	if items[0].ID != "aaa" || items[0].Title != "First again" {
		t.Fatalf("newest opening did not win: %+v", items[0])
	}
	if items[1].ID != "bbb" || items[1].Title != "" || items[1].Channel != "Chan" {
		t.Fatalf("null title handling: %+v", items[1])
	}
	if items[2].Title != "Stream" {
		t.Fatalf("suffix not cleaned: %+v", items[2])
	}
}

// reset puts the package cache back to a fresh start with a counting export.
func reset(t *testing.T, fn func(string) ([]Item, error)) *int {
	t.Helper()
	runs := 0
	mu.Lock()
	cached, lastErr, triedAt, refreshing = nil, nil, time.Time{}, false
	runExport = func(exe string) ([]Item, error) { mu.Lock(); runs++; mu.Unlock(); return fn(exe) }
	mu.Unlock()
	t.Cleanup(func() {
		waitIdle(t)
		mu.Lock()
		cached, lastErr, triedAt, refreshing, runExport = nil, nil, time.Time{}, false, export
		mu.Unlock()
	})
	return &runs
}

func waitIdle(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		busy := refreshing
		mu.Unlock()
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("export never finished")
		}
		time.Sleep(time.Millisecond)
	}
}

func count(runs *int) int {
	mu.Lock()
	defer mu.Unlock()
	return *runs
}

// The shelf is polled every three seconds. A slow Omoi must not hold a poll,
// and ten minutes of polls inside one cache period run one export.
func TestRecentNeverWaitsAndExportsOncePerPeriod(t *testing.T) {
	runs := reset(t, func(string) ([]Item, error) {
		time.Sleep(150 * time.Millisecond)
		return []Item{{ID: "aaa"}}, nil
	})
	start := time.Now()
	if items, _ := Recent("omoi.exe", 24); items != nil {
		t.Fatalf("first call answered before any export: %v", items)
	}
	if time.Since(start) > 50*time.Millisecond {
		t.Fatalf("a poll waited %v for Omoi", time.Since(start))
	}
	waitIdle(t)
	for i := 0; i < 200; i++ { // 200 polls, ten minutes at the UI's pace
		if items, err := Recent("omoi.exe", 24); err != nil || len(items) != 1 {
			t.Fatalf("poll %d: %v %v", i, items, err)
		}
	}
	if got := count(runs); got != 1 {
		t.Fatalf("%d exports inside one cache period, want 1", got)
	}
}

// A broken Omoi is tried once per period, not on every poll, and earlier rows
// survive the failure.
func TestFailedExportIsCachedAndKeepsRows(t *testing.T) {
	fail := false
	runs := reset(t, func(string) ([]Item, error) {
		if fail {
			return nil, errors.New("omoi export: database locked")
		}
		return []Item{{ID: "aaa"}}, nil
	})
	Recent("omoi.exe", 24)
	waitIdle(t)

	fail = true
	mu.Lock()
	triedAt = time.Time{} // the five minutes are up
	mu.Unlock()
	for i := 0; i < 200; i++ {
		if items, _ := Recent("omoi.exe", 24); len(items) != 1 {
			t.Fatalf("poll %d lost the earlier rows: %v", i, items)
		}
		waitIdle(t)
	}
	if got := count(runs); got != 2 {
		t.Fatalf("%d exports, want 2: one good, then one failure cached for the period", got)
	}
}

func TestTake(t *testing.T) {
	items := []Item{{ID: "1"}, {ID: "2"}, {ID: "3"}}
	if got := take(items, 2); len(got) != 2 {
		t.Fatalf("got %d", len(got))
	}
	if got := take(items, 0); len(got) != 3 {
		t.Fatalf("limit 0 must mean all, got %d", len(got))
	}
}

func TestRecentWaitWaitsForTheFirstExport(t *testing.T) {
	release := make(chan struct{})
	runs := reset(t, func(string) ([]Item, error) {
		<-release
		return []Item{{Platform: "youtube", ID: "a", Watched: 1}}, nil
	})
	done := make(chan []Item)
	go func() {
		items, _ := RecentWait(context.Background(), "omoi.exe", 10)
		done <- items
	}()
	select {
	case <-done:
		t.Fatal("RecentWait returned before the export finished")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if items := <-done; len(items) != 1 || items[0].ID != "a" {
		t.Fatalf("items = %+v", items)
	}
	if items, _ := RecentWait(context.Background(), "omoi.exe", 10); len(items) != 1 {
		t.Fatalf("cached items = %+v", items)
	}
	mu.Lock()
	defer mu.Unlock()
	if *runs != 1 {
		t.Fatalf("exports = %d, want 1", *runs)
	}
}

func TestRecentWaitStopsWithItsContext(t *testing.T) {
	release := make(chan struct{})
	reset(t, func(string) ([]Item, error) { <-release; return nil, nil })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := RecentWait(ctx, "omoi.exe", 10); err == nil {
		t.Fatal("RecentWait did not stop with its context")
	}
	close(release)
}

// A refresh the reader asked for runs a new export inside the cache period
// and returns its rows; a failed one keeps the earlier rows.
func TestFreshExportsAgainInsideThePeriod(t *testing.T) {
	rows, fail := "aaa", false
	runs := reset(t, func(string) ([]Item, error) {
		if fail {
			return nil, errors.New("omoi export: database locked")
		}
		return []Item{{ID: rows}}, nil
	})
	ctx := context.Background()
	if items, err := RecentWait(ctx, "omoi.exe", 24); err != nil || items[0].ID != "aaa" {
		t.Fatalf("first read: %v %v", items, err)
	}
	rows = "bbb"
	if items, _ := Recent("omoi.exe", 24); items[0].ID != "aaa" {
		t.Fatalf("cached read changed inside the period: %v", items)
	}
	if items, err := Fresh(ctx, "omoi.exe", 24); err != nil || items[0].ID != "bbb" {
		t.Fatalf("fresh read: %v %v", items, err)
	}
	fail = true
	if items, err := Fresh(ctx, "omoi.exe", 24); err == nil || len(items) != 1 || items[0].ID != "bbb" {
		t.Fatalf("failed fresh read: %v %v", items, err)
	}
	if got := count(runs); got != 3 {
		t.Fatalf("%d exports, want 3", got)
	}
}
