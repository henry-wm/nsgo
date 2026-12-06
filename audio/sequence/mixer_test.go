package sequence

import (
	"context"
	"io"
	"math"
	"testing"
	"time"
)

func TestGaplessTransitionUsesOneOutputClock(t *testing.T) {
	first := readyTrack(t, .2, .3)
	next := readyTrack(t, .5, .6)
	var m Mixer
	m.ResetClock(20)
	m.Set(first, next, 0)
	assertRender(t, &m, 4, .2, .3, .5, .6, 0, 0)
	if first.EnteredFrame() != 21 || first.EndFrame() != 22 || next.EnteredFrame() != 23 || next.EndFrame() != 24 {
		t.Fatalf("output boundaries = (%d, %d), (%d, %d)", first.EnteredFrame(), first.EndFrame(), next.EnteredFrame(), next.EndFrame())
	}
}

func TestCrossfadeConsumesNextTrackOnce(t *testing.T) {
	first := readyTrack(t, .8, .8, .8, .8)
	next := readyTrack(t, .2, .2, .2, .2)
	var m Mixer
	m.Set(first, next, 2)
	assertRender(t, &m, 3, .8, .8, .6)
	assertRender(t, &m, 2, .4, .2)
	if first.EndFrame() != 4 || next.EnteredFrame() != 5 {
		t.Fatalf("primary item boundary was (%d, %d)", first.EndFrame(), next.EnteredFrame())
	}
	third := readyTrack(t, -.2)
	m.Set(next, third, 0)
	assertRender(t, &m, 2, .2, -.2, 0)
}

func TestLateNextTrackKeepsTheDeviceClock(t *testing.T) {
	first := readyTrack(t, .5, .4)
	release := make(chan struct{})
	next, err := Prepare(t.Context(), Source{
		Frames: 2,
		Open: func(ctx context.Context, start int64) (Reader, error) {
			select {
			case <-release:
				return &monoFixture{samples: []float32{.6, .7}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.Close)
	var m Mixer
	m.Set(first, next, 2)
	assertRender(t, &m, 2, .5, .4, 0, 0)
	if next.EnteredFrame() != 0 || first.EndFrame() != 2 {
		t.Fatal("an unready next item changed the completed item boundary")
	}
	close(release)
	waitPrepared(t, next)
	assertRender(t, &m, 2, .6, .7)
	if next.EnteredFrame() != 5 {
		t.Errorf("the next item starts at %d, want the first frame after the underrun", next.EnteredFrame())
	}
}

func TestReplaceNextUsesTheNewPreparedTrack(t *testing.T) {
	first := readyTrack(t, .5, .4)
	replaced := readyTrack(t, .1, .1)
	replacement := readyTrack(t, .8, .9)
	var m Mixer
	m.Set(first, replaced, 0)
	assertRender(t, &m, 1, .5)
	m.Set(first, replacement, 0)
	replaced.Close()
	assertRender(t, &m, 3, .4, .8, .9, 0)
	if replaced.EnteredFrame() != 0 || replacement.EnteredFrame() != 3 {
		t.Fatal("an obsolete item reached the playback timeline")
	}
}

func TestPrepareUsesOffsetAndCancelsReader(t *testing.T) {
	opening := make(chan int64, 1)
	canceled := make(chan struct{})
	track, err := Prepare(t.Context(), Source{
		Frames: 100,
		Open: func(ctx context.Context, start int64) (Reader, error) {
			opening <- start
			<-ctx.Done()
			close(canceled)
			return nil, ctx.Err()
		},
	}, 58)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(track.Close)
	select {
	case got := <-opening:
		if got != 58 {
			t.Fatalf("decoded from %d, want 58", got)
		}
	case <-time.After(time.Second):
		t.Fatal("the reader did not open")
	}
	track.Close()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("closing a prepared track left its reader pending")
	}
}

func TestRenderDoesNotAllocate(t *testing.T) {
	track := readyTrack(t, make([]float32, 256)...)
	out := make([]float32, 2)
	var m Mixer
	m.Set(track, nil, 0)
	if n := testing.AllocsPerRun(100, func() { m.Render(out) }); n != 0 {
		t.Fatalf("the audio callback allocated %v times per frame", n)
	}
}

func readyTrack(t *testing.T, samples ...float32) *Track {
	t.Helper()
	track, err := Prepare(t.Context(), Source{
		Frames: int64(len(samples)),
		Open: func(context.Context, int64) (Reader, error) {
			return &monoFixture{samples: samples}, nil
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(track.Close)
	waitPrepared(t, track)
	return track
}

func waitPrepared(t *testing.T, track *Track) {
	t.Helper()
	for deadline := time.Now().Add(time.Second); !track.complete.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("fixture did not finish decoding")
		}
	}
	if err := track.Err(); err != nil {
		t.Fatal(err)
	}
}

func assertRender(t *testing.T, m *Mixer, rendered int, samples ...float32) {
	t.Helper()
	out := make([]float32, len(samples)*2)
	if n := m.Render(out); n != rendered {
		t.Fatalf("rendered %d frames, want %d", n, rendered)
	}
	for i, want := range samples {
		for channel := range 2 {
			if got := out[i*2+channel]; math.Abs(float64(got-want)) > 1e-6 {
				t.Errorf("frame %d channel %d = %v, want %v", i, channel, got, want)
			}
		}
	}
}

type monoFixture struct{ samples []float32 }

func (r *monoFixture) ReadFrames(out []float32) (int, error) {
	n := min(len(out)/2, len(r.samples))
	for i, sample := range r.samples[:n] {
		out[2*i], out[2*i+1] = sample, sample
	}
	r.samples = r.samples[n:]
	if len(r.samples) == 0 {
		return n, io.EOF
	}
	return n, nil
}

func (*monoFixture) Close() error { return nil }
