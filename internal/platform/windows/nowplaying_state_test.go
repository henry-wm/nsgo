package windows

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestNowPlayingSelectsPublishedCommands(t *testing.T) {
	update := driver.NowPlayingUpdate{HandlesCommands: true, Info: driver.NowPlaying{
		Duration: time.Minute,
		Commands: []driver.MediaCommandKind{driver.MediaPlay, driver.MediaTogglePlayPause, driver.MediaSeek},
	}}
	for _, test := range []struct{ button, want driver.MediaCommandKind }{
		{driver.MediaPlay, driver.MediaPlay},
		{driver.MediaPause, driver.MediaTogglePlayPause},
		{driver.MediaSeek, driver.MediaSeek},
		{driver.MediaNext, 0},
		{0, 0},
	} {
		if got := smtcCommand(&update, test.button); got != test.want {
			t.Errorf("button %v dispatches %v, want %v", test.button, got, test.want)
		}
	}
	update.Info.Duration = 0
	if got := smtcCommand(&update, driver.MediaSeek); got != 0 {
		t.Errorf("live stream handles seek as %v", got)
	}
	update.HandlesCommands = false
	if got := smtcCommand(&update, driver.MediaPlay); got != 0 {
		t.Errorf("play without a handler dispatches %v", got)
	}
}

func TestNowPlayingPositionTracksRateAndBounds(t *testing.T) {
	at := time.Unix(100, 0)
	update := driver.NowPlayingUpdate{At: at, Info: driver.NowPlaying{Position: 10 * time.Second, Duration: time.Minute}}
	for _, test := range []struct {
		rate         float32
		elapsed, end time.Duration
	}{
		{0, 5 * time.Second, 10 * time.Second},
		{1.5, 2 * time.Second, 13 * time.Second},
		{2, time.Minute, time.Minute},
		{-1, 15 * time.Second, 0},
		{1, -5 * time.Second, 10 * time.Second},
	} {
		update.Info.Rate = test.rate
		if got := smtcPosition(&update, at.Add(test.elapsed)); got != test.end {
			t.Errorf("rate %v elapsed %v gives %v, want %v", test.rate, test.elapsed, got, test.end)
		}
	}
}
