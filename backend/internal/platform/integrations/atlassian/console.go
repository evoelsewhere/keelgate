package atlassian

import (
	"context"
	"net/http"

	atlassianclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/atlassian"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

const (
	scopeReadWork = "read:jira-work"
	scopeReadUser = "read:jira-user"
)

// Connector checks a site and a key of the console's Atlassian form.
type Connector struct {
	client *atlassianclient.Client
}

// NewConnector returns the check.
func NewConnector(client *atlassianclient.Client) *Connector {
	return &Connector{client: client}
}

// CheckConsole implements integrations.ConsoleConnector: the site's cloud id,
// then a read of Jira through the API gateway with the key.
func (c *Connector) CheckConsole(ctx context.Context, in integrations.ConsoleInput) (integrations.ConsoleAccount, error) {
	var none integrations.ConsoleAccount
	refuse := func(field, reason string, scopes ...string) (integrations.ConsoleAccount, error) {
		return none, &integrations.CheckError{Field: field, Reason: reason, Scopes: scopes}
	}
	cloudID, status, err := c.client.TenantInfo(ctx, "https://"+in.Account)
	switch {
	case status == http.StatusNotFound:
		return refuse(integrations.FieldSite, integrations.ReasonNotFound)
	case err != nil:
		return refuse(integrations.FieldSite, httpclient.CheckFailure(status, err))
	case !cloudIDPattern.MatchString(cloudID):
		return refuse(integrations.FieldSite, integrations.ReasonNotFound)
	}

	status, err = c.client.ReadProjects(ctx, apiURL, in.Token, cloudID)
	switch {
	case status == http.StatusUnauthorized:
		return refuse(integrations.FieldToken, integrations.ReasonInvalidCredential)
	case status == http.StatusForbidden:
		return refuse(integrations.FieldToken, integrations.ReasonMissingScope, scopeReadWork)
	case status == http.StatusNotFound:
		return refuse(integrations.FieldSite, integrations.ReasonNotFound)
	case err != nil:
		return refuse(integrations.FieldToken, httpclient.CheckFailure(status, err))
	}

	account := integrations.ConsoleAccount{ID: in.Account, Name: in.Account, CloudID: cloudID}
	if in.AccountLinking {
		// The other scopes cannot be asked for. A refusal here is only a warning.
		if status, _ = c.client.ReadMyself(ctx, apiURL, in.Token, cloudID); status == http.StatusUnauthorized || status == http.StatusForbidden {
			account.Warnings = []integrations.CheckWarning{
				{Code: integrations.ReasonMissingScope, Field: integrations.FieldToken, Scopes: []string{scopeReadUser}},
			}
		}
	}
	return account, nil
}
