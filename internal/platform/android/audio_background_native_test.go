//go:build android && nsgotest

package android

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/audio"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestNativeAndroidBackgroundAudioPlayback(t *testing.T) {
	var cx *core.Scope
	window, err := testhost.Current().Open(func(scope *core.Scope) core.Node {
		cx = scope
		return core.View{}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := window.(*testSurface)
	s.Sync()
	do := func(op string, args map[string]any) {
		t.Helper()
		if args == nil {
			args = map[string]any{}
		}
		args["op"] = op
		if err := s.do(args); err != nil {
			t.Fatal(err)
		}
	}
	visible := func(value bool) { do("view-visibility", map[string]any{"visible": value}) }
	background := func(value bool) { do("background-audio-playback", map[string]any{"enabled": value}) }

	var first, second *audio.Player
	var firstProgress, secondProgress atomic.Int64
	var playbackError atomic.Pointer[string]
	report := func(err error) {
		if err != nil {
			message := err.Error()
			playbackError.Store(&message)
		}
	}
	start := func(progress *atomic.Int64, onEnd func()) *audio.Player {
		p := audio.NewPlayer(cx, audio.Source{Data: silentAudioWAV(20 * time.Second)}, audio.PlayerOptions{
			ProgressInterval: 50 * time.Millisecond,
			OnProgress:       func(pos, _ time.Duration) { progress.Store(int64(pos)) },
			OnEnd:            onEnd,
			OnError:          report,
		})
		p.Play(report)
		return p
	}
	wait := func(reason string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(6 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
			if message := playbackError.Load(); message != nil {
				t.Fatal(*message)
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: first=%s second=%s", reason, time.Duration(firstProgress.Load()), time.Duration(secondProgress.Load()))
			}
		}
	}
	state := func(p **audio.Player) audio.PlayerState {
		result := make(chan audio.PlayerState, 1)
		cx.Post(func() { result <- (*p).State() })
		return awaitAudio(t, result)
	}
	cx.Post(func() {
		first = start(&firstProgress, func() {
			first.Close()
			second = start(&secondProgress, nil)
		})
	})
	wait("the first track starts", func() bool { return firstProgress.Load() > 0 })
	visible(false)
	wait("a hidden view pauses by default", func() bool { return state(&first) == audio.PlayerPaused })
	background(true)
	before := firstProgress.Load()
	cx.Post(func() { first.Play(report) })
	wait("play requested while hidden advances", func() bool { return firstProgress.Load() > before })

	visible(true)
	do("remove-view-from-window", nil)
	removed := true
	t.Cleanup(func() {
		if removed {
			_ = s.do(map[string]any{"op": "return-view-to-window"})
		}
	})
	before = firstProgress.Load()
	wait("the first track advances without a window", func() bool {
		return firstProgress.Load()-before >= int64(200*time.Millisecond)
	})
	cx.Post(func() { first.Seek(19700 * time.Millisecond) })
	wait("the second track starts from the background end callback", func() bool { return secondProgress.Load() > 0 })
	do("return-view-to-window", nil)
	removed = false
	before = secondProgress.Load()
	wait("the same player advances after returning", func() bool { return secondProgress.Load() > before })
	visible(false)
	background(false)
	wait("disabling background playback pauses a hidden player", func() bool { return state(&second) == audio.PlayerPaused })
	background(true)
	cx.Post(func() { second.Play(report) })
	wait("the player resumes while opted in", func() bool { return state(&second) == audio.PlayerPlaying })
	do("detach-view", nil)
	wait("explicit engine detach pauses the player", func() bool { return state(&second) == audio.PlayerPaused })
	do("reattach-view", nil)
	visible(true)
}
