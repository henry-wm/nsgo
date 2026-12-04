//go:build android || nsgoandroidhost

package android

import (
	"context"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

type nowPlayingState struct {
	mu         sync.Mutex
	active     bool
	artworkGen uint32
	artwork    *driver.ImageSource
	cancel     context.CancelFunc
}

func (s *surface) setNowPlaying(revision uint32, update *driver.NowPlayingUpdate) {
	if update == nil {
		s.clearNowPlaying()
		return
	}
	if !s.nowPlayingCap.Load() {
		return
	}
	s.nowPlaying.mu.Lock()
	keepArtwork := s.nowPlaying.active && sameArtworkSource(s.nowPlaying.artwork, update.Info.Artwork)
	if !keepArtwork {
		if s.nowPlaying.cancel != nil {
			s.nowPlaying.cancel()
			s.nowPlaying.cancel = nil
		}
		s.nowPlaying.artworkGen++
		s.nowPlaying.artwork = update.Info.Artwork
	}
	s.nowPlaying.active = true
	gen := s.nowPlaying.artworkGen
	var loadSrc *driver.ImageSource
	var ctx context.Context
	if !keepArtwork && update.Info.Artwork != nil {
		src := *update.Info.Artwork
		loadSrc = &src
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(context.Background())
		s.nowPlaying.cancel = cancel
	}
	s.nowPlaying.mu.Unlock()

	now := time.Now()
	_ = s.sendExtended(extNowPlaying, func(w *writer) {
		writeNowPlayingPublish(w, revision, gen, update, keepArtwork, now)
	})
	if loadSrc != nil {
		go s.loadNowPlayingArtwork(ctx, gen, *loadSrc)
	}
}

func (s *surface) loadNowPlayingArtwork(ctx context.Context, gen uint32, src driver.ImageSource) {
	var data []byte
	var err error
	if src.Pixels != nil {
		data, err = encodeArtworkPixels(src.Pixels)
	} else {
		raw, loadErr := imageload.Load(ctx, src, nil)
		if loadErr != nil {
			err = loadErr
		} else {
			img, prepErr := s.prepareImage(ctx, raw, src.URI, driver.Size{})
			data, err = img.data, prepErr
		}
	}
	if err != nil || len(data) == 0 || ctx.Err() != nil {
		return
	}
	s.nowPlaying.mu.Lock()
	stillCurrent := s.nowPlaying.active && s.nowPlaying.artworkGen == gen
	s.nowPlaying.mu.Unlock()
	if !stillCurrent {
		return
	}
	_ = s.sendExtended(extNowPlaying, func(w *writer) {
		writeNowPlayingArtwork(w, gen, data)
	})
}

func (s *surface) clearNowPlaying() {
	s.nowPlaying.mu.Lock()
	wasActive := s.nowPlaying.active
	s.nowPlaying.active = false
	s.nowPlaying.artwork = nil
	s.nowPlaying.artworkGen++
	if s.nowPlaying.cancel != nil {
		s.nowPlaying.cancel()
		s.nowPlaying.cancel = nil
	}
	s.nowPlaying.mu.Unlock()
	if wasActive && s.nowPlayingCap.Load() {
		_ = s.sendExtended(extNowPlaying, writeNowPlayingClear)
	}
}

func (s *surface) closeNowPlaying() {
	s.nowPlaying.mu.Lock()
	s.nowPlaying.active = false
	s.nowPlaying.artwork = nil
	s.nowPlaying.artworkGen++
	if s.nowPlaying.cancel != nil {
		s.nowPlaying.cancel()
		s.nowPlaying.cancel = nil
	}
	s.nowPlaying.mu.Unlock()
}

func (s *surface) nowPlayingCommand(r *reader) {
	revision, cmd, ok := readNowPlayingCommand(r)
	if !ok {
		return
	}
	s.dispatchTo(0, driver.Event{Kind: driver.EventMediaCommand, Count: revision, Data: cmd})
}
