// Package sequence prepares and transitions between long PCM sources on one
// audio.Output. Sample data is read off the audio thread, with bounded lookahead.
package sequence

import (
	"context"
	"errors"
	"io"
	"math"
	"sync/atomic"
)

const blockFrames = 1024

// Reader yields interleaved stereo PCM in the output's sample rate. ReadFrames
// returns a frame count, which is half as many as the values written. It may
// return data and io.EOF together. Reads should end when Open's context is canceled.
type Reader interface {
	ReadFrames([]float32) (int, error)
	Close() error
}

// Source opens a PCM source at a given frame. Frames is its total length, or
// zero when unknown (which silently turns a crossfade out of this track into a
// gapless join). Gain adjusts its level before mixing, with zero meaning unity.
// BufferFrames is the lookahead, in frames, and defaults to 32768.
type Source struct {
	Open         func(context.Context, int64) (Reader, error)
	Frames       int64
	Gain         float32
	BufferFrames int
}

// Track is one prepared pass through a source, from an optional starting frame.
// A Track is consumed by one Mixer. Prepare another pass to replay or seek.
type Track struct {
	cancel   context.CancelFunc
	queue    chan []float32
	complete atomic.Bool
	closed   atomic.Bool
	failure  atomic.Pointer[error]
	entered  atomic.Int64
	left     atomic.Int64

	// Only the render goroutine reads or writes these fields after Prepare.
	start, length, consumed int64
	gain                    float32
	data                    []float32
}

// Prepare starts opening and reading source away from the render thread.
func Prepare(ctx context.Context, source Source, startFrame int64) (*Track, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if source.Open == nil || source.Frames < 0 || startFrame < 0 || (source.Frames > 0 && startFrame >= source.Frames) {
		return nil, errors.New("audio sequence: invalid PCM source or starting frame")
	}
	if source.BufferFrames < 0 || source.BufferFrames > 1<<20 {
		return nil, errors.New("audio sequence: invalid lookahead")
	}
	if source.Gain < 0 || math.IsNaN(float64(source.Gain)) || math.IsInf(float64(source.Gain), 0) {
		return nil, errors.New("audio sequence: invalid track gain")
	}
	if source.BufferFrames == 0 {
		source.BufferFrames = 32 * blockFrames
	}
	if source.Gain == 0 {
		source.Gain = 1
	}
	ctx, cancel := context.WithCancel(ctx)
	t := &Track{
		cancel: cancel,
		queue:  make(chan []float32, (source.BufferFrames+blockFrames-1)/blockFrames),
		start:  startFrame,
		length: max(0, source.Frames-startFrame),
		gain:   source.Gain,
	}
	go t.read(ctx, source)
	return t, nil
}

// Close cancels decoding. Subsequent renders take no samples from this track.
func (t *Track) Close() {
	t.closed.Store(true)
	t.cancel()
}

// Err returns a decoder failure, if any. Frames already read can still play.
func (t *Track) Err() error {
	if err := t.failure.Load(); err != nil {
		return *err
	}
	return nil
}

// EnteredFrame returns the frame of the shared output at which the track takes
// over as the current item, or zero until that frame has been rendered. Compare
// it with audio.Output.Position before showing the transition to the listener.
// In a crossfade, this falls at the end of the fade rather than its start, so
// displayed metadata lags when the next track first becomes audible by the fade
// length.
func (t *Track) EnteredFrame() int64 { return t.entered.Load() }

// EndFrame returns the last output frame belonging to this track as the
// current item, or zero while its tail has not reached the renderer. It stays
// zero for a track that Mixer.Set replaced before it ended.
func (t *Track) EndFrame() int64 { return t.left.Load() }

func (t *Track) read(ctx context.Context, source Source) {
	defer t.complete.Store(true)
	if ctx.Err() != nil {
		return
	}
	reader, err := source.Open(ctx, t.start)
	if err != nil {
		if ctx.Err() == nil {
			t.failure.Store(&err)
		}
		return
	}
	if reader == nil {
		err := errors.New("audio sequence: source returned no reader")
		t.failure.Store(&err)
		return
	}
	defer reader.Close()
	var produced int64
	for ctx.Err() == nil {
		frames := int64(blockFrames)
		if t.length > 0 {
			frames = min(frames, t.length-produced)
			if frames == 0 {
				return
			}
		}
		block := make([]float32, frames*2)
		n, err := reader.ReadFrames(block)
		if n < 0 || int64(n) > frames || (n == 0 && err == nil) {
			err := errors.New("audio sequence: decoder returned an invalid frame count")
			t.failure.Store(&err)
			return
		}
		if n > 0 {
			select {
			case t.queue <- block[:n*2]:
				produced += int64(n)
			case <-ctx.Done():
				return
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				if t.length > 0 && produced < t.length && ctx.Err() == nil {
					short := io.ErrUnexpectedEOF
					t.failure.Store(&short)
				}
			} else if ctx.Err() == nil {
				t.failure.Store(&err)
			}
			return
		}
	}
}

func (t *Track) available() bool {
	if t.closed.Load() {
		return false
	}
	if len(t.data) == 0 {
		select {
		case t.data = <-t.queue:
		default:
			return false
		}
	}
	return true
}

func (t *Track) take() (float32, float32) {
	left, right := t.data[0]*t.gain, t.data[1]*t.gain
	t.data = t.data[2:]
	t.consumed++
	return left, right
}
