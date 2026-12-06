package codec

import (
	"encoding/binary"
	"io"

	"github.com/hajimehoshi/go-mp3"
)

func openMP3(r io.ReadSeeker, start int64, probe bool) (decoded, error) {
	timing, err := mp3Timing(r)
	if err != nil {
		return decoded{}, err
	}
	var input io.Reader = r
	if start == 0 && (!probe || timing.frames != 0) {
		// Skip the whole-file frame index when it is not needed to seek.
		input = struct{ io.Reader }{r}
	}
	d, err := mp3.NewDecoder(input)
	if err != nil {
		return decoded{}, err
	}
	indexedFrames := max(0, d.Length()/4)
	frames := timing.frames
	if frames == 0 {
		frames = indexedFrames
	}
	startEncoded := start + timing.skip
	if start != 0 && (start >= frames || startEncoded >= indexedFrames) {
		return decoded{}, io.ErrUnexpectedEOF
	}

	// Decode some frames before a seek target to rebuild both the bit
	// reservoir and the synthesis filter's history.
	const preroll = 8 * 1152
	at := max(0, startEncoded-preroll)
	if at != 0 {
		if _, err := d.Seek(at*4, io.SeekStart); err != nil {
			return decoded{}, err
		}
	}
	if startEncoded != at {
		if _, err := io.CopyN(io.Discard, d, (startEncoded-at)*4); err != nil {
			return decoded{}, err
		}
	}

	left := frames - start
	var block [4096]byte
	read := func(out []float32) (int, error) {
		count := min(len(out)/2, len(block)/4)
		if frames != 0 {
			count = int(min(int64(count), left))
			if count == 0 {
				return 0, io.EOF
			}
		}
		n, err := io.ReadFull(d, block[:count*4])
		if n%4 != 0 {
			return n / 4, io.ErrUnexpectedEOF
		}
		for i := range n / 2 {
			out[i] = float32(int16(binary.LittleEndian.Uint16(block[2*i:]))) / 32768
		}
		if frames == 0 && err == io.ErrUnexpectedEOF {
			err = io.EOF
		}
		left -= int64(n / 4)
		if frames != 0 && left > 0 && err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return n / 4, err
	}
	return decoded{frames: frames, rate: d.SampleRate(), read: read}, nil
}

type mp3Length struct {
	skip, frames int64
}

// mp3Timing reads the optional Xing/Info tag ahead of the audio frames. The
// playback decoder includes that header frame in its output. Encoders with a
// LAME-compatible extension also describe priming and trailing padding.
func mp3Timing(r io.ReadSeeker) (mp3Length, error) {
	var tag [10]byte
	if _, err := io.ReadFull(r, tag[:]); err != nil {
		return mp3Length{}, err
	}
	var offset int64
	if string(tag[:3]) == "ID3" {
		for _, value := range tag[6:] {
			if value > 127 {
				return mp3Length{}, io.ErrUnexpectedEOF
			}
			offset = offset<<7 | int64(value)
		}
		offset += int64(len(tag))
		if tag[3] == 4 && tag[5]&16 != 0 {
			offset += int64(len(tag))
		}
	}
	if _, err := r.Seek(offset, io.SeekStart); err != nil {
		return mp3Length{}, err
	}
	var header [192]byte
	n, err := io.ReadFull(r, header[:])
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return mp3Length{}, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return mp3Length{}, err
	}
	return xingLength(header[:n]), nil
}

func xingLength(data []byte) mp3Length {
	if len(data) < 4 || data[0] != 0xff || data[1]&0xe6 != 0xe2 {
		return mp3Length{}
	}
	version := (data[1] >> 3) & 3
	samples, side := int64(1152), 32
	mono := data[3]>>6 == 3
	if version != 3 {
		samples, side = 576, 17
		if mono {
			side = 9
		}
	} else if mono {
		side = 17
	}
	at := 4 + side
	if data[1]&1 == 0 {
		at += 2 // CRC
	}
	if len(data) < at+12 || (string(data[at:at+4]) != "Xing" && string(data[at:at+4]) != "Info") {
		return mp3Length{}
	}
	flags := binary.BigEndian.Uint32(data[at+4:])
	packets := int64(binary.BigEndian.Uint32(data[at+8:]))
	if flags&1 == 0 || packets == 0 {
		return mp3Length{}
	}
	result := mp3Length{skip: samples, frames: packets * samples}
	at += 12
	if flags&2 != 0 {
		at += 4
	}
	if flags&4 != 0 {
		at += 100
	}
	if flags&8 != 0 {
		at += 4
	}
	if len(data) < at+24 {
		return result
	}
	switch string(data[at : at+4]) {
	case "LAME", "Lavc", "Lavf":
		delay := int64(data[at+21])<<4 | int64(data[at+22])>>4
		padding := int64(data[at+22]&15)<<8 | int64(data[at+23])
		const decoderDelay = 529 // Layer III synthesis delay
		if padding >= decoderDelay && result.frames > delay+padding {
			result.skip += delay + decoderDelay
			result.frames -= delay + padding
		}
	}
	return result
}
