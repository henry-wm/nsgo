// Package stream adapts authenticated HTTP media and application-owned readers
// to the URI accepted by audio.Player on native platforms.
package stream

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/audio"
)

// Source describes a stream. Use URI for remote HTTP media, with Headers sent
// on each request to its origin, or OpenReader for application-owned data. A
// reader is opened anew for each request and should unblock reads when its
// context is canceled. Name supplies a file extension for decoder selection
// when the URI has none.
type Source struct {
	URI        string
	Headers    map[string]string
	Name       string
	OpenReader func(context.Context) (io.ReadSeekCloser, error)
}

// Input leases a source URI. Keep it open for the life of its audio.Player.
// It closes when the context passed to Open ends or Close is called.
type Input struct {
	Source audio.Source
	close  func()
}

// Close stops the input and cancels in-progress reads. It is safe to call again.
func (input *Input) Close() {
	if input != nil && input.close != nil {
		input.close()
	}
}

// ErrUnsupported reports a target whose players cannot reach a loopback
// listener: the web and mini programs.
var ErrUnsupported = errors.New("audio stream: unsupported on this target")

// Open prepares a loopback-only input for audio.NewPlayer. A native player
// can read the resource as it plays, including through byte ranges. Android
// standalone apps enable android.loopback_cleartext to accept the local URI.
func Open(ctx context.Context, source Source) (*Input, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Go's js and wasip1 networks are in-process fakes no browser player reaches.
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		return nil, ErrUnsupported
	}
	handler, name, err := source.handler()
	if err != nil {
		return nil, err
	}
	var capability [24]byte
	if _, err := rand.Read(capability[:]); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	url := url.URL{Scheme: "http", Host: listener.Addr().String(), Path: "/" + hex.EncodeToString(capability[:]) + "/" + name}
	ctx, cancel := context.WithCancel(ctx)
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != url.Host || r.URL.Path != url.Path || r.URL.RawQuery != "" {
				http.NotFound(w, r)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			handler(w, r)
		}),
	}
	close := sync.OnceFunc(func() {
		cancel()
		_ = server.Close()
	})
	context.AfterFunc(ctx, close)
	go func() {
		defer close()
		_ = server.Serve(listener)
	}()
	return &Input{Source: audio.Source{URI: url.String()}, close: close}, nil
}

func (source Source) handler() (http.HandlerFunc, string, error) {
	name := path.Base(source.Name)
	if source.OpenReader != nil {
		if source.URI != "" || len(source.Headers) != 0 {
			return nil, "", errors.New("audio stream: reader and HTTP source cannot be combined")
		}
		if invalidName(name) {
			name = "audio"
		}
		return func(w http.ResponseWriter, r *http.Request) {
			reader, err := source.OpenReader(r.Context())
			if err != nil || reader == nil {
				http.Error(w, "could not open audio", http.StatusBadGateway)
				return
			}
			defer reader.Close()
			http.ServeContent(w, r, name, time.Time{}, reader)
		}, name, nil
	}
	remote, err := url.Parse(source.URI)
	if err != nil || !httpURL(remote) {
		return nil, "", errors.New("audio stream: an HTTP URI or a seekable reader is required")
	}
	if invalidName(name) {
		name = path.Base(remote.Path)
		if invalidName(name) {
			name = "audio"
		}
	}
	return remoteInput(remote, source.Headers), name, nil
}

func invalidName(name string) bool { return name == "." || name == ".." || name == "/" }

func httpURL(u *url.URL) bool {
	return u != nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && strings.EqualFold(a.Host, b.Host)
}

var transport = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ForceAttemptHTTP2:     true,
	ResponseHeaderTimeout: 30 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	IdleConnTimeout:       30 * time.Second,
	MaxIdleConns:          16,
}

func remoteInput(remote *url.URL, supplied map[string]string) http.HandlerFunc {
	headers := make(http.Header)
	for k, v := range supplied {
		switch http.CanonicalHeaderKey(k) {
		case "Connection", "Content-Length", "Host", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Proxy-Connection", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Range", "If-Range", "Accept-Encoding":
		default:
			headers.Set(k, v)
		}
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || !httpURL(req.URL) {
			return errors.New("audio stream: invalid redirect")
		}
		for _, previous := range via {
			if !sameOrigin(previous.URL, remote) || !sameOrigin(req.URL, remote) {
				for k := range headers {
					req.Header.Del(k)
				}
				req.Header.Del("Referer")
				break
			}
		}
		return nil
	}}
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := http.NewRequestWithContext(r.Context(), r.Method, remote.String(), nil)
		if err != nil {
			http.Error(w, "invalid audio URI", http.StatusBadGateway)
			return
		}
		out.Header = headers.Clone()
		out.Header.Set("Accept-Encoding", "identity")
		for _, key := range []string{"Range", "If-Range"} {
			if value := r.Header.Get(key); value != "" {
				out.Header.Set(key, value)
			}
		}
		response, err := client.Do(out)
		if err != nil {
			http.Error(w, "audio request failed", http.StatusBadGateway)
			return
		}
		defer response.Body.Close()
		for _, key := range []string{"Accept-Ranges", "Content-Encoding", "Content-Length", "Content-Range", "Content-Type", "Etag", "Last-Modified"} {
			if value := response.Header.Get(key); value != "" {
				w.Header().Set(key, value)
			}
		}
		w.WriteHeader(response.StatusCode)
		if r.Method != http.MethodHead {
			_, _ = io.Copy(w, response.Body)
		}
	}
}
