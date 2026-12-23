package gitlab

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	gitlabclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/gitlab"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// The scopes of a legacy token. keelgate reads the group and its members with
// read_api or api, which covers it; the others are each a feature.
const (
	scopeAPI       = "api"
	scopeReadAPI   = "read_api"
	scopeReadRepo  = "read_repository"
	scopeWriteRepo = "write_repository"
	scopeMCP       = "mcp"
	// scopeGranular marks a fine-grained token, whose permissions are not scopes.
	scopeGranular = "granular"
)

// Connector checks a token and a group of the console's GitLab form.
type Connector struct {
	client *gitlabclient.Client
	now    func() time.Time
}

// NewConnector returns the check.
func NewConnector(client *gitlabclient.Client) *Connector {
	return &Connector{client: client, now: time.Now}
}

// CheckConsole implements integrations.ConsoleConnector: the token's own
// record, its scopes and expiry, and the group.
func (c *Connector) CheckConsole(ctx context.Context, in integrations.ConsoleInput) (integrations.ConsoleAccount, error) {
	var none integrations.ConsoleAccount
	refuse := func(field, reason string, scopes ...string) (integrations.ConsoleAccount, error) {
		return none, &integrations.CheckError{Field: field, Reason: reason, Scopes: scopes}
	}
	api := apiOrigin(in.Address)
	// A call that reaches nothing is about the address when one was typed.
	transport := integrations.FieldToken
	if in.Address != "" {
		transport = integrations.FieldAddress
	}

	token, status, err := c.client.TokenSelf(ctx, api, in.Token)
	switch {
	case status == http.StatusUnauthorized:
		return refuse(integrations.FieldToken, integrations.ReasonInvalidCredential)
	case status == http.StatusForbidden:
		return refuse(integrations.FieldToken, integrations.ReasonMissingScope, scopeReadAPI)
	case status == http.StatusNotFound:
		return refuse(transport, integrations.ReasonNotFound)
	case err != nil:
		return refuse(transport, httpclient.CheckFailure(status, err))
	}
	if day, parseErr := time.Parse(time.DateOnly, token.ExpiresAt); parseErr == nil && !c.now().UTC().Before(day) {
		return refuse(integrations.FieldToken, integrations.ReasonExpired)
	}
	if token.Revoked || !token.Active {
		return refuse(integrations.FieldToken, integrations.ReasonInvalidCredential)
	}
	granular := slices.Contains(token.Scopes, scopeGranular)
	if !granular && !slices.Contains(token.Scopes, scopeAPI) && !slices.Contains(token.Scopes, scopeReadAPI) {
		return refuse(integrations.FieldToken, integrations.ReasonMissingScope, scopeAPI)
	}

	group, status, err := c.client.ReadGroup(ctx, api, in.Token, in.Account)
	switch {
	case status == http.StatusUnauthorized:
		return refuse(integrations.FieldToken, integrations.ReasonInvalidCredential)
	// GitLab hides a group from a token with no access behind either status.
	case status == http.StatusNotFound, status == http.StatusForbidden:
		return refuse(integrations.FieldGroup, integrations.ReasonNotFound)
	case err != nil:
		return refuse(transport, httpclient.CheckFailure(status, err))
	// The path goes into the resource, so only the one that was asked for is taken.
	case !strings.EqualFold(group.FullPath, in.Account) || !groupPattern.MatchString(group.FullPath):
		return refuse(integrations.FieldGroup, integrations.ReasonNotFound)
	}

	var warnings []integrations.CheckWarning
	if !granular {
		wanted := []string{scopeAPI, scopeWriteRepo}
		if !slices.Contains(token.Scopes, scopeWriteRepo) {
			wanted = append(wanted, scopeReadRepo)
		}
		if in.Tools {
			wanted = append(wanted, scopeMCP)
		}
		warnings = integrations.MissingScopes(integrations.FieldToken, token.Scopes, wanted)
	}
	return integrations.ConsoleAccount{ID: group.FullPath, Name: group.FullPath, Warnings: warnings}, nil
}
