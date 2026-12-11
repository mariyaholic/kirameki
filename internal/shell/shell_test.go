//go:build windows

package shell

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mariyaholic/kirameki/internal/engines"
	"github.com/mariyaholic/kirameki/internal/mpv"
	"github.com/mariyaholic/kirameki/internal/platform"
	"github.com/mariyaholic/kirameki/internal/presence"
)

func newTestApp(t *testing.T) (*App, string) {
	t.Helper()
	app := New(Options{
		Home:    t.TempDir(),
		Engines: engines.New(t.TempDir()),
		Player:  mpv.Player{},
		Search: func(q string) ([]Result, error) {
			return []Result{{ID: "aqz-KE-bpKQ", Title: q, URL: "https://www.youtube.com/watch?v=aqz-KE-bpKQ"}}, nil
		},
	})
	return app, app.token
}

func TestPageIsServedWithToken(t *testing.T) {
	app, token := newTestApp(t)
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	if !strings.Contains(b.String(), token) {
		t.Fatal("page did not carry the token")
	}
	if strings.Contains(b.String(), "{{TOKEN}}") {
		t.Fatal("placeholder was not replaced")
	}
	for _, want := range []string{"kiramekiStage", `id="seek"`, `id="engine"`, "prefers-reduced-motion"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("page is missing %s", want)
		}
	}
	for _, fn := range []struct {
		start string
		want  []string
	}{
		{`window.kiramekiWatch = function () {`, []string{
			`openingUntil = Date.now() + 8000;`, `if (!now)`, `textContent = "Opening"`, `dataset.tone = "pending"`,
		}},
		{`function watchDPI() {`, []string{
			`window.matchMedia("(resolution: " + (window.devicePixelRatio || 1) + "dppx)")`,
			`addEventListener("change"`, `syncStage();`, `watchDPI();`, `{ once: true }`,
		}},
	} {
		_, body, _ := strings.Cut(b.String(), fn.start)
		body, _, _ = strings.Cut(body, "\n}")
		for _, want := range fn.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s is missing %q", fn.start, want)
			}
		}
	}
	if !strings.Contains(b.String(), "\nwatchDPI();") {
		t.Error("page does not start watching for DPI changes")
	}
}

func TestAPIRequiresToken(t *testing.T) {
	app, token := newTestApp(t)
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()

	resp, _ := http.Get(srv.URL + "/api/state")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthenticated request got %d", resp.StatusCode)
	}
	resp, _ = http.Get(srv.URL + "/api/state?t=" + token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated request got %d", resp.StatusCode)
	}
	var st stateReply
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if st.Ready {
		t.Fatal("engines reported ready in an empty folder")
	}
	if len(st.Sites) == 0 {
		t.Fatal("site list missing")
	}
}

func TestSearchReturnsRows(t *testing.T) {
	app, token := newTestApp(t)
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/search?q=lofi", nil)
	req.Header.Set("X-Kirameki-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var rows []Result
	if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "aqz-KE-bpKQ" {
		t.Fatalf("got %+v", rows)
	}
}

func TestPlayRejectsUnknownLink(t *testing.T) {
	app, token := newTestApp(t)
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/api/play", "application/json", strings.NewReader(`{"url":"https://example.com/x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusUnsupportedMediaType && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthenticated POST got %d", resp.StatusCode)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/api/play", strings.NewReader(`{"url":"https://example.com/x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Kirameki-Token", token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown link got %d", resp.StatusCode)
	}
}

func shellRequest(app *App, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Kirameki-Token", app.token)
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	app.Handler().ServeHTTP(resp, req)
	return resp
}

func TestStopClearsPlaybackAndSidecar(t *testing.T) {
	app, home := appWithFakes(t, &recorder{})
	quits := 0
	app.opt.Quit = func() { quits++ }
	app.cur = mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
	app.playing, app.hasCur, app.embedded = true, true, true
	app.st = mpv.State{Path: app.cur.URL, Title: "Playing"}
	if err := presence.Sidecar(home, &presence.Activity{Title: "Playing"}); err != nil {
		t.Fatal(err)
	}
	resp := shellRequest(app, http.MethodPost, "/api/stop", `{}`)
	if resp.Code != http.StatusOK || quits != 1 {
		t.Fatalf("stop returned %d with %d quit calls", resp.Code, quits)
	}
	if _, err := os.Stat(filepath.Join(home, "now-playing.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("sidecar after stop: %v", err)
	}
	resp = shellRequest(app, http.MethodGet, "/api/state", "")
	var state stateReply
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil || resp.Code != http.StatusOK {
		t.Fatalf("state returned %d, decode error %v", resp.Code, err)
	}
	if state.Now != nil || app.st != (mpv.State{}) || app.cur != (platform.Target{}) || app.hasCur || app.embedded {
		t.Errorf("stop left playback state: now=%+v, st=%+v, cur=%+v, hasCur=%v, embedded=%v",
			state.Now, app.st, app.cur, app.hasCur, app.embedded)
	}
}

func TestSeekRejectsInvalidPositions(t *testing.T) {
	app, _ := newTestApp(t)
	for _, position := range []string{"-1", "NaN", "Inf", "-Inf", "1e309"} {
		t.Run(position, func(t *testing.T) {
			resp := shellRequest(app, http.MethodPost, "/api/seek", `{"to":`+position+`}`)
			if resp.Code != http.StatusBadRequest {
				t.Errorf("seek to %s returned %d: %s", position, resp.Code, resp.Body)
			}
		})
	}
}

func TestPauseAndSeekRequirePlayer(t *testing.T) {
	if c, err := mpv.Dial(); err == nil {
		c.Close()
		t.Skip("an external mpv is listening on the control pipe")
	}
	app, _ := newTestApp(t)
	for path, body := range map[string]string{"/api/pause": `{"on":true}`, "/api/seek": `{"to":2.5}`} {
		resp := shellRequest(app, http.MethodPost, path, body)
		if resp.Code != http.StatusConflict {
			t.Errorf("%s returned %d: %s", path, resp.Code, resp.Body)
		}
	}
}

func TestInstallRejectsConcurrentRequestAndLaunchesPending(t *testing.T) {
	rec := &recorder{}
	app, _ := appWithFakes(t, rec)
	target := mustTarget(t, "https://youtu.be/aqz-KE-bpKQ")
	app.pending = target.URL
	if err := os.Remove(app.opt.Player.MPV); err != nil {
		t.Fatal(err)
	}
	gate, release := launchGate(t)
	installing := make(chan struct{})
	app.opt.Install = func(context.Context) error {
		close(installing)
		<-gate
		return os.WriteFile(app.opt.Player.MPV, []byte("x"), 0o755)
	}
	played := make(chan platform.Target, 1)
	app.opt.OnPlayed = func(target platform.Target) { played <- target }
	if resp := shellRequest(app, http.MethodPost, "/api/install", `{}`); resp.Code != http.StatusAccepted {
		t.Fatalf("install returned %d: %s", resp.Code, resp.Body)
	}
	awaitTestValue(t, installing)
	if resp := shellRequest(app, http.MethodPost, "/api/install", `{}`); resp.Code != http.StatusConflict {
		t.Errorf("concurrent install returned %d: %s", resp.Code, resp.Body)
	}
	release()
	if got := awaitTestValue(t, played); got != target || rec.launches() != 1 {
		t.Fatalf("install played %+v in %d launches", got, rec.launches())
	}
	app.mu.Lock()
	active, pending := app.install, app.pending
	app.mu.Unlock()
	if active || pending != "" {
		t.Errorf("completed install left installing=%v, pending=%q", active, pending)
	}
}

func TestWatchScriptTargetsYouTubeWatchPages(t *testing.T) {
	for _, want := range []string{"/watch", "youtu.be", "shorts", "window.kirameki", "preventDefault"} {
		if !strings.Contains(watch, want) {
			t.Fatalf("interception script lost %q", want)
		}
	}
	if strings.Contains(watch, "video.play") {
		t.Fatal("interception script must not start playback in the page")
	}
}
