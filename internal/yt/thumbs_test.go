package yt

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestThumbCacheLRUAndCoalescing(t *testing.T) {
	var hits sync.Map
	record := func(path string) int32 {
		count, _ := hits.LoadOrStore(path, new(atomic.Int32))
		return count.(*atomic.Int32).Add(1)
	}
	coalesced := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := record(r.URL.Path); n > 1 && r.URL.Path == "/x" {
			t.Error("duplicate coalesced HTTP request")
		}
		if r.URL.Path == "/x" {
			select {
			case <-coalesced:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = fmt.Fprint(w, strings.Repeat(strings.TrimPrefix(r.URL.Path, "/"), 4))
	}))
	defer server.Close()
	dir := t.TempDir()
	cache, err := NewThumbCache(dir, 8, 12)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	fetch := func(cache *ThumbCache, key string) []byte {
		t.Helper()
		data, err := cache.Fetch(ctx, server.URL+"/"+key)
		if err != nil || string(data) != strings.Repeat(key, 4) {
			t.Fatalf("fetch %s = %q, error = %v", key, data, err)
		}
		return data
	}
	fetch(cache, "a")[0] = '!'
	fetch(cache, "b")
	fetch(cache, "a")
	fetch(cache, "c")
	if cache.mem.bytes != 8 || len(cache.mem.items) != 2 || cache.disk.bytes != 12 || len(cache.disk.items) != 3 {
		t.Fatal("memory and disk LRU budgets were not enforced")
	}
	if cache.mem.items[thumbKey(server.URL+"/b")] != nil || cache.mem.items[thumbKey(server.URL+"/a")] == nil {
		t.Fatal("the memory cache evicted the wrong entry")
	}
	fetch(cache, "a")
	fetch(cache, "d") // B is least recently used on disk and ineligible for a memory hit.
	if _, err := os.Stat(cache.diskPath(thumbKey(server.URL + "/b"))); !os.IsNotExist(err) {
		t.Fatalf("B disk entry was not evicted: %v", err)
	}
	reopened, err := NewThumbCache(dir, 8, 12)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"a", "c", "d"} {
		fetch(reopened, key)
		if count, _ := hits.Load("/" + key); count.(*atomic.Int32).Load() != 1 {
			t.Errorf("reopened cache downloaded %s again", key)
		}
	}
	fetch(reopened, "b")
	if count, _ := hits.Load("/b"); count.(*atomic.Int32).Load() != 2 {
		t.Fatal("the evicted entry did not fetch again")
	}

	const callers = 10
	results := make(chan error, callers)
	first, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	canceled := make(chan error, 1)
	go func() {
		_, err := reopened.Fetch(first, server.URL+"/x")
		canceled <- err
	}()
	waitForThumbnailWaiters(t, ctx, reopened, 1)
	for range callers {
		go func() {
			data, err := reopened.Fetch(ctx, server.URL+"/x")
			if err == nil && string(data) != "xxxx" {
				err = fmt.Errorf("incorrect coalesced response %q", data)
			}
			results <- err
		}()
	}
	waitForThumbnailWaiters(t, ctx, reopened, callers+1)
	cancelFirst()
	if err := <-canceled; !errors.Is(err, context.Canceled) {
		t.Fatalf("first caller returned %v after cancellation", err)
	}
	close(coalesced)
	for range callers {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if count, _ := hits.Load("/x"); count.(*atomic.Int32).Load() != 1 {
		t.Fatal("the thumbnail was downloaded more than once")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("disk cache contains %d entries, want 3", len(entries))
	}
	for _, entry := range entries {
		if len(entry.Name()) != 64+len(".thumb") || !strings.HasSuffix(entry.Name(), ".thumb") {
			t.Errorf("unexpected disk cache filename %q", entry.Name())
		}
	}
}

func waitForThumbnailWaiters(t *testing.T, ctx context.Context, cache *ThumbCache, want int) {
	t.Helper()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		cache.mu.Lock()
		for _, request := range cache.pending {
			if request.waiters == want {
				cache.mu.Unlock()
				return
			}
		}
		cache.mu.Unlock()
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %d thumbnail waiters", want)
		}
	}
}

func TestBestThumbURLsTriesSharperSizesFirst(t *testing.T) {
	got := BestThumbURLs("https://i.ytimg.com/vi/HcaPr2FdaQc/hqdefault.jpg?sqp=abc")
	want := []string{
		"https://i.ytimg.com/vi/HcaPr2FdaQc/maxresdefault.jpg",
		"https://i.ytimg.com/vi/HcaPr2FdaQc/hq720.jpg",
		"https://i.ytimg.com/vi/HcaPr2FdaQc/sddefault.jpg",
		"https://i.ytimg.com/vi/HcaPr2FdaQc/hqdefault.jpg?sqp=abc",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	if got := BestThumbURLs("https://i.ytimg.com/vi/HcaPr2FdaQc/sddefault.jpg"); len(got) != 3 {
		t.Fatalf("an sddefault URL repeated itself: %v", got)
	}
	for _, other := range []string{"https://yt3.ggpht.com/avatar.jpg", "https://static-cdn.jtvnw.net/x.jpg", "https://i.ytimg.com/an_webp/x/mqdefault_6s.webp"} {
		if got := BestThumbURLs(other); !slices.Equal(got, []string{other}) {
			t.Fatalf("%s: %v", other, got)
		}
	}
}
