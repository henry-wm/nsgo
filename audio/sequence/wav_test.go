package sequence

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestWAVResamplesMonoAndSeeksInOutputFrames(t *testing.T) {
	file := wavFixture([]int16{0, 16384})
	source, err := WAV(t.Context(), openWAVFixture(file), 16000)
	if err != nil {
		t.Fatal(err)
	}
	if source.Frames != 4 {
		t.Fatalf("resampled duration is %d frames, want 4", source.Frames)
	}
	track, err := Prepare(t.Context(), source, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(track.Close)
	waitPrepared(t, track)
	var mixer Mixer
	mixer.Set(track, nil, 0)
	assertRender(t, &mixer, 3, .25, .5, .5, 0)
}

func TestWAVSkipsOddSizedRIFFChunks(t *testing.T) {
	file := wavFixture([]int16{8192, -8192})
	withMetadata := append(append(append([]byte{}, file[:12]...), []byte{'J', 'U', 'N', 'K', 1, 0, 0, 0, 99, 0}...), file[12:]...)
	binary.LittleEndian.PutUint32(withMetadata[4:], uint32(len(withMetadata)-8))
	source, err := WAV(t.Context(), openWAVFixture(withMetadata), 8000)
	if err != nil {
		t.Fatal(err)
	}
	track, err := Prepare(t.Context(), source, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(track.Close)
	waitPrepared(t, track)
	var mixer Mixer
	mixer.Set(track, nil, 0)
	assertRender(t, &mixer, 2, .25, -.25, 0)
}

func TestWAVRejectsADeclaredChunkOutsideRIFF(t *testing.T) {
	file := wavFixture([]int16{8192, -8192})
	binary.LittleEndian.PutUint32(file[40:], 60)
	if _, err := WAV(t.Context(), openWAVFixture(file), 8000); err == nil {
		t.Error("accepted data chunk larger than its container")
	}
}

func TestWAVReportsTruncatedSamples(t *testing.T) {
	file := wavFixture([]int16{0, 8192, 16384})
	source, err := WAV(t.Context(), openWAVFixture(file[:len(file)-2]), 8000)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := source.Open(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := reader.ReadFrames(make([]float32, 12)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("truncated data error = %v, want unexpected EOF", err)
	}
}

func wavFixture(samples []int16) []byte {
	file := make([]byte, 44+2*len(samples))
	copy(file, "RIFF")
	binary.LittleEndian.PutUint32(file[4:], uint32(len(file)-8))
	copy(file[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(file[16:], 16)
	binary.LittleEndian.PutUint16(file[20:], 1)
	binary.LittleEndian.PutUint16(file[22:], 1)
	binary.LittleEndian.PutUint32(file[24:], 8000)
	binary.LittleEndian.PutUint32(file[28:], 16000)
	binary.LittleEndian.PutUint16(file[32:], 2)
	binary.LittleEndian.PutUint16(file[34:], 16)
	copy(file[36:], "data")
	binary.LittleEndian.PutUint32(file[40:], uint32(len(file)-44))
	for index, sample := range samples {
		binary.LittleEndian.PutUint16(file[44+index*2:], uint16(sample))
	}
	return file
}

type waveFixtureReader struct{ *bytes.Reader }

func (waveFixtureReader) Close() error { return nil }

func openWAVFixture(file []byte) func(context.Context) (io.ReadSeekCloser, error) {
	return func(context.Context) (io.ReadSeekCloser, error) {
		return waveFixtureReader{bytes.NewReader(file)}, nil
	}
}

func TestResampleUnknownLengthKeepsFinalSample(t *testing.T) {
	file := wavFixture([]int16{0, 16384, 8192})
	source, err := WAV(t.Context(), openWAVFixture(file), 8000)
	if err != nil {
		t.Fatal(err)
	}
	source.Frames = 0
	source, err = Resample(source, 8000, 12000)
	if err != nil {
		t.Fatal(err)
	}
	if source.Frames != 0 {
		t.Fatalf("unknown duration became %d", source.Frames)
	}
	reader, err := source.Open(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var buf [16]float32
	n, err := reader.ReadFrames(buf[:])
	if n != 4 || !errors.Is(err, io.EOF) {
		t.Fatalf("read returned %d frames, %v", n, err)
	}
	for i, value := range []float32{1.0 / 3, 5.0 / 12, .25, .25} {
		if buf[2*i] != value || buf[2*i+1] != value {
			t.Errorf("frame %d = %v, want %f", i, buf[2*i:2*i+2], value)
		}
	}
}
