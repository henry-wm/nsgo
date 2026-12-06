package codec

import (
	"bytes"
	"errors"
	"io"
	"math/bits"

	aacformat "github.com/Eyevinn/mp4ff/aac"
	"github.com/Eyevinn/mp4ff/mp4"
	aacdecoder "github.com/arabian9ts/aac-go"
)

func openM4A(r io.ReadSeeker, start int64, _ bool) (decoded, error) {
	file, err := mp4.DecodeFile(r, mp4.WithDecodeMode(mp4.DecModeLazyMdat))
	if err != nil {
		return decoded{}, err
	}
	if file.IsFragmented() || file.Moov == nil {
		return decoded{}, errors.New("audio codec: expected a progressive M4A file")
	}
	for _, track := range file.Moov.Traks {
		if track.Mdia == nil || track.Mdia.Hdlr == nil || track.Mdia.Hdlr.HandlerType != "soun" ||
			track.Mdia.Minf == nil || track.Mdia.Minf.Stbl == nil {
			continue
		}
		table := track.Mdia.Minf.Stbl
		if table.Stsd == nil || table.Stsd.SampleCount != 1 || table.Stsd.Mp4a == nil {
			continue
		}
		return decodeM4ATrack(r, file, track, table, start)
	}
	return decoded{}, aacdecoder.ErrUnsupported
}

func decodeM4ATrack(r io.ReadSeeker, file *mp4.File, track *mp4.TrakBox, table *mp4.StblBox, start int64) (decoded, error) {
	count := track.GetNrSamples()
	desc := table.Stsd.Mp4a.Esds
	if count == 0 || desc == nil || desc.DecConfigDescriptor == nil || desc.DecConfigDescriptor.DecSpecificInfo == nil ||
		table.Stts == nil || track.Mdia.Mdhd == nil {
		return decoded{}, errors.New("audio codec: incomplete AAC track")
	}
	config, err := aacformat.DecodeAudioSpecificConfig(bytes.NewReader(desc.DecConfigDescriptor.DecSpecificInfo.DecConfig))
	if err != nil {
		return decoded{}, err
	}
	rate, channels := config.SamplingFrequency, config.NrChannels()
	if config.ObjectType != aacformat.AAClc || config.SBRPresentFlag || config.PSPresentFlag ||
		config.FrameLengthFlag || config.DependsOnCoreCoder || rate <= 0 ||
		uint32(rate) != track.Mdia.Mdhd.Timescale || config.ChannelConfiguration == 0 {
		return decoded{}, aacdecoder.ErrUnsupported
	}
	if err := checkChannels(channels); err != nil {
		return decoded{}, err
	}
	total, err := m4aFrames(table.Stts, count)
	if err != nil {
		return decoded{}, err
	}
	skip, frames, err := m4aEdit(file.Moov.Mvhd, track.Edts, total, rate)
	if err != nil {
		return decoded{}, err
	}
	if start >= frames {
		return decoded{}, io.EOF
	}
	skip += start
	first := max(0, skip/aacFrames-aacPreroll)
	packets := &m4aPackets{
		input: r, file: file, track: track, sizes: table.Stsz, count: count,
		at: uint32(first), until: uint32(first), rate: rate, channels: byte(channels),
	}
	stream, err := aacPCM(rate, channels, frames, skip-first*aacFrames, packets.next)
	if err != nil {
		return decoded{}, err
	}
	read := stream.read
	left := frames - start
	stream.read = func(out []float32) (int, error) {
		n := min(int64(len(out)/2), left)
		if n == 0 {
			return 0, io.EOF
		}
		readFrames, err := read(out[:n*2])
		left -= int64(readFrames)
		if left > 0 && errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return readFrames, err
	}
	return stream, nil
}

func m4aFrames(timing *mp4.SttsBox, packets uint32) (int64, error) {
	var length, count int64
	for i, n := range timing.SampleCount {
		count += int64(n)
		delta := timing.SampleTimeDelta[i]
		// A container may shorten only the last access unit's duration.
		if delta != aacFrames && (n != 1 || count != int64(packets) || delta == 0 || delta > aacFrames) {
			return 0, aacdecoder.ErrUnsupported
		}
		length += int64(n) * int64(delta)
	}
	if count != int64(packets) {
		return 0, errors.New("audio codec: AAC sample count and timing differ")
	}
	return length, nil
}

func m4aEdit(movie *mp4.MvhdBox, edits *mp4.EdtsBox, total int64, rate int) (int64, int64, error) {
	if edits == nil || len(edits.Elst) == 0 {
		return 0, total, nil
	}
	if len(edits.Elst) != 1 {
		return 0, 0, aacdecoder.ErrUnsupported
	}
	list := edits.Elst[0].Entries
	if len(list) != 1 || movie == nil || movie.Timescale == 0 || list[0].MediaTime < 0 ||
		list[0].MediaTime >= total || list[0].MediaRateFixed32() != 1<<16 {
		return 0, 0, aacdecoder.ErrUnsupported
	}
	edit := list[0]
	left := total - edit.MediaTime
	hi, lo := bits.Mul64(edit.SegmentDuration, uint64(rate))
	if hi >= uint64(movie.Timescale) {
		return 0, 0, errors.New("audio codec: AAC edit duration is too large")
	}
	n, _ := bits.Div64(hi, lo, uint64(movie.Timescale))
	if n == 0 {
		return 0, 0, errors.New("audio codec: empty AAC edit")
	}
	return edit.MediaTime, int64(min(uint64(left), n)), nil
}

type m4aPackets struct {
	input     io.ReadSeeker
	file      *mp4.File
	track     *mp4.TrakBox
	sizes     *mp4.StszBox
	at, until uint32
	count     uint32
	rate      int
	channels  byte
	pending   []byte
	packet    [8191]byte
}

func (p *m4aPackets) next() ([]byte, error) {
	if p.at == p.count {
		return nil, io.EOF
	}
	if p.at == p.until {
		// Bundle a few accesses into one bounded read for remote and SAF files.
		p.until = p.at + min(p.count-p.at, 32)
		for i := p.at; i < p.until; i++ {
			size := p.sizes.GetSampleSize(int(i) + 1)
			if size == 0 || size > uint32(len(p.packet)-7) {
				return nil, errors.New("audio codec: AAC access unit does not fit ADTS")
			}
		}
		data, err := p.file.ReadSampleData(p.track, p.at+1, p.until, p.input, nil)
		if err != nil {
			return nil, err
		}
		p.pending = data
	}
	size := p.sizes.GetSampleSize(int(p.at) + 1)
	if uint32(len(p.pending)) < size {
		return nil, io.ErrUnexpectedEOF
	}
	h, err := aacformat.NewADTSHeader(p.rate, p.channels, aacformat.AAClc, uint16(size))
	if err != nil {
		return nil, err
	}
	copy(p.packet[:], h.Encode())
	copy(p.packet[7:], p.pending[:size])
	p.pending = p.pending[size:]
	p.at++
	return p.packet[:size+7], nil
}
