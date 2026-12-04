package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNowPlayingExample(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless Now Playing verification")
	}
	app := nsgotest.Start(t, Root, nsgotest.Environment(core.Environment{
		OS:         core.OSAndroid,
		NowPlaying: true,
	}))

	info := app.NowPlaying()
	if info == nil || info.Title != playlist[0].title {
		t.Fatalf("initial publication = %+v, want %q", info, playlist[0].title)
	}

	app.Press("id:play-pause")
	if got := app.NowPlaying(); got == nil || got.Rate != 1 {
		t.Fatalf("after Play: publication = %+v, want Rate=1", got)
	}

	app.MediaCommand(core.MediaCommand{Kind: core.MediaSeek, Position: 45 * time.Second})
	if got := app.Find("id:track-clock").Text; got != "0:45 / 3:42" {
		t.Fatalf("track-clock = %q, want 0:45 / 3:42", got)
	}
	if got := app.Find("id:last-command").Text; got != "Seek → 0:45" {
		t.Fatalf("last-command = %q, want Seek → 0:45", got)
	}

	app.MediaCommand(core.MediaCommand{Kind: core.MediaNext})
	if got := app.NowPlaying(); got == nil || got.Title != playlist[1].title {
		t.Fatalf("after MediaNext: publication = %+v, want %q", got, playlist[1].title)
	}

	app.Press("id:clear")
	if app.NowPlaying() != nil {
		t.Fatal("Clear did not remove Now Playing publication")
	}
}
