package httpclient

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// CheckFailure is the reason of a check call that failed for something other
// than what the provider says about the credential. status is 0 when no answer
// came. An answer that does not read as the provider's is unreachable: the
// address is not the system it claims to be.
func CheckFailure(status int, err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, integrations.ErrAddressRefused), errors.Is(err, ErrRedirectRefused):
		return integrations.ReasonAddressRefused
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return integrations.ReasonTimeout
	case status == http.StatusTooManyRequests:
		return integrations.ReasonRateLimited
	default:
		return integrations.ReasonUnreachable
	}
}

// NewGuarded constructs a Base for calls to an address a person typed into the
// console: every connection is checked by guard, and a redirect to another host
// or scheme is refused, so a credential never follows one.
func NewGuarded(tracerName string, logger logging.Logger, timeout time.Duration, guard *EndpointGuard) *Base {
	return NewWithTransport(tracerName, logger, timeout, guard.Transport(), guard.CheckRedirect)
}
