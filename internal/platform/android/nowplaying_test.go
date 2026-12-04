package android

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestNowPlayingCapabilityAndProtocol(t *testing.T) {
	testhost.RequireSource(t)

	if capNowPlaying == 0 || capNowPlaying&(capNowPlaying-1) != 0 {
		t.Fatalf("capNowPlaying %d is not a single bit of the fifth capability byte", capNowPlaying)
	}

	protocol, err := os.ReadFile("java/dev/oneo/nsgo/Protocol.java")
	if err != nil {
		t.Fatal(err)
	}
	goSrc, err := os.ReadFile("android.go")
	if err != nil {
		t.Fatal(err)
	}

	checkJavaConst := func(name string, want int) {
		t.Helper()
		re := regexp.MustCompile(`static final int ` + name + ` = (\d+);`)
		m := re.FindSubmatch(protocol)
		if m == nil || string(m[1]) != strconv.Itoa(want) {
			t.Fatalf("Protocol.java %s = %q, want %d", name, m, want)
		}
	}
	checkJavaConst("CAP_NOW_PLAYING", capNowPlaying)
	checkJavaConst("NOW_PLAYING_CLEAR", nowPlayingClear)
	checkJavaConst("NOW_PLAYING_PUBLISH", nowPlayingPublish)
	checkJavaConst("NOW_PLAYING_ARTWORK", nowPlayingArtwork)
	checkJavaConst("MEDIA_PLAY", int(driver.MediaPlay))
	checkJavaConst("MEDIA_PAUSE", int(driver.MediaPause))
	checkJavaConst("MEDIA_TOGGLE_PLAY_PAUSE", int(driver.MediaTogglePlayPause))
	checkJavaConst("MEDIA_STOP", int(driver.MediaStop))
	checkJavaConst("MEDIA_NEXT", int(driver.MediaNext))
	checkJavaConst("MEDIA_PREVIOUS", int(driver.MediaPrevious))
	checkJavaConst("MEDIA_SEEK", int(driver.MediaSeek))
	checkJavaConst("MEDIA_SKIP_FORWARD", int(driver.MediaSkipForward))
	checkJavaConst("MEDIA_SKIP_BACKWARD", int(driver.MediaSkipBackward))

	goCmd := regexp.MustCompile(`msgNowPlayingCommand\s*=\s*(\d+)`).FindSubmatch(goSrc)
	if goCmd == nil {
		t.Fatal("android.go lacks msgNowPlayingCommand")
	}
	cmdNum, _ := strconv.Atoi(string(goCmd[1]))
	checkJavaConst("NOW_PLAYING_COMMAND", cmdNum)

	view, err := os.ReadFile("java/dev/oneo/nsgo/NsgoView.java")
	if err != nil {
		t.Fatal(err)
	}
	viewSrc := string(view)
	if !strings.Contains(viewSrc, "Protocol.CAP_NOW_PLAYING") {
		t.Fatal("NsgoView.java does not advertise Protocol.CAP_NOW_PLAYING")
	}
	if !strings.Contains(viewSrc, "Protocol.EXT_NOW_PLAYING") {
		t.Fatal("NsgoView.java does not handle Protocol.EXT_NOW_PLAYING")
	}

	for _, c := range []struct {
		third byte
		fifth []byte
		want  bool
	}{
		{capExtendedMessages, nil, false},
		{capExtendedMessages, []byte{0}, false},
		{capExtendedMessages, []byte{capWebSnapshot | capWebSubresources}, false},
		{0, []byte{capNowPlaying}, false},
		{capExtendedMessages, []byte{capNowPlaying | capWebSnapshot | capWebSubresources}, true},
	} {
		var w writer
		writeBaseEnvironment(&w, "en-US")
		w.byte(1)
		for range 4 {
			w.str("")
		}
		w.byte(c.third)
		w.flags(false)
		w.str("")
		w.byte(capDataSync)
		w.buf = append(w.buf, c.fifth...)
		r := reader{w.buf}
		if env, _, _ := readEnvironmentCapabilities(&r); env.NowPlaying != c.want {
			t.Errorf("third %d fifth %v: env.NowPlaying = %v, want %v", c.third, c.fifth, env.NowPlaying, c.want)
		}
		if got := readFifthCapabilities(&r); len(c.fifth) > 0 && got != c.fifth[0] {
			t.Errorf("surface fifth capabilities = %d, want %d", got, c.fifth[0])
		}
	}
}

func TestNowPlayingEncodingAndCommandDecoding(t *testing.T) {
	base := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	update := &driver.NowPlayingUpdate{
		Info: driver.NowPlaying{
			Title:    "Track One",
			Artist:   "Artist",
			Album:    "Album",
			Duration: 90 * time.Second,
			Position: 10 * time.Second,
			Rate:     1.5,
			Commands: []driver.MediaCommandKind{driver.MediaPlay, driver.MediaSeek, driver.MediaSkipBackward},
		},
		At:              base,
		HandlesCommands: true,
	}

	var w writer
	writeNowPlayingPublish(&w, 7, 3, update, true, base.Add(4*time.Second))
	r := reader{w.buf}
	if op := r.byte(); op != nowPlayingPublish {
		t.Fatalf("op = %d, want %d", op, nowPlayingPublish)
	}
	if rev := r.u32(); rev != 7 {
		t.Fatalf("revision = %d, want 7", rev)
	}
	if gen := r.u32(); gen != 3 {
		t.Fatalf("artworkGen = %d, want 3", gen)
	}
	if title, artist, album := r.str(), r.str(), r.str(); title != "Track One" || artist != "Artist" || album != "Album" {
		t.Fatalf("metadata = (%q, %q, %q)", title, artist, album)
	}
	if dur, pos := r.u64(), r.u64(); dur != 90_000 || pos != 16_000 {
		t.Fatalf("duration=%d position=%d, want 90000 and 16000", dur, pos)
	}
	if rate := r.float(); rate != 1.5 {
		t.Fatalf("rate = %v, want 1.5", rate)
	}
	flags := r.byte()
	if flags&1 != 0 || flags&2 == 0 || flags&4 == 0 {
		t.Fatalf("flags = %b, want live=0 handles=1 keepArtwork=1", flags)
	}
	wantMask := uint32(1<<(driver.MediaPlay-1) | 1<<(driver.MediaSeek-1) | 1<<(driver.MediaSkipBackward-1))
	if mask := r.u32(); mask != wantMask {
		t.Fatalf("commandsMask = %b, want %b", mask, wantMask)
	}
	if len(r.buf) != 0 {
		t.Fatalf("unexpected trailing bytes: %d", len(r.buf))
	}

	// Clear message.
	var cw writer
	writeNowPlayingClear(&cw)
	if len(cw.buf) != 1 || cw.buf[0] != nowPlayingClear {
		t.Fatalf("clear payload = %v, want [%d]", cw.buf, nowPlayingClear)
	}

	// Artwork message.
	var aw writer
	writeNowPlayingArtwork(&aw, 3, []byte{1, 2, 3, 4})
	ar := reader{aw.buf}
	if ar.byte() != nowPlayingArtwork || ar.u32() != 3 || !bytes.Equal(ar.bytes(), []byte{1, 2, 3, 4}) {
		t.Fatal("artwork message round-trip failed")
	}

	// Command decoding.
	var cmdw writer
	cmdw.u32(7)
	cmdw.byte(byte(driver.MediaSeek))
	cmdw.u64(12_500)
	rev, cmd, ok := readNowPlayingCommand(&reader{cmdw.buf})
	if !ok || rev != 7 || cmd.Kind != driver.MediaSeek || cmd.Position != 12500*time.Millisecond {
		t.Fatalf("readNowPlayingCommand = (%d, %+v, %v)", rev, cmd, ok)
	}

	// Unknown command rejected.
	var bad writer
	bad.u32(7)
	bad.byte(99)
	bad.u64(0)
	if _, _, ok := readNowPlayingCommand(&reader{bad.buf}); ok {
		t.Fatal("readNowPlayingCommand accepted invalid command kind")
	}
}

func TestNowPlayingArtworkHelpers(t *testing.T) {
	px1 := image.NewRGBA(image.Rect(0, 0, 2, 2))
	px1.Pix[0] = 42
	px2 := image.NewRGBA(image.Rect(0, 0, 2, 2))
	px2.Pix[0] = 42
	if !sameArtworkSource(&driver.ImageSource{Pixels: px1}, &driver.ImageSource{Pixels: px2}) {
		t.Fatal("identical pixel sources compared different")
	}
	px2.Pix[0] = 99
	if sameArtworkSource(&driver.ImageSource{Pixels: px1}, &driver.ImageSource{Pixels: px2}) {
		t.Fatal("different pixel sources compared equal")
	}
	if !sameArtworkSource(&driver.ImageSource{URI: "https://example.com/a.png"}, &driver.ImageSource{URI: "https://example.com/a.png"}) {
		t.Fatal("identical URI sources compared different")
	}
	if sameArtworkSource(&driver.ImageSource{URI: "a"}, nil) {
		t.Fatal("non-nil and nil artwork compared equal")
	}

	encoded, err := encodeArtworkPixels(px1)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds() != px1.Bounds() {
		t.Fatalf("decoded bounds = %v, want %v", decoded.Bounds(), px1.Bounds())
	}
}
