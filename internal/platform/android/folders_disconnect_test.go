//go:build android || nsgoandroidhost

package android

import (
	"errors"
	"io"
	"testing"
	"time"
)

func TestFolderRequestReturnsWriteFailure(t *testing.T) {
	s := &surface{out: folderTestPipe{write: func([]byte) (int, error) {
		return 0, io.ErrShortWrite
	}}}
	if err := askFolderTest(s); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("folder request = %v, want short write", err)
	}
	if len(s.folders.waiting) != 0 {
		t.Fatal("failed write left a queued request")
	}
}

func TestFolderRequestWakesOnDisconnect(t *testing.T) {
	sent := make(chan struct{})
	s := &surface{out: folderTestPipe{write: func(p []byte) (int, error) {
		close(sent)
		return len(p), nil
	}}}
	done := make(chan error, 1)
	go func() { done <- askFolderTest(s) }()
	select {
	case <-sent:
	case <-time.After(time.Second):
		t.Fatal("folder request did not write")
	}
	s.folders.close()
	select {
	case err := <-done:
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("pending folder request = %v, want closed pipe", err)
		}
	case <-time.After(time.Second):
		t.Fatal("pending folder request stayed blocked after disconnect")
	}
	if err := askFolderTest(s); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("new folder request = %v, want closed pipe", err)
	}
	s.folders.close()
}

type folderTestPipe struct {
	write func([]byte) (int, error)
}

func (f folderTestPipe) Write(p []byte) (int, error) { return f.write(p) }
func (folderTestPipe) Close() error                  { return nil }

func askFolderTest(s *surface) error {
	_, err := s.askFolder(folderReopen, func(w *writer) { w.str("content://provider/tree/music") })
	return err
}
