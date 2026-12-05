package stream

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuthenticatedHTTPRange(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("X-Stream-ID") != "track" {
			http.Error(w, "authentication missing", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Range") != "bytes=2-4" || r.Header.Get("If-Range") != `"version"` {
			http.Error(w, "range missing", http.StatusBadRequest)
			return
		}
		w.Header().Set("Etag", `"version"`)
		http.ServeContent(w, r, "music.wav", time.Time{}, strings.NewReader("0123456789"))
	}))
	defer origin.Close()
	headers := http.Header{"Authorization": {"Bearer fixture"}, "X-Stream-Id": {"track"}}
	input, err := Open(t.Context(), Source{URI: origin.URL + "/music.wav", Headers: headers})
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	headers.Set("Authorization", "changed after Open")
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method, func(t *testing.T) {
			r := request(t, method, input.Source.URI, http.Header{"Range": {"bytes=2-4"}, "If-Range": {`"version"`}})
			if r.StatusCode != http.StatusPartialContent || r.Header.Get("Content-Range") != "bytes 2-4/10" || r.Header.Get("Content-Length") != "3" {
				t.Fatalf("range response is %s with %v", r.Status, r.Header)
			}
			want := "234"
			if method == http.MethodHead {
				want = ""
			}
			if got := readBody(t, r); got != want {
				t.Errorf("response body = %q, want %q", got, want)
			}
		})
	}
}

func TestHeadersStopAtOriginBoundary(t *testing.T) {
	var independentOriginURL atomic.Pointer[string]
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/same-origin", http.StatusTemporaryRedirect)
		case "/same-origin":
			if r.Header.Get("X-Stream-Key") != "secret" {
				http.Error(w, "header omitted from same-origin request", http.StatusBadRequest)
				return
			}
			http.Redirect(w, r, *independentOriginURL.Load()+"/external", http.StatusTemporaryRedirect)
		default:
			if r.Header.Get("X-Stream-Key") != "" || r.Header.Get("Referer") != "" {
				http.Error(w, "credentials were restored", http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, "audio")
		}
	}))
	defer origin.Close()
	independent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, key := range []string{"Authorization", "X-Stream-Key", "Cookie", "Referer"} {
			if r.Header.Get(key) != "" {
				http.Error(w, "upstream received "+key, http.StatusBadRequest)
				return
			}
		}
		http.Redirect(w, r, origin.URL+"/returned", http.StatusTemporaryRedirect)
	}))
	defer independent.Close()
	independentOriginURL.Store(&independent.URL)
	input, err := Open(t.Context(), Source{URI: origin.URL + "/start?key=fixture", Headers: http.Header{
		"Authorization": {"Bearer fixture"}, "X-Stream-Key": {"secret"}, "Cookie": {"token=fixture"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if got := readBody(t, request(t, http.MethodGet, input.Source.URI, nil)); got != "audio" {
		t.Fatalf("body = %q", got)
	}
}

func TestSeekableInputOwnsItsReadersAndPath(t *testing.T) {
	var opened atomic.Int32
	closed := make(chan struct{}, 1)
	input, err := Open(t.Context(), Source{Name: "test.wav", OpenReader: func(context.Context) (io.ReadSeekCloser, error) {
		opened.Add(1)
		return &countedReader{Reader: bytes.NewReader([]byte("0123456789")), closed: closed}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if !strings.HasSuffix(input.Source.URI, "/test.wav") {
		t.Errorf("URI did not retain the extension: %s", input.Source.URI)
	}
	invalid := request(t, http.MethodGet, input.Source.URI+"?other=true", nil)
	invalid.Body.Close()
	if invalid.StatusCode != http.StatusNotFound || opened.Load() != 0 {
		t.Fatalf("unexpected path opened the source: %s", invalid.Status)
	}
	r := request(t, http.MethodGet, input.Source.URI, http.Header{"Range": {"bytes=6-8"}})
	if got := readBody(t, r); r.StatusCode != http.StatusPartialContent || got != "678" {
		t.Errorf("range response = %s with body %q", r.Status, got)
	}
	input.Close()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("the response reader did not close")
	}
	if opened.Load() != 1 {
		t.Errorf("opened %d readers, want 1", opened.Load())
	}
	client := &http.Client{Timeout: time.Second}
	if r, err := client.Get(input.Source.URI); err == nil {
		r.Body.Close()
		t.Error("closed input still accepts requests")
	}
}

func TestClosingInputCancelsSourceOpen(t *testing.T) {
	starting, finished := make(chan struct{}), make(chan struct{})
	input, err := Open(t.Context(), Source{OpenReader: func(ctx context.Context) (io.ReadSeekCloser, error) {
		close(starting)
		<-ctx.Done()
		close(finished)
		return nil, ctx.Err()
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	go func() {
		client := &http.Client{Timeout: 3 * time.Second}
		if response, err := client.Get(input.Source.URI); err == nil {
			response.Body.Close()
		}
	}()
	select {
	case <-starting:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not reach opener")
	}
	input.Close()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not cancel source acquisition")
	}
}

type countedReader struct {
	*bytes.Reader
	closed chan<- struct{}
}

func (r *countedReader) Close() error {
	r.closed <- struct{}{}
	return nil
}

func request(t *testing.T, method, uri string, headers http.Header) *http.Response {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, uri, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header = headers
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func readBody(t *testing.T, r *http.Response) string {
	t.Helper()
	defer r.Body.Close()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
