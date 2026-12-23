package identity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// sealedSecretsDir names the directory in the place of a sealed secret. It is
// the writer's name for the directory and not the path it is mounted at.
const sealedSecretsDir = "integration-secrets"

// ErrIntegrationSecretMissing is returned when `keelgate apply` has not written
// a secret an integration's account linking needs.
var ErrIntegrationSecretMissing = errors.New("integration secret is not set")

// RegisteredIntegration is the part of an integrations.json entry identity reads.
type RegisteredIntegration struct {
	TenantID       string          `json:"tenant_id"`
	Namespace      string          `json:"namespace"`
	Name           string          `json:"name"`
	UID            string          `json:"uid"`
	Provider       string          `json:"provider"`
	DisplayName    string          `json:"display_name"`
	// Origin is declarative.OriginConsole for an integration connected in the console.
	Origin         string          `json:"origin"`
	AccountLinking *AccountLinking `json:"account_linking"`
}

// AccountLinking is an integration's sign-in client. A nil block means the
// integration has account linking off.
type AccountLinking struct {
	ClientID      string `json:"client_id"`
	EmailMatching bool   `json:"email_matching"`
	// ExternalAccount is the outside account the integration connects: the
	// GitHub owner, the Slack team id, the Plane workspace slug, the GitLab
	// group path or the Atlassian site's cloudId.
	ExternalAccount string `json:"external_account"`
	AuthorizeURL    string `json:"authorize_url"`
	TokenURL        string `json:"token_url"`
	APIURL          string `json:"api_url"`
}

// ref is the name and UID a link row must carry to be in use.
func (in RegisteredIntegration) ref() IntegrationRef {
	return IntegrationRef{Name: in.Name, UID: in.UID, EmailMatching: in.AccountLinking != nil && in.AccountLinking.EmailMatching}
}

// IntegrationRegistry reads the integration registry and the secrets directory
// `keelgate apply` writes. It reads a secret at each use, and a registry that
// fails to parse or disappears keeps its last good contents.
type IntegrationRegistry struct {
	file       *integrations.Registry[RegisteredIntegration]
	secretsDir string
	// box opens the secrets config-sync sealed. Nil is an install without the key.
	box *secretbox.Box
}

// NewIntegrationRegistry returns the registry at path with secrets under secretsDir.
func NewIntegrationRegistry(path, secretsDir string, logger logging.Logger) *IntegrationRegistry {
	return &IntegrationRegistry{secretsDir: secretsDir, file: integrations.NewRegistry[RegisteredIntegration](path, func(err error) {
		logger.Error(context.Background(), "integration registry is unreadable, keeping the last good contents",
			logging.Field{Key: "error", Value: err.Error()})
	})}
}

// WithBox opens sealed secrets with box, which may be nil.
func (r *IntegrationRegistry) WithBox(box *secretbox.Box) *IntegrationRegistry {
	r.box = box
	return r
}

// Get returns the tenant's integration with the name.
func (r *IntegrationRegistry) Get(tenantID, name string) (RegisteredIntegration, bool) {
	for _, in := range r.load() {
		if in.TenantID == tenantID && in.Name == name {
			return in, true
		}
	}
	return RegisteredIntegration{}, false
}

// Linkable returns the tenant's integrations that have account linking on,
// sorted by name.
func (r *IntegrationRegistry) Linkable(tenantID string) []RegisteredIntegration {
	var out []RegisteredIntegration
	for _, in := range r.load() {
		if in.TenantID == tenantID && in.AccountLinking != nil {
			out = append(out, in)
		}
	}
	slices.SortFunc(out, func(a, b RegisteredIntegration) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// ClientSecret returns the integration's sign-in client secret.
func (r *IntegrationRegistry) ClientSecret(in RegisteredIntegration) (string, error) {
	return r.secret(in, "client-secret")
}

// BotToken returns the integration's bot token, which reads senders' emails,
// names and memberships.
func (r *IntegrationRegistry) BotToken(in RegisteredIntegration) (string, error) {
	return r.secret(in, "bot-token")
}

// secret reads the file <namespace>.<name>.<kind> under secretsDir.
func (r *IntegrationRegistry) secret(in RegisteredIntegration, kind string) (string, error) {
	key := in.Namespace + "." + in.Name + "." + kind
	if r.secretsDir == "" || in.Namespace == "" || key != filepath.Base(key) {
		return "", fmt.Errorf("%w: %s", ErrIntegrationSecretMissing, key)
	}
	data, err := os.ReadFile(filepath.Join(r.secretsDir, key)) // #nosec G304 -- the key is one path element under secretsDir
	if err == nil && secretbox.Sealed(data) {
		if r.box == nil {
			return "", fmt.Errorf("%w: %s is sealed and %s is not set", ErrIntegrationSecretMissing, key, secretbox.EnvKey)
		}
		if data, err = r.box.Open(secretbox.RegistryFilePlace(sealedSecretsDir, key), string(data)); err != nil {
			return "", fmt.Errorf("%w: %s: %w", ErrIntegrationSecretMissing, key, err)
		}
	}
	value := strings.TrimSpace(string(data))
	if err != nil || value == "" {
		return "", fmt.Errorf("%w: %s", ErrIntegrationSecretMissing, key)
	}
	return value, nil
}

func (r *IntegrationRegistry) load() []RegisteredIntegration {
	entries, _ := r.file.Entries()
	return entries
}
