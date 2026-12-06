package sequence

import (
	"math"
	"sync/atomic"
)

type playlist struct {
	current, next *Track
	overlap       int64
}

// Mixer renders a current track and an optional next track for a stereo
// audio.Output. Its zero value is ready to use. Set may run concurrently with
// Render. The output must be paused when calling ResetClock.
type Mixer struct {
	plan      atomic.Pointer[playlist]
	equalizer atomic.Pointer[Equalizer]
	volume    atomic.Pointer[VolumeRamp]

	applied *playlist
	current *Track
	next    *Track
	frame   int64
	last    int64
	fade    int64
	faded   int64
	effects effects
}

// SetEqualizer replaces the output's equalizer. Nil bypasses it.
func (m *Mixer) SetEqualizer(eq *Equalizer) { m.equalizer.Store(eq) }

// SetVolume targets a level between zero and one, reached over frames of the
// output. Zero frames changes it on the next rendered frame. A later call
// replaces a ramp that is still in progress.
func (m *Mixer) SetVolume(gain float64, frames int64) *VolumeRamp {
	if math.IsNaN(gain) {
		gain = 1
	}
	ramp := &VolumeRamp{gain: min(1, max(0, gain)), frames: max(0, frames)}
	m.volume.Store(ramp)
	return ramp
}

// Set publishes a pair of tracks. Zero overlap joins them sample-contiguously
// when the next track is ready. A positive overlap is measured in frames.
// The caller closes tracks removed from a plan. The same next track can be
// published as current after it takes over without resetting its position.
func (m *Mixer) Set(current, next *Track, overlap int64) {
	if current == next {
		next = nil
	}
	m.plan.Store(&playlist{current: current, next: next, overlap: max(0, overlap)})
}

// ResetClock aligns the render clock with audio.Output.Position after pausing
// and discarding buffered frames. Supply newly prepared tracks before resuming.
func (m *Mixer) ResetClock(played int64) {
	m.frame, m.last = played, played
}

func (m *Mixer) apply(plan *playlist) {
	if plan == m.applied || plan == nil {
		return
	}
	if m.applied == nil || plan.current != m.applied.current {
		m.current = plan.current
	}
	if plan.next != m.next || m.applied == nil || plan.overlap != m.applied.overlap || plan.current != m.applied.current {
		m.fade, m.faded = 0, 0
	}
	m.next = plan.next
	if m.next == m.current {
		m.next = nil
	}
	m.applied = plan
}

// Render fills the output's interleaved stereo buffer without blocking or
// allocating. It returns the number of source frames written. The output
// supplies silence for an underrun. Those frames still count on its clock.
func (m *Mixer) Render(out []float32) int {
	m.apply(m.plan.Load())
	m.effects.configure(m.equalizer.Load(), m.volume.Load())
	n := len(out) / 2
	defer func() { m.frame += int64(n) }()
	for i := range n {
		frame := m.frame + int64(i) + 1
		if !m.ready() {
			m.effects.advance(frame, int64(n-i))
			return i
		}
		m.current.entered.CompareAndSwap(0, frame)
		left, right := m.mix()
		m.effects.advance(frame, 1)
		out[2*i], out[2*i+1] = m.effects.channel(left, 0), m.effects.channel(right, 1)
		m.last = frame
	}
	return n
}

func (m *Mixer) ready() bool {
	if m.current == nil {
		return false
	}
	if m.current.available() {
		return true
	}
	if !m.current.complete.Load() && !m.current.closed.Load() {
		return false
	}
	// The producer may have enqueued its final packet between the first
	// read and our noticing that it completed.
	if m.current.available() {
		return true
	}
	if m.current.entered.Load() != 0 {
		m.current.left.CompareAndSwap(0, m.last)
	}
	if m.next == nil || !m.next.available() {
		return false
	}
	m.current, m.next = m.next, nil
	m.fade, m.faded = 0, 0
	return true
}

func (m *Mixer) mix() (float32, float32) {
	a, b := m.current, m.next
	if b != nil && m.fade == 0 && m.applied.overlap > 0 && a.length > 0 {
		window := min(m.applied.overlap, a.length/2)
		if b.length > 0 {
			window = min(window, b.length/2)
		}
		remaining := a.length - a.consumed
		if remaining > 0 && remaining <= window && b.produced.Load()-b.consumed >= remaining && b.available() {
			m.fade = remaining
		}
	}
	left, right := a.take()
	if m.fade > 0 && b != nil && b.available() {
		m.faded++
		t := float32(m.faded) / (float32(m.fade) + 1)
		x, y := b.take()
		left, right = left*(1-t)+x*t, right*(1-t)+y*t
	}
	return left, right
}

func limitSample(value float32) float32 {
	if math.IsNaN(float64(value)) {
		return 0
	}
	return max(-1, min(1, value))
}
