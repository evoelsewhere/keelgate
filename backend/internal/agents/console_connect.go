package agents

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/check"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	slackintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// Connecting Slack, GitLab, Plane, Atlassian and ServiceNow with a form. A setup reserves
// the id, and so the webhook address, before the person has the values. A
// credential is stored only after the provider accepted it.

// fieldToken is the credential field of the bot token, service account token,
// workspace token or API key.
const (
	fieldToken  = "token"
	maxClientID = 256
)

// WithConnectors adds the checks of the providers that are connected with a form.
func (s *IntegrationAuthoring) WithConnectors(connectors map[string]integrations.ConsoleConnector) *IntegrationAuthoring {
	s.connectors = connectors
	return s
}

// setupValues are what a person copies to the provider.
type setupValues struct {
	WebhookURL  string `json:"webhook_url"`
	CallbackURL string `json:"callback_url"`
	// Manifest and CreateURL are Slack's: the app's manifest, and the page that creates the app from it.
	Manifest  string `json:"manifest,omitempty"`
	CreateURL string `json:"create_url,omitempty"`
}

func (s *IntegrationAuthoring) setupValues(provider, id, name string) (setupValues, error) {
	out := setupValues{
		WebhookURL:  s.cfg.APIURL + "/api/v1/webhooks/" + id,
		CallbackURL: s.cfg.ConsoleURL + "/api/integration-links/callback",
	}
	if provider != slackintegration.Provider {
		return out, nil
	}
	manifest, err := slackintegration.Manifest(s.cfg.Product.ProductName()+" "+name, out.WebhookURL, out.CallbackURL)
	if err != nil {
		return out, fmt.Errorf("encode the slack manifest: %w", err)
	}
	out.Manifest, out.CreateURL = manifest, slackintegration.CreateAppURL(manifest)
	return out, nil
}

// ProviderSetup is the answer of the start of a setup.
type ProviderSetup struct {
	Setup
	setupValues
}

// StartProviderSetup reserves the id of an integration of a provider with a form.
func (s *IntegrationAuthoring) StartProviderSetup(ctx context.Context, tenantID, principalID, provider, name string) (ProviderSetup, error) {
	var none ProviderSetup
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	if _, ok := providerForms[provider]; !ok {
		return none, ErrSetupNotFound
	}
	if err := checkIntegrationName(name); err != nil {
		return none, err
	}
	if err := s.store.DeleteExpiredSetups(ctx, tenantID); err != nil {
		return none, err
	}
	rows, err := s.store.TenantResources(ctx, tenantID)
	if err != nil {
		return none, err
	}
	if err = s.checkFree(tenantID, name, "", rows); err != nil {
		return none, err
	}
	id := uuid.NewString()
	values, err := s.setupValues(provider, id, name)
	if err != nil {
		return none, err
	}
	st, err := s.store.InsertSetup(ctx, integrationSetup{
		ID: id, TenantID: tenantID, PrincipalID: principalID, Provider: provider, Name: name,
		ExpiresAt: s.now().Add(installTTL).UTC(),
	})
	if errors.Is(err, errSetupNameTaken) {
		return none, conflictf("the name %q is used by a setup that is not finished", name)
	}
	if err != nil {
		return none, err
	}
	return ProviderSetup{
		Setup: Setup{
			ID: st.ID, Provider: provider, Name: st.Name, Stage: stageCreated, ExpiresAt: st.ExpiresAt, CreatedAt: st.CreatedAt,
		},
		setupValues: values,
	}, nil
}

// ProviderForm is the form of a finish. Each provider reads the fields it has.
type ProviderForm struct {
	DisplayName string `json:"display_name"`
	// Address is the origin of a self-hosted GitLab or Plane, "" for their clouds.
	Address       string           `json:"address"`
	Group         string           `json:"group"`
	Workspace     string           `json:"workspace"`
	Site          string           `json:"site"`
	Token         secretbox.Secret `json:"token"`
	WebhookSecret secretbox.Secret `json:"webhook_secret"`
	// ClientID and ClientSecret of account linking are optional, and come together.
	ClientID     string           `json:"client_id"`
	ClientSecret secretbox.Secret `json:"client_secret"`
	// Tools and Feedback are on unless the form turns them off.
	Tools    *bool `json:"tools"`
	Feedback *bool `json:"feedback"`
}

// connectValues are the values of a form, in the form they are stored in.
type connectValues struct {
	displayName, address, account, clientID string
	// credentials maps a sealed field to its value.
	credentials     map[string]string
	tools, feedback bool
}

func malformed(field string) error {
	return &integrations.CheckError{Field: field, Reason: integrations.ReasonMalformed}
}

// printable reports whether v is non-empty visible ASCII of at most maxLen bytes.
func printable(v string, maxLen int) bool {
	return v != "" && len(v) <= maxLen && strings.IndexFunc(v, func(r rune) bool { return r <= ' ' || r > '~' }) < 0
}

// read checks the form of each value before the provider is asked anything.
func (p providerForm) read(req ProviderForm) (connectValues, error) {
	out := connectValues{
		displayName: strings.TrimSpace(req.DisplayName), clientID: strings.TrimSpace(req.ClientID),
		credentials: map[string]string{},
		tools:       req.Tools == nil || *req.Tools, feedback: req.Feedback == nil || *req.Feedback,
	}
	if len(out.displayName) > maxDisplayName || strings.IndexFunc(out.displayName, unicode.IsControl) >= 0 {
		return out, malformed(integrations.FieldDisplayName)
	}
	var err error
	if out.address, err = p.address(req.Address); err != nil {
		return out, err
	}
	if p.account != nil {
		if out.account = p.account(req); out.account == "" {
			return out, malformed(p.accountField)
		}
	}
	token := strings.TrimSpace(req.Token.Reveal())
	if !printable(token, check.MaxCredentialSize) {
		return out, malformed(integrations.FieldToken)
	}
	out.credentials[fieldToken] = token
	if p.webhookSecret != nil {
		webhookSecret := strings.TrimSpace(req.WebhookSecret.Reveal())
		if !p.webhookSecret(webhookSecret) {
			return out, malformed(integrations.FieldWebhookSecret)
		}
		out.credentials[fieldWebhookSecret] = webhookSecret
	}
	if p.setClient != nil {
		if !printable(out.clientID, maxClientID) {
			return out, malformed(integrations.FieldClientID)
		}
		return out, nil
	}
	clientSecret, err := clientCredential(out.clientID, req.ClientSecret)
	if err != nil {
		return out, err
	}
	if clientSecret != "" {
		out.credentials[fieldClientSecret] = clientSecret
	}
	return out, nil
}

// clientCredential checks the sign-in client of account linking. Both empty is none.
func clientCredential(clientID string, secret secretbox.Secret) (string, error) {
	value := strings.TrimSpace(secret.Reveal())
	switch {
	case clientID == "" && value == "":
		return "", nil
	case !printable(clientID, maxClientID):
		return "", malformed(integrations.FieldClientID)
	case !printable(value, check.MaxCredentialSize):
		return "", malformed(integrations.FieldClientSecret)
	}
	return value, nil
}

// Connected is the answer of the finish of a form.
type Connected struct {
	Finished
	// Warnings name what a feature lacks. The integration is saved all the same.
	Warnings []integrations.CheckWarning `json:"warnings"`
}

// FinishProviderSetup tests the form's values with the provider and creates the
// integration. Only the person who started the setup may. A setup that is
// already an integration answers with it.
func (s *IntegrationAuthoring) FinishProviderSetup(ctx context.Context, tenantID, principalID, provider, id string, req ProviderForm) (Connected, error) {
	var none Connected
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	form, ok := providerForms[provider]
	connector := s.connectors[provider]
	if _, err := uuid.Parse(id); err != nil || !ok || connector == nil {
		return none, ErrSetupNotFound
	}
	setup, err := s.store.GetSetup(ctx, tenantID, id)
	if errors.Is(err, ErrSetupNotFound) {
		return s.alreadyConnected(ctx, tenantID, provider, id)
	}
	if err != nil {
		return none, err
	}
	if setup.Provider != provider || setup.PrincipalID != principalID {
		return none, ErrSetupNotFound
	}
	values, err := form.read(req)
	if err != nil {
		return none, err
	}
	// The provider is asked outside the transaction, which locks the setup row.
	account, err := connector.CheckConsole(ctx, integrations.ConsoleInput{
		Address: values.address, Account: values.account, Token: values.credentials[fieldToken],
		ClientID: values.clientID, Tools: values.tools, AccountLinking: form.setClient == nil && values.clientID != "",
	})
	if err != nil {
		return none, err
	}

	return s.createFromForm(ctx, principalID, form, setup, values, account)
}

// createFromForm stores the checked values as the integration of the setup.
func (s *IntegrationAuthoring) createFromForm(ctx context.Context, principalID string, form providerForm, setup integrationSetup,
	values connectValues, account integrations.ConsoleAccount,
) (Connected, error) {
	var none Connected
	tenantID, provider, id := setup.TenantID, setup.Provider, setup.ID
	created, err := s.store.CreateFromSetup(ctx, tenantID, id,
		func(_ context.Context, st integrationSetup, others []consoleResource) (consoleResource, error) {
			if st.Provider != provider || st.PrincipalID != principalID {
				return consoleResource{}, ErrSetupNotFound
			}
			return s.formResource(principalID, form, st, values, account, others)
		})
	switch {
	case errors.Is(err, ErrSetupNotFound):
		// Another finish came first, or the setup was cancelled.
		return s.alreadyConnected(ctx, tenantID, provider, id)
	case errors.Is(err, errResourceNameTaken):
		return none, conflictf("the name %q is already used by an integration of this tenant", setup.Name)
	case err != nil:
		return none, err
	}
	finished, err := s.connected(ctx, tenantID, created.Name)
	return Connected{Finished: finished, Warnings: warningsOf(account.Warnings)}, err
}

func warningsOf(w []integrations.CheckWarning) []integrations.CheckWarning {
	return slices.Concat([]integrations.CheckWarning{}, w)
}

// alreadyConnected answers for a setup that is gone.
func (s *IntegrationAuthoring) alreadyConnected(ctx context.Context, tenantID, provider, id string) (Connected, error) {
	row, err := s.store.IntegrationByID(ctx, tenantID, id)
	if errors.Is(err, ErrIntegrationNotFound) {
		return Connected{}, ErrSetupNotFound
	}
	if err != nil {
		return Connected{}, err
	}
	spec, err := specOf[v1.IntegrationSpec](row)
	if err != nil {
		return Connected{}, err
	}
	if spec.Provider != provider {
		return Connected{}, ErrSetupNotFound
	}
	finished, err := s.connected(ctx, tenantID, row.Name)
	return Connected{Finished: finished, Warnings: warningsOf(row.Details.Warnings)}, err
}

// formResource is the integration a form becomes, with its credentials sealed.
func (s *IntegrationAuthoring) formResource(principalID string, form providerForm, st integrationSetup, v connectValues,
	account integrations.ConsoleAccount, others []consoleResource,
) (consoleResource, error) {
	var none consoleResource
	if err := s.checkFree(st.TenantID, st.Name, "", others); err != nil {
		return none, err
	}
	app := consoleApp{
		Account: account.ID, AccountName: account.Name, CloudID: account.CloudID, Address: v.address,
		ClientID: v.clientID, Warnings: account.Warnings,
	}
	spec := form.spec(app)
	spec.Provider = st.Provider
	spec.DisplayName = v.displayName
	if spec.DisplayName == "" {
		spec.DisplayName = truncateRunes(app.label(), maxDisplayName)
	}
	if !v.tools {
		spec.Tools = &v1.IntegrationTools{Enabled: &v.tools}
	}
	if !v.feedback {
		spec.Feedback = &v1.IntegrationFeedback{Enabled: &v.feedback}
	}
	if app.ClientID != "" && form.setClient == nil {
		spec.AccountLinking = accountLinking(app.ClientID)
	}
	raw, err := s.encodeSpec(st.Name, spec)
	if err != nil {
		return none, err
	}
	if conn, projects := projectedConnection(spec); projects {
		if err = checkConnectionFree(s.cfg.ConnectionsPath, others, st.TenantID, "", conn); err != nil {
			return none, err
		}
	}
	sealed := map[string]string{}
	for field, value := range v.credentials {
		if sealed[field], err = s.seal(st.TenantID, st.Name, field, []byte(value)); err != nil {
			return none, err
		}
	}
	return consoleResource{
		ID: st.ID, TenantID: st.TenantID, Kind: v1.KindIntegration, Name: st.Name, Spec: raw, Details: app,
		Sealed: sealed, CreatedBy: principalID, UpdatedBy: principalID,
	}, nil
}

// truncateRunes bounds a name the provider chose.
func truncateRunes(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}

// replacement is what a change of a form's credentials writes.
type replacement struct {
	credentials map[string]string
	clientID    string
	// account is set when a new token was checked.
	account *integrations.ConsoleAccount
}

// setFormCredentials replaces credentials of a provider with a form. A new
// token passes the same check, and must be of the same account.
func (s *IntegrationAuthoring) setFormCredentials(ctx context.Context, principalID string, form providerForm,
	row consoleResource, spec v1.IntegrationSpec, req CredentialUpdate,
) (Integration, error) {
	var none Integration
	// A stale change is refused before the provider is asked.
	if req.Version > 0 && row.Version != req.Version {
		return none, ErrIntegrationVersion
	}
	r, err := s.newFormCredentials(ctx, form, row, spec, req)
	if err != nil {
		return none, err
	}
	tenantID, name := row.TenantID, row.Name
	_, err = s.store.UpdateIntegration(ctx, tenantID, name, req.Version, func(before consoleResource) (consoleResource, []string, error) {
		after := before
		after.Sealed = maps.Clone(before.Sealed)
		for field, value := range r.credentials {
			sealed, sealErr := s.seal(tenantID, name, field, []byte(value))
			if sealErr != nil {
				return before, nil, sealErr
			}
			after.Sealed[field] = sealed
		}
		changed := []string{changedCredential}
		if r.account != nil {
			after.Details.Warnings = r.account.Warnings
		}
		if r.clientID != "" {
			next, specErr := specOf[v1.IntegrationSpec](before)
			if specErr != nil {
				return before, nil, specErr
			}
			after.Details.ClientID = r.clientID
			if form.setClient != nil {
				form.setClient(&next, r.clientID)
			} else {
				// A new client turns account linking on.
				if next.AccountLinking == nil {
					changed = append(changed, "account_linking")
				}
				next.AccountLinking = accountLinking(r.clientID)
			}
			if after.Spec, specErr = s.encodeSpec(name, next); specErr != nil {
				return before, nil, specErr
			}
		}
		after.UpdatedBy = principalID
		return after, changed, nil
	})
	if err != nil {
		return none, err
	}
	return s.reader.Get(ctx, tenantID, name)
}

func (s *IntegrationAuthoring) newFormCredentials(ctx context.Context, form providerForm, row consoleResource,
	spec v1.IntegrationSpec, req CredentialUpdate,
) (replacement, error) {
	if form.setClient != nil {
		return s.newSignInClient(ctx, form, row, spec, req)
	}
	out := replacement{credentials: map[string]string{}, clientID: strings.TrimSpace(req.ClientID)}
	token := strings.TrimSpace(req.Token.Reveal())
	webhookSecret := strings.TrimSpace(req.WebhookSecret.Reveal())
	clientSecret, err := clientCredential(out.clientID, req.ClientSecret)
	switch {
	case err != nil:
		return out, err
	case req.PrivateKey.Reveal() != "":
		return out, invalidf("this integration takes no private_key")
	case req.Version <= 0 || (token == "" && webhookSecret == "" && clientSecret == ""):
		return out, invalidf("version and token, webhook_secret or client_id with client_secret are required")
	}
	if clientSecret != "" {
		out.credentials[fieldClientSecret] = clientSecret
	}
	if webhookSecret != "" {
		if !form.webhookSecret(webhookSecret) {
			return out, malformed(integrations.FieldWebhookSecret)
		}
		out.credentials[fieldWebhookSecret] = webhookSecret
	}
	if token == "" {
		return out, nil
	}
	if !printable(token, check.MaxCredentialSize) {
		return out, malformed(integrations.FieldToken)
	}
	account, err := s.checkSameAccount(ctx, form, row, spec, token, "")
	if err != nil {
		return out, err
	}
	out.credentials[fieldToken], out.account = token, &account
	return out, nil
}

// newSignInClient reads the new secret of the client a provider signs in with,
// and its new id when the client is another one.
func (s *IntegrationAuthoring) newSignInClient(ctx context.Context, form providerForm, row consoleResource,
	spec v1.IntegrationSpec, req CredentialUpdate,
) (replacement, error) {
	out := replacement{credentials: map[string]string{}, clientID: cmp.Or(strings.TrimSpace(req.ClientID), row.Details.ClientID)}
	token := strings.TrimSpace(req.Token.Reveal())
	switch {
	case req.PrivateKey.Reveal() != "" || req.WebhookSecret.Reveal() != "" || req.ClientSecret.Reveal() != "":
		return out, invalidf("this integration takes only token, with client_id for another client")
	case req.Version <= 0 || token == "":
		return out, invalidf("version and token are required")
	case !printable(token, check.MaxCredentialSize):
		return out, malformed(integrations.FieldToken)
	case !printable(out.clientID, maxClientID):
		return out, malformed(integrations.FieldClientID)
	}
	account, err := s.checkSameAccount(ctx, form, row, spec, token, out.clientID)
	if err != nil {
		return out, err
	}
	out.credentials[fieldToken], out.account = token, &account
	return out, nil
}

// checkSameAccount tests a new token and refuses one of another workspace,
// group or site.
func (s *IntegrationAuthoring) checkSameAccount(ctx context.Context, form providerForm, row consoleResource,
	spec v1.IntegrationSpec, token, clientID string,
) (integrations.ConsoleAccount, error) {
	var none integrations.ConsoleAccount
	connector := s.connectors[spec.Provider]
	if connector == nil {
		return none, fmt.Errorf("no check for the provider %q", spec.Provider)
	}
	different := &integrations.CheckError{Field: integrations.FieldToken, Reason: integrations.ReasonDifferentAccount}
	in := integrations.ConsoleInput{
		Address: row.Details.Address, Token: token, ClientID: clientID, Tools: toolsEnabled(spec), AccountLinking: spec.AccountLinking != nil,
	}
	if form.account != nil {
		in.Account = row.Details.Account
	}
	account, err := connector.CheckConsole(ctx, in)
	var refused *integrations.CheckError
	// The stored account was asked for, so a token that finds nothing there is of another.
	if errors.As(err, &refused) && refused.Reason == integrations.ReasonNotFound && refused.Field == form.accountField {
		return none, different
	}
	if err != nil {
		return none, err
	}
	if account.ID != row.Details.Account || account.CloudID != row.Details.CloudID {
		return none, different
	}
	return account, nil
}
