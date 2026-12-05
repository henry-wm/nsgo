//go:build windows

package windows

import (
	"bytes"
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

// WinRT interfaces and slots follow Windows.Media and Windows.Storage.Streams
// in Microsoft's Windows SDK metadata. The two event IIDs are the WinRT
// TypedEventHandler IIDs parameterized by the controls and each event's args.
var (
	iidSMTCInterop   = parseGUID("ddb0472d-c911-4a1f-86d9-dc3d71a95b5b")
	iidSMTC          = parseGUID("99fa3ff4-1742-42a6-902e-087d41f965ec")
	iidSMTC2         = parseGUID("ea98d2f6-7f3c-4af2-a586-72889808efb1")
	iidSMTCButton    = parseGUID("0557e996-7b23-5bae-aa81-ea0d671143a4")
	iidSMTCSeek      = parseGUID("44e34f15-bdc0-50a7-ace4-39e91fb753f1")
	iidSMTCTimeline  = parseGUID("5125316a-c3a2-475b-8507-93534dc88f15")
	iidMusicDisplay2 = parseGUID("00368462-97d3-44b9-b00f-008afcefaf18")
	iidCoverStream   = parseGUID("905a0fe1-bc53-11df-8c49-001e4fc686da")
	iidCoverRef      = parseGUID("857309dc-3fbf-4e7d-986f-ef3b1a07a964")
	streamOverCOM    = syscall.NewLazyDLL("shcore.dll").NewProc("CreateRandomAccessStreamOverStream")
)

const (
	smtcClass               = "Windows.Media.SystemMediaTransportControls"
	smtcGetForWindow        = 6
	smtcSetStatus           = 7
	smtcGetDisplayUpdater   = 8
	smtcSetEnabled          = 11
	smtcAddButton           = 32
	smtcRemoveButton        = 33
	smtcSetRate             = 11
	smtcUpdateTimeline      = 12
	smtcAddSeek             = 13
	smtcRemoveSeek          = 14
	smtcProperty            = 6
	smtcDisplaySetType      = 7
	smtcDisplaySetThumbnail = 11
	smtcDisplayGetMusic     = 12
	smtcDisplayClear        = 16
	smtcDisplayUpdate       = 17
	smtcMusicTitle          = 7
	smtcMusicArtist         = 11
	smtcMusicAlbumTitle     = 7
	smtcTimelineEnd         = 9
	smtcTimelineMinSeek     = 11
	smtcTimelineMaxSeek     = 13
	smtcTimelinePosition    = 15
	smtcCoverFromStream     = 8
)

// SMTC defines Play, Pause, Stop, Record, FastForward, Rewind, Next and
// Previous in this order. A zero kind omits a button NSGo does not offer.
var smtcButtons = [...]struct {
	kind driver.MediaCommandKind
	slot int
}{
	{driver.MediaPlay, 13},
	{driver.MediaPause, 17},
	{driver.MediaStop, 15},
	{},
	{driver.MediaSkipForward, 21},
	{driver.MediaSkipBackward, 23},
	{driver.MediaNext, 27},
	{driver.MediaPrevious, 25},
}

var smtcAvailable = sync.OnceValue(func() bool {
	comApartment()
	factory := activationFactory(smtcClass, &iidSMTCInterop)
	defer factory.release()
	return factory != nil
})

// windowNowPlaying belongs to the window thread except revision, which is
// captured at entry to the WinRT event before posting it back to the window.
type windowNowPlaying struct {
	controls, timelineAPI, display, timeline *comObject
	buttons, seek                            eventToken
	buttonsOn, seekOn                        bool
	revision                                 atomic.Uint32
	update                                   *driver.NowPlayingUpdate
	artwork                                  *driver.ImageSource
	loadCancel                               context.CancelFunc
}

func (w *window) setNowPlaying(revision uint32, update *driver.NowPlayingUpdate) {
	if update == nil {
		w.clearNowPlaying()
		return
	}
	if w.nowPlaying == nil {
		w.nowPlaying = w.openNowPlaying()
	}
	n := w.nowPlaying
	if n == nil {
		return
	}
	old := n.update
	n.update = update
	n.revision.Store(revision)
	info := update.Info
	for _, button := range smtcButtons {
		if button.kind != 0 {
			n.controls.call(button.slot, boolArg(n.buttonsOn && smtcCommand(update, button.kind) != 0))
		}
	}
	status := uintptr(4) // MediaPlaybackStatus.Paused
	if info.Rate != 0 {
		status = 3 // MediaPlaybackStatus.Playing
	}
	n.controls.call(smtcSetStatus, status)
	n.publishTimeline(update, time.Now())
	n.controls.call(smtcSetEnabled, 1)

	if old == nil || info.Title != old.Info.Title || info.Artist != old.Info.Artist || info.Album != old.Info.Album {
		n.publishText(info)
	}
	if !sameSMTCArtwork(n.artwork, info.Artwork) {
		w.loadNowPlayingArtwork(n, info.Artwork)
	}
}

func (w *window) openNowPlaying() *windowNowPlaying {
	hwnd := w.owner()
	if hwnd == 0 || !smtcAvailable() {
		return nil
	}
	factory := activationFactory(smtcClass, &iidSMTCInterop)
	if factory == nil {
		return nil
	}
	defer factory.release()
	n := new(windowNowPlaying)
	if failed(factory.call(smtcGetForWindow, hwnd, uintptr(unsafe.Pointer(&iidSMTC)), uintptr(unsafe.Pointer(&n.controls)))) || n.controls == nil {
		n.controls.release()
		return nil
	}
	if failed(n.controls.call(smtcGetDisplayUpdater, uintptr(unsafe.Pointer(&n.display)))) || n.display == nil {
		n.close()
		return nil
	}
	buttons := newHandler(&iidSMTCButton, func(_ uintptr, args unsafe.Pointer) {
		var button uint32
		if args != nil && !failed((*comObject)(args).call(smtcProperty, uintptr(unsafe.Pointer(&button)))) && button < uint32(len(smtcButtons)) {
			w.postMediaCommand(n, driver.MediaCommand{Kind: smtcButtons[button].kind})
		}
	})
	buttons.agile = true
	n.buttonsOn = !failed(n.controls.call(smtcAddButton, buttons.ptr(), uintptr(unsafe.Pointer(&n.buttons))))
	buttons.release()
	if n.timelineAPI = n.controls.query(&iidSMTC2); n.timelineAPI != nil {
		n.timeline = activate(smtcClass+"TimelineProperties", &iidSMTCTimeline)
		seek := newHandler(&iidSMTCSeek, func(_ uintptr, args unsafe.Pointer) {
			var ticks int64
			if args != nil && !failed((*comObject)(args).call(smtcProperty, uintptr(unsafe.Pointer(&ticks)))) {
				const lastTick = (1<<63 - 1) / 100
				w.postMediaCommand(n, driver.MediaCommand{Kind: driver.MediaSeek, Position: time.Duration(min(max(0, ticks), lastTick) * 100)})
			}
		})
		seek.agile = true
		n.seekOn = n.timeline != nil && !failed(n.timelineAPI.call(smtcAddSeek, seek.ptr(), uintptr(unsafe.Pointer(&n.seek))))
		seek.release()
	}
	return n
}

func (w *window) postMediaCommand(n *windowNowPlaying, command driver.MediaCommand) {
	revision := n.revision.Load()
	w.post(func() {
		if w.nowPlaying != n || n.revision.Load() != revision {
			return
		}
		command.Kind = smtcCommand(n.update, command.Kind)
		if command.Kind == driver.MediaSeek {
			command.Position = min(command.Position, n.update.Info.Duration)
		}
		if command.Kind != 0 {
			w.engine.Dispatch(driver.Event{Kind: driver.EventMediaCommand, Count: revision, Data: command})
		}
	})
}

func (n *windowNowPlaying) publishText(info driver.NowPlaying) {
	n.display.call(smtcDisplaySetType, 1) // MediaPlaybackType.Music
	var music *comObject
	if !failed(n.display.call(smtcDisplayGetMusic, uintptr(unsafe.Pointer(&music)))) && music != nil {
		defer music.release()
		set := func(object *comObject, slot int, value string) {
			text := hstring(value)
			defer deleteHString(text)
			object.call(slot, text)
		}
		set(music, smtcMusicTitle, info.Title)
		set(music, smtcMusicArtist, info.Artist)
		if album := music.query(&iidMusicDisplay2); album != nil {
			set(album, smtcMusicAlbumTitle, info.Album)
			album.release()
		}
	}
	n.display.call(smtcDisplayUpdate)
}

func (n *windowNowPlaying) publishTimeline(update *driver.NowPlayingUpdate, now time.Time) {
	if n.timeline == nil {
		return
	}
	if rate := update.Info.Rate; rate != 0 {
		n.timelineAPI.callDouble(smtcSetRate, float64(rate))
	}
	end := uint64(update.Info.Duration / (100 * time.Nanosecond))
	position := uint64(smtcPosition(update, now) / (100 * time.Nanosecond))
	minimum, maximum := position, position
	if n.seekOn && smtcCommand(update, driver.MediaSeek) != 0 {
		minimum, maximum = 0, end
	}
	n.timeline.call(smtcTimelineEnd, u64Args(end)...)
	n.timeline.call(smtcTimelineMinSeek, u64Args(minimum)...)
	n.timeline.call(smtcTimelineMaxSeek, u64Args(maximum)...)
	n.timeline.call(smtcTimelinePosition, u64Args(position)...)
	n.timelineAPI.call(smtcUpdateTimeline, n.timeline.ptr())
}

func sameSMTCArtwork(a, b *driver.ImageSource) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Pixels != nil || b.Pixels != nil {
		return a.Pixels != nil && b.Pixels != nil && a.Pixels.Rect == b.Pixels.Rect && bytes.Equal(a.Pixels.Pix, b.Pixels.Pix)
	}
	return a.URI == b.URI && bytes.Equal(a.Data, b.Data)
}

func (w *window) loadNowPlayingArtwork(n *windowNowPlaying, src *driver.ImageSource) {
	if n.loadCancel != nil {
		n.loadCancel()
	}
	n.artwork = src
	n.display.call(smtcDisplaySetThumbnail, 0)
	n.display.call(smtcDisplayUpdate)
	if src == nil {
		n.loadCancel = nil
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.loadCancel = cancel
	go func() {
		data, _ := imageload.Load(ctx, imagedecode.AsPNG(*src), nil)
		w.post(func() {
			if ctx.Err() != nil || w.nowPlaying != n {
				return
			}
			cancel()
			n.loadCancel = nil
			if thumb := smtcArtwork(data); thumb != nil {
				n.display.call(smtcDisplaySetThumbnail, thumb.ptr())
				n.display.call(smtcDisplayUpdate)
				thumb.release()
			}
		})
	}()
}

func smtcArtwork(data []byte) *comObject {
	if len(data) == 0 || uint64(len(data)) > 1<<32-1 || streamOverCOM.Find() != nil || shCreateMemStream.Find() != nil {
		return nil
	}
	address, _, _ := shCreateMemStream.Call(uintptr(unsafe.Pointer(unsafe.SliceData(data))), uintptr(len(data)))
	runtime.KeepAlive(data)
	stream := *(**comObject)(unsafe.Pointer(&address))
	if stream == nil {
		return nil
	}
	defer stream.release()
	var random *comObject
	hr, _, _ := streamOverCOM.Call(stream.ptr(), 0, uintptr(unsafe.Pointer(&iidCoverStream)), uintptr(unsafe.Pointer(&random)))
	if failed(hr) || random == nil {
		return nil
	}
	defer random.release()
	factory := activationFactory("Windows.Storage.Streams.RandomAccessStreamReference", &iidCoverRef)
	if factory == nil {
		return nil
	}
	defer factory.release()
	var thumb *comObject
	if failed(factory.call(smtcCoverFromStream, random.ptr(), uintptr(unsafe.Pointer(&thumb)))) {
		return nil
	}
	return thumb
}

func (w *window) clearNowPlaying() {
	if n := w.nowPlaying; n != nil {
		w.nowPlaying = nil
		n.close()
	}
}

func (n *windowNowPlaying) close() {
	if n.loadCancel != nil {
		n.loadCancel()
	}
	if n.buttonsOn {
		n.controls.call(smtcRemoveButton, u64Args(uint64(n.buttons.value))...)
	}
	if n.seekOn {
		n.timelineAPI.call(smtcRemoveSeek, u64Args(uint64(n.seek.value))...)
	}
	n.controls.call(smtcSetEnabled, 0)
	n.controls.call(smtcSetStatus, 0) // MediaPlaybackStatus.Closed
	if n.display != nil {
		n.display.call(smtcDisplayClear)
		n.display.call(smtcDisplayUpdate)
	}
	releaseAll(&n.timeline, &n.timelineAPI, &n.display, &n.controls)
}
