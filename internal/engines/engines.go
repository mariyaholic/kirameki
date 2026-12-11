// Package engines installs and updates the two open-source programs Kirameki
// plays through: mpv (the player) and yt-dlp (which finds the streams). Both
// come from their projects' own GitHub releases into one private folder;
// nothing is installed system-wide.
package engines

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"
)

const (
	mpvRepo   = "shinchiro/mpv-winbuild-cmake"
	ytdlpRepo = "yt-dlp/yt-dlp"
	maxBytes  = 200 << 20
)

// mpvAsset matches the baseline x86-64 build, which runs on any 64-bit PC.
var mpvAsset = regexp.MustCompile(`^mpv-x86_64-[0-9]{8}-git-[0-9a-f]+\.7z$`)

// Engines is the folder holding mpv.exe and yt-dlp.exe.
type Engines struct {
	Dir string
	// API and Client default to GitHub; tests point them at a local server.
	API      string
	Client   *http.Client
	Progress func(what string, done, total int64)
}

// New returns engines stored in dir.
func New(dir string) *Engines {
	return &Engines{Dir: dir, API: "https://api.github.com", Client: &http.Client{Timeout: 10 * time.Minute}}
}

func (e *Engines) MPV() string   { return filepath.Join(e.Dir, "mpv.exe") }
func (e *Engines) YTDLP() string { return filepath.Join(e.Dir, "yt-dlp.exe") }

// Ready reports whether both programs are present.
func (e *Engines) Ready() bool { return exists(e.MPV()) && exists(e.YTDLP()) }

// Install downloads whichever program is missing.
func (e *Engines) Install(ctx context.Context) error {
	if err := os.MkdirAll(e.Dir, 0o755); err != nil {
		return err
	}
	if !exists(e.YTDLP()) {
		if err := e.installYTDLP(ctx); err != nil {
			return fmt.Errorf("yt-dlp: %w", err)
		}
	}
	if !exists(e.MPV()) {
		if err := e.installMPV(ctx); err != nil {
			return fmt.Errorf("mpv: %w", err)
		}
	}
	return nil
}

type release struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func (e *Engines) latest(ctx context.Context, repo string) (release, error) {
	var r release
	req, _ := http.NewRequestWithContext(ctx, "GET", e.API+"/repos/"+repo+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := e.Client.Do(req)
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return r, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r)
	return r, err
}

// installYTDLP downloads yt-dlp.exe and checks it against the SHA2-256SUMS
// file published in the same release.
func (e *Engines) installYTDLP(ctx context.Context) error {
	rel, err := e.latest(ctx, ytdlpRepo)
	if err != nil {
		return err
	}
	var exeURL, sumsURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case "yt-dlp.exe":
			exeURL = a.URL
		case "SHA2-256SUMS":
			sumsURL = a.URL
		}
	}
	if exeURL == "" || sumsURL == "" {
		return errors.New("release " + rel.Tag + " has no Windows build or checksums")
	}
	sums, err := e.fetch(ctx, sumsURL, 64<<10)
	if err != nil {
		return err
	}
	want := checksumFor(string(sums), "yt-dlp.exe")
	if want == "" {
		return errors.New("no checksum listed for yt-dlp.exe")
	}
	tmp := e.YTDLP() + ".download"
	got, err := e.download(ctx, exeURL, tmp, "yt-dlp")
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, want) {
		os.Remove(tmp)
		return fmt.Errorf("checksum mismatch (got %s, release lists %s); not installed", got, want)
	}
	return os.Rename(tmp, e.YTDLP())
}

// installMPV downloads the latest baseline build and extracts the player.
func (e *Engines) installMPV(ctx context.Context) error {
	rel, err := e.latest(ctx, mpvRepo)
	if err != nil {
		return err
	}
	var url string
	for _, a := range rel.Assets {
		if mpvAsset.MatchString(a.Name) {
			url = a.URL
		}
	}
	if url == "" {
		return errors.New("release " + rel.Tag + " has no x86-64 build")
	}
	archive := filepath.Join(e.Dir, "mpv.7z.download")
	defer os.Remove(archive)
	if _, err := e.download(ctx, url, archive, "mpv"); err != nil {
		return err
	}
	return extractMPV(archive, e.Dir)
}

// extractMPV copies mpv.exe and any DLLs from the archive's top level.
func extractMPV(archive, dir string) error {
	r, err := sevenzip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer r.Close()
	found := false
	for _, f := range r.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		low := strings.ToLower(name)
		if strings.Contains(name, "/") || f.FileInfo().IsDir() ||
			(low != "mpv.exe" && low != "mpv.com" && !strings.HasSuffix(low, ".dll")) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeFile(filepath.Join(dir, name), rc)
		rc.Close()
		if err != nil {
			return err
		}
		found = found || low == "mpv.exe"
	}
	if !found {
		return errors.New("archive has no mpv.exe")
	}
	return nil
}

func writeFile(dst string, src io.Reader) error {
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(src, maxBytes))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// counted reports download progress and guards the size limit.
type counted struct {
	what     string
	done     int64
	total    int64
	progress func(string, int64, int64)
}

func (c *counted) Write(b []byte) (int, error) {
	c.done += int64(len(b))
	if c.progress != nil {
		c.progress(c.what, c.done, c.total)
	}
	return len(b), nil
}

// download writes url to path and returns the file's SHA-256.
func (e *Engines) download(ctx context.Context, url, path, what string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := e.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("download answered %s", resp.Status)
	}
	if resp.ContentLength > maxBytes {
		return "", errors.New("download is unexpectedly large")
	}
	out, err := os.Create(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	c := &counted{what: what, total: resp.ContentLength, progress: e.Progress}
	n, err := io.Copy(io.MultiWriter(out, h), io.TeeReader(io.LimitReader(resp.Body, maxBytes+1), c))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxBytes {
		err = errors.New("download is unexpectedly large")
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (e *Engines) fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := e.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("download answered %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// checksumFor finds name in a "hash  filename" checksum list.
func checksumFor(sums, name string) string {
	sc := bufio.NewScanner(strings.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return f[0]
		}
	}
	return ""
}

func exists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && fi.Size() > 0
}
