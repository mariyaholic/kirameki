package mpv

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeYTDLP answers -U with update and --version with version.
func fakeYTDLP(t *testing.T, update string, updateErr error, version string) {
	t.Helper()
	old := runYTDLP
	runYTDLP = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[0] == "-U" {
			return []byte(update), updateErr
		}
		return []byte(version + "\n"), nil
	}
	t.Cleanup(func() { runYTDLP = old })
}

func TestUpdateChecksTheVersionItLeaves(t *testing.T) {
	p := Player{YTDLP: "yt-dlp.exe"}
	const updated = "Current version: stable@2026.08.19 from yt-dlp/yt-dlp\n" +
		"Latest version: stable@2026.12.06 from yt-dlp/yt-dlp\n" +
		"Updated yt-dlp to stable@2026.12.06 from yt-dlp/yt-dlp\n"
	const upToDate = "Latest version: stable@2026.12.06 from yt-dlp/yt-dlp\n" +
		"yt-dlp is up to date (stable@2026.12.06 from yt-dlp/yt-dlp)\n"

	for _, c := range []struct {
		name, update, version string
		updateErr             error
		ok                    bool
	}{
		{"updated", updated, "2026.12.06", nil, true},
		{"already latest", upToDate, "2026.12.06", nil, true},
		// The case seen on the owner's PC: exit 0, old binary left in place.
		{"exit 0 but old", updated, "2026.08.19", nil, false},
		{"no latest line", "ERROR: Unable to obtain version info\n", "2026.08.19", nil, false},
		{"failed", "ERROR: Unable to write\n", "2026.08.19", errors.New("exit status 100"), false},
	} {
		fakeYTDLP(t, c.update, c.updateErr, c.version)
		err := p.Update(time.Second)
		if (err == nil) != c.ok {
			t.Errorf("%s: Update returned %v", c.name, err)
		}
		if err != nil && c.name == "exit 0 but old" && !strings.Contains(err.Error(), "still 2026.08.19") {
			t.Errorf("%s: error does not name the stale version: %v", c.name, err)
		}
	}
}
