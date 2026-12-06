package sequence

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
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

func TestWAVSupportsExtensiblePCMAndFloat(t *testing.T) {
	pcm24 := make([]byte, 6) // 2 mono 24-bit samples: +0.5 (0x400000), -0.5 (0xC00000)
	pcm24[0], pcm24[1], pcm24[2] = 0x00, 0x00, 0x40
	pcm24[3], pcm24[4], pcm24[5] = 0x00, 0x00, 0xc0
	file24 := wavExtensibleFixture(1, 8000, 24, 24, waveSubformatPCM, pcm24)
	source, err := WAV(t.Context(), openWAVFixture(file24), 8000)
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
	assertRender(t, &mixer, 2, .5, -.5, 0)

	floatBytes := make([]byte, 8)
	binary.LittleEndian.PutUint32(floatBytes[0:], math.Float32bits(.25))
	binary.LittleEndian.PutUint32(floatBytes[4:], math.Float32bits(-.75))
	fileFloat := wavExtensibleFixture(1, 8000, 32, 32, waveSubformatFloat, floatBytes)
	source, err = WAV(t.Context(), openWAVFixture(fileFloat), 8000)
	if err != nil {
		t.Fatal(err)
	}
	track, err = Prepare(t.Context(), source, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(track.Close)
	waitPrepared(t, track)
	mixer = Mixer{}
	mixer.Set(track, nil, 0)
	assertRender(t, &mixer, 2, .25, -.75, 0)

	unknown := waveSubformatPCM
	unknown[0] = 0x99
	if _, err := WAV(t.Context(), openWAVFixture(wavExtensibleFixture(1, 8000, 24, 24, unknown, pcm24)), 8000); err == nil {
		t.Error("accepted WAVE_FORMAT_EXTENSIBLE with unsupported subformat")
	}
}

func wavExtensibleFixture(channels, rate, bits, validBits int, subformat [16]byte, data []byte) []byte {
	alignment := channels * bits / 8
	file := make([]byte, 12+8+40+8+len(data))
	copy(file, "RIFF")
	binary.LittleEndian.PutUint32(file[4:], uint32(len(file)-8))
	copy(file[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(file[16:], 40)
	binary.LittleEndian.PutUint16(file[20:], waveFormatExtensible)
	binary.LittleEndian.PutUint16(file[22:], uint16(channels))
	binary.LittleEndian.PutUint32(file[24:], uint32(rate))
	binary.LittleEndian.PutUint32(file[28:], uint32(rate*alignment))
	binary.LittleEndian.PutUint16(file[32:], uint16(alignment))
	binary.LittleEndian.PutUint16(file[34:], uint16(bits))
	binary.LittleEndian.PutUint16(file[36:], 22)
	binary.LittleEndian.PutUint16(file[38:], uint16(validBits))
	binary.LittleEndian.PutUint32(file[40:], 0)
	copy(file[44:60], subformat[:])
	copy(file[60:], "data")
	binary.LittleEndian.PutUint32(file[64:], uint32(len(data)))
	copy(file[68:], data)
	return file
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
