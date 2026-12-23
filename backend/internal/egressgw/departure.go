package egressgw

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// cancelWhenClientLeaves returns r with a context that ends when the client of
// its hijacked connection goes away. net/http stops watching a connection it no
// longer owns, so without this an upstream that sends its headers and then
// nothing holds the tunnel after the client has left.
//
// The connection is read only once the request body is consumed, and then with
// no deadline: a quiet stream to a client that is still there is never cut. A
// tunnel carries one request, so whatever arrives after it is discarded. The
// caller calls the returned function when it is done, and closes conn, which
// ends the read.
func cancelWhenClientLeaves(r *http.Request, conn net.Conn) (*http.Request, context.CancelFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	r = r.WithContext(ctx)
	watch := sync.OnceFunc(func() {
		// Before the goroutine, so that no later deadline of the reader's wins.
		_ = conn.SetReadDeadline(time.Time{})
		go func() {
			_, _ = io.Copy(io.Discard, conn)
			cancel()
		}()
	})
	if r.ContentLength == 0 {
		watch()
	} else {
		r.Body = &consumedBody{ReadCloser: r.Body, consumed: watch}
	}
	return r, cancel
}

// consumedBody calls consumed once the request body is read to its end, or
// closed, which reads what is left of it.
type consumedBody struct {
	io.ReadCloser
	consumed func()
}

func (b *consumedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.consumed()
	}
	return n, err
}

func (b *consumedBody) Close() error {
	err := b.ReadCloser.Close()
	b.consumed()
	return err
}
