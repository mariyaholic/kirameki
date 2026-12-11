package yt

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxMemBytes  = 48 << 20
	defaultMaxDiskBytes = 200 << 20
	maxThumbnailBytes   = 16 << 20
)

// ThumbCache stores thumbnail bytes in memory and on disk.
type ThumbCache struct {
	mu       sync.Mutex
	cacheDir string
	mem      thumbLRU
	disk     thumbLRU
	pending  map[string]*thumbRequest
}

type thumbRequest struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	data    []byte
	err     error
}

type thumbEntry struct {
	key  string
	size int64
	data []byte
}

type thumbLRU struct {
	order list.List
	items map[string]*list.Element
	bytes int64
	max   int64
}

func (l *thumbLRU) access(key string) *thumbEntry {
	elem := l.items[key]
	if elem == nil {
		return nil
	}
	l.order.MoveToFront(elem)
	return elem.Value.(*thumbEntry)
}

func (l *thumbLRU) insert(entry *thumbEntry) {
	l.items[entry.key] = l.order.PushFront(entry)
	l.bytes += entry.size
}

func (l *thumbLRU) remove(elem *list.Element) {
	entry := l.order.Remove(elem).(*thumbEntry)
	delete(l.items, entry.key)
	l.bytes -= entry.size
}

// NewThumbCache loads the cache directory and enforces its disk budget.
// A zero or negative budget uses the default for that tier.
func NewThumbCache(cacheDir string, maxMemBytes, maxDiskBytes int64) (*ThumbCache, error) {
	if maxMemBytes <= 0 {
		maxMemBytes = defaultMaxMemBytes
	}
	if maxDiskBytes <= 0 {
		maxDiskBytes = defaultMaxDiskBytes
	}
	if cacheDir == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			return nil, errors.New("LOCALAPPDATA is unavailable")
		}
		cacheDir = filepath.Join(local, "Kirameki", "thumbnails")
	}
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		return nil, err
	}
	c := &ThumbCache{
		cacheDir: cacheDir,
		mem:      thumbLRU{max: maxMemBytes, items: make(map[string]*list.Element)},
		disk:     thumbLRU{max: maxDiskBytes, items: make(map[string]*list.Element)},
		pending:  make(map[string]*thumbRequest),
	}
	files, err := os.ReadDir(cacheDir)
	if err != nil {
		return nil, err
	}
	var entries []os.FileInfo
	for _, file := range files {
		key, ok := strings.CutSuffix(file.Name(), ".thumb")
		if !ok || len(key) != sha256.Size*2 || !file.Type().IsRegular() {
			continue
		}
		if _, err := hex.DecodeString(key); err != nil {
			continue
		}
		info, err := file.Info()
		if err == nil {
			entries = append(entries, info)
		}
	}
	slices.SortStableFunc(entries, func(a, b os.FileInfo) int {
		return a.ModTime().Compare(b.ModTime())
	})
	for _, file := range entries {
		key := strings.TrimSuffix(file.Name(), ".thumb")
		c.disk.insert(&thumbEntry{key: key, size: file.Size()})
	}
	if err := c.reserveDisk(0); err != nil {
		return nil, err
	}
	return c, nil
}

// Fetch returns a copy of the cached bytes or downloads them once per URL.
func (c *ThumbCache) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := url.Parse(rawURL)
	if err != nil || !validHTTPURL(target) {
		return nil, errors.New("invalid thumbnail URL")
	}
	key := thumbKey(rawURL)
	c.mu.Lock()
	if entry := c.mem.access(key); entry != nil {
		c.touchDisk(key)
		c.mu.Unlock()
		return bytes.Clone(entry.data), nil
	}
	if data := c.readDisk(key); data != nil {
		c.remember(key, data)
		c.mu.Unlock()
		return bytes.Clone(data), nil
	}

	request := c.pending[key]
	if request == nil {
		download, cancel := context.WithCancel(context.WithoutCancel(ctx))
		request = &thumbRequest{done: make(chan struct{}), cancel: cancel}
		c.pending[key] = request
		go c.download(download, key, target.String(), request)
	}
	request.waiters++
	c.mu.Unlock()

	select {
	case <-request.done:
		return bytes.Clone(request.data), request.err
	case <-ctx.Done():
		c.mu.Lock()
		request.waiters--
		if request.waiters == 0 && c.pending[key] == request {
			delete(c.pending, key)
			request.cancel()
		}
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

func thumbKey(rawURL string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(rawURL)))
}

func (c *ThumbCache) download(ctx context.Context, key, imageURL string, request *thumbRequest) {
	defer request.cancel()
	data, err := fetchThumbnail(ctx, imageURL)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending[key] == request {
		if err == nil {
			c.remember(key, data)
			c.writeDisk(key, data)
		}
		delete(c.pending, key)
	}
	request.data, request.err = data, err
	close(request.done)
}

// BestThumbURLs lists sharper versions of a YouTube thumbnail, largest
// first, ending with rawURL itself: maxresdefault (1280 x 720), hq720 and
// sddefault (640 x 480). Older uploads lack the larger ones, so callers try
// them in order. Other images come back as rawURL alone.
func BestThumbURLs(rawURL string) []string {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.HasSuffix(u.Hostname(), "ytimg.com") {
		return []string{rawURL}
	}
	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(parts) < 3 || (parts[0] != "vi" && parts[0] != "vi_webp") || parts[1] == "" {
		return []string{rawURL}
	}
	base := "https://i.ytimg.com/vi/" + parts[1] + "/"
	out := []string{base + "maxresdefault.jpg", base + "hq720.jpg", base + "sddefault.jpg"}
	if !slices.Contains(out, rawURL) {
		out = append(out, rawURL)
	}
	return out
}

func fetchThumbnail(ctx context.Context, imageURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := defaultHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp, "fetch thumbnail"); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxThumbnailBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxThumbnailBytes {
		return nil, errors.New("invalid thumbnail size")
	}
	return data, nil
}

func (c *ThumbCache) remember(key string, data []byte) {
	size := int64(len(data))
	if size > c.mem.max {
		return
	}
	for c.mem.bytes > c.mem.max-size {
		c.mem.remove(c.mem.order.Back())
	}
	c.mem.insert(&thumbEntry{key: key, size: size, data: data})
}

func (c *ThumbCache) diskPath(key string) string {
	return filepath.Join(c.cacheDir, key+".thumb")
}

func (c *ThumbCache) touchDisk(key string) {
	if c.disk.access(key) != nil {
		now := time.Now()
		_ = os.Chtimes(c.diskPath(key), now, now)
	}
}

func (c *ThumbCache) readDisk(key string) []byte {
	elem := c.disk.items[key]
	if elem == nil {
		return nil
	}
	data, err := readThumbnailFile(c.diskPath(key))
	if err == nil && len(data) > 0 && len(data) <= maxThumbnailBytes && int64(len(data)) == elem.Value.(*thumbEntry).size {
		c.touchDisk(key)
		return data
	}
	if err := os.Remove(c.diskPath(key)); err == nil || errors.Is(err, os.ErrNotExist) {
		c.disk.remove(elem)
	}
	return nil
}

func readThumbnailFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, maxThumbnailBytes+1))
}

func (c *ThumbCache) writeDisk(key string, data []byte) {
	size := int64(len(data))
	if c.disk.items[key] != nil || size > c.disk.max || c.reserveDisk(size) != nil {
		return
	}
	if err := writeAtomic(c.diskPath(key), "", data); err == nil {
		c.disk.insert(&thumbEntry{key: key, size: size})
	}
}

func (c *ThumbCache) reserveDisk(size int64) error {
	for c.disk.bytes > c.disk.max-size {
		elem := c.disk.order.Back()
		path := c.diskPath(elem.Value.(*thumbEntry).key)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		c.disk.remove(elem)
	}
	return nil
}
