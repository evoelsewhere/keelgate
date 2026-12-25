// Package messagehook sends a message to a web address that a person entered.
//
// The address is a secret: its path and query are what lets a sender in. No error, log line or span of this package
// holds more of it than the host.
package messagehook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	tracerName    = "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/messagehook"
	clientTimeout = 10 * time.Second
	// maxAddressLen bounds an address.
	maxAddressLen = 2048
	// drainLimit is how much of an answer is read, so that the connection can be used again.
	drainLimit = 4 << 10
)

// The headers of a message.
const (
	HeaderDelivery  = "X-Keelgate-Delivery"
	HeaderTimestamp = "X-Keelgate-Timestamp"
	HeaderSignature = "X-Keelgate-Signature"
)

var (
	// ErrAddress is returned for an address that no message can be sent to. Its text names the rule and never the address.
	ErrAddress = errors.New("the address cannot be used")
	// ErrPrivate is returned when the address leads into a private network or the platform's own.
	ErrPrivate = errors.New("the address leads into a private network or the platform's own")
	// ErrUnavailable is returned when no answer came, or one that says to try again.
	ErrUnavailable = errors.New("the address did not take the message")
	// ErrRefused is returned for any other answer that is not a success.
	ErrRefused = errors.New("the address refused the message")
	// ErrRedirect is returned for a redirect, which is not followed.
	ErrRedirect = errors.New("the address answered with a redirect, which is not followed; enter the final address")
)

// RetryError is an ErrUnavailable whose answer says how long to wait.
type RetryError struct {
	Status int
	After  time.Duration
}

func (e *RetryError) Error() string { return fmt.Sprintf("%s: status %d", ErrUnavailable, e.Status) }

func (e *RetryError) Unwrap() error { return ErrUnavailable }

// ParseAddress checks an address that a person entered: https, a host and nothing that reads as credentials. A literal
// address inside a private network is refused here, and a name that leads there when it is connected to.
func ParseAddress(raw string) (*url.URL, error) {
	if raw == "" || len(raw) > maxAddressLen {
		return nil, fmt.Errorf("%w: it needs 1 to %d characters", ErrAddress, maxAddressLen)
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		// The parser's error holds the address.
		return nil, fmt.Errorf("%w: it is not a URL", ErrAddress)
	case u.Scheme != "https":
		return nil, fmt.Errorf("%w: it must start with https://", ErrAddress)
	case u.Hostname() == "" || u.Opaque != "":
		return nil, fmt.Errorf("%w: it has no host", ErrAddress)
	case u.User != nil:
		return nil, fmt.Errorf("%w: it must not hold a user name or password", ErrAddress)
	case u.Fragment != "":
		return nil, fmt.Errorf("%w: it must not hold a #", ErrAddress)
	}
	if addr, err := netip.ParseAddr(strings.Trim(u.Hostname(), "[]")); err == nil && integrations.CheckEndpointAddress(addr, false, nil) != nil {
		return nil, ErrPrivate
	}
	return u, nil
}

// Client sends messages.
type Client struct {
	*httpclient.Base
	now func() time.Time
}

// NewClient returns a client whose connections guard checks. It follows no redirect.
func NewClient(logger logging.Logger, guard *httpclient.EndpointGuard) *Client {
	return newClient(logger, guard.Transport())
}

func newClient(logger logging.Logger, transport http.RoundTripper) *Client {
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{
		Base: httpclient.NewWithTransport(tracerName, logger, clientTimeout, hiddenAddress{httpclient.HTTPSOnly(transport)}, noRedirect),
		now:  time.Now,
	}
}

// addressKey carries the address past the tracing and the errors of the HTTP client, which see its host alone.
type addressKey struct{}

// hiddenAddress puts the address into the request at the last moment, and takes the platform's trace out: it goes to
// a stranger.
type hiddenAddress struct{ next http.RoundTripper }

func (t hiddenAddress) RoundTrip(r *http.Request) (*http.Response, error) {
	target, ok := r.Context().Value(addressKey{}).(*url.URL)
	if !ok {
		return nil, ErrAddress
	}
	out := r.Clone(r.Context())
	out.URL, out.Host = target, target.Host
	for _, h := range []string{"Traceparent", "Tracestate", "Baggage"} {
		out.Header.Del(h)
	}
	resp, err := t.next.RoundTrip(out)
	if resp != nil {
		resp.Request = r
	}
	return resp, err
}

// Post sends body to address, signed with key: the signature is an HMAC-SHA256 over the timestamp, a dot and the body.
func (c *Client) Post(ctx context.Context, address *url.URL, key, deliveryID string, body []byte) error {
	stamp := strconv.FormatInt(c.now().Unix(), 10)
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set(HeaderDelivery, deliveryID)
	header.Set(HeaderTimestamp, stamp)
	header.Set(HeaderSignature, "sha256="+Sign(key, stamp, body))

	_, span, resp, err := c.Do(context.WithValue(ctx, addressKey{}, address), httpclient.Request{
		Method: http.MethodPost, BaseURL: "https://" + address.Host, Path: "/", Header: header, Body: bytes.NewReader(body),
	})
	defer span.End()
	switch {
	case errors.Is(err, integrations.ErrAddressRefused):
		// The error names the address it resolved to, which says something about the inside.
		return c.RecordError(span, ErrPrivate)
	case err != nil:
		return fmt.Errorf("%w: no answer from %s", c.RecordError(span, ErrUnavailable), address.Hostname())
	}
	defer func() { _ = resp.Body.Close() }()
	// What the address answers is never shown: it could be read as a page of the inside.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, drainLimit))
	switch s := resp.StatusCode; {
	case s >= 200 && s < 300:
		return nil
	case s >= 300 && s < 400:
		return c.RecordError(span, ErrRedirect)
	case s == http.StatusTooManyRequests, s == http.StatusRequestTimeout, s >= 500:
		c.RecordError(span, ErrUnavailable)
		seconds, _ := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
		return &RetryError{Status: s, After: time.Duration(max(seconds, 0)) * time.Second}
	default:
		return fmt.Errorf("%w: status %d", c.RecordError(span, ErrRefused), s)
	}
}

// Sign is the hex HMAC-SHA256 of a message's timestamp and body, as a receiver works it out.
func Sign(key, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
