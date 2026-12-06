package sequence

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// WAV reads the header of a WAV source and returns a PCM Source for Prepare.
// It supports stereo and mono integer PCM and 32-bit floating-point WAV,
// with linear resampling to sampleRate. Open must return a fresh reader for
// each call. Call WAV away from the UI thread when opening the file can block.
func WAV(ctx context.Context, open func(context.Context) (io.ReadSeekCloser, error), sampleRate int) (Source, error) {
	if open == nil || !pcmRate(sampleRate) {
		return Source{}, errors.New("audio sequence: invalid WAV opener or output rate")
	}
	if err := ctx.Err(); err != nil {
		return Source{}, err
	}
	r, err := open(ctx)
	if err != nil {
		return Source{}, err
	}
	if r == nil {
		return Source{}, errors.New("audio sequence: WAV source returned no reader")
	}
	file, err := waveHeader(r)
	_ = r.Close()
	if err != nil {
		return Source{}, err
	}
	source := Source{
		Frames: file.frames,
		Open: func(ctx context.Context, start int64) (Reader, error) {
			r, err := open(ctx)
			if err != nil {
				return nil, err
			}
			if r == nil {
				return nil, errors.New("audio sequence: WAV source returned no reader")
			}
			wave, err := newWaveReader(r, file, start)
			if err != nil {
				_ = r.Close()
				return nil, err
			}
			return wave, nil
		},
	}
	return Resample(source, file.rate, sampleRate)
}

type waveFile struct {
	data, frames int64
	rate         int
	channels     int
	bytes        int
	float        bool
}

func waveHeader(r io.ReadSeeker) (waveFile, error) {
	var header [16]byte
	if _, err := io.ReadFull(r, header[:12]); err != nil {
		return waveFile{}, err
	}
	if string(header[:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return waveFile{}, errors.New("audio sequence: invalid RIFF/WAVE header")
	}
	remaining := int64(binary.LittleEndian.Uint32(header[4:])) - 4 // WAVE already read
	var file waveFile
	for offset := int64(12); remaining >= 8; {
		if _, err := io.ReadFull(r, header[:8]); err != nil {
			return waveFile{}, err
		}
		id := string(header[:4])
		length := int64(binary.LittleEndian.Uint32(header[4:]))
		padded := length + length%2
		offset += 8
		remaining -= 8
		if padded > remaining {
			return waveFile{}, errors.New("audio sequence: WAV chunk exceeds its RIFF container")
		}
		switch id {
		case "fmt ":
			if length < 16 {
				return waveFile{}, errors.New("audio sequence: short WAV format chunk")
			}
			if _, err := io.ReadFull(r, header[:]); err != nil {
				return waveFile{}, err
			}
			var err error
			file, err = waveFormat(header)
			if err != nil {
				return waveFile{}, err
			}
		case "data":
			alignment := int64(file.bytes * file.channels)
			if alignment == 0 || length == 0 || length%alignment != 0 {
				return waveFile{}, errors.New("audio sequence: invalid WAV data chunk")
			}
			file.data, file.frames = offset, length/alignment
			return file, nil
		}
		offset += padded
		remaining -= padded
		if _, err := r.Seek(offset, io.SeekStart); err != nil {
			return waveFile{}, err
		}
	}
	return waveFile{}, errors.New("audio sequence: WAV data chunk missing")
}

func waveFormat(data [16]byte) (waveFile, error) {
	format := binary.LittleEndian.Uint16(data[:])
	channels := int(binary.LittleEndian.Uint16(data[2:]))
	rate := int(binary.LittleEndian.Uint32(data[4:]))
	alignment := int(binary.LittleEndian.Uint16(data[12:]))
	bits := int(binary.LittleEndian.Uint16(data[14:]))
	pcm := format == 1 && (bits == 8 || bits == 16 || bits == 24 || bits == 32)
	float := format == 3 && bits == 32
	if (!pcm && !float) || channels < 1 || channels > 2 || !pcmRate(rate) || alignment != channels*bits/8 {
		return waveFile{}, fmt.Errorf("audio sequence: unsupported WAV format %d, %d-bit, %d channels at %d Hz", format, bits, channels, rate)
	}
	return waveFile{rate: rate, channels: channels, bytes: bits / 8, float: float}, nil
}

type waveReader struct {
	file   waveFile
	closer io.Closer
	input  *bufio.Reader
	left   int64
}

func newWaveReader(r io.ReadSeekCloser, file waveFile, start int64) (*waveReader, error) {
	if start < 0 || start >= file.frames {
		return nil, errors.New("audio sequence: WAV start is outside the track")
	}
	if _, err := r.Seek(file.data+start*int64(file.bytes*file.channels), io.SeekStart); err != nil {
		return nil, err
	}
	return &waveReader{file: file, closer: r, input: bufio.NewReader(r), left: file.frames - start}, nil
}

func (w *waveReader) readFrame(out []float32) error {
	var raw [8]byte
	if _, err := io.ReadFull(w.input, raw[:w.file.bytes*w.file.channels]); err != nil {
		if errors.Is(err, io.EOF) {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	for n := range w.file.channels {
		p := raw[n*w.file.bytes:]
		switch w.file.bytes {
		case 1:
			out[n] = float32(int(p[0])-128) / 128
		case 2:
			out[n] = float32(int16(binary.LittleEndian.Uint16(p))) / 32768
		case 3:
			value := int32(p[0])<<8 | int32(p[1])<<16 | int32(p[2])<<24
			out[n] = float32(value) / (1 << 31)
		case 4:
			bits := binary.LittleEndian.Uint32(p)
			if w.file.float {
				out[n] = math.Float32frombits(bits)
			} else {
				out[n] = float32(int32(bits)) / (1 << 31)
			}
		}
	}
	if w.file.channels == 1 {
		out[1] = out[0]
	}
	return nil
}

func (w *waveReader) ReadFrames(out []float32) (int, error) {
	frames := min(w.left, int64(len(out)/2))
	for i := range frames {
		if err := w.readFrame(out[2*i:]); err != nil {
			return int(i), err
		}
		w.left--
	}
	if w.left == 0 {
		return int(frames), io.EOF
	}
	return int(frames), nil
}

func (w *waveReader) Close() error { return w.closer.Close() }
