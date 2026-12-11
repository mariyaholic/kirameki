//go:build windows

package nativeapp

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

const (
	// replayCacheMax is the most mpv keeps on disk for one video: enough for
	// about an hour of 720p H.264.
	replayCacheMax = 1024
	// replayCacheMin is the least worth using; below it a loop streams again.
	replayCacheMin = 128
	// replaySpare is the free space left on the drive for everything else.
	replaySpare = 1 << 30
)

// replayCacheMiB returns how many MiB mpv may keep on disk in dir for the
// next video, or 0 when the drive is too full and replays should stream.
func replayCacheMiB(dir string) int {
	if os.MkdirAll(dir, 0o700) != nil {
		return 0
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0
	}
	var free, total, totalFree uint64
	if windows.GetDiskFreeSpaceEx(path, &free, &total, &totalFree) != nil {
		return 0
	}
	return replayCacheSize(free)
}

func replayCacheSize(free uint64) int {
	if free <= replaySpare {
		return 0
	}
	mib := int(min((free-replaySpare)>>20, replayCacheMax))
	if mib < replayCacheMin {
		return 0
	}
	return mib
}

// clearReplayCache removes cache files an mpv left behind when it was killed.
// A file an open mpv still uses cannot be removed on Windows and stays.
func clearReplayCache(home string) {
	dir := filepath.Join(home, "cache", "mpv")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
