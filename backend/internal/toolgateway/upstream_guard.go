// The dialer of the MCP servers made in the console.
// See docs/adr/2026-12-23-console-connections-tools-and-clients.md, section 4.
package toolgateway

import (
	"fmt"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// ConsoleEndpoints is the transport of the servers whose address a person typed
// into the console. Each connection is checked on the address the socket
// connects to, and plain http needs the operator's setting for private
// addresses.
type ConsoleEndpoints struct {
	allowPrivate bool
	transport    *http.Transport
}

// NewConsoleEndpoints returns the transport guard checks.
func NewConsoleEndpoints(guard *httpclient.EndpointGuard) *ConsoleEndpoints {
	return &ConsoleEndpoints{allowPrivate: guard.AllowPrivate, transport: guard.Transport()}
}

// RoundTrip implements http.RoundTripper.
func (c *ConsoleEndpoints) RoundTrip(req *http.Request) (*http.Response, error) {
	// The setting may have been turned off after the server was saved.
	if req.URL.Scheme != "https" && !c.allowPrivate {
		return nil, fmt.Errorf("%w: %s needs https", integrations.ErrAddressRefused, req.URL.Host)
	}
	return c.transport.RoundTrip(req)
}
