package compatible

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// An upstream can echo the credential a request carried, in an error body, in a
// stream's error event or in a redirect. Scrubbed removes those answers before
// an SDK, a log, a span or a caller sees them.

const (
	// fragment is the shortest part of a key that must not pass.
	fragment = 6
	// maxErrorBody bounds an error body that is passed on.
	maxErrorBody = 64 << 10
)

const (
	refusedBody = `{"error":{"type":"authentication_error","message":"the provider refused the gateway's credential"}}`
	removedBody = `{"error":{"type":"api_error","message":"the provider's error message was removed"}}`
)

// errScrubbed replaces a transport error whose text repeated the credential.
var errScrubbed = errors.New("the request to the provider failed")

// keyPrefix is the public start of a vendor key, such as "sk-ant-api03-".
var keyPrefix = regexp.MustCompile(`^([a-z0-9]{1,8}-){0,3}`)

type scrubber struct {
	inner http.RoundTripper
	// fragments are the parts of the secret portion of the key.
	fragments map[string]bool
	short     string
	// hideReads removes every error body of a GET, which is how models are
	// listed.
	hideReads bool
}

// Scrubbed returns a transport over inner for requests that carry key: the
// answers of a refused credential lose their bodies, and no answer passes with
// a part of the key in its error.
func Scrubbed(inner http.RoundTripper, key string) http.RoundTripper {
	return newScrubber(inner, key)
}

func newScrubber(inner http.RoundTripper, key string) *scrubber {
	s := &scrubber{inner: inner, fragments: map[string]bool{}}
	secret := key[len(keyPrefix.FindString(key)):]
	if len(secret) < fragment {
		secret = key
	}
	if len(secret) < fragment {
		s.short = secret
		return s
	}
	for i := 0; i+fragment <= len(secret); i++ {
		s.fragments[secret[i:i+fragment]] = true
	}
	return s
}

// leaks reports whether text holds a part of the key.
func (s *scrubber) leaks(text string) bool {
	if s.short != "" {
		return strings.Contains(text, s.short)
	}
	if len(s.fragments) == 0 {
		return false
	}
	for i := 0; i+fragment <= len(text); i++ {
		if s.fragments[text[i:i+fragment]] {
			return true
		}
	}
	return false
}

// RoundTrip implements http.RoundTripper.
func (s *scrubber) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := s.inner.RoundTrip(req)
	if err != nil {
		if s.leaks(err.Error()) {
			return nil, errScrubbed
		}
		return nil, err
	}
	if s.leaks(resp.Header.Get("Location")) {
		resp.Header.Del("Location")
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		replaceBody(resp, refusedBody)
	case resp.StatusCode >= http.StatusBadRequest:
		if s.hideReads && req.Method == http.MethodGet {
			replaceBody(resp, removedBody)
			break
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		if s.leaks(string(body)) {
			replaceBody(resp, removedBody)
		} else {
			replaceBody(resp, string(body))
		}
	case strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream"):
		resp.Body = &eventScrubber{source: resp.Body, lines: bufio.NewReader(resp.Body), leaks: s.leaks}
	}
	return resp, nil
}

func replaceBody(resp *http.Response, body string) {
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(strings.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Del("Content-Length")
	resp.Header.Del("Content-Encoding")
}

// eventScrubber passes a server-sent event stream on line by line, replacing
// an error event that holds a part of the key.
type eventScrubber struct {
	source  io.Closer
	lines   *bufio.Reader
	leaks   func(string) bool
	pending []byte
	err     error
}

func (e *eventScrubber) Read(p []byte) (int, error) {
	for len(e.pending) == 0 {
		if e.err != nil {
			return 0, e.err
		}
		var line []byte
		line, e.err = e.lines.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"error"`)) && e.leaks(string(line)) {
			line = []byte("data: " + strings.Replace(removedBody, `{"error"`, `{"type":"error","error"`, 1) + "\n")
		}
		e.pending = line
	}
	n := copy(p, e.pending)
	e.pending = e.pending[n:]
	return n, nil
}

func (e *eventScrubber) Close() error { return e.source.Close() }
