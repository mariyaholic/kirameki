package yt

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func testStore(t *testing.T, dir string, cookies ...Cookie) *SessionStore {
	t.Helper()
	// HTTP fixtures exercise cookie persistence with synthetic cookies.
	store, err := openSessionStore(dir, func(data []byte, _ bool) ([]byte, error) {
		return bytes.Clone(data), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cookies) != 0 {
		if err := store.Save(Session{AccountName: "Test Account", Cookies: cookies}); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func TestDPAPISessionRoundTripAndSignOut(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	cookies := []Cookie{
		{Name: "SAPISID", Value: "session-secret", Domain: ".youtube.com", Path: "/", Secure: true, HTTPOnly: true},
		{Name: "SIDCC", Value: "other-secret", Domain: ".google.com", Path: "/", Expires: time.Now().Add(time.Hour).Unix()},
	}
	store, err := NewSessionStore("")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(Session{AccountName: "Test Account", Cookies: cookies}); err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && currentProfileUnloaded() {
			t.Skipf("current Windows token has no loaded user profile for DPAPI: %v", err)
		}
		t.Fatal(err)
	}
	path := filepath.Join(dir, "Kirameki", "session.bin")
	encrypted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"session-secret", "other-secret", "SAPISID", "Test Account"} {
		if bytes.Contains(encrypted, []byte(marker)) {
			t.Fatal("the encrypted file contains a plaintext marker")
		}
	}
	if _, err := os.Stat(path + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary session file status = %v", err)
	}
	reopened, err := NewSessionStore("")
	if err != nil {
		t.Fatal(err)
	}
	actual := reopened.Snapshot()
	if actual.AccountName != "Test Account" || actual.UpdatedAt == 0 || !slices.Equal(actual.Cookies, cookies) {
		t.Fatal("the encrypted session did not round trip")
	}
	actual.Cookies[0].Value = "mutated copy"
	if !reopened.HasAuth() || reopened.CookieHeader() != "SAPISID=session-secret" {
		t.Fatal("the reloaded cookie header is incorrect")
	}
	for _, instance := range []*SessionStore{reopened, store} {
		if err := instance.SignOut(); err != nil {
			t.Fatal(err)
		}
		if instance.HasAuth() || len(instance.Snapshot().Cookies) != 0 || instance.Snapshot().AccountName != "" {
			t.Fatal("sign out left account data in memory")
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session file status after sign out = %v", err)
	}
}

func currentProfileUnloaded() bool {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	sid, err := windows.UTF16PtrFromString(user.User.Sid.String())
	if err != nil {
		return false
	}
	var key windows.Handle
	err = windows.RegOpenKeyEx(windows.HKEY_USERS, sid, 0, windows.KEY_READ, &key)
	if err == nil {
		windows.RegCloseKey(key)
	}
	return errors.Is(err, windows.ERROR_FILE_NOT_FOUND)
}

func TestSAPISIDHashAndCookieRotation(t *testing.T) {
	dir := t.TempDir()
	store := testStore(t, dir,
		Cookie{Name: "SAPISID", Value: "test-sapisid", Domain: ".youtube.com", Path: "/"},
		Cookie{Name: "__Secure-3PAPISID", Value: "fallback", Domain: ".youtube.com", Path: "/", Secure: true},
		Cookie{Name: "SID", Value: "old", Domain: ".google.com", Path: "/"},
		Cookie{Name: "EXPIRED", Value: "old", Domain: ".youtube.com", Path: "/", Expires: 1},
		Cookie{Name: "PATH", Value: "other", Domain: ".youtube.com", Path: "/watch"},
	)
	now := time.Unix(1700000000, 987654321)
	hash, ok := store.SAPISIDHash(now, youtubeOrigin)
	if !ok || hash != "SAPISIDHASH 1700000000_14963cac63f39c9532ddd26bf69ca8d5e4d8aab6" {
		t.Fatal("unexpected SAPISID hash")
	}
	deletion := &http.Cookie{Name: "SAPISID", Domain: ".youtube.com", Path: "/", MaxAge: -1}
	foreign := &http.Cookie{Name: "FOREIGN", Value: "unexpected", Domain: ".bad.test", Path: "/"}
	if !store.MergeSetCookies([]*http.Cookie{deletion, foreign}) || store.MergeSetCookies([]*http.Cookie{deletion, foreign}) {
		t.Fatal("cookie deletion, foreign domain rejection, or change detection failed")
	}
	hash, ok = store.SAPISIDHash(now, youtubeOrigin)
	if !ok || hash != "SAPISIDHASH 1700000000_6d9c153c76da6efe046385f1604ce1ddce6f81a1" {
		t.Fatal("unexpected fallback SAPISID hash")
	}
	if store.CookieHeader() != "__Secure-3PAPISID=fallback" {
		t.Fatal("cookie applicability did not honor domain, path, or expiration")
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/RotateCookies" || r.Header.Get("Cookie") != "SID=old" {
			t.Error("rotation request did not use POST and the Google-scoped cookie")
		}
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "new", Domain: ".google.com", Path: "/", MaxAge: 600, Secure: true, HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: "HOST", Value: "only-here"})
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	if err := store.RotateCookies(t.Context(), server.Client(), server.URL+"/RotateCookies"); err != nil {
		t.Fatal(err)
	}
	reopened := testStore(t, dir)
	snapshot := reopened.Snapshot()
	idx := slices.IndexFunc(snapshot.Cookies, func(cookie Cookie) bool { return cookie.Name == "SID" })
	if idx < 0 || snapshot.Cookies[idx].Value != "new" || !snapshot.Cookies[idx].HTTPOnly ||
		snapshot.Cookies[idx].Expires <= time.Now().Unix() {
		t.Fatal("the rotated cookie did not persist with its attributes")
	}
	if strings.Contains(reopened.CookieHeader(), "SID=new") {
		t.Fatal("a Google cookie was exposed to YouTube")
	}
}

func TestSignOutDiscardsInFlightCookies(t *testing.T) {
	dir := t.TempDir()
	store := testStore(t, dir, Cookie{Name: "SAPISID", Value: "active"})
	requested := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(requested)
		select {
		case <-release:
			http.SetCookie(w, &http.Cookie{Name: "SAPISID", Value: "late", Path: "/"})
			_, _ = w.Write([]byte("{}"))
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := (&Client{BaseURL: server.URL, Store: store}).Home(ctx, "")
		result <- err
	}()
	select {
	case <-requested:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	err := store.SignOut()
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if store.HasAuth() {
		t.Fatal("an in-flight response restored the signed-out account")
	}
	if _, err := os.Stat(filepath.Join(dir, "session.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session file status after late response = %v", err)
	}
}

func TestCorruptedSessionBinRecoversToSignedOut(t *testing.T) {
	for _, tc := range []struct {
		name      string
		bytes     []byte
		makeCrypt func() func([]byte, bool) ([]byte, error)
	}{
		{
			name:  "undecryptable",
			bytes: []byte("corrupt-dpapi-blob"),
			makeCrypt: func() func([]byte, bool) ([]byte, error) {
				failedOnce := false
				return func(data []byte, decrypt bool) ([]byte, error) {
					if decrypt && !failedOnce {
						failedOnce = true
						return nil, errors.New("decrypt failed")
					}
					return bytes.Clone(data), nil
				}
			},
		},
		{
			name:  "invalid-json",
			bytes: []byte("{not-json"),
			makeCrypt: func() func([]byte, bool) ([]byte, error) {
				return func(data []byte, _ bool) ([]byte, error) {
					return bytes.Clone(data), nil
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "session.bin")
			if err := os.WriteFile(path, tc.bytes, 0o600); err != nil {
				t.Fatal(err)
			}
			crypt := tc.makeCrypt()
			store, err := openSessionStore(dir, crypt)
			if err != nil {
				t.Fatalf("openSessionStore failed on %s: %v", tc.name, err)
			}
			if store.HasAuth() {
				t.Fatal("expected corrupted session to recover signed-out")
			}
			if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("expected corrupted session.bin removed, got %v", statErr)
			}
			if err := store.Save(Session{
				AccountName: "Recovered",
				Cookies:     []Cookie{{Name: "SAPISID", Value: "fresh", Domain: ".youtube.com", Path: "/"}},
			}); err != nil {
				t.Fatalf("subsequent Save failed: %v", err)
			}
			reopened, err := openSessionStore(dir, crypt)
			if err != nil {
				t.Fatal(err)
			}
			if !reopened.HasAuth() || reopened.Snapshot().AccountName != "Recovered" {
				t.Fatalf("reopened session after recovery invalid: %+v", reopened.Snapshot())
			}
		})
	}
}
