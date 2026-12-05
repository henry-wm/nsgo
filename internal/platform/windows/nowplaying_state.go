package windows

import (
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func smtcCommand(update *driver.NowPlayingUpdate, kind driver.MediaCommandKind) driver.MediaCommandKind {
	if kind == 0 || !update.HandlesCommands || (kind == driver.MediaSeek && update.Info.Duration <= 0) {
		return 0
	}
	if slices.Contains(update.Info.Commands, kind) {
		return kind
	}
	if (kind == driver.MediaPlay || kind == driver.MediaPause) && slices.Contains(update.Info.Commands, driver.MediaTogglePlayPause) {
		return driver.MediaTogglePlayPause
	}
	return 0
}

func smtcPosition(update *driver.NowPlayingUpdate, now time.Time) time.Duration {
	duration := update.Info.Duration
	if duration <= 0 {
		return 0
	}
	position := float64(update.Info.Position) + float64(max(0, now.Sub(update.At)))*float64(update.Info.Rate)
	if position >= float64(duration) {
		return duration
	}
	return time.Duration(max(0, position))
}
