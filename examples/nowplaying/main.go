// Command nowplaying demonstrates publishing playback metadata, artwork and
// transport controls to the system's Now Playing center (macOS Control Center,
// Windows system media controls and Android MediaSession). Run with:
//
//	go tool nsgo dev examples/nowplaying
//	go tool nsgo dev -target android examples/nowplaying
package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/audio"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

type track struct {
	title, artist, album string
	duration             time.Duration
	top, bottom          color.RGBA
}

var playlist = []track{
	{
		title: "Midnight Express", artist: "NSGo Ensemble", album: "Native Sessions",
		duration: 3*time.Minute + 42*time.Second,
		top:      color.RGBA{R: 34, G: 90, B: 215, A: 255},
		bottom:   color.RGBA{R: 138, G: 58, B: 220, A: 255},
	},
	{
		title: "Coastal Drift", artist: "Harbor Lights", album: "Open Waters",
		duration: 4*time.Minute + 15*time.Second,
		top:      color.RGBA{R: 16, G: 145, B: 135, A: 255},
		bottom:   color.RGBA{R: 25, G: 78, B: 148, A: 255},
	},
	{
		title: "Amber Skyline", artist: "Late Transit", album: "City Loops",
		duration: 2*time.Minute + 58*time.Second,
		top:      color.RGBA{R: 224, G: 112, B: 44, A: 255},
		bottom:   color.RGBA{R: 168, G: 42, B: 88, A: 255},
	},
}

func makeArtwork(top, bottom color.RGBA) *image.RGBA {
	const size = 128
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		t := float64(y) / float64(size-1)
		c := color.RGBA{
			R: uint8(float64(top.R)*(1-t) + float64(bottom.R)*t),
			G: uint8(float64(top.G)*(1-t) + float64(bottom.G)*t),
			B: uint8(float64(top.B)*(1-t) + float64(bottom.B)*t),
			A: 255,
		}
		for x := range size {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

var artworks = func() []*image.RGBA {
	out := make([]*image.RGBA, len(playlist))
	for i, tr := range playlist {
		out[i] = makeArtwork(tr.top, tr.bottom)
	}
	return out
}()

func formatClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

func formatCommand(cmd core.MediaCommand) string {
	switch cmd.Kind {
	case core.MediaPlay:
		return "Play"
	case core.MediaPause:
		return "Pause"
	case core.MediaTogglePlayPause:
		return "Toggle Play/Pause"
	case core.MediaStop:
		return "Stop"
	case core.MediaNext:
		return "Next Track"
	case core.MediaPrevious:
		return "Previous Track"
	case core.MediaSeek:
		return fmt.Sprintf("Seek → %s", formatClock(cmd.Position))
	case core.MediaSkipForward:
		return "Skip Forward (+15s)"
	case core.MediaSkipBackward:
		return "Skip Backward (-15s)"
	default:
		return fmt.Sprintf("Command(%d)", cmd.Kind)
	}
}

func main() { nsgo.Run(Root, nsgo.WindowSize(420, 620)) }

func Root(cx *core.Scope) core.Node {
	index := core.NewSignal(cx, 0)
	playing := core.NewSignal(cx, false)
	published := core.NewSignal(cx, false)
	position := core.NewSignal(cx, time.Duration(0))
	lastCommand := core.NewSignal(cx, "None yet")

	var activeTrack atomic.Int32
	var phase float64
	var sampleCount uint64
	// Simple 3-note arpeggio frequencies (Hz) per track so each track sounds distinct.
	trackNotes := [][3]float64{
		{220.00, 277.18, 329.63}, // A3 major
		{196.00, 246.94, 293.66}, // G3 major
		{174.61, 220.00, 261.63}, // F3 major
	}
	const sampleRate = 48000
	audioOut, _ := audio.NewOutput(cx, audio.OutputConfig{
		SampleRate: sampleRate,
		Channels:   1,
		Render: func(buf []float32) int {
			notes := trackNotes[int(activeTrack.Load())%len(trackNotes)]
			for i := range buf {
				note := notes[(sampleCount/(sampleRate/3))%3]
				phase += 2 * math.Pi * note / sampleRate
				if phase > 2*math.Pi {
					phase -= 2 * math.Pi
				}
				buf[i] = float32(0.12 * math.Sin(phase))
				sampleCount++
			}
			return len(buf)
		},
	})

	publish := func() {
		activeTrack.Store(int32(index.Get()))
		if audioOut != nil {
			if playing.Get() {
				_ = audioOut.Start()
			} else {
				audioOut.Pause()
			}
		}
		tr := playlist[index.Get()]
		var rate float32
		if playing.Get() {
			rate = 1
		}
		published.Set(true)
		cx.SetNowPlaying(core.NowPlaying{
			Title:    tr.title,
			Artist:   tr.artist,
			Album:    tr.album,
			Artwork:  &core.ImageSource{Pixels: artworks[index.Get()]},
			Duration: tr.duration,
			Position: position.Get(),
			Rate:     rate,
			Commands: []core.MediaCommandKind{
				core.MediaPlay,
				core.MediaPause,
				core.MediaTogglePlayPause,
				core.MediaStop,
				core.MediaNext,
				core.MediaPrevious,
				core.MediaSeek,
				core.MediaSkipForward,
				core.MediaSkipBackward,
			},
		})
	}

	stepTrack := func(delta int) {
		n := len(playlist)
		index.Set((index.Get() + delta + n) % n)
		position.Set(0)
		publish()
	}

	seekTo := func(pos time.Duration) {
		dur := playlist[index.Get()].duration
		pos = max(0, min(pos, dur))
		position.Set(pos)
		publish()
	}

	clearPlayback := func() {
		playing.Set(false)
		published.Set(false)
		if audioOut != nil {
			audioOut.Pause()
		}
		cx.ClearNowPlaying()
	}

	cx.OnMediaCommand(func(cmd core.MediaCommand) {
		lastCommand.Set(formatCommand(cmd))
		switch cmd.Kind {
		case core.MediaPlay:
			playing.Set(true)
			publish()
		case core.MediaPause:
			playing.Set(false)
			publish()
		case core.MediaTogglePlayPause:
			playing.Set(!playing.Get())
			publish()
		case core.MediaStop:
			clearPlayback()
		case core.MediaNext:
			stepTrack(1)
		case core.MediaPrevious:
			stepTrack(-1)
		case core.MediaSeek:
			seekTo(cmd.Position)
		case core.MediaSkipForward:
			seekTo(position.Get() + 15*time.Second)
		case core.MediaSkipBackward:
			seekTo(position.Get() - 15*time.Second)
		}
	})

	// Advance the displayed playback clock while playing.
	done := make(chan struct{})
	cx.Cleanup(func() { close(done) })
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				cx.Post(func() {
					if !playing.Get() {
						return
					}
					next := position.Get() + time.Second
					dur := playlist[index.Get()].duration
					if next >= dur {
						stepTrack(1)
						return
					}
					position.Set(next)
				})
			}
		}
	}()

	// Publish initial metadata once when supported.
	initialized := false
	cx.Effect(func() {
		if !initialized && cx.Env().CanShowNowPlaying() {
			initialized = true
			if cx.Env().OS() == core.OSAndroid {
				cx.RequestNotificationPermission(nil)
			}
			publish()
		}
	})

	return core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
		core.View{Style: core.Style{Padding: core.All(24), Gap: 16}, Children: []core.Node{
			core.Text{Content: "Now Playing", Style: ui.TypeHeading},
			core.Text{
				TestID: "support-status",
				ContentFunc: func() string {
					if !cx.Env().CanShowNowPlaying() {
						return "Now Playing is unavailable on this platform"
					}
					if !published.Get() {
						return "Cleared (not published to system controls)"
					}
					if playing.Get() {
						return "Published — Playing"
					}
					return "Published — Paused"
				},
			},
			core.View{Style: core.Style{Direction: core.Row, Gap: 16, AlignItems: core.AlignCenter}, Children: []core.Node{
				core.Image{
					SourceFunc: func() core.ImageSource { return core.ImageSource{Pixels: artworks[index.Get()]} },
					Style:      core.Style{Width: core.Pt(88), Height: core.Pt(88), CornerRadius: 12},
				},
				core.View{Style: core.Style{FlexGrow: 1, Gap: 4}, Children: []core.Node{
					core.Text{TestID: "track-title", ContentFunc: func() string { return playlist[index.Get()].title }, Style: ui.TypeHeading},
					core.Text{TestID: "track-artist", ContentFunc: func() string { return playlist[index.Get()].artist }},
					core.Text{TestID: "track-album", ContentFunc: func() string { return playlist[index.Get()].album }},
					core.Text{
						TestID: "track-clock",
						ContentFunc: func() string {
							return fmt.Sprintf("%s / %s", formatClock(position.Get()), formatClock(playlist[index.Get()].duration))
						},
					},
				}},
			}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				ui.Button{TestID: "prev", Text: "Prev", OnPress: func() { stepTrack(-1) }},
				ui.Button{
					TestID: "play-pause",
					TextFunc: func() string {
						if playing.Get() {
							return "Pause"
						}
						return "Play"
					},
					OnPress: func() {
						playing.Set(!playing.Get())
						publish()
					},
				},
				ui.Button{TestID: "next", Text: "Next", OnPress: func() { stepTrack(1) }},
			}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				ui.Button{TestID: "skip-back", Text: "-15s", OnPress: func() { seekTo(position.Get() - 15*time.Second) }},
				ui.Button{TestID: "skip-fwd", Text: "+15s", OnPress: func() { seekTo(position.Get() + 15*time.Second) }},
				ui.Button{TestID: "clear", Text: "Clear", OnPress: clearPlayback},
			}},
			core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
				core.Text{Content: "Last system media command:"},
				core.Text{TestID: "last-command", ContentFunc: lastCommand.Get},
			}},
		}},
	}}
}
