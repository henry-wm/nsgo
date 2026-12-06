package codec

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"testing"
)

func TestCompressedSources(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		format     Format
		frames     int64
		tolerance  float64
	}{
		{"FLAC", "tone.flac", FLAC, 24000, 0},
		{"Vorbis", "tone.ogg", Vorbis, 24000, .004},
		{"MP3", "tone.mp3", MP3, 24000, 0},
		{"M4A", "tone.m4a", M4A, 24000, .003},
		{"ADTS", "tone.aac", AAC, 25635, .003},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			opens, closes := 0, 0
			open := func(context.Context) (io.ReadSeekCloser, error) {
				opens++
				return encodedReader{bytes.NewReader(data), func() { closes++ }}, nil
			}
			source, err := Open(t.Context(), tc.format, open, 48000)
			if err != nil {
				t.Fatal(err)
			}
			if source.Frames != tc.frames {
				t.Fatalf("frame count = %d, want %d", source.Frames, tc.frames)
			}
			full, err := source.Open(t.Context(), 0)
			if err != nil {
				t.Fatal(err)
			}
			samples := make([]float32, 2*(source.Frames+1))
			n, err := full.ReadFrames(samples)
			if n != int(source.Frames) || !errors.Is(err, io.EOF) {
				t.Fatalf("whole track returned %d, %v", n, err)
			}
			if err := full.Close(); err != nil {
				t.Fatal(err)
			}
			var peak float64
			for i := range n {
				if samples[2*i] != samples[2*i+1] {
					t.Fatalf("mono sample differs by channel at frame %d", i)
				}
				peak = max(peak, math.Abs(float64(samples[2*i])))
			}
			if peak < .15 || peak > .4 {
				t.Fatalf("unexpected decoded tone peak %f", peak)
			}
			// A delayed decoder would return the encoder's silence here.
			if tc.format != AAC && (samples[2*27] < .15 || samples[2*23973] > -.15) {
				t.Fatal("tone is missing near a track boundary")
			}

			const start = 15001
			positioned, err := source.Open(t.Context(), start)
			if err != nil {
				t.Fatal(err)
			}
			var part [256]float32
			n, err = positioned.ReadFrames(part[:])
			if n != len(part)/2 || err != nil {
				t.Fatalf("seek read returned %d, %v", n, err)
			}
			if err := positioned.Close(); err != nil {
				t.Fatal(err)
			}
			for i, got := range part {
				want := samples[2*start+i]
				if math.Abs(float64(got-want)) > tc.tolerance {
					t.Fatalf("seek sample %d = %f, want %f", i, got, want)
				}
			}
			if opens != 3 || closes != opens {
				t.Fatalf("opened %d handles, closed %d", opens, closes)
			}
		})
	}
}

func TestCompressedSourceCancellationAndBadHeader(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	open := func(context.Context) (io.ReadSeekCloser, error) {
		t.Fatal("opened a canceled source")
		return nil, nil
	}
	if _, err := Open(ctx, FLAC, open, 48000); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled probe = %v", err)
	}
	closed := false
	open = func(context.Context) (io.ReadSeekCloser, error) {
		return encodedReader{bytes.NewReader([]byte("wrong header")), func() { closed = true }}, nil
	}
	if _, err := Open(t.Context(), FLAC, open, 48000); err == nil || !closed {
		t.Fatalf("bad probe returned %v and closed=%v", err, closed)
	}
}

type encodedReader struct {
	*bytes.Reader
	onClose func()
}

func (r encodedReader) Close() error { r.onClose(); return nil }
