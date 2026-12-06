package codec

import (
	"bufio"
	"bytes"
	"errors"
	"io"

	aacformat "github.com/Eyevinn/mp4ff/aac"
	aacdecoder "github.com/arabian9ts/aac-go"
)

const aacFrames = aacdecoder.SamplesPerFrame

// A previous access unit populates the overlap history of an AAC-LC decoder.
const aacPreroll = 2

func openAAC(r io.ReadSeeker, start int64, probe bool) (decoded, error) {
	input := bufio.NewReader(r)
	var block [8191]byte
	packet := func() ([]byte, error) {
		if _, err := io.ReadFull(input, block[:7]); err != nil {
			return nil, err
		}
		size := int(block[3]&3)<<11 | int(block[4])<<3 | int(block[5]>>5)
		if size <= 7 {
			return nil, errors.New("audio codec: invalid ADTS frame length")
		}
		if _, err := io.ReadFull(input, block[7:size]); err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
		return block[:size], nil
	}
	data, err := packet()
	if err != nil {
		return decoded{}, err
	}
	header, offset, err := aacformat.DecodeADTSHeader(bytes.NewReader(data))
	if err != nil {
		return decoded{}, err
	}
	if offset != 0 || header.ObjectType != aacformat.AAClc {
		return decoded{}, aacdecoder.ErrUnsupported
	}
	channels, rate := int(header.ChannelConfig), header.Frequency()
	if err := checkChannels(channels); err != nil {
		return decoded{}, err
	}

	var frames int64
	if probe {
		frames = aacFrames
		for {
			if _, err := packet(); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return decoded{}, err
			}
			frames += aacFrames
		}
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return decoded{}, err
	}
	input.Reset(r)
	first := max(0, start/aacFrames-aacPreroll)
	for range first {
		if _, err := packet(); err != nil {
			return decoded{}, err
		}
	}
	return aacPCM(rate, channels, frames, start-first*aacFrames, packet)
}

func aacPCM(rate, channels int, frames, skip int64, packet func() ([]byte, error)) (decoded, error) {
	decoder, err := aacdecoder.NewDecoder()
	if err != nil {
		return decoded{}, err
	}
	stream := &aacReader{decoder: decoder, packet: packet, rate: rate, channels: channels, skip: skip}
	if err := stream.fill(); err != nil {
		return decoded{}, err
	}
	return decoded{frames: frames, rate: rate, read: stream.read}, nil
}

type aacReader struct {
	decoder        *aacdecoder.Decoder
	packet         func() ([]byte, error)
	pcm            []int16
	rate, channels int
	skip           int64
}

func (r *aacReader) fill() error {
	for {
		data, err := r.packet()
		if err != nil {
			return err
		}
		pcm, err := r.decoder.Decode(data)
		if err != nil {
			return err
		}
		if len(pcm) != aacFrames*r.channels || r.decoder.SampleRate() != r.rate || r.decoder.Channels() != r.channels {
			return errors.New("audio codec: AAC configuration changed")
		}
		skip := min(r.skip, int64(aacFrames))
		r.skip -= skip
		r.pcm = pcm[int(skip)*r.channels:]
		if len(r.pcm) != 0 {
			return nil
		}
	}
}

func (r *aacReader) read(out []float32) (int, error) {
	written := 0
	for written < len(out)/2 {
		if len(r.pcm) == 0 {
			if err := r.fill(); err != nil {
				return written, err
			}
		}
		n := min(len(out)/2-written, len(r.pcm)/r.channels)
		for i := range n {
			at := i * r.channels
			out[2*(written+i)] = float32(r.pcm[at]) / 32768
			out[2*(written+i)+1] = float32(r.pcm[at+r.channels-1]) / 32768
		}
		r.pcm = r.pcm[n*r.channels:]
		written += n
	}
	return written, nil
}
