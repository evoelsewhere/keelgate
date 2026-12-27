package httpclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// ErrSilent is the cause of a context whose server sent nothing for its limit.
var ErrSilent = errors.New("the server sent nothing for too long")

type silenceKey struct{}

type silence struct {
	limit  time.Duration
	cancel context.CancelCauseFunc
}

// WithSilenceLimit bounds how long a client of [NewStreamingHTTPClient] waits
// for the next byte of an answer, its headers included. When the server sends
// nothing for limit, the context ends with [ErrSilent] as its cause, and with it
// every retry of an SDK. A server that is still at work can keep the call open
// with any byte, such as an SSE comment. A limit of 0 or less is none. Call
// release when the answer has been read.
func WithSilenceLimit(ctx context.Context, limit time.Duration) (watched context.Context, release context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(ctx)
	if limit > 0 {
		ctx = context.WithValue(ctx, silenceKey{}, &silence{limit, cancel})
	}
	return ctx, func() { cancel(nil) }
}

// silenceTransport enforces the limit of [WithSilenceLimit].
type silenceTransport struct{ inner http.RoundTripper }

// RoundTrip implements http.RoundTripper.
func (t silenceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	s, ok := req.Context().Value(silenceKey{}).(*silence)
	if !ok {
		return t.inner.RoundTrip(req)
	}
	timer := time.AfterFunc(s.limit, func() { s.cancel(ErrSilent) })
	resp, err := t.inner.RoundTrip(req)
	timer.Stop()
	if err != nil {
		return nil, err
	}
	resp.Body = &watchedBody{ReadCloser: resp.Body, timer: timer, limit: s.limit}
	return resp, nil
}

// watchedBody runs the timer only while it waits for the server, so a slow
// reader does not count as a silent server.
type watchedBody struct {
	io.ReadCloser
	timer *time.Timer
	limit time.Duration
}

func (b *watchedBody) Read(p []byte) (int, error) {
	b.timer.Reset(b.limit)
	defer b.timer.Stop()
	return b.ReadCloser.Read(p)
}
