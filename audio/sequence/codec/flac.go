package codec

import (
	"io"

	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
)

func openFLAC(r io.ReadSeeker, start int64, _ bool) (decoded, error) {
	var stream *flac.Stream
	var err error
	if start == 0 {
		stream, err = flac.New(r)
	} else {
		stream, err = flac.NewSeek(r)
	}
	if err != nil {
		return decoded{}, err
	}
	channels := int(stream.Info.NChannels)
	if err := checkChannels(channels); err != nil {
		return decoded{}, err
	}
	reader := flacReader{stream: stream, channels: channels, scale: float32(uint64(1) << (stream.Info.BitsPerSample - 1))}
	if start != 0 {
		first, err := stream.Seek(uint64(start))
		if err != nil {
			return decoded{}, err
		}
		if first > uint64(start) {
			return decoded{}, io.ErrUnexpectedEOF
		}
		reader.offset = int(uint64(start) - first)
	}
	return decoded{frames: int64(stream.Info.NSamples), rate: int(stream.Info.SampleRate), read: reader.read}, nil
}

type flacReader struct {
	stream   *flac.Stream
	channels int
	scale    float32
	current  *frame.Frame
	offset   int
}

func (r *flacReader) read(out []float32) (int, error) {
	written := 0
	for written < len(out)/2 {
		if r.current == nil {
			f, err := r.stream.ParseNext()
			if err != nil {
				return written, err
			}
			r.current = f
			if len(f.Subframes) != r.channels || int(f.BlockSize) <= r.offset {
				return written, io.ErrUnexpectedEOF
			}
		}
		block := r.current
		n := min(len(out)/2-written, int(block.BlockSize)-r.offset)
		left := block.Subframes[0].Samples[r.offset : r.offset+n]
		right := block.Subframes[r.channels-1].Samples[r.offset : r.offset+n]
		for i := range n {
			out[2*(written+i)] = float32(left[i]) / r.scale
			out[2*(written+i)+1] = float32(right[i]) / r.scale
		}
		written += n
		r.offset += n
		if r.offset == int(block.BlockSize) {
			r.current = nil
			r.offset = 0
		}
	}
	return written, nil
}
