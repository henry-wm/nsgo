package android

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Operations carried in extNowPlaying, kept in sync with Protocol.java's NOW_PLAYING_* constants.
const (
	nowPlayingClear   = 0
	nowPlayingPublish = 1
	nowPlayingArtwork = 2
)

// mediaCommandsMask packs a slice of MediaCommandKind values into the bitmask
// NowPlaying.java maps to Android's PlaybackState.ACTION_* flags.
func mediaCommandsMask(commands []driver.MediaCommandKind) uint32 {
	var mask uint32
	for _, kind := range commands {
		if kind >= driver.MediaPlay && kind <= driver.MediaSkipBackward {
			mask |= 1 << (kind - 1)
		}
	}
	return mask
}

// nowPlayingElapsedMs returns the playback position in milliseconds at now,
// advancing Position from at by Rate and clamping to Duration when finite.
func nowPlayingElapsedMs(info driver.NowPlaying, at, now time.Time) uint64 {
	elapsed := info.Position.Seconds()
	if !at.IsZero() && info.Rate != 0 {
		elapsed += now.Sub(at).Seconds() * float64(info.Rate)
	}
	if math.IsNaN(elapsed) || math.IsInf(elapsed, 0) || elapsed < 0 {
		elapsed = 0
	}
	if info.Duration > 0 {
		elapsed = min(elapsed, info.Duration.Seconds())
	}
	ms := math.Round(elapsed * 1000)
	if ms < 0 {
		return 0
	}
	return uint64(ms)
}

func writeNowPlayingClear(w *writer) {
	w.byte(nowPlayingClear)
}

func writeNowPlayingPublish(w *writer, revision, artworkGen uint32, update *driver.NowPlayingUpdate, keepArtwork bool, now time.Time) {
	info := update.Info
	live := info.Duration <= 0
	var durationMs uint64
	if !live {
		durationMs = uint64(info.Duration.Milliseconds())
	}
	w.byte(nowPlayingPublish)
	w.u32(revision)
	w.u32(artworkGen)
	w.str(info.Title)
	w.str(info.Artist)
	w.str(info.Album)
	w.u64(durationMs)
	w.u64(nowPlayingElapsedMs(info, update.At, now))
	w.float(info.Rate)
	w.flags(live, update.HandlesCommands, keepArtwork)
	w.u32(mediaCommandsMask(info.Commands))
}

func writeNowPlayingArtwork(w *writer, artworkGen uint32, data []byte) {
	w.byte(nowPlayingArtwork)
	w.u32(artworkGen)
	w.u32(uint32(len(data)))
	w.buf = append(w.buf, data...)
}

// readNowPlayingCommand decodes a msgNowPlayingCommand payload written by NowPlaying.java.
func readNowPlayingCommand(r *reader) (uint32, driver.MediaCommand, bool) {
	if len(r.buf) < 13 {
		return 0, driver.MediaCommand{}, false
	}
	revision := r.u32()
	kind := driver.MediaCommandKind(r.byte())
	posMs := r.u64()
	if kind < driver.MediaPlay || kind > driver.MediaSkipBackward {
		return 0, driver.MediaCommand{}, false
	}
	cmd := driver.MediaCommand{Kind: kind}
	if kind == driver.MediaSeek {
		if posMs > uint64(math.MaxInt64/int64(time.Millisecond)) {
			return 0, driver.MediaCommand{}, false
		}
		cmd.Position = time.Duration(posMs) * time.Millisecond
	}
	return revision, cmd, true
}

// sameArtworkSource compares two cloned artwork sources by content so updates
// that only change playback state or handlers keep the existing artwork.
func sameArtworkSource(a, b *driver.ImageSource) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Pixels != nil || b.Pixels != nil {
		return a.Pixels != nil && b.Pixels != nil &&
			a.Pixels.Rect == b.Pixels.Rect && slices.Equal(a.Pixels.Pix, b.Pixels.Pix)
	}
	return a.URI == b.URI && slices.Equal(a.Data, b.Data)
}

func encodeArtworkPixels(pixels *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, pixels); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
