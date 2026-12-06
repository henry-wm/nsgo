package codec

import (
	"io"

	"github.com/jfreymuth/oggvorbis"
)

func openVorbis(r io.ReadSeeker, start int64, probe bool) (decoded, error) {
	var input io.Reader = r
	if start == 0 && !probe {
		input = struct{ io.Reader }{r}
	}
	d, err := oggvorbis.NewReader(input)
	if err != nil {
		return decoded{}, err
	}
	channels := d.Channels()
	if err := checkChannels(channels); err != nil {
		return decoded{}, err
	}
	if start != 0 {
		if err := d.SetPosition(start); err != nil {
			return decoded{}, err
		}
	}
	read := func(out []float32) (int, error) {
		if channels == 2 {
			n, err := d.Read(out)
			return n / 2, err
		}
		n, err := d.Read(out[:len(out)/2])
		for i := n - 1; i >= 0; i-- {
			out[2*i], out[2*i+1] = out[i], out[i]
		}
		return n, err
	}
	return decoded{frames: d.Length(), rate: d.SampleRate(), read: read}, nil
}
