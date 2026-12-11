package yt

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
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
	youtubeOrigin  = "https://www.youtube.com"
	rotationURL    = "https://accounts.google.com/RotateCookies"
	youtubeHost    = "www.youtube.com"
	googleAuthHost = "accounts.google.com"
)

type Cookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Expires  int64  `json:"expires"`
	Secure   bool   `json:"secure"`
	HTTPOnly bool   `json:"httpOnly"`
}

type Session struct {
	Cookies     []Cookie `json:"cookies"`
	AccountName string   `json:"accountName"`
	UpdatedAt   int64    `json:"updatedAt"`
}

// SessionStore manages one account session. Share one store across the app.
type SessionStore struct {
	mu         sync.Mutex
	path       string
	crypt      func(data []byte, decrypt bool) ([]byte, error)
	session    Session
	generation uint64
}

// NewSessionStore loads the encrypted session if the file exists.
func NewSessionStore(dir string) (*SessionStore, error) {
	return openSessionStore(dir, protectSession)
}

func openSessionStore(dir string, crypt func([]byte, bool) ([]byte, error)) (*SessionStore, error) {
	if dir == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			return nil, errors.New("LOCALAPPDATA is unavailable")
		}
		dir = filepath.Join(local, "Kirameki")
	}
	store := &SessionStore{path: filepath.Join(dir, "session.bin"), crypt: crypt}
	data, err := os.ReadFile(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	plain, err := store.crypt(data, true)
	if err != nil {
		_ = os.Remove(store.path)
		return store, nil
	}
	defer clear(plain)
	if err := json.Unmarshal(plain, &store.session); err != nil {
		store.session = Session{}
		_ = os.Remove(store.path)
		return store, nil
	}
	return store, nil
}

// Snapshot returns a copy of the current session.
func (s *SessionStore) Snapshot() Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := s.session
	result.Cookies = slices.Clone(result.Cookies)
	return result
}

// Save replaces the account session with cookies imported by the sign-in flow.
func (s *SessionStore) Save(session Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	session.Cookies = slices.Clone(session.Cookies)
	if err := s.save(session, time.Now()); err != nil {
		return err
	}
	s.generation++
	return nil
}

func (s *SessionStore) save(session Session, now time.Time) error {
	session.UpdatedAt = now.Unix()
	plain, err := json.Marshal(session)
	if err != nil {
		return err
	}
	defer clear(plain)
	data, err := s.crypt(plain, false)
	if err != nil {
		return fmt.Errorf("encrypt session: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	if err := writeAtomic(s.path, s.path+".tmp", data); err != nil {
		return err
	}
	s.session = session
	return nil
}

func (s *SessionStore) SignOut() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.session = Session{}
	s.generation++
	err := os.Remove(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *SessionStore) HasAuth() bool {
	_, ok := s.SAPISIDHash(time.Now(), youtubeOrigin)
	return ok
}

func (s *SessionStore) SAPISIDHash(now time.Time, origin string) (string, bool) {
	scope := youtubeScope()
	_, auth, _ := s.credentials(scope, now, origin)
	return auth, auth != ""
}

// CookieHeader returns the cookies applicable to YouTube's WEB API.
func (s *SessionStore) CookieHeader() string {
	header, _, _ := s.credentials(youtubeScope(), time.Now(), "")
	return header
}

func youtubeScope() *url.URL {
	return &url.URL{Scheme: "https", Host: youtubeHost, Path: "/youtubei/v1/"}
}

func (s *SessionStore) credentials(scope *url.URL, now time.Time, origin string) (string, string, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var eligible []Cookie
	for _, cookie := range s.session.Cookies {
		if cookie.applies(scope, now) {
			eligible = append(eligible, cookie)
		}
	}
	slices.SortStableFunc(eligible, func(a, b Cookie) int {
		return len(b.Path) - len(a.Path)
	})
	var headers []string
	var sapisid, fallback string
	for _, cookie := range eligible {
		header := http.Cookie{Name: cookie.Name, Value: cookie.Value}
		if header.Valid() != nil {
			continue
		}
		headers = append(headers, header.String())
		switch cookie.Name {
		case "SAPISID":
			if sapisid == "" {
				sapisid = cookie.Value
			}
		case "__Secure-3PAPISID":
			if fallback == "" {
				fallback = cookie.Value
			}
		}
	}
	if sapisid == "" {
		sapisid = fallback
	}
	var auth string
	if origin != "" && sapisid != "" {
		stamp := fmt.Sprint(now.Unix())
		hash := sha1.Sum([]byte(stamp + " " + sapisid + " " + origin))
		auth = fmt.Sprintf("SAPISIDHASH %s_%x", stamp, hash)
	}
	return strings.Join(headers, "; "), auth, s.generation
}

func (c Cookie) applies(scope *url.URL, now time.Time) bool {
	if (c.Expires != 0 && c.Expires <= now.Unix()) || (c.Secure && scope.Scheme != "https") {
		return false
	}
	domain := strings.ToLower(c.Domain)
	if domain == "" {
		domain = youtubeHost
	}
	host := strings.ToLower(scope.Hostname())
	if !domainMatches(host, domain) {
		return false
	}
	path := cookiePath(c.Path)
	requestPath := scope.EscapedPath()
	return path == "/" || requestPath == path ||
		strings.HasPrefix(requestPath, strings.TrimSuffix(path, "/")+"/")
}

func domainMatches(host, domain string) bool {
	return host == strings.TrimPrefix(domain, ".") ||
		(strings.HasPrefix(domain, ".") && strings.HasSuffix(host, domain))
}

func cookiePath(path string) string {
	if !strings.HasPrefix(path, "/") {
		return "/"
	}
	return path
}

// MergeSetCookies applies headers received from YouTube's WEB API.
// It reports whether the updated session was persisted.
func (s *SessionStore) MergeSetCookies(headers []*http.Cookie) bool {
	changed, _ := s.mergeCookies(youtubeScope(), headers, nil)
	return changed
}

func (s *SessionStore) mergeCookies(scope *url.URL, headers []*http.Cookie, generation *uint64) (bool, error) {
	if len(headers) == 0 {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if generation != nil && *generation != s.generation {
		return false, nil
	}
	now := time.Now()
	next := s.session
	next.Cookies = slices.Clone(next.Cookies)
	for _, header := range headers {
		cookie, ok := responseCookie(scope, header, now)
		if !ok {
			continue
		}
		idx := slices.IndexFunc(next.Cookies, func(existing Cookie) bool {
			domain := existing.Domain
			if domain == "" {
				domain = youtubeHost
			}
			return existing.Name == cookie.Name && cookiePath(existing.Path) == cookie.Path &&
				strings.EqualFold(strings.TrimPrefix(domain, "."), strings.TrimPrefix(cookie.Domain, "."))
		})
		switch {
		case cookie.Expires != 0 && cookie.Expires <= now.Unix():
			if idx >= 0 {
				next.Cookies = slices.Delete(next.Cookies, idx, idx+1)
			}
		case idx >= 0:
			next.Cookies[idx] = cookie
		default:
			next.Cookies = append(next.Cookies, cookie)
		}
	}
	if slices.Equal(next.Cookies, s.session.Cookies) {
		return false, nil
	}
	if err := s.save(next, now); err != nil {
		return false, err
	}
	return true, nil
}

func responseCookie(scope *url.URL, header *http.Cookie, now time.Time) (Cookie, bool) {
	if header == nil || header.Valid() != nil || (header.Secure && scope.Scheme != "https") {
		return Cookie{}, false
	}
	host := strings.ToLower(scope.Hostname())
	domain := host
	if header.Domain != "" {
		domain = "." + strings.TrimPrefix(strings.ToLower(header.Domain), ".")
		if !domainMatches(host, domain) ||
			(!domainMatches(strings.TrimPrefix(domain, "."), ".youtube.com") &&
				!domainMatches(strings.TrimPrefix(domain, "."), ".google.com")) {
			return Cookie{}, false
		}
	}
	path := header.Path
	if !strings.HasPrefix(path, "/") {
		reqPath := scope.EscapedPath()
		path = "/"
		if slash := strings.LastIndexByte(reqPath, '/'); slash > 0 {
			path = reqPath[:slash]
		}
	}
	var expires int64
	switch {
	case header.MaxAge < 0:
		expires = -1
	case header.MaxAge > 0:
		expires = now.Unix() + int64(header.MaxAge)
	case !header.Expires.IsZero():
		expires = header.Expires.Unix()
		if expires == 0 {
			expires = -1
		}
	}
	return Cookie{
		Name: header.Name, Value: header.Value, Domain: domain, Path: path,
		Expires: expires, Secure: header.Secure, HTTPOnly: header.HttpOnly,
	}, true
}

func (s *SessionStore) RotateCookies(ctx context.Context, httpClient *http.Client, endpoint string) error {
	if endpoint == "" {
		endpoint = rotationURL
	}
	target, err := url.Parse(endpoint)
	if err != nil || !validHTTPURL(target) ||
		(!isLoopback(target) && !(target.Scheme == "https" && strings.EqualFold(target.Hostname(), googleAuthHost) &&
			(target.Port() == "" || target.Port() == "443"))) {
		return errors.New("invalid Google cookie rotation endpoint")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), nil)
	if err != nil {
		return err
	}
	scope := *target
	scope.Host = googleAuthHost
	cookies, _, generation := s.credentials(&scope, time.Now(), "")
	if cookies != "" {
		req.Header.Set("Cookie", cookies)
	}
	resp, err := serviceRequest(httpClient, req, "rotate cookies")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = s.mergeCookies(&scope, resp.Cookies(), &generation)
	if err != nil {
		return fmt.Errorf("save rotated cookies: %w", err)
	}
	return checkStatus(resp, "rotate cookies")
}
