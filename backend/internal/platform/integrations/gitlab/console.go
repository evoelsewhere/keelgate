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
	token, err := c.checkToken(ctx, in)
	if err != nil {
		return none, err
	}
	group, status, err := c.client.ReadGroup(ctx, apiOrigin(in.Address), in.Token, in.Account)
	switch {
	case status == http.StatusUnauthorized:
		return none, refusal(integrations.FieldToken, integrations.ReasonInvalidCredential)
	// GitLab hides a group from a token with no access behind either status.
	case status == http.StatusNotFound, status == http.StatusForbidden:
		return none, refusal(integrations.FieldGroup, integrations.ReasonNotFound)
	case err != nil:
		return none, refusal(transportField(in), httpclient.CheckFailure(status, err))
	// The path goes into the resource, so only the one that was asked for is taken.
	case !strings.EqualFold(group.FullPath, in.Account) || !groupPattern.MatchString(group.FullPath):
		return none, refusal(integrations.FieldGroup, integrations.ReasonNotFound)
	}
	return integrations.ConsoleAccount{ID: group.FullPath, Name: group.FullPath, Warnings: scopeWarnings(token.Scopes, in.Tools)}, nil
}

// checkToken reads the token's own record and refuses one that cannot work.
func (c *Connector) checkToken(ctx context.Context, in integrations.ConsoleInput) (gitlabclient.Token, error) {
	token, status, err := c.client.TokenSelf(ctx, apiOrigin(in.Address), in.Token)
	switch {
	case status == http.StatusUnauthorized:
		return token, refusal(integrations.FieldToken, integrations.ReasonInvalidCredential)
	case status == http.StatusForbidden:
		return token, refusal(integrations.FieldToken, integrations.ReasonMissingScope, scopeReadAPI)
	case status == http.StatusNotFound:
		return token, refusal(transportField(in), integrations.ReasonNotFound)
	case err != nil:
		return token, refusal(transportField(in), httpclient.CheckFailure(status, err))
	}
	if day, parseErr := time.Parse(time.DateOnly, token.ExpiresAt); parseErr == nil && !c.now().UTC().Before(day) {
		return token, refusal(integrations.FieldToken, integrations.ReasonExpired)
	}
	if token.Revoked || !token.Active {
		return token, refusal(integrations.FieldToken, integrations.ReasonInvalidCredential)
	}
	if !slices.ContainsFunc(token.Scopes, func(s string) bool { return s == scopeGranular || s == scopeAPI || s == scopeReadAPI }) {
		return token, refusal(integrations.FieldToken, integrations.ReasonMissingScope, scopeAPI)
	}
	return token, nil
}

// scopeWarnings names what a legacy token lacks. A fine-grained one has no scopes to compare.
func scopeWarnings(have []string, tools bool) []integrations.CheckWarning {
	if slices.Contains(have, scopeGranular) {
		return nil
	}
	wanted := []string{scopeAPI, scopeWriteRepo}
	if !slices.Contains(have, scopeWriteRepo) {
		wanted = append(wanted, scopeReadRepo)
	}
	if tools {
		wanted = append(wanted, scopeMCP)
	}
	return integrations.MissingScopes(integrations.FieldToken, have, wanted)
}

// transportField is what a call that reaches nothing is about: the address when one was typed.
func transportField(in integrations.ConsoleInput) string {
	if in.Address != "" {
		return integrations.FieldAddress
	}
	return integrations.FieldToken
}

func refusal(field, reason string, scopes ...string) error {
	return &integrations.CheckError{Field: field, Reason: reason, Scopes: scopes}
}
