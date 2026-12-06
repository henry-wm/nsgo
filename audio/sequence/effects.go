package sequence

import (
	"errors"
	"math"
	"sync/atomic"
)

// Equalizer is immutable. A Mixer applies it after mixing the tracks and
// before setting the output volume.
type Equalizer struct {
	filters [10]biquad
	count   int
}

// NewEqualizer configures ten bands centered at 31.25, 62.5, 125, 250,
// 500, 1000, 2000, 4000, 8000, and 16000 Hz. Gains are between -24 and +24 dB.
// Bands at or above half the output rate are skipped.
func NewEqualizer(sampleRate int, gains [10]float64) (*Equalizer, error) {
	if !pcmRate(sampleRate) {
		return nil, errors.New("audio sequence: invalid equalizer sample rate")
	}
	eq := &Equalizer{}
	for index, gain := range gains {
		if math.IsNaN(gain) || gain < -24 || gain > 24 {
			return nil, errors.New("audio sequence: equalizer gain is outside -24 to +24 dB")
		}
		frequency := math.Ldexp(31.25, index)
		if gain == 0 || frequency*2 >= float64(sampleRate) {
			continue
		}
		eq.filters[eq.count] = peaking(frequency/float64(sampleRate), gain)
		eq.count++
	}
	return eq, nil
}

type biquad struct{ b0, b1, b2, a1, a2 float64 }
type filterState struct{ z1, z2 float64 }

// Peaking filters use the normalized coefficients from the W3C Audio EQ Cookbook.
func peaking(fraction, gainDB float64) biquad {
	sine, cosine := math.Sincos(2 * math.Pi * fraction)
	const q = math.Sqrt2
	alpha := sine / (2 * q)
	amplitude := math.Pow(10, gainDB/40)
	a0 := 1 + alpha/amplitude
	return biquad{
		b0: (1 + alpha*amplitude) / a0,
		b1: -2 * cosine / a0,
		b2: (1 - alpha*amplitude) / a0,
		a1: -2 * cosine / a0,
		a2: (1 - alpha/amplitude) / a0,
	}
}

func (b biquad) apply(input float64, s *filterState) float64 {
	output := input*b.b0 + s.z1
	s.z1 = input*b.b1 - output*b.a1 + s.z2
	s.z2 = input*b.b2 - output*b.a2
	return output
}

// ReplayGain converts a selected track or album gain to a linear Source.Gain.
// peak is the measured linear peak, where 1 means full scale. A missing peak
// is treated as 1. The result limits gain so that the tagged peak stays in range.
func ReplayGain(gainDB, peak, preampDB float64) float32 {
	if math.IsNaN(gainDB) || math.IsInf(gainDB, 0) {
		return 1
	}
	if peak <= 0 || math.IsNaN(peak) || math.IsInf(peak, 0) {
		peak = 1
	}
	if math.IsNaN(preampDB) || math.IsInf(preampDB, 0) {
		preampDB = 0
	}
	level := min(math.Pow(10, (gainDB+preampDB)/20), 1/peak)
	// Zero means unity in Source.Gain. Keep extremely small gains positive.
	return float32(min(math.MaxFloat32, max(math.SmallestNonzeroFloat32, level)))
}

// VolumeRamp reports where a requested volume reached its target. Call
// DoneFrame alongside audio.Output.Position to wait for the audible change.
type VolumeRamp struct {
	gain   float64
	frames int64
	done   atomic.Int64
}

// DoneFrame returns zero until the audio callback completes the requested ramp.
func (r *VolumeRamp) DoneFrame() int64 { return r.done.Load() }

type effects struct {
	equalizer   *Equalizer
	history     [2][10]filterState
	applied     *VolumeRamp
	volume      float64
	from        float64
	remaining   int64
	initialized bool
	finished    bool
}

func (e *effects) configure(eq *Equalizer, volume *VolumeRamp) {
	if !e.initialized {
		e.volume, e.initialized = 1, true
	}
	if eq != e.equalizer {
		e.equalizer, e.history = eq, [2][10]filterState{}
	}
	if volume != e.applied && volume != nil {
		e.applied, e.from, e.remaining, e.finished = volume, e.volume, volume.frames, false
	}
}

func (e *effects) advance(first, frames int64) {
	if e.applied == nil || e.finished || frames <= 0 {
		return
	}
	if e.remaining > frames {
		e.remaining -= frames
		progress := 1 - float64(e.remaining)/float64(e.applied.frames)
		e.volume = e.from + (e.applied.gain-e.from)*progress
		return
	}
	e.volume = e.applied.gain
	e.applied.done.Store(first + max(1, e.remaining) - 1)
	e.remaining, e.finished = 0, true
}

func (e *effects) channel(input float32, channel int) float32 {
	value := float64(input)
	if math.IsNaN(value) || math.IsInf(value, 0) {
		value = float64(limitSample(input))
	}
	if eq := e.equalizer; eq != nil {
		for index, filter := range eq.filters[:eq.count] {
			value = filter.apply(value, &e.history[channel][index])
		}
	}
	return limitSample(float32(value * e.volume))
}
