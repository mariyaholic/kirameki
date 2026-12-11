package signin

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mariyaholic/kirameki/internal/yt"
)

const (
	loginURL               = "https://accounts.google.com/ServiceLogin?service=youtube&continue=https%3A%2F%2Fwww.youtube.com%2F"
	cookieHandlerIIDString = "{5A4F5069-5C15-47C3-8646-F4DE1C116670}"

	// ICoreWebView2Cookie vtable slots (accounting for IUnknown and put_* setters).
	cookieSlotName       = 3
	cookieSlotValue      = 4
	cookieSlotDomain     = 6
	cookieSlotPath       = 7
	cookieSlotExpires    = 8
	cookieSlotIsHttpOnly = 10
	cookieSlotIsSecure   = 14
	cookieSlotIsSession  = 16
)

var (
	youtubeOrigins = []string{"https://www.youtube.com", "https://accounts.google.com"}
)

// filterCookies normalizes domains, drops expired, invalid, or non-Google/YouTube
// cookies, and deduplicates by cookie identity.
func filterCookies(cookies []yt.Cookie, now time.Time) []yt.Cookie {
	type cookieKey struct {
		name, domain, path string
	}
	seen := make(map[cookieKey]int, len(cookies))
	out := make([]yt.Cookie, 0, len(cookies))
	unixNow := now.Unix()
	for _, c := range cookies {
		if c.Name == "" || (&http.Cookie{Name: c.Name, Value: c.Value}).Valid() != nil {
			continue
		}
		if c.Expires != 0 && c.Expires <= unixNow {
			continue
		}
		c.Domain = strings.ToLower(strings.TrimSpace(c.Domain))
		if !isAllowedCookieDomain(c.Domain) {
			continue
		}
		if !strings.HasPrefix(c.Path, "/") {
			c.Path = "/"
		}
		key := cookieKey{name: c.Name, domain: c.Domain, path: c.Path}
		if idx, ok := seen[key]; ok {
			out[idx] = c
			continue
		}
		seen[key] = len(out)
		out = append(out, c)
	}
	return out
}

func isAllowedCookieDomain(domain string) bool {
	host := strings.TrimPrefix(domain, ".")
	if host == "" {
		return false
	}
	return host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") ||
		host == "google.com" || strings.HasSuffix(host, ".google.com")
}

func hasYouTubeAuth(cookies []yt.Cookie) bool {
	for _, c := range cookies {
		if c.Value == "" {
			continue
		}
		if c.Name != "SAPISID" && c.Name != "__Secure-3PAPISID" {
			continue
		}
		host := strings.TrimPrefix(strings.ToLower(c.Domain), ".")
		if host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") {
			return true
		}
	}
	return false
}

// SignOut clears the persisted session and removes the WebView2 sign-in profile.
func SignOut(store *yt.SessionStore, profileDir string) error {
	var err error
	if store != nil {
		err = store.SignOut()
	}
	if profileDir != "" {
		err = errors.Join(err, removeDirWithRetry(profileDir))
	}
	return err
}

func removeDirWithRetry(dir string) error {
	var err error
	for i := range 5 {
		err = os.RemoveAll(dir)
		if err == nil {
			return nil
		}
		if i < 4 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	return err
}

// ImportExistingProfile reads cookies from an already-signed-in WebView2 profile
// without showing a window. If the session already has auth or no profile exists,
// it returns false, nil.
func ImportExistingProfile(ctx context.Context, store *yt.SessionStore, profileDir string) (bool, error) {
	if store != nil && store.HasAuth() {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if profileDir == "" {
		return false, nil
	}
	info, err := os.Stat(filepath.Join(profileDir, "EBWebView"))
	if err != nil || !info.IsDir() {
		return false, nil
	}
	return importProfileCookies(ctx, store, profileDir)
}
