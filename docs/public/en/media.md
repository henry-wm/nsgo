---
title: Audio and speech
description: Play sounds and streams, render PCM, record, show what is playing, recognize speech and speak text.
group: Platform features
order: 67
---

For video and the camera, see [Web views, video and camera](web-views.md).

## Audio

`audio.LoadSound` loads a short sound into memory, to play many times at once:

```go
audio.LoadSound(cx, audio.Source{URI: "asset:sounds/click.wav"}, func(click *audio.Sound, err error) {
	if err != nil {
		return
	}
	click.Play(audio.Voice{})                                  // center, full volume, normal rate
	click.Play(audio.Voice{Volume: 0.5, Rate: 1.2, Pan: -0.5}) // overlaps, panned left
})
```

- `audio.Voice` sets each playback's `Volume`, `Rate` and `Pan`. `Play` returns a handle to change or stop that playback.
- `audio.NewPlayer` streams long audio, with `Play`, `Pause`, `Seek`, `SetVolume`, `SetRate` and `SetMuted`.
- WAV, AAC and MP3 play on Apple platforms, Windows, Android and the web; Linux uses GStreamer. `cx.Env().CanPlayAudio()` says whether audio works.
- Browsers play only after the user presses something: load ahead, then play from a press.

### Authenticated and seekable streams

On native targets, `stream.Open` from `github.com/nsgo-dev/nsgo/audio/stream` provides an `Input.Source` for `audio.NewPlayer`. Give it an HTTP `URI` with `Headers` or an `OpenReader` that opens a new seekable reader for each request. When using a reader, set `Name` to include the audio extension and let reads observe their context. Close the input after the player closes or cancel its context. On Android enable `android.loopback_cleartext: true`. The web and mini programs return `stream.ErrUnsupported`.

## Looping audio

`audio.Voice.Loop` repeats a sound. For music with an intro, set `audio.PlayerOptions.LoopStart` and call `SetLoop(true)`: later passes start there. Most platforms loop without a gap.

## Audio timing

`audio.Now(cx)` is the audio clock. Where `audio.CanSchedule(cx)` is true (Apple platforms, Linux, the web), `Voice.StartAt` starts a sound at an exact time. `audio.OutputLatency` reports the output's delay.

## Sound limits

By default a sound holds up to 5 seconds and 8 MiB, with 64 sounds and 32 overlapping playbacks. Raise them with `audio.SetSoundLimits` before loading.

## Pull PCM audio

`audio.NewOutput` plays Float32 samples your app makes, such as from a decoder or synthesizer. Its `Render` function runs on the audio thread: fill the buffer quickly, without blocking or allocating.

`audio/sequence` prepares the current and next stereo PCM tracks for one `audio.Output`. Set `OutputConfig.Render` to `Mixer.Render` and use `Mixer.Set` to choose gapless playback or a crossfade in frames, at most half of either track (requiring a known current `Source.Frames`; zero turns a crossfade into a gapless join). Use `Track.EnteredFrame` (recorded at the end of a crossfade) with `Output.Position()` to update the current track, and pause the output once the last track ends so later renders do not count as underruns. `sequence.WAV` makes a source from a seekable WAV reader using linear resampling without a low-pass filter.

## Choosing a microphone

`microphone.Devices()` lists inputs, and `RecordOptions.Device` records from one. `WatchDevices` hears connections:

```go
stop := microphone.WatchDevices(func() {
	inputs := microphone.Devices()
	cx.Post(func() { setInputs(inputs) })
})
cx.Cleanup(stop)
```

Only macOS lists inputs so far; elsewhere the default records.

## Now Playing

`cx.SetNowPlaying` shows the current track in macOS's Control Center, Windows's system media controls and Android's media controls, with its title, artwork, position and rate. Register `cx.OnMediaCommand` to handle the controls your app publishes, and call `cx.ClearNowPlaying()` to remove the session. `cx.Env().CanShowNowPlaying()` reports support.

## Speech recognition

`cx.StartSpeech` turns speech into text with the system's recognizer, on macOS, iOS, Android, Windows and some browsers. Declare the microphone and speech permissions.

```go
session, err := cx.StartSpeech(core.SpeechOptions{
	Lang:    "en-US",
	Interim: true,
	OnResult: func(text string, final bool) {
		transcript.Set(text)
	},
})
if err == nil {
	defer session.Stop()
}
```

## Speaking text

`cx.Speak` reads text aloud. Another `Speak` or `cx.StopSpeaking` cuts it off.

```go
cx.Speak("Guten Morgen", core.Voice{Lang: "de-DE", Rate: 0.8}, func(stopped bool, err error) {
	speaking.Set(false)
})
```

- `Rate` and `Pitch` run from 0.5 to 2.
- `cx.Voices("ja", ...)` lists installed voices.
- `cx.Env().CanSpeak()` says whether the platform speaks. Mini programs only speak on WeChat, with a [plugin](building/mini-programs.md#good-to-know).
