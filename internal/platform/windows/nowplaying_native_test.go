//go:build windows

package windows

import (
	"image"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWindowsPublishesAndClearsNowPlaying(t *testing.T) {
	if testing.Short() {
		t.Skip("uses a native window and the system media session")
	}
	scope := make(chan *core.Scope, 1)
	commands := make(chan core.MediaCommand, 1)
	hwnd := startAppWith(t, func(cx *core.Scope) core.Node {
		cx.OnMediaCommand(func(command core.MediaCommand) { commands <- command })
		scope <- cx
		return core.View{}
	}, Options{Title: "nsgo-now-playing-test", Width: 200, Height: 120, PlatformMain: true})
	cx := <-scope
	cx.Post(func() {
		cx.SetNowPlaying(core.NowPlaying{
			Title:    "NSGo test track",
			Artist:   "Test artist",
			Album:    "Test album",
			Artwork:  &core.ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 4, 4))},
			Duration: time.Minute,
			Position: 10 * time.Second,
			Commands: []core.MediaCommandKind{core.MediaPlay, core.MediaSeek},
		})
	})
	waitFor := func(description string, predicate func(*window) bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			var ready bool
			onMain(t, hwnd, func(w *window) { ready = predicate(w) })
			if ready {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", description)
			}
		}
	}
	waitFor("the native SMTC session and its artwork", func(w *window) bool {
		n := w.nowPlaying
		if n == nil || n.loadCancel != nil {
			return false
		}
		var thumb *comObject
		n.display.call(smtcDisplaySetThumbnail-1, uintptr(unsafe.Pointer(&thumb)))
		defer thumb.release()
		return thumb != nil
	})
	onMain(t, hwnd, func(w *window) {
		n := w.nowPlaying
		var music *comObject
		if failed(n.display.call(smtcDisplayGetMusic, uintptr(unsafe.Pointer(&music)))) || music == nil {
			t.Fatal("the native session has no music properties")
		}
		defer music.release()
		if got := winrtStringProp(music, smtcMusicTitle-1); got != "NSGo test track" {
			t.Errorf("native title = %q", got)
		}
		if got := winrtStringProp(music, smtcMusicArtist-1); got != "Test artist" {
			t.Errorf("native artist = %q", got)
		}
		album := music.query(&iidMusicDisplay2)
		if album == nil {
			t.Fatal("the native session has no album properties")
		}
		defer album.release()
		if got := winrtStringProp(album, smtcMusicAlbumTitle-1); got != "Test album" {
			t.Errorf("native album = %q", got)
		}
		if !n.buttonsOn || !n.seekOn {
			t.Fatal("the native session could not subscribe to media commands")
		}
		var end, position int64
		if failed(n.timeline.call(smtcTimelineEnd-1, uintptr(unsafe.Pointer(&end)))) || end != 600_000_000 {
			t.Errorf("native timeline end = %d ticks, want 600000000", end)
		}
		if failed(n.timeline.call(smtcTimelinePosition-1, uintptr(unsafe.Pointer(&position)))) || position != 100_000_000 {
			t.Errorf("native timeline position = %d ticks, want 100000000", position)
		}
		var rate float64
		if failed(n.timelineAPI.call(smtcSetRate-1, uintptr(unsafe.Pointer(&rate)))) || rate != 0 {
			t.Errorf("native playback rate = %v while paused, want 0", rate)
		}
		w.postMediaCommand(n, driver.MediaCommand{Kind: driver.MediaSeek, Position: 13 * time.Second})
	})
	select {
	case command := <-commands:
		if command.Kind != core.MediaSeek || command.Position != 13*time.Second {
			t.Fatalf("the app received %+v, want the seek to 13s", command)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not receive the media command")
	}
	cx.Post(cx.ClearNowPlaying)
	waitFor("the session to clear", func(w *window) bool { return w.nowPlaying == nil })
}
