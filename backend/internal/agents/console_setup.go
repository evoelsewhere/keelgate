package agents

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/check"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// Connecting GitHub in the console with the App manifest flow.

const (
	// setupTTL is how long a person has to create the App on GitHub.
	setupTTL = time.Hour
	// installTTL is how long an organization owner has to approve the installation.
	installTTL = 7 * 24 * time.Hour
	// exchangeTimeout bounds the exchange of a code once the state is used. It
	// does not end with the request: GitHub gives the credentials only once.
	exchangeTimeout = 30 * time.Second
	// maxAppName is GitHub's limit of an App name.
	maxAppName = 34

	maxIntegrationName = 52
	maxDisplayName     = 128
	maxPrivateKey      = 16 << 10
	minWebhookSecret   = 16
	maxWebhookSecret   = 256
	maxCommentToken    = 1 << 10

	// The credential fields of a console GitHub integration.
	fieldPrivateKey    = "private-key"
	fieldWebhookSecret = "webhook-secret"
	fieldClientSecret  = "client-secret"
	fieldCommentToken  = "comment-token"
	// consoleSecretName is the Secret name of every reference in a console spec.
	consoleSecretName = "console"

	// changedCredential marks a rotation in the changed fields of an event.
	changedCredential = "credential_updated_at"

	stageCreated    = "created"
	stageAppCreated = "app_created"

	githubProvider = "github"
)

var (
	// ErrSetupNotFound is one answer for a setup that is unknown, expired, used
	// or of another tenant or person.
	ErrSetupNotFound = errors.New("this setup is unknown, expired or already used; start again")
	// ErrIntegrationVersion refuses a change of an integration that changed since it was read.
	ErrIntegrationVersion = errors.New("the integration changed since it was read; reload it and try again")
	// ErrIntegrationDeclared refuses a change of an integration declared in a file.
	ErrIntegrationDeclared = errors.New("this integration is declared in a file; change the file instead")
	// ErrGitHubUnreachable is a GitHub call with no usable answer.
	ErrGitHubUnreachable = errors.New("GitHub did not answer; try again")
)

// IntegrationRefusal is a write refused for a reason the person can act on.
type IntegrationRefusal struct {
	// Conflict is set when the refusal is about what something else holds.
	Conflict bool
	Message  string
}

func (e *IntegrationRefusal) Error() string { return e.Message }

func conflictf(format string, args ...any) error {
	return &IntegrationRefusal{Conflict: true, Message: fmt.Sprintf(format, args...)}
}

func invalidf(format string, args ...any) error {
	return &IntegrationRefusal{Message: fmt.Sprintf(format, args...)}
}

var (
	integrationNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	githubLoginPattern     = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	appSlugPattern         = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)
)

// githubPermission is one permission of the App the console creates.
type githubPermission struct {
	Name  string `json:"name"`
	Level string `json:"level"`
}

var appPermissions = []githubPermission{
	{"metadata", "read"}, {"contents", "write"}, {"pull_requests", "write"}, {"issues", "write"},
	{"statuses", "write"}, {"checks", "read"}, {"actions", "read"},
}

var appEvents = []string{
	"push", "issues", "issue_comment", "pull_request", "pull_request_review", "pull_request_review_comment", "workflow_run",
}

func permissionMap() map[string]string {
	out := make(map[string]string, len(appPermissions))
	for _, p := range appPermissions {
		out[p.Name] = p.Level
	}
	return out
}

// appManifest is the GitHub App the browser posts to GitHub.
type appManifest struct {
	Name           string   `json:"name"`
	URL            string   `json:"url"`
	Public         bool     `json:"public"`
	RedirectURL    string   `json:"redirect_url"`
	SetupURL       string   `json:"setup_url"`
	CallbackURLs   []string `json:"callback_urls"`
	HookAttributes struct {
		URL string `json:"url"`
	} `json:"hook_attributes"`
	DefaultPermissions map[string]string `json:"default_permissions"`
	DefaultEvents      []string          `json:"default_events"`
}

// consoleIntegrationStore is what the authoring of integrations needs of the rows.
type consoleIntegrationStore interface {
	ListIntegrations(ctx context.Context, tenantID string) ([]consoleResource, error)
	TenantResources(ctx context.Context, tenantID string) ([]consoleResource, error)
	GetIntegration(ctx context.Context, tenantID, name string) (consoleResource, error)
	IntegrationByID(ctx context.Context, tenantID, id string) (consoleResource, error)
	DeleteExpiredSetups(ctx context.Context, tenantID string) error
	ListSetups(ctx context.Context, tenantID string) ([]integrationSetup, error)
	GetSetup(ctx context.Context, tenantID, id string) (integrationSetup, error)
	InsertSetup(ctx context.Context, st integrationSetup) (integrationSetup, error)
	ClaimSetup(ctx context.Context, stateHash, tenantID, principalID string) (integrationSetup, error)
	CompleteSetup(ctx context.Context, tenantID, id string, app consoleApp, sealed map[string]string, expires time.Time) error
	DeleteSetup(ctx context.Context, tenantID, id, principalID string) error
	CreateFromSetup(ctx context.Context, tenantID, id string,
		build func(ctx context.Context, st integrationSetup, others []consoleResource) (consoleResource, error)) (consoleResource, error)
	UpdateIntegration(ctx context.Context, tenantID, name string, version int64,
		decide func(consoleResource) (consoleResource, []string, error)) (consoleResource, error)
	DeleteIntegration(ctx context.Context, tenantID, name string) error
}

// githubApps is what the authoring of integrations asks GitHub.
type githubApps interface {
	ConvertManifest(ctx context.Context, code string) (ghclient.AppConversion, error)
	GetApp(ctx context.Context, appJWT string) (ghclient.App, error)
	ListAppInstallations(ctx context.Context, appJWT string) ([]ghclient.AppInstallation, error)
	GetTokenUser(ctx context.Context, token string) (ghclient.User, error)
}

// IntegrationAuthoringConfig is the addresses and files the authoring works with.
type IntegrationAuthoringConfig struct {
	// ConsoleURL and APIURL are the public addresses of the console and the API, with no trailing slash.
	ConsoleURL, APIURL string
	// GitHubWebURL and GitHubAPIURL are GitHub's addresses. A request cannot change them.
	GitHubWebURL, GitHubAPIURL string
	// Product names the GitHub App after the product name of the moment.
	Product productNamer
	// The registry files whose names a console integration must not take.
	IntegrationsPath, ConnectionsPath, MCPServersPath string
}

// IntegrationAuthoring connects, changes and disconnects the integrations made in the console.
type IntegrationAuthoring struct {
	store   consoleIntegrationStore
	github  githubApps
	box     *secretbox.Box
	tenants authoringSwitch
	reader  *IntegrationService
	files   integrationFiles
	cfg     IntegrationAuthoringConfig
	logger  logging.Logger
	now     func() time.Time
	// connectors check the forms of the providers but GitHub.
	connectors map[string]integrations.ConsoleConnector
}

// NewIntegrationAuthoring returns the authoring service. reader serves the
// integration a write answers with.
func NewIntegrationAuthoring(store consoleIntegrationStore, github githubApps, box *secretbox.Box, tenants authoringSwitch,
	reader *IntegrationService, cfg IntegrationAuthoringConfig, logger logging.Logger,
) *IntegrationAuthoring {
	return &IntegrationAuthoring{
		store: store, github: github, box: box, tenants: tenants, reader: reader, cfg: cfg, logger: logger, now: time.Now,
		files: integrationFiles{Integrations: cfg.IntegrationsPath, Connections: cfg.ConnectionsPath, MCPServers: cfg.MCPServersPath},
	}
}

// StartReaper deletes expired setups and their credentials until ctx ends.
// Every start and list also deletes those of its tenant.
func (s *IntegrationAuthoring) StartReaper(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.store.DeleteExpiredSetups(ctx, ""); err != nil {
				s.logger.Error(ctx, "integration setup reaper failed", logging.Field{Key: "error", Value: err.Error()})
			}
		}
	}
}

func (s *IntegrationAuthoring) writable(tenantID string) error {
	if !s.tenants.APIAuthoringEnabled(tenantID) {
		return declarative.ErrAPIAuthoringDisabled
	}
	return nil
}

// SetupStart is what the browser needs to post the manifest to GitHub.
type SetupStart struct {
	ID          string             `json:"id"`
	GitHubURL   string             `json:"github_url"`
	Manifest    string             `json:"manifest"`
	State       string             `json:"state"`
	Permissions []githubPermission `json:"permissions"`
	ExpiresAt   time.Time          `json:"expires_at"`
}

// StartSetup begins connecting GitHub. organization is empty for the person's own account.
func (s *IntegrationAuthoring) StartSetup(ctx context.Context, tenantID, principalID, name, organization string) (SetupStart, error) {
	var none SetupStart
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	if err := checkIntegrationName(name); err != nil {
		return none, err
	}
	if organization != "" && !githubLoginPattern.MatchString(organization) {
		return none, invalidf("organization must be a GitHub organization name")
	}
	if err := s.store.DeleteExpiredSetups(ctx, tenantID); err != nil {
		return none, err
	}
	rows, err := s.store.TenantResources(ctx, tenantID)
	if err != nil {
		return none, err
	}
	if err = s.checkFree(tenantID, name, organization, rows); err != nil {
		return none, err
	}

	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return none, fmt.Errorf("make the state of a setup: %w", err)
	}
	state := base64.RawURLEncoding.EncodeToString(raw)
	setup, err := s.store.InsertSetup(ctx, integrationSetup{
		ID: uuid.NewString(), TenantID: tenantID, PrincipalID: principalID, Provider: githubProvider,
		Name: name, Organization: organization,
		StateHash: hashState(state), ExpiresAt: s.now().Add(setupTTL).UTC(),
	})
	if errors.Is(err, errSetupNameTaken) {
		return none, conflictf("the name %q is used by a setup that is not finished", name)
	}
	if err != nil {
		return none, err
	}

	manifest, err := json.Marshal(s.manifest(setup.ID, organization))
	if err != nil {
		return none, fmt.Errorf("encode the app manifest: %w", err)
	}
	target := s.cfg.GitHubWebURL + "/settings/apps/new"
	if organization != "" {
		target = s.cfg.GitHubWebURL + "/organizations/" + url.PathEscape(organization) + "/settings/apps/new"
	}
	return SetupStart{
		ID: setup.ID, GitHubURL: target + "?" + url.Values{"state": {state}}.Encode(), Manifest: string(manifest),
		State: state, Permissions: appPermissions, ExpiresAt: setup.ExpiresAt,
	}, nil
}

func checkIntegrationName(name string) error {
	// "setups" is a route under /integrations, so an integration of that name could not be read.
	if !integrationNamePattern.MatchString(name) || len(name) > maxIntegrationName || name == "setups" {
		return invalidf("name must be at most %d lower-case letters, digits and hyphens, and not \"setups\"", maxIntegrationName)
	}
	return nil
}

// checkFree refuses a taken name, and a taken GitHub owner when owner is known.
func (s *IntegrationAuthoring) checkFree(tenantID, name, owner string, rows []consoleResource) error {
	if err := rowHoldsName(rows, name); err != nil {
		return err
	}
	if err := s.files.checkNameFree(tenantID, name); err != nil {
		return err
	}
	if owner == "" {
		return nil
	}
	if err := s.files.checkOwnerFree(tenantID, owner, rows); err != nil {
		return err
	}
	return s.checkHostFree(owner, rows)
}

// checkHostFree refuses a GitHub account whose connection the egress gateway
// could not tell from a connection added in the console.
func (s *IntegrationAuthoring) checkHostFree(owner string, rows []consoleResource) error {
	mine, _ := projectedConnection(s.githubSpec(consoleApp{Owner: owner}, 1))
	for _, r := range rows {
		if r.Kind != v1.KindConnection {
			continue
		}
		spec, err := specOf[v1.ConnectionSpec](r)
		if err != nil {
			return err
		}
		if check.ConnectionsConflict(mine, spec) {
			return conflictf("the connection %q already serves the host of this GitHub account", r.Name)
		}
	}
	return nil
}

func hashState(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

func (s *IntegrationAuthoring) manifest(setupID, organization string) appManifest {
	m := appManifest{
		Name: s.appName(organization), URL: s.cfg.ConsoleURL, Public: false,
		RedirectURL:        s.cfg.ConsoleURL + "/integrations/github/created",
		SetupURL:           s.cfg.ConsoleURL + "/integrations/github/installed/" + setupID,
		CallbackURLs:       []string{s.cfg.ConsoleURL + "/api/integration-links/callback"},
		DefaultPermissions: permissionMap(), DefaultEvents: appEvents,
	}
	m.HookAttributes.URL = s.cfg.APIURL + "/api/v1/webhooks/" + setupID
	return m
}

// appName is "<product>-<organization or console host>", within GitHub's limit.
func (s *IntegrationAuthoring) appName(organization string) string {
	owner := organization
	if owner == "" {
		if u, err := url.Parse(s.cfg.ConsoleURL); err == nil {
			owner = u.Hostname()
		}
	}
	name := []rune(strings.Join(strings.Fields(strings.ToLower(s.cfg.Product.ProductName())), "-") + "-" + owner)
	if len(name) > maxAppName {
		name = name[:maxAppName]
	}
	return strings.TrimRight(string(name), "-.")
}

// Setup is an unfinished setup as the console lists it.
type Setup struct {
	ID           string    `json:"id"`
	Provider     string    `json:"provider"`
	Name         string    `json:"name"`
	Organization string    `json:"organization"`
	Stage        string    `json:"stage"`
	InstallURL   string    `json:"install_url"`
	ExpiresAt    time.Time `json:"expires_at"`
	CreatedAt    time.Time `json:"created_at"`
	// The values to copy to the provider, for a setup of a form.
	*setupValues
}

// ListSetups returns the tenant's unfinished setups. A setup with no App yet is
// only of the person who started it.
func (s *IntegrationAuthoring) ListSetups(ctx context.Context, tenantID, principalID string) ([]Setup, error) {
	if err := s.store.DeleteExpiredSetups(ctx, tenantID); err != nil {
		return nil, err
	}
	rows, err := s.store.ListSetups(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := []Setup{}
	for _, st := range rows {
		item := Setup{
			ID: st.ID, Provider: st.Provider, Name: st.Name, Organization: st.Organization, Stage: stageCreated,
			ExpiresAt: st.ExpiresAt, CreatedAt: st.CreatedAt,
		}
		switch {
		case st.App != nil:
			item.Stage, item.InstallURL = stageAppCreated, installURL(s.cfg.GitHubWebURL, st.App.Slug)
		case st.PrincipalID != principalID:
			continue
		case st.Provider != githubProvider:
			values, err := s.setupValues(st.Provider, st.ID, st.Name)
			if err != nil {
				return nil, err
			}
			item.setupValues = &values
		}
		out = append(out, item)
	}
	return out, nil
}

// CancelSetup deletes a setup and its credentials.
func (s *IntegrationAuthoring) CancelSetup(ctx context.Context, tenantID, principalID, id string) error {
	if err := s.writable(tenantID); err != nil {
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return ErrSetupNotFound
	}
	return s.store.DeleteSetup(ctx, tenantID, id, principalID)
}

// Exchanged is the answer of an exchange.
type Exchanged struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	InstallURL string `json:"install_url"`
}

// Exchange trades the code GitHub returned for the new App's credentials, for
// the person who started the setup, once.
func (s *IntegrationAuthoring) Exchange(ctx context.Context, tenantID, principalID string, state, code secretbox.Secret) (Exchanged, error) {
	var none Exchanged
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	if state.Reveal() == "" || !ghclient.ValidManifestCode(code.Reveal()) {
		return none, invalidf("state and code are required, as GitHub returned them")
	}
	// The state is used before GitHub is called, so that one code is never exchanged twice at once.
	setup, err := s.store.ClaimSetup(ctx, hashState(state.Reveal()), tenantID, principalID)
	if err != nil {
		return none, err
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), exchangeTimeout)
	defer cancel()
	app, sealed, err := s.convert(ctx, setup, code.Reveal())
	if err == nil {
		err = s.store.CompleteSetup(ctx, tenantID, setup.ID, app, sealed, s.now().Add(installTTL).UTC())
	}
	if err != nil {
		// The code is spent or lost: the person starts again.
		if delErr := s.store.DeleteSetup(ctx, tenantID, setup.ID, principalID); delErr != nil && !errors.Is(delErr, ErrSetupNotFound) {
			s.logger.Error(ctx, "failed to delete a failed integration setup",
				logging.Field{Key: "setup", Value: setup.ID}, logging.Field{Key: "error", Value: delErr.Error()})
		}
		return none, err
	}
	return Exchanged{ID: setup.ID, Name: setup.Name, InstallURL: installURL(s.cfg.GitHubWebURL, app.Slug)}, nil
}

// convert exchanges the code and seals the credentials of the App at once.
func (s *IntegrationAuthoring) convert(ctx context.Context, setup integrationSetup, code string) (consoleApp, map[string]string, error) {
	var none consoleApp
	answer, err := s.github.ConvertManifest(ctx, code)
	switch {
	case errors.Is(err, ghclient.ErrManifestCode):
		return none, nil, ErrSetupNotFound
	case err != nil:
		s.logger.Warn(ctx, "app manifest conversion failed",
			logging.Field{Key: "setup", Value: setup.ID}, logging.Field{Key: "error", Value: err.Error()})
		return none, nil, ErrGitHubUnreachable
	}
	if answer.ID <= 0 || !appSlugPattern.MatchString(answer.Slug) || !githubLoginPattern.MatchString(answer.Owner.Login) ||
		answer.ClientID == "" || answer.ClientSecret == "" || answer.WebhookSecret == "" || answer.PEM == "" {
		s.logger.Warn(ctx, "app manifest conversion gave an incomplete app", logging.Field{Key: "setup", Value: setup.ID})
		return none, nil, ErrGitHubUnreachable
	}
	app := consoleApp{AppID: answer.ID, Slug: answer.Slug, Owner: answer.Owner.Login, OwnerType: answer.Owner.Type, ClientID: answer.ClientID}
	rows, err := s.store.ListIntegrations(ctx, setup.TenantID)
	if err != nil {
		return none, nil, err
	}
	if err = s.files.checkOwnerFree(setup.TenantID, app.Owner, rows); err != nil {
		return none, nil, err
	}
	sealed := map[string]string{}
	for field, value := range map[string]string{
		fieldPrivateKey: answer.PEM, fieldWebhookSecret: answer.WebhookSecret, fieldClientSecret: answer.ClientSecret,
	} {
		if sealed[field], err = s.box.Seal(secretbox.IntegrationSetupPlace(setup.ID, field), []byte(value)); err != nil {
			return none, nil, fmt.Errorf("seal the %s of integration setup %s: %w", field, setup.ID, err)
		}
	}
	return app, sealed, nil
}

// Finished is the answer of a finish.
type Finished struct {
	// Status is connected or waiting.
	Status      string       `json:"status"`
	Integration *Integration `json:"integration,omitempty"`
}

// Finish finds the installation of the setup's App and creates the
// integration. No installation means the organization has not approved it yet.
// Any admin of the tenant may finish.
func (s *IntegrationAuthoring) Finish(ctx context.Context, tenantID, principalID, id string) (Finished, error) {
	var none Finished
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return none, ErrSetupNotFound
	}
	setup, err := s.store.GetSetup(ctx, tenantID, id)
	if errors.Is(err, ErrSetupNotFound) {
		return s.finished(ctx, tenantID, id)
	}
	if err != nil {
		return none, err
	}
	if setup.Provider != githubProvider || setup.App == nil {
		return none, ErrSetupNotFound
	}
	installation, err := s.installation(ctx, setup)
	if err != nil {
		return none, err
	}
	if installation == nil {
		return Finished{Status: "waiting"}, nil
	}

	created, err := s.store.CreateFromSetup(ctx, tenantID, id,
		func(_ context.Context, st integrationSetup, others []consoleResource) (consoleResource, error) {
			return s.resource(principalID, st, installation.ID, others)
		})
	switch {
	case errors.Is(err, ErrSetupNotFound):
		// Another finish came first, or the setup was cancelled.
		return s.finished(ctx, tenantID, id)
	case errors.Is(err, errResourceNameTaken):
		return none, conflictf("the name %q is already used by an integration of this tenant", setup.Name)
	case err != nil:
		return none, err
	}
	return s.connected(ctx, tenantID, created.Name)
}

// finished answers for a setup that is gone: connected when it became an integration.
func (s *IntegrationAuthoring) finished(ctx context.Context, tenantID, id string) (Finished, error) {
	r, err := s.store.IntegrationByID(ctx, tenantID, id)
	if errors.Is(err, ErrIntegrationNotFound) {
		return Finished{}, ErrSetupNotFound
	}
	if err != nil {
		return Finished{}, err
	}
	return s.connected(ctx, tenantID, r.Name)
}

func (s *IntegrationAuthoring) connected(ctx context.Context, tenantID, name string) (Finished, error) {
	item, err := s.reader.Get(ctx, tenantID, name)
	if err != nil {
		return Finished{}, err
	}
	return Finished{Status: "connected", Integration: &item}, nil
}

// installation returns the installation of the setup's App on its owner, or
// nil while there is none. GitHub is asked with the App's own key: the
// installation_id a browser brings back can be forged and is never read.
func (s *IntegrationAuthoring) installation(ctx context.Context, setup integrationSetup) (*ghclient.AppInstallation, error) {
	key, err := s.box.Open(secretbox.IntegrationSetupPlace(setup.ID, fieldPrivateKey), setup.Sealed[fieldPrivateKey])
	if err != nil {
		return nil, conflictf("the credentials of this setup cannot be read; cancel it and start again")
	}
	appJWT, err := ghclient.SignAppJWT(strconv.FormatInt(setup.App.AppID, 10), key, s.now())
	if err != nil {
		return nil, fmt.Errorf("sign the app jwt of integration setup %s: %w", setup.ID, err)
	}
	list, err := s.github.ListAppInstallations(ctx, appJWT)
	switch {
	case errors.Is(err, ghclient.ErrUnauthorized):
		return nil, conflictf("GitHub refused the App's key; cancel this setup and start again")
	case err != nil:
		s.logger.Warn(ctx, "list app installations failed",
			logging.Field{Key: "setup", Value: setup.ID}, logging.Field{Key: "error", Value: err.Error()})
		return nil, ErrGitHubUnreachable
	case len(list) > 1:
		return nil, conflictf("the App has more than one installation; keep the one on %q and check again", setup.App.Owner)
	}
	for i := range list {
		if !equalOwner(list[i].Account.Login, setup.App.Owner) || list[i].AppID != setup.App.AppID || list[i].ID <= 0 {
			continue
		}
		if list[i].SuspendedAt != nil {
			return nil, conflictf("the installation on %q is suspended; unsuspend it on GitHub and check again", setup.App.Owner)
		}
		return &list[i], nil
	}
	return nil, nil
}

// resource is the integration a setup becomes, with its credentials sealed for their new place.
func (s *IntegrationAuthoring) resource(principalID string, st integrationSetup, installationID int64, others []consoleResource) (consoleResource, error) {
	var none consoleResource
	if st.App == nil {
		return none, ErrSetupNotFound
	}
	if err := s.checkFree(st.TenantID, st.Name, st.App.Owner, others); err != nil {
		return none, err
	}
	sealed := map[string]string{}
	for _, field := range []string{fieldPrivateKey, fieldWebhookSecret, fieldClientSecret} {
		value, err := s.box.Open(secretbox.IntegrationSetupPlace(st.ID, field), st.Sealed[field])
		if err != nil {
			return none, conflictf("the credentials of this setup cannot be read; cancel it and start again")
		}
		if sealed[field], err = s.seal(st.TenantID, st.Name, field, value); err != nil {
			return none, err
		}
	}
	spec, err := s.encodeSpec(st.Name, s.githubSpec(*st.App, installationID))
	if err != nil {
		return none, err
	}
	return consoleResource{
		ID: st.ID, TenantID: st.TenantID, Kind: v1.KindIntegration, Name: st.Name, Spec: spec, Details: *st.App,
		Sealed: sealed, CreatedBy: principalID, UpdatedBy: principalID,
	}, nil
}

func (s *IntegrationAuthoring) seal(tenantID, name, field string, value []byte) (string, error) {
	sealed, err := s.box.Seal(secretbox.ConsoleCredentialPlace(v1.KindIntegration, tenantID, name, field), value)
	if err != nil {
		return "", fmt.Errorf("seal the %s of integration %q: %w", field, name, err)
	}
	return sealed, nil
}

func consoleSecretRef(field string) v1.SecretKeyRef {
	return v1.SecretKeyRef{Name: consoleSecretName, Key: field}
}

// githubSpec is the spec of a new console integration.
func (s *IntegrationAuthoring) githubSpec(app consoleApp, installationID int64) v1.IntegrationSpec {
	spec := v1.IntegrationSpec{
		Provider: githubProvider, DisplayName: app.Owner,
		GitHub: &v1.IntegrationGitHub{
			AppID: strconv.FormatInt(app.AppID, 10), InstallationID: installationID, Owner: app.Owner,
			PrivateKeyRef: consoleSecretRef(fieldPrivateKey), WebhookSecretRef: consoleSecretRef(fieldWebhookSecret),
			Permissions: permissionMap(),
		},
		AccountLinking: accountLinking(app.ClientID),
	}
	// Another GitHub than github.com, such as an Enterprise Server, is named on the resource.
	if s.cfg.GitHubAPIURL != ghclient.DefaultBaseURL {
		spec.Endpoints.API = s.cfg.GitHubAPIURL
	}
	if s.cfg.GitHubWebURL != DefaultGitHubWebURL {
		spec.Endpoints.OAuthAuthorize = s.cfg.GitHubWebURL + "/login/oauth/authorize"
		spec.Endpoints.OAuthToken = s.cfg.GitHubWebURL + "/login/oauth/access_token"
	}
	return spec
}

func accountLinking(clientID string) *v1.IntegrationAccountLinking {
	return &v1.IntegrationAccountLinking{ClientID: clientID, ClientSecretRef: consoleSecretRef(fieldClientSecret)}
}

// encodeSpec checks a spec as the reconciler will and encodes it.
func (s *IntegrationAuthoring) encodeSpec(name string, spec v1.IntegrationSpec) (json.RawMessage, error) {
	resource := v1.Integration{ObjectMeta: v1.ObjectMeta{Name: name}, Spec: spec}
	if err := resource.Validate(); err != nil {
		return nil, invalidf("%s", err.Error())
	}
	if err := validateDefinition(name, spec); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("encode the spec of integration %q: %w", name, err)
	}
	return raw, nil
}

// IntegrationUpdate is the editable fields of a console integration. All are set.
type IntegrationUpdate struct {
	Version        int64  `json:"version"`
	DisplayName    string `json:"display_name"`
	Tools          *bool  `json:"tools"`
	Feedback       *bool  `json:"feedback"`
	AccountLinking *bool  `json:"account_linking"`
}

// Update changes the display name, tools, feedback and account linking.
func (s *IntegrationAuthoring) Update(ctx context.Context, tenantID, principalID, name string, req IntegrationUpdate) (Integration, error) {
	var none Integration
	if err := s.authorable(ctx, tenantID, name); err != nil {
		return none, err
	}
	displayName := strings.TrimSpace(req.DisplayName)
	switch {
	case req.Version <= 0 || req.Tools == nil || req.Feedback == nil || req.AccountLinking == nil:
		return none, invalidf("version, display_name, tools, feedback and account_linking are required")
	case len(displayName) > maxDisplayName || strings.IndexFunc(displayName, unicode.IsControl) >= 0:
		return none, invalidf("display_name must be at most %d characters with no control character", maxDisplayName)
	}
	_, err := s.store.UpdateIntegration(ctx, tenantID, name, req.Version, func(before consoleResource) (consoleResource, []string, error) {
		var spec v1.IntegrationSpec
		if err := json.Unmarshal(before.Spec, &spec); err != nil {
			return before, nil, fmt.Errorf("decode the spec of integration %q: %w", name, err)
		}
		// A form's client id and secret are optional, so there may be none to link with.
		if *req.AccountLinking && spec.AccountLinking == nil && before.Details.ClientID == "" {
			return before, nil, &integrations.CheckError{Field: integrations.FieldClientID, Reason: integrations.ReasonMalformed}
		}
		changed := applyUpdate(&spec, before.Details, displayName, *req.Tools, *req.Feedback, *req.AccountLinking)
		after := before
		raw, err := s.encodeSpec(name, spec)
		after.Spec, after.UpdatedBy = raw, principalID
		return after, changed, err
	})
	if err != nil {
		return none, err
	}
	return s.reader.Get(ctx, tenantID, name)
}

// applyUpdate makes spec what was asked and names the fields that changed. An
// empty display name is the account's own. Account linking turns on again with
// the client the details keep.
func applyUpdate(spec *v1.IntegrationSpec, app consoleApp, displayName string, tools, feedback, linking bool) []string {
	if displayName == "" {
		displayName = app.label()
	}
	var changed []string
	if spec.DisplayName != displayName {
		spec.DisplayName, changed = displayName, append(changed, "display_name")
	}
	if toolsEnabled(*spec) != tools {
		spec.Tools, changed = nil, append(changed, "tools")
		if !tools {
			spec.Tools = &v1.IntegrationTools{Enabled: &tools}
		}
	}
	if feedbackEnabled(*spec) != feedback {
		spec.Feedback, changed = nil, append(changed, "feedback")
		if !feedback {
			spec.Feedback = &v1.IntegrationFeedback{Enabled: &feedback}
		}
	}
	if (spec.AccountLinking != nil) != linking {
		spec.AccountLinking, changed = nil, append(changed, "account_linking")
		if linking {
			spec.AccountLinking = accountLinking(app.ClientID)
		}
	}
	return changed
}

func toolsEnabled(spec v1.IntegrationSpec) bool {
	return spec.Tools == nil || spec.Tools.Enabled == nil || *spec.Tools.Enabled
}

func feedbackEnabled(spec v1.IntegrationSpec) bool {
	return spec.Feedback == nil || spec.Feedback.Enabled == nil || *spec.Feedback.Enabled
}

// authorable refuses a write in a locked tenant, to a declared integration and
// to a name that is no console integration.
func (s *IntegrationAuthoring) authorable(ctx context.Context, tenantID, name string) error {
	if err := s.writable(tenantID); err != nil {
		return err
	}
	declared, err := s.reader.declared(ctx, tenantID, name)
	if err != nil {
		return err
	}
	if declared {
		return ErrIntegrationDeclared
	}
	_, err = s.store.GetIntegration(ctx, tenantID, name)
	return err
}

// CredentialUpdate replaces credentials with ones made on GitHub.
type CredentialUpdate struct {
	Version       int64            `json:"version"`
	PrivateKey    secretbox.Secret `json:"private_key"`
	WebhookSecret secretbox.Secret `json:"webhook_secret"`
	// CommentToken is the token of the user account that posts comments.
	CommentToken secretbox.Secret `json:"comment_token"`
	// RemoveCommentToken deletes that token, so the App posts comments again.
	RemoveCommentToken bool `json:"remove_comment_token"`
	// The providers of a form take these, and no private key.
	Token        secretbox.Secret `json:"token"`
	ClientID     string           `json:"client_id"`
	ClientSecret secretbox.Secret `json:"client_secret"`
}

// githubCredentials is a checked CredentialUpdate of a GitHub integration.
type githubCredentials struct {
	// values are the new credentials by field.
	values map[string]string
	// commentAccount is the login the new comment token belongs to.
	commentAccount     string
	removeCommentToken bool
}

// commentTokenOf makes the row post comments with the token of c, or as the App.
func (s *IntegrationAuthoring) commentTokenOf(row *consoleResource, c githubCredentials) error {
	if c.commentAccount == "" && !c.removeCommentToken {
		return nil
	}
	spec, err := specOf[v1.IntegrationSpec](*row)
	if err != nil {
		return err
	}
	if spec.GitHub == nil {
		return fmt.Errorf("integration %q has no GitHub App", row.Name)
	}
	spec.GitHub.CommentTokenRef = nil
	if c.removeCommentToken {
		delete(row.Sealed, fieldCommentToken)
	} else {
		ref := consoleSecretRef(fieldCommentToken)
		spec.GitHub.CommentTokenRef = &ref
	}
	row.Details.CommentAccount = c.commentAccount
	row.Spec, err = s.encodeSpec(row.Name, spec)
	return err
}

// SetCredentials replaces credentials. A new private key or token is checked
// with the provider before it is stored.
func (s *IntegrationAuthoring) SetCredentials(ctx context.Context, tenantID, principalID, name string, req CredentialUpdate) (Integration, error) {
	var none Integration
	if err := s.authorable(ctx, tenantID, name); err != nil {
		return none, err
	}
	row, err := s.store.GetIntegration(ctx, tenantID, name)
	if err != nil {
		return none, err
	}
	spec, err := specOf[v1.IntegrationSpec](row)
	if err != nil {
		return none, err
	}
	if form, ok := providerForms[spec.Provider]; ok {
		return s.setFormCredentials(ctx, principalID, form, row, spec, req)
	}
	creds, err := s.newCredentials(ctx, tenantID, name, req)
	if err != nil {
		return none, err
	}
	_, err = s.store.UpdateIntegration(ctx, tenantID, name, req.Version, func(before consoleResource) (consoleResource, []string, error) {
		after := before
		after.Sealed = maps.Clone(before.Sealed)
		for field, value := range creds.values {
			sealed, sealErr := s.seal(tenantID, name, field, []byte(value))
			if sealErr != nil {
				return before, nil, sealErr
			}
			after.Sealed[field] = sealed
		}
		if tokenErr := s.commentTokenOf(&after, creds); tokenErr != nil {
			return before, nil, tokenErr
		}
		after.UpdatedBy = principalID
		return after, []string{changedCredential}, nil
	})
	if err != nil {
		return none, err
	}
	return s.reader.Get(ctx, tenantID, name)
}

// githubValues are the trimmed credentials of a CredentialUpdate for GitHub.
type githubValues struct{ privateKey, webhookSecret, commentToken string }

// githubValuesOf checks the form of the credentials of req.
func githubValuesOf(req CredentialUpdate) (githubValues, error) {
	v := githubValues{
		privateKey:    strings.TrimSpace(req.PrivateKey.Reveal()),
		webhookSecret: strings.TrimSpace(req.WebhookSecret.Reveal()),
		commentToken:  strings.TrimSpace(req.CommentToken.Reveal()),
	}
	switch {
	case req.Token.Reveal() != "" || req.ClientID != "" || req.ClientSecret.Reveal() != "":
		return v, invalidf("a GitHub integration takes private_key, webhook_secret and comment_token only")
	case req.Version <= 0 || (v == githubValues{} && !req.RemoveCommentToken):
		return v, invalidf("version and private_key, webhook_secret, comment_token or remove_comment_token are required")
	case v.commentToken != "" && req.RemoveCommentToken:
		return v, invalidf("comment_token and remove_comment_token exclude each other")
	case len(v.privateKey) > maxPrivateKey:
		return v, invalidf("private_key is too long")
	case !validCommentToken(v.commentToken):
		return v, invalidf("comment_token must be at most %d printable characters with no space", maxCommentToken)
	case v.webhookSecret != "" && !validWebhookSecret(v.webhookSecret):
		return v, invalidf("webhook_secret must be %d to %d printable characters", minWebhookSecret, maxWebhookSecret)
	}
	return v, nil
}

// newCredentials checks the credentials of req, the private key and the comment token with GitHub.
func (s *IntegrationAuthoring) newCredentials(ctx context.Context, tenantID, name string, req CredentialUpdate) (githubCredentials, error) {
	none := githubCredentials{}
	values, err := githubValuesOf(req)
	if err != nil {
		return none, err
	}
	row, err := s.store.GetIntegration(ctx, tenantID, name)
	if err != nil {
		return none, err
	}
	// A stale change is refused before GitHub is asked.
	if row.Version != req.Version {
		return none, ErrIntegrationVersion
	}
	creds := githubCredentials{values: map[string]string{}, removeCommentToken: req.RemoveCommentToken}
	if values.privateKey != "" {
		if err = s.checkPrivateKey(ctx, row.Details.AppID, []byte(values.privateKey)); err != nil {
			return none, err
		}
		creds.values[fieldPrivateKey] = values.privateKey + "\n"
	}
	if values.webhookSecret != "" {
		creds.values[fieldWebhookSecret] = values.webhookSecret
	}
	if values.commentToken != "" {
		if creds.commentAccount, err = s.commentAccount(ctx, values.commentToken); err != nil {
			return none, err
		}
		creds.values[fieldCommentToken] = values.commentToken
	}
	return creds, nil
}

func validCommentToken(v string) bool {
	return len(v) <= maxCommentToken && strings.IndexFunc(v, func(r rune) bool { return r <= ' ' || r > '~' }) < 0
}

// commentAccount asks GitHub which account the token belongs to. No message carries the token.
func (s *IntegrationAuthoring) commentAccount(ctx context.Context, token string) (string, error) {
	user, err := s.github.GetTokenUser(ctx, token)
	switch {
	case errors.Is(err, ghclient.ErrUnauthorized):
		return "", invalidf("GitHub refused this comment token")
	case err != nil:
		s.logger.Warn(ctx, "check of a comment token failed", logging.Field{Key: "error", Value: err.Error()})
		return "", ErrGitHubUnreachable
	case user.Login == "":
		return "", invalidf("this comment token belongs to no user account")
	}
	return user.Login, nil
}

func validWebhookSecret(v string) bool {
	return len(v) >= minWebhookSecret && len(v) <= maxWebhookSecret &&
		strings.IndexFunc(v, func(r rune) bool { return r < ' ' || r > '~' }) < 0
}

// checkPrivateKey asks GitHub which App the key signs for. No message carries the key.
func (s *IntegrationAuthoring) checkPrivateKey(ctx context.Context, appID int64, key []byte) error {
	appJWT, err := ghclient.SignAppJWT(strconv.FormatInt(appID, 10), key, s.now())
	if err != nil {
		return invalidf("private_key is not an RSA private key in PEM form")
	}
	app, err := s.github.GetApp(ctx, appJWT)
	switch {
	case errors.Is(err, ghclient.ErrUnauthorized):
		return invalidf("GitHub refused this private key")
	case err != nil:
		s.logger.Warn(ctx, "check of a private key failed", logging.Field{Key: "error", Value: err.Error()})
		return ErrGitHubUnreachable
	case app.ID != appID:
		return invalidf("this private key belongs to another App")
	}
	return nil
}

// Delete disconnects a console integration and deletes its credentials. The app
// or token stays at the provider.
func (s *IntegrationAuthoring) Delete(ctx context.Context, tenantID, name string) error {
	if err := s.authorable(ctx, tenantID, name); err != nil {
		return err
	}
	return s.store.DeleteIntegration(ctx, tenantID, name)
}
