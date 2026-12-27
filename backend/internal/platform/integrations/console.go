package integrations

import (
	"context"
	"slices"
	"strings"
)

// The reasons a value of the console's form is refused. The list is fixed: the
// console words each one, and no text of a provider is passed on.
const (
	ReasonInvalidCredential = "invalid_credential"
	ReasonMissingScope      = "missing_scope"
	ReasonNotFound          = "not_found"
	ReasonWrongKind         = "wrong_kind"
	ReasonExpired           = "expired"
	ReasonAddressRefused    = "address_refused"
	ReasonUnreachable       = "unreachable"
	ReasonTimeout           = "timeout"
	ReasonRateLimited       = "rate_limited"
	ReasonMalformed         = "malformed"
	// ReasonDifferentAccount is a new credential of another workspace, group or site.
	ReasonDifferentAccount = "different_account"
)

// The fields of the console's forms that a refusal can name.
const (
	FieldAddress       = "address"
	FieldGroup         = "group"
	FieldWorkspace     = "workspace"
	FieldSite          = "site"
	FieldToken         = "token"
	FieldWebhookSecret = "webhook_secret"
	FieldClientID      = "client_id"
	FieldClientSecret  = "client_secret"
	FieldDisplayName   = "display_name"
)

// CheckError refuses one value of the form.
type CheckError struct {
	Field  string
	Reason string
	// Scopes are the missing ones of ReasonMissingScope.
	Scopes []string
}

func (e *CheckError) Error() string {
	msg := e.Field + ": " + e.Reason
	if len(e.Scopes) > 0 {
		msg += " (" + strings.Join(e.Scopes, ", ") + ")"
	}
	return msg
}

// CheckWarning is something a feature lacks and the integration works without.
type CheckWarning struct {
	Code   string   `json:"code"`
	Field  string   `json:"field"`
	Scopes []string `json:"scopes,omitempty"`
}

// MissingScopes returns the warning for the wanted scopes that have does not
// hold, or nil.
func MissingScopes(field string, have, wanted []string) []CheckWarning {
	missing := Without(wanted, have)
	if len(missing) == 0 {
		return nil
	}
	return []CheckWarning{{Code: ReasonMissingScope, Field: field, Scopes: missing}}
}

// Without returns the entries of wanted that have does not hold.
func Without(wanted, have []string) []string {
	var out []string
	for _, s := range wanted {
		if !slices.Contains(have, s) {
			out = append(out, s)
		}
	}
	return out
}

// ConsoleInput is what a ConsoleConnector checks. Its values have the right form.
type ConsoleInput struct {
	// Address is the origin of a self-hosted system, or "" for the hosted one.
	Address string
	// Account is the group path, workspace slug or site host, or "" for a
	// provider that names the account of the token itself.
	Account string
	Token   string
	// ClientID is the OAuth client that Token is the secret of, for a provider that signs in with one.
	ClientID string
	// Tools and AccountLinking say which features need their scopes.
	Tools          bool
	AccountLinking bool
}

// ConsoleAccount is the outside account the credential belongs to, as the
// provider reports it.
type ConsoleAccount struct {
	// ID is the Slack team id, the GitLab group path, the Plane workspace slug
	// or the host of the Atlassian site or ServiceNow instance.
	ID   string
	Name string
	// CloudID is set for Atlassian only.
	CloudID  string
	Warnings []CheckWarning
}

// ConsoleConnector checks the values a person typed into the console's form
// against the provider, before anything is saved. Its error is a *CheckError.
type ConsoleConnector interface {
	CheckConsole(ctx context.Context, in ConsoleInput) (ConsoleAccount, error)
}
