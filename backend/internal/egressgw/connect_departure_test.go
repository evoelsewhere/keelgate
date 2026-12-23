package egressgw

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// openStream sends request through a tunnel to the upstream and returns the
// connection with the answer's headers read.
func openStream(t *testing.T, gatewayAddr, authority, request string) (net.Conn, *http.Response) {
	t.Helper()
	raw, err := net.Dial("tcp", gatewayAddr)
	if err != nil {
		t.Fatalf("dial gateway: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := fmt.Fprintf(raw, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", authority, authority); err != nil {
		t.Fatalf("write CONNECT: %v", err)
	}
	connResp, err := http.ReadResponse(bufio.NewReader(raw), &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatalf("read CONNECT response: %v", err)
	}
	_ = connResp.Body.Close()
	tlsConn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, ServerName: "stream.test"})
	if _, err := io.WriteString(tlsConn, request); err != nil {
		t.Fatalf("write inner request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(tlsConn), nil)
	if err != nil {
		t.Fatalf("read inner response: %v", err)
	}
	return raw, resp
}

var streamRequests = map[string]string{
	"without a body":    "GET /v1 HTTP/1.1\r\nHost: stream.test\r\n\r\n",
	"with a body":       "POST /v1 HTTP/1.1\r\nHost: stream.test\r\nContent-Length: 4\r\n\r\nping",
	"with chunked body": "POST /v1 HTTP/1.1\r\nHost: stream.test\r\nTransfer-Encoding: chunked\r\n\r\n4\r\nping\r\n0\r\n\r\n",
}

// An upstream that sent its headers and then nothing held the tunnel, and its
// sockets, for as long as it liked after the client had left.
func TestConnect_ClientThatLeavesEndsTheUpstreamCall(t *testing.T) {
	for name, request := range streamRequests {
		t.Run(name, func(t *testing.T) {
			ended := make(chan struct{})
			release := make(chan struct{})
			upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					close(ended)
				case <-release:
				}
			}))
			defer upstream.Close()
			defer close(release)
			gateway := buildPassthroughGateway(t)
			defer gateway.Close()

			conn, _ := openStream(t, strings.TrimPrefix(gateway.URL, "http://"), strings.TrimPrefix(upstream.URL, "https://"), request)
			_ = conn.Close()

			select {
			case <-ended:
			case <-time.After(5 * time.Second):
				t.Error("the upstream call outlived the client")
			}
		})
	}
}

// A client that is still there is not cut off, however long the upstream is
// quiet: longer here than the tunnel's idle deadline.
func TestConnect_QuietStreamToAPresentClientIsKept(t *testing.T) {
	restore := interceptIdleTimeout
	interceptIdleTimeout = 200 * time.Millisecond
	t.Cleanup(func() { interceptIdleTimeout = restore })

	for name, request := range streamRequests {
		t.Run(name, func(t *testing.T) {
			upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
				case <-time.After(800 * time.Millisecond):
					_, _ = io.WriteString(w, "late")
				}
			}))
			defer upstream.Close()
			gateway := buildPassthroughGateway(t)
			defer gateway.Close()

			_, resp := openStream(t, strings.TrimPrefix(gateway.URL, "http://"), strings.TrimPrefix(upstream.URL, "https://"), request)
			defer func() { _ = resp.Body.Close() }()
			body, err := io.ReadAll(resp.Body)
			if err != nil || string(body) != "late" {
				t.Errorf("body = %q, %v, want the late chunk", body, err)
			}
		})
	}
}
