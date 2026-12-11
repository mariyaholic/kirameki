package yt

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultClientVersion = "2.20261201.00.00"

var defaultHTTPClient = &http.Client{Timeout: 30 * time.Second}

type VideoItem struct {
	ID        string
	Platform  string
	Title     string
	Channel   string
	ChannelID string
	URL       string
	ShortURL  string
	Duration  string
	ThumbURL  string
	ViewCount string
	Published string
	WatchedAt int64
	// Day is the History heading the video sat under ("Today", "Yesterday",
	// "Monday", "Nov 28", "Nov 28, 2025"). MergeHistory turns it into a date.
	Day string
	// Origin says where Kirameki found the video: OriginYouTube,
	// OriginOmoi, or both joined by " + ".
	Origin string
}

const (
	OriginYouTube = "YouTube"
	OriginOmoi    = "Omoi"
)

type FeedResult struct {
	Title        string
	Items        []VideoItem
	Continuation string
}

type WatchNextResult struct {
	Title   string
	Channel string
	Related []VideoItem
}

type PlaybackPings struct {
	PlaybackURL  string
	WatchtimeURL string
	CPN          string
}

// Client uses YouTube WEB endpoints. Configure its fields before sharing it.
type Client struct {
	BaseURL       string
	HTTPClient    *http.Client
	Store         *SessionStore
	ClientVersion string
	VisitorData   string
}

func (c *Client) Home(ctx context.Context, continuation string) (FeedResult, error) {
	return c.browse(ctx, "FEwhat_to_watch", "Home", continuation)
}

func (c *Client) Subscriptions(ctx context.Context, continuation string) (FeedResult, error) {
	return c.browse(ctx, "FEsubscriptions", "Subscriptions", continuation)
}

func (c *Client) History(ctx context.Context, continuation string) (FeedResult, error) {
	return c.browse(ctx, "FEhistory", "History", continuation)
}

func (c *Client) WatchLater(ctx context.Context, continuation string) (FeedResult, error) {
	return c.browse(ctx, "VLWL", "Watch Later", continuation)
}

func (c *Client) Channel(ctx context.Context, browseID, continuation string) (FeedResult, error) {
	return c.browse(ctx, browseID, "", continuation)
}

func (c *Client) Playlist(ctx context.Context, playlistID, continuation string) (FeedResult, error) {
	return c.browse(ctx, "VL"+playlistID, "", continuation)
}

func (c *Client) browse(ctx context.Context, browseID, title, continuation string) (FeedResult, error) {
	return c.feed(ctx, "browse", "browseId", browseID, title, continuation)
}

func (c *Client) Search(ctx context.Context, query, continuation string) (FeedResult, error) {
	return c.feed(ctx, "search", "query", query, query, continuation)
}

func (c *Client) feed(ctx context.Context, operation, key, value, title, continuation string) (FeedResult, error) {
	if continuation != "" {
		key, value = "continuation", continuation
	}
	root, err := c.post(ctx, operation, key, value)
	if err != nil {
		return FeedResult{}, err
	}
	return parseFeed(root, title), nil
}

func (c *Client) Next(ctx context.Context, videoID string) (WatchNextResult, error) {
	root, err := c.post(ctx, "next", "videoId", videoID)
	if err != nil {
		return WatchNextResult{}, err
	}
	return parseNext(root), nil
}

func (c *Client) PlayerPings(ctx context.Context, videoID string) (PlaybackPings, error) {
	root, err := c.post(ctx, "player", "videoId", videoID)
	if err != nil {
		return PlaybackPings{}, err
	}
	pings := PlaybackPings{
		PlaybackURL:  stringValue(at(root, "playbackTracking", "videostatsPlaybackUrl", "baseUrl")),
		WatchtimeURL: stringValue(at(root, "playbackTracking", "videostatsWatchtimeUrl", "baseUrl")),
	}
	if pings.PlaybackURL == "" && pings.WatchtimeURL == "" {
		return PlaybackPings{}, errors.New("YouTube player returned no playback tracking URLs")
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return PlaybackPings{}, err
	}
	pings.CPN = base64.RawURLEncoding.EncodeToString(nonce[:])
	return pings, nil
}

func (c *Client) ReportPlayback(ctx context.Context, pings PlaybackPings) error {
	return c.report(ctx, pings.PlaybackURL, pings.CPN, nil)
}

func (c *Client) ReportWatchtime(ctx context.Context, pings PlaybackPings, startSec, endSec, durationSec float64) error {
	if math.IsNaN(startSec) || math.IsNaN(endSec) || math.IsNaN(durationSec) ||
		math.IsInf(durationSec, 0) || startSec < 0 || endSec < startSec || endSec > durationSec {
		return errors.New("invalid watchtime interval")
	}
	return c.report(ctx, pings.WatchtimeURL, pings.CPN, map[string]float64{
		"st": startSec, "et": endSec, "len": durationSec,
	})
}

func (c *Client) report(ctx context.Context, endpoint, cpn string, seconds map[string]float64) error {
	base, err := c.base()
	if err != nil {
		return err
	}
	target, err := url.Parse(endpoint)
	if err != nil || !validHTTPURL(target) ||
		(!isYouTube(target) && !(isLoopback(base) && sameOrigin(base, target))) {
		return errors.New("invalid YouTube playback tracking URL")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cpn)
	if err != nil || len(decoded) != 12 || len(cpn) != 16 {
		return errors.New("invalid client playback nonce")
	}
	query := target.Query()
	query.Set("cpn", cpn)
	query.Set("el", "detailpage")
	query.Set("ns", "yt")
	for key, value := range seconds {
		query.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
	}
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return err
	}
	resp, err := c.do(req, base, "report playback")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func (c *Client) base() (*url.URL, error) {
	raw := c.BaseURL
	if raw == "" {
		raw = youtubeOrigin
	}
	base, err := url.Parse(raw)
	if err != nil || !validHTTPURL(base) || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("invalid InnerTube base URL")
	}
	return base, nil
}

func (c *Client) post(ctx context.Context, operation, key, value string) (map[string]any, error) {
	base, err := c.base()
	if err != nil {
		return nil, err
	}
	version := c.ClientVersion
	if version == "" {
		version = defaultClientVersion
	}
	// utcOffsetMinutes puts History's "Today" and "Yesterday" on local days.
	_, offset := time.Now().Zone()
	web := map[string]any{"clientName": "WEB", "clientVersion": version, "hl": "en", "gl": "US", "utcOffsetMinutes": offset / 60}
	if c.VisitorData != "" {
		web["visitorData"] = c.VisitorData
	}
	data, err := json.Marshal(map[string]any{"context": map[string]any{"client": web}, key: value})
	if err != nil {
		return nil, err
	}
	endpoint := base.JoinPath("youtubei", "v1", operation)
	endpoint.RawQuery = "prettyPrint=false"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-YouTube-Client-Name", "1")
	req.Header.Set("X-YouTube-Client-Version", version)
	if c.VisitorData != "" {
		req.Header.Set("X-Goog-Visitor-Id", c.VisitorData)
	}
	resp, err := c.do(req, base, "InnerTube "+operation)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	const responseLimit = 32 << 20
	data, err = io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		return nil, fmt.Errorf("read InnerTube %s response: %w", operation, err)
	}
	if len(data) > responseLimit {
		return nil, errors.New("InnerTube response exceeds size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var root map[string]any
	if err := decoder.Decode(&root); err != nil || root == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("invalid InnerTube %s response", operation)
	}
	return root, nil
}

func (c *Client) do(req *http.Request, base *url.URL, operation string) (*http.Response, error) {
	var scope *url.URL
	switch {
	case isYouTube(req.URL):
		scope = req.URL
	case isLoopback(base) && sameOrigin(base, req.URL):
		logical := *req.URL
		logical.Host = youtubeHost
		scope = &logical
	}
	req.Header.Set("Origin", youtubeOrigin)
	req.Header.Set("Referer", youtubeOrigin+"/")
	req.Header.Set("X-Origin", youtubeOrigin)
	var generation uint64
	if scope != nil && c.Store != nil {
		cookies, auth, version := c.Store.credentials(scope, time.Now(), youtubeOrigin)
		generation = version
		if cookies != "" {
			req.Header.Set("Cookie", cookies)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
	}
	resp, err := serviceRequest(c.HTTPClient, req, operation)
	if err != nil {
		return nil, err
	}
	if scope != nil && c.Store != nil {
		if _, err := c.Store.mergeCookies(scope, resp.Cookies(), &generation); err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("save YouTube cookies: %w", err)
		}
	}
	if err := checkStatus(resp, operation); err != nil {
		resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

func serviceRequest(client *http.Client, req *http.Request, operation string) (*http.Response, error) {
	if client == nil {
		client = defaultHTTPClient
	}
	// Keep session cookies and authorization on the original destination.
	isolated := *client
	isolated.Jar = nil
	isolated.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := isolated.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s: %w", operation, context.DeadlineExceeded)
		}
		return nil, fmt.Errorf("%s request failed", operation)
	}
	return resp, nil
}

func checkStatus(resp *http.Response, operation string) error {
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s returned HTTP %d", operation, resp.StatusCode)
	}
	return nil
}

func validHTTPURL(u *url.URL) bool {
	return u != nil && u.Hostname() != "" && u.User == nil &&
		(u.Scheme == "http" || u.Scheme == "https")
}

func isLoopback(u *url.URL) bool {
	host := u.Hostname()
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func isYouTube(u *url.URL) bool {
	return u.Scheme == "https" && (u.Port() == "" || u.Port() == "443") &&
		domainMatches(strings.ToLower(u.Hostname()), ".youtube.com")
}

func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && strings.EqualFold(a.Host, b.Host)
}
