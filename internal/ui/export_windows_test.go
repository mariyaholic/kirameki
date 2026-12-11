//go:build windows

package ui

import "time"

// RenderPixels draws one frame on a device from NewOffscreenDevice through
// the capture path and returns BGRA pixels.
func RenderPixels(dev *Device, now time.Time, draw func(*DrawCtx)) ([]byte, error) {
	return dev.renderOffscreen(now, draw)
}
