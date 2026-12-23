package plane

import (
	"context"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	planeclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/plane"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// Connector checks a workspace token of the console's Plane form.
type Connector struct {
	client *planeclient.Client
}

// NewConnector returns the check.
func NewConnector(client *planeclient.Client) *Connector { return &Connector{client: client} }

// CheckConsole implements integrations.ConsoleConnector with the workspace's members.
func (c *Connector) CheckConsole(ctx context.Context, in integrations.ConsoleInput) (integrations.ConsoleAccount, error) {
	refuse := func(field, reason string) (integrations.ConsoleAccount, error) {
		return integrations.ConsoleAccount{}, &integrations.CheckError{Field: field, Reason: reason}
	}
	transport := integrations.FieldToken
	if in.Address != "" {
		transport = integrations.FieldAddress
	}
	status, err := c.client.CheckWorkspace(ctx, apiOrigin(in.Address), in.Token, in.Account)
	switch {
	// Plane answers 403 both for a token it does not know and for a workspace the token is not in.
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return refuse(integrations.FieldToken, integrations.ReasonInvalidCredential)
	case status == http.StatusNotFound:
		return refuse(integrations.FieldWorkspace, integrations.ReasonNotFound)
	case err != nil:
		return refuse(transport, httpclient.CheckFailure(status, err))
	}
	return integrations.ConsoleAccount{ID: in.Account, Name: in.Account}, nil
}
