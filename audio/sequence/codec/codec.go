// Package codec opens compressed sources for audio/sequence.
package codec

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/nsgo-dev/nsgo/audio/sequence"
)

// Format names the encoded content provided by Open.
type Format uint8

const (
	MP3 Format = iota + 1
	FLAC
	Vorbis // Ogg Vorbis
	AAC    // AAC-LC in ADTS
	M4A    // AAC-LC in MPEG-4
)

// Open probes a seekable mono or stereo track and returns a source of
// interleaved PCM at outputRate. Each call to open must return a fresh handle
// at the start of the same track. The handle must honor its opening context
// if an operation can block. Call Open away from the UI thread: probing can
// read across the file when the format does not provide duration metadata.
func Open(ctx context.Context, format Format, open func(context.Context) (io.ReadSeekCloser, error), outputRate int) (sequence.Source, error) {
	if open == nil {
		return sequence.Source{}, errors.New("audio codec: missing source opener")
	}
	var decode func(io.ReadSeeker, int64, bool) (decoded, error)
	switch format {
	case MP3:
		decode = openMP3
	case FLAC:
		decode = openFLAC
	case Vorbis:
		decode = openVorbis
	case AAC:
		decode = openAAC
	case M4A:
		decode = openM4A
	default:
		return sequence.Source{}, errors.New("audio codec: unknown format")
	}
	start := func(ctx context.Context) (*input, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raw, err := open(ctx)
		if err != nil {
			return nil, err
		}
		if raw == nil {
			return nil, errors.New("audio codec: source returned no reader")
		}
		return &input{ctx: ctx, ReadSeekCloser: raw}, nil
	}
	f, err := start(ctx)
	if err != nil {
		return sequence.Source{}, err
	}
	probe, err := decode(f, 0, true)
	_ = f.Close()
	if err != nil {
		return sequence.Source{}, err
	}
	source := sequence.Source{
		Frames: probe.frames,
		Open: func(ctx context.Context, frame int64) (sequence.Reader, error) {
			if frame < 0 || (probe.frames > 0 && frame >= probe.frames) {
				return nil, errors.New("audio codec: starting frame is outside the track")
			}
			f, err := start(ctx)
			if err != nil {
				return nil, err
			}
			stream, err := decode(f, frame, false)
			if err == nil && (stream.rate != probe.rate || (stream.frames != 0 && probe.frames != 0 && stream.frames != probe.frames)) {
				err = errors.New("audio codec: track changed since opening")
			}
			if err != nil {
				_ = f.Close()
				return nil, err
			}
			return &reader{input: f, read: stream.read}, nil
		},
	}
	return sequence.Resample(source, probe.rate, outputRate)
}

type decoded struct {
	read   func([]float32) (int, error)
	frames int64
	rate   int
}

type input struct {
	ctx context.Context
	io.ReadSeekCloser
}

func (f *input) Read(p []byte) (int, error) {
	if err := f.ctx.Err(); err != nil {
		return 0, err
	}
	return f.ReadSeekCloser.Read(p)
}

func (f *input) Seek(offset int64, whence int) (int64, error) {
	if err := f.ctx.Err(); err != nil {
		return 0, err
	}
	return f.ReadSeekCloser.Seek(offset, whence)
}

type reader struct {
	input *input
	read  func([]float32) (int, error)
}

func (r *reader) Close() error { return r.input.Close() }

func (r *reader) ReadFrames(out []float32) (int, error) {
	if err := r.input.ctx.Err(); err != nil {
		return 0, err
	}
	out = out[:len(out)-len(out)%2]
	if len(out) == 0 {
		return 0, nil
	}
	return r.read(out)
}

func checkChannels(channels int) error {
	if channels != 1 && channels != 2 {
		return fmt.Errorf("audio codec: unsupported channel count %d", channels)
	}
	return nil
}
