package android

import "testing"

func TestPlaybackServiceLifecycleOnJVM(t *testing.T) {
	runJavaAlgorithm(t, "playback", "PlaybackServiceCheck", nil, "PlaybackService")
}
