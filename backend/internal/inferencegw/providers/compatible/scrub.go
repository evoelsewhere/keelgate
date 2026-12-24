package compatible

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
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
	// fragments are the parts of the secret portion of each key.
	fragments map[string]bool
	short     []string
	// hideReads removes every error body of a GET, which is how models are
	// listed.
	hideReads bool
	// fromRequest also guards what a request itself carries, for a credential
	// that is turned into a token or a signature.
	fromRequest bool
}

// Scrubbed returns a transport over inner for requests that carry key: the
// answers of a refused credential lose their bodies, and no answer passes with
// a part of the key in its error.
func Scrubbed(inner http.RoundTripper, key string) http.RoundTripper {
	return newScrubber(inner, key)
}

func newScrubber(inner http.RoundTripper, key string) *scrubber {
	s := &scrubber{inner: inner, fragments: map[string]bool{}}
	s.add(key)
	return s
}

// ScrubbedCloud is Scrubbed for a cloud provider: several secrets, the token,
// access key id and session token of each request, every error body of the
// model list, and the error frames of an AWS event stream.
func ScrubbedCloud(inner http.RoundTripper, secrets ...string) http.RoundTripper {
	s := &scrubber{inner: inner, fragments: map[string]bool{}, hideReads: true, fromRequest: true}
	for _, secret := range secrets {
		s.add(secret)
	}
	return s
}

// add guards the secret portion of key.
func (s *scrubber) add(key string) {
	secret := key[len(keyPrefix.FindString(key)):]
	if len(secret) < fragment {
		secret = key
	}
	if len(secret) < fragment {
		if secret != "" {
			s.short = append(s.short, secret)
		}
		return
	}
	for i := 0; i+fragment <= len(secret); i++ {
		s.fragments[secret[i:i+fragment]] = true
	}
}

// leaks reports whether text holds a part of the key.
func (s *scrubber) leaks(text string) bool {
	for _, short := range s.short {
		if strings.Contains(text, short) {
			return true
		}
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

// leaksOf reports whether a text holds a secret of s or of req.
func (s *scrubber) leaksOf(req *http.Request) func(string) bool {
	if !s.fromRequest {
		return s.leaks
	}
	sent := &scrubber{fragments: map[string]bool{}}
	authorization := req.Header.Get("Authorization")
	if token, ok := strings.CutPrefix(authorization, "Bearer "); ok {
		sent.add(token)
	}
	if _, after, ok := strings.Cut(authorization, "Credential="); ok {
		id, _, _ := strings.Cut(after, "/")
		sent.add(id)
	}
	sent.add(req.Header.Get("X-Amz-Security-Token"))
	return func(text string) bool { return s.leaks(text) || sent.leaks(text) }
}

// scrubHeaders removes a header that holds a secret: the address of a redirect,
// and for a cloud provider, whose SDK reads errors from headers too, any.
func (s *scrubber) scrubHeaders(header http.Header, leaks func(string) bool) {
	for name, values := range header {
		if (s.fromRequest || name == "Location") && slices.ContainsFunc(values, leaks) {
			header.Del(name)
		}
	}
}

// RoundTrip implements http.RoundTripper.
func (s *scrubber) RoundTrip(req *http.Request) (*http.Response, error) {
	leaks := s.leaksOf(req)
	resp, err := s.inner.RoundTrip(req)
	if err != nil {
		if leaks(err.Error()) {
			return nil, errScrubbed
		}
		return nil, err
	}
	s.scrubHeaders(resp.Header, leaks)
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		replaceBody(resp, refusedBody)
	case resp.StatusCode >= http.StatusBadRequest:
		if s.hideReads && req.Method == http.MethodGet {
			replaceBody(resp, removedBody)
			break
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		if leaks(string(body)) {
			replaceBody(resp, removedBody)
		} else {
			replaceBody(resp, string(body))
		}
	case strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream"):
		resp.Body = &eventScrubber{source: resp.Body, lines: bufio.NewReader(resp.Body), leaks: leaks}
	case s.fromRequest && strings.HasPrefix(resp.Header.Get("Content-Type"), "application/vnd.amazon.eventstream"):
		resp.Body = &frameScrubber{source: resp.Body, leaks: leaks}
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

// frameScrubber passes an AWS event stream on frame by frame, replacing an
// exception or error frame that holds a secret.
type frameScrubber struct {
	source  io.ReadCloser
	leaks   func(string) bool
	pending bytes.Buffer
}

func (f *frameScrubber) Read(p []byte) (int, error) {
	if f.pending.Len() == 0 {
		msg, err := eventstream.NewDecoder().Decode(f.source, nil)
		if err != nil {
			return 0, err
		}
		if kind := msg.Headers.Get(":message-type"); kind == nil || kind.String() != "event" {
			leaked := f.leaks(string(msg.Payload))
			for _, h := range msg.Headers {
				leaked = leaked || f.leaks(h.Value.String())
			}
			if leaked {
				msg.Payload = []byte(`{"message":"the provider's error message was removed"}`)
				if msg.Headers.Get(":error-message") != nil {
					msg.Headers.Set(":error-message", eventstream.StringValue("the provider's error message was removed"))
				}
			}
		}
		if err := eventstream.NewEncoder().Encode(&f.pending, msg); err != nil {
			return 0, err
		}
	}
	return f.pending.Read(p)
}

func (f *frameScrubber) Close() error { return f.source.Close() }
