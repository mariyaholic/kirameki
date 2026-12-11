package engines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGitHub serves a yt-dlp release whose checksum file lists sum.
func fakeGitHub(t *testing.T, exe []byte, sum string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/yt-dlp/yt-dlp/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"2026.08.19","assets":[
				{"name":"yt-dlp.exe","size":%d,"browser_download_url":"%s/dl/yt-dlp.exe"},
				{"name":"SHA2-256SUMS","size":100,"browser_download_url":"%s/dl/SHA2-256SUMS"}]}`, len(exe), srv.URL, srv.URL)
		case "/dl/yt-dlp.exe":
			w.Write(exe)
		case "/dl/SHA2-256SUMS":
			fmt.Fprintf(w, "%s  yt-dlp\n%s  yt-dlp.exe\n", strings.Repeat("0", 64), sum)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestYTDLPInstallVerifiesChecksum(t *testing.T) {
	exe := []byte("MZ pretend executable")
	h := sha256.Sum256(exe)
	srv := fakeGitHub(t, exe, hex.EncodeToString(h[:]))
	e := &Engines{Dir: t.TempDir(), API: srv.URL, Client: srv.Client()}
	if err := e.installYTDLP(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(e.YTDLP())
	if string(got) != string(exe) {
		t.Fatal("installed file differs from the download")
	}
}

func TestYTDLPInstallRejectsTamperedDownload(t *testing.T) {
	srv := fakeGitHub(t, []byte("MZ tampered"), strings.Repeat("a", 64))
	e := &Engines{Dir: t.TempDir(), API: srv.URL, Client: srv.Client()}
	err := e.installYTDLP(context.Background())
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("got %v", err)
	}
	if exists(e.YTDLP()) {
		t.Fatal("a file failing its checksum was installed")
	}
	entries, _ := os.ReadDir(e.Dir)
	if len(entries) != 0 {
		t.Fatalf("left files behind: %v", entries)
	}
}

func TestChecksumFor(t *testing.T) {
	sums := "abc  other\n" + strings.Repeat("f", 64) + " *yt-dlp.exe\n"
	if got := checksumFor(sums, "yt-dlp.exe"); got != strings.Repeat("f", 64) {
		t.Fatalf("got %q", got)
	}
	if got := checksumFor(sums, "missing"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestMPVAssetPattern(t *testing.T) {
	for name, want := range map[string]bool{
		"mpv-x86_64-20261007-git-eb0ee10315.7z":     true,
		"mpv-x86_64-v3-20261007-git-eb0ee10315.7z":  false, // needs AVX2
		"mpv-i686-20261007-git-eb0ee10315.7z":       false,
		"mpv-dev-x86_64-20261007-git-eb0ee10315.7z": false,
		"ffmpeg-x86_64-git-abc.7z":                  false,
	} {
		if mpvAsset.MatchString(name) != want {
			t.Errorf("%s: match=%v", name, !want)
		}
	}
}

// TestInstallLive downloads the real engines when KIRAMEKI_ENGINES names a
// folder. It is skipped by default so ordinary test runs stay offline.
func TestInstallLive(t *testing.T) {
	dir := os.Getenv("KIRAMEKI_ENGINES")
	if dir == "" {
		t.Skip("set KIRAMEKI_ENGINES to download mpv and yt-dlp")
	}
	e := New(dir)
	last := map[string]int64{}
	e.Progress = func(what string, done, total int64) {
		if done-last[what] > 8<<20 || done == total {
			last[what] = done
			t.Logf("%s %d/%d MB", what, done>>20, total>>20)
		}
	}
	if err := e.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{e.MPV(), e.YTDLP()} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d MB", filepath.Base(p), fi.Size()>>20)
	}
}
