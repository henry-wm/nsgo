package sequence

import (
	"context"
	"errors"
	"io"
	"math"
	"math/bits"
)

// Resample changes a stereo PCM source to a different sample rate using linear
// interpolation. Source length and starting offsets are in output frames in
// the returned source. Set BufferFrames after resampling to choose lookahead.
func Resample(source Source, inputRate, outputRate int) (Source, error) {
	if source.Open == nil || source.Frames < 0 || !pcmRate(inputRate) || !pcmRate(outputRate) {
		return Source{}, errors.New("audio sequence: invalid PCM source or sample rate")
	}
	if inputRate == outputRate {
		return source, nil
	}
	length, remainder, ok := scaleFrames(source.Frames, outputRate, inputRate)
	if !ok || (length == math.MaxInt64 && remainder != 0) {
		return Source{}, errors.New("audio sequence: resampled track is too long")
	}
	if remainder != 0 {
		length++
	}
	result := source
	result.Frames = length
	result.Open = func(ctx context.Context, start int64) (Reader, error) {
		frame, phase, ok := scaleFrames(start, inputRate, outputRate)
		if !ok || (length > 0 && start >= length) {
			return nil, errors.New("audio sequence: resampling start is outside the track")
		}
		input, err := source.Open(ctx, frame)
		if err != nil {
			return nil, err
		}
		if input == nil {
			return nil, errors.New("audio sequence: resampling source returned no reader")
		}
		reader := &resampler{
			input: input, from: int64(inputRate), to: int64(outputRate),
			left: length - start, bounded: length > 0,
		}
		reader.advance()
		reader.advance()
		reader.phase = phase
		return reader, nil
	}
	return result, nil
}

func pcmRate(rate int) bool { return rate >= 4000 && rate <= 768000 }

func scaleFrames(frames int64, multiply, divide int) (int64, int64, bool) {
	if frames < 0 {
		return 0, 0, false
	}
	high, low := bits.Mul64(uint64(frames), uint64(multiply))
	if high >= uint64(divide) {
		return 0, 0, false
	}
	q, r := bits.Div64(high, low, uint64(divide))
	return int64(q), int64(r), q <= math.MaxInt64
}

type resampler struct {
	input                 Reader
	raw                   [2 * blockFrames]float32
	at, end               int
	current, next         [2]float32
	haveCurrent, haveNext bool
	pending               error
	from, to, phase, left int64
	bounded               bool
}

func (r *resampler) advance() {
	r.current, r.haveCurrent = r.next, r.haveNext
	if r.at == r.end && r.pending == nil {
		n, err := r.input.ReadFrames(r.raw[:])
		if n < 0 || n > len(r.raw)/2 {
			n, err = 0, errors.New("audio sequence: invalid PCM frame count")
		}
		if n == 0 && err == nil {
			err = io.ErrNoProgress
		}
		r.at, r.end, r.pending = 0, n*2, err
	}
	r.haveNext = r.at < r.end
	if r.haveNext {
		r.next = [2]float32{r.raw[r.at], r.raw[r.at+1]}
		r.at += 2
	} else {
		r.next = r.current
	}
}

func (r *resampler) ReadFrames(out []float32) (int, error) {
	for i := range len(out) / 2 {
		if r.bounded && r.left == 0 {
			return i, io.EOF
		}
		for r.phase >= r.to && r.haveCurrent {
			r.phase -= r.to
			r.advance()
		}
		if !r.haveCurrent {
			if r.bounded && errors.Is(r.pending, io.EOF) {
				return i, io.ErrUnexpectedEOF
			}
			return i, r.pending
		}
		fraction := float32(r.phase) / float32(r.to)
		for channel := range 2 {
			before := r.current[channel]
			out[2*i+channel] = before + (r.next[channel]-before)*fraction
		}
		r.phase += r.from
		if r.bounded {
			r.left--
		}
	}
	return len(out) / 2, nil
}

func (r *resampler) Close() error { return r.input.Close() }
