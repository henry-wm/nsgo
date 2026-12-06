package sequence

import (
	"math"
	"testing"
)

func TestVolumeRampFinishesOnTheOutputClock(t *testing.T) {
	track := readyTrack(t, 1, 1, 1, 1, 1, 1)
	var mixer Mixer
	mixer.ResetClock(10)
	mixer.Set(track, nil, 0)
	ramp := mixer.SetVolume(0, 4)
	assertRender(t, &mixer, 3, .75, .5, .25)
	if ramp.DoneFrame() != 0 {
		t.Fatal("volume reached its target too early")
	}
	assertRender(t, &mixer, 1, 0)
	if ramp.DoneFrame() != 14 {
		t.Errorf("ramp completed at frame %d, want 14", ramp.DoneFrame())
	}
	resume := mixer.SetVolume(1, 2)
	assertRender(t, &mixer, 2, .5, 1)
	if resume.DoneFrame() != 16 {
		t.Errorf("resume completed at frame %d, want 16", resume.DoneFrame())
	}
}

func TestVolumeRampCanFinishThroughAnUnderrun(t *testing.T) {
	var mixer Mixer
	mixer.ResetClock(40)
	ramp := mixer.SetVolume(0, 2)
	assertRender(t, &mixer, 0, 0, 0, 0, 0)
	if ramp.DoneFrame() != 42 {
		t.Errorf("ramp during an underrun completed at frame %d, want 42", ramp.DoneFrame())
	}
	mixer.Set(readyTrack(t, .5, .5), nil, 0)
	assertRender(t, &mixer, 2, 0, 0)
}

func TestVolumeRampRetargetsFromItsCurrentLevel(t *testing.T) {
	track := readyTrack(t, 1, 1, 1, 1)
	var mixer Mixer
	mixer.Set(track, nil, 0)
	obsolete := mixer.SetVolume(0, 4)
	assertRender(t, &mixer, 1, .75)
	current := mixer.SetVolume(1, 2)
	assertRender(t, &mixer, 3, .875, 1, 1)
	if obsolete.DoneFrame() != 0 || current.DoneFrame() != 3 {
		t.Fatal("obsolete volume ramp completed or the replacement used the wrong frame")
	}
}

func TestEqualizerBoostsOneBandAndCanBeRemoved(t *testing.T) {
	const rate, frequency = 48000, 1000
	gains := [10]float64{5: 6}
	eq, err := NewEqualizer(rate, gains)
	if err != nil {
		t.Fatal(err)
	}
	samples := make([]float32, 4096)
	for i := range samples {
		samples[i] = float32(.1 * math.Sin(2*math.Pi*frequency*float64(i)/rate))
	}
	track := readyTrack(t, samples...)
	var mixer Mixer
	mixer.Set(track, nil, 0)
	mixer.SetEqualizer(eq)
	out := make([]float32, 4096)
	if n := mixer.Render(out); n != 2048 {
		t.Fatalf("rendered %d frames, want 2048", n)
	}
	var before, after float64
	for i := 1024; i < 2048; i++ {
		original, actual := float64(samples[i]), float64(out[i*2])
		before += original * original
		after += actual * actual
		if out[i*2] != out[i*2+1] {
			t.Fatalf("the filter changed identical left and right samples differently at frame %d", i)
		}
	}
	if gain := 10 * math.Log10(after/before); math.Abs(gain-6) > .05 {
		t.Errorf("measured band gain %.3f dB, want 6 dB", gain)
	}
	mixer.SetEqualizer(nil)
	assertRender(t, &mixer, 3, samples[2048:2051]...)
}

func TestReplayGainHonorsPeakAndPreamp(t *testing.T) {
	if got := ReplayGain(0, .5, 12); got != 2 {
		t.Errorf("gain limited by peak = %v, want 2", got)
	}
	want := math.Pow(10, -6.0/20)
	if got := ReplayGain(-10, 0, 4); math.Abs(float64(got)-want) > 1e-6 {
		t.Errorf("gain with preamp = %v, want %v", got, want)
	}
	if got := ReplayGain(math.NaN(), 1, 6); got != 1 {
		t.Errorf("gain for invalid tag = %v, want 1", got)
	}
}
