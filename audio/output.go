package audio

import "github.com/nsgo-dev/nsgo/core"

// Output is a scope-owned stream of PCM samples pulled by an audio device.
type Output = core.AudioOutput

// OutputRoute describes the device selected by the system for a PCM stream.
// ID is an opaque platform identifier suitable for device-specific preferences
// on that system. Name is a display name when available.
type OutputRoute = core.AudioOutputRoute

// OutputConfig describes the sample rate, channels and callback for a PCM stream.
type OutputConfig = core.AudioOutputConfig

// ErrUnsupported reports a target without pull PCM output.
var ErrUnsupported = core.ErrAudioOutputUnsupported

// NewOutput opens a paused stream on macOS, iOS, Android, Windows, Linux and the web. Start begins pulling samples. Other targets return ErrUnsupported.
func NewOutput(cx *core.Scope, opts OutputConfig) (*Output, error) {
	return cx.NewAudioOutput(opts)
}
