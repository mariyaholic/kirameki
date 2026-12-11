package signin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mariyaholic/kirameki/internal/yt"
)

func TestFilterCookies(t *testing.T) {
	now := time.Unix(1700000000, 0)
	auth := yt.Cookie{Name: "SAPISID", Value: "fixture", Domain: ".YouTube.com", Path: "/", Secure: true, HTTPOnly: true}
	google := yt.Cookie{Name: "__Secure-1PSIDTS", Value: "rotation", Domain: ".google.com", Path: "/", Expires: now.Unix() + 60}
	got := filterCookies([]yt.Cookie{
		auth, auth, google,
		{Name: "SID", Value: "unrelated", Domain: "evil.youtube.com.attacker.example", Path: "/"},
		{Name: "SID", Value: "expired", Domain: ".youtube.com", Path: "/", Expires: now.Unix()},
		{Name: "bad name", Value: "invalid", Domain: "accounts.google.com", Path: "/"},
	}, now)
	auth.Domain = ".youtube.com"
	if len(got) != 2 || got[0] != auth || got[1] != google || !hasYouTubeAuth(got) {
		t.Fatal("expected the valid, deduplicated YouTube and Google cookies")
	}
}

func TestSignOutRemovesSessionAndProfile(t *testing.T) {
	dir := t.TempDir()
	store := signedInStore(t, dir)
	profile := filepath.Join(dir, "webview")
	if err := os.MkdirAll(filepath.Join(profile, "EBWebView"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := SignOut(store, profile); err != nil {
		t.Fatal(err)
	}
	if store.HasAuth() {
		t.Fatal("session still has authentication")
	}
	for _, path := range []string{profile, filepath.Join(dir, "session.bin")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed, got %v", path, err)
		}
	}
}

func TestImportExistingProfileSkipsSignedInSession(t *testing.T) {
	store := signedInStore(t, t.TempDir())
	// An invalid path would fail the profile lookup if it were attempted.
	imported, err := ImportExistingProfile(context.Background(), store, strings.Repeat("\x00", 2))
	if imported || err != nil || !store.HasAuth() {
		t.Fatalf("imported=%t, err=%v, signed in=%t", imported, err, store.HasAuth())
	}
}

func signedInStore(t *testing.T, dir string) *yt.SessionStore {
	t.Helper()
	store, err := yt.NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(yt.Session{Cookies: []yt.Cookie{
		{Name: "SAPISID", Value: "fixture", Domain: ".youtube.com", Path: "/", Secure: true},
	}}); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestWebView2CookieHandlerIIDAndSlots(t *testing.T) {
	if cookieHandlerIIDString != "{5A4F5069-5C15-47C3-8646-F4DE1C116670}" {
		t.Fatalf("cookieHandlerIIDString = %s", cookieHandlerIIDString)
	}
	got := []int{
		cookieSlotName,
		cookieSlotValue,
		cookieSlotDomain,
		cookieSlotPath,
		cookieSlotExpires,
		cookieSlotIsHttpOnly,
		cookieSlotIsSecure,
		cookieSlotIsSession,
	}
	want := []int{3, 4, 6, 7, 8, 10, 14, 16}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("slot[%d] = %d, want %d", i, got[i], want[i])
		}
	}
}
