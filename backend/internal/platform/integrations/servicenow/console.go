package servicenow

import (
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	servicenowclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicenow"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// checkedTable is the table the check of the form reads.
const checkedTable = "incident"

// Connector checks an instance and an OAuth client of the console's ServiceNow form.
type Connector struct {
	client *servicenowclient.Client
}

// NewConnector returns the check.
func NewConnector(client *servicenowclient.Client) *Connector { return &Connector{client: client} }

// CheckConsole implements integrations.ConsoleConnector: a sign-in with the
// client, then a read of one incident as its user.
func (c *Connector) CheckConsole(ctx context.Context, in integrations.ConsoleInput) (integrations.ConsoleAccount, error) {
	refuse := func(field, reason string) (integrations.ConsoleAccount, error) {
		return integrations.ConsoleAccount{}, &integrations.CheckError{Field: field, Reason: reason}
	}
	login := servicenowclient.Login{Instance: in.Account, ClientID: in.ClientID, ClientSecret: in.Token}
	_, status, err := c.client.SignIn(ctx, login)
	switch {
	case errors.Is(err, servicenowclient.ErrSignIn):
		return refuse(integrations.FieldToken, integrations.ReasonInvalidCredential)
	case status == http.StatusNotFound:
		return refuse(integrations.FieldSite, integrations.ReasonNotFound)
	case err != nil:
		return refuse(integrations.FieldSite, httpclient.CheckFailure(status, err))
	}
	account := integrations.ConsoleAccount{ID: in.Account, Name: in.Account}
	status, err = c.client.ReadCheck(ctx, login, checkedTable)
	switch {
	// The client works, and its user may not read. That is set in ServiceNow, so the integration is saved.
	case status == http.StatusUnauthorized, status == http.StatusForbidden, status == http.StatusNotFound:
		account.Warnings = []integrations.CheckWarning{
			{Code: integrations.ReasonMissingScope, Field: integrations.FieldToken, Scopes: []string{"read access to incidents"}},
		}
	case err != nil:
		return refuse(integrations.FieldSite, httpclient.CheckFailure(status, err))
	}
	return account, nil
}
