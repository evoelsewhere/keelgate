package skills

// A private repository is read with the token of a connected GitHub
// integration of the tenant, minted for that one repository with
// contents:read.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// connectionSecretsDir is the writer's name for the directory of connection
// secrets, which a sealed secret is bound to.
const connectionSecretsDir = "connection-secrets"

// integrationConnection is the part of a connections.json entry read here.
type integrationConnection struct {
	TenantID    string `json:"tenant_id"`
	Integration string `json:"integration"`
	Adapter     string `json:"adapter"`
	SecretRef   string `json:"secret_ref"`
	Config      struct {
		AppID          string `json:"app_id"`
		InstallationID int64  `json:"installation_id"`
		Owner          string `json:"owner"`
		APIBaseURL     string `json:"api_base_url"`
	} `json:"config"`
}

// UnmarshalJSON leaves the config of a connection of another adapter unread,
// whose fields may have other types.
func (c *integrationConnection) UnmarshalJSON(data []byte) error {
	type plain integrationConnection
	var typeErr *json.UnmarshalTypeError
	if err := json.Unmarshal(data, (*plain)(c)); err != nil && !errors.As(err, &typeErr) {
		return err
	}
	return nil
}

// IntegrationTokens mints repository tokens from the GitHub integrations of the
// connection registry.
type IntegrationTokens struct {
	connections *integrations.Registry[integrationConnection]
	secretsDir  string
	// box opens sealed private keys. Nil is a service without the key of the install.
	box    *secretbox.Box
	minter installationTokenMinter
	logger logging.Logger
}

// NewIntegrationTokens reads the connections at path and their keys in
// secretsDir. box may be nil.
func NewIntegrationTokens(path, secretsDir string, box *secretbox.Box, minter installationTokenMinter, logger logging.Logger) *IntegrationTokens {
	return &IntegrationTokens{
		connections: integrations.NewRegistry[integrationConnection](path, nil),
		secretsDir:  secretsDir, box: box, minter: minter, logger: logger,
	}
}

// Token returns a token that reads owner/repo through the tenant's integration
// name. An integration that does not exist, is another tenant's, or is of
// another account answers ErrIntegration.
func (t *IntegrationTokens) Token(ctx context.Context, tenantID, name, owner, repo string) (string, error) {
	entries, err := t.connections.Entries()
	if err != nil && entries == nil {
		t.logger.Warn(ctx, "connection registry is unreadable", logging.Field{Key: "error", Value: err.Error()})
		return "", ErrIntegration
	}
	i := slices.IndexFunc(entries, func(c integrationConnection) bool {
		return c.TenantID == tenantID && c.Integration == name && c.Adapter == connections.AdapterGitHubApp
	})
	// Only GitHub.com is read, so an integration of another host has no token for it.
	if name == "" || i < 0 || !strings.EqualFold(entries[i].Config.Owner, owner) || entries[i].Config.APIBaseURL != "" {
		return "", ErrIntegration
	}
	c := entries[i]
	key, err := t.key(c.SecretRef)
	if err != nil {
		t.logger.Warn(ctx, "GitHub integration has no readable private key",
			logging.Field{Key: "tenant", Value: tenantID}, logging.Field{Key: "integration", Value: name},
			logging.Field{Key: "error", Value: err.Error()})
		return "", ErrCredentialUnavailable
	}
	provider, err := newTokenProvider(t.minter, c.Config.AppID, c.Config.InstallationID, repo, key)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrCredentialUnavailable, err)
	}
	return provider.Token(ctx)
}

func (t *IntegrationTokens) key(ref string) ([]byte, error) {
	if ref == "" || ref != filepath.Base(ref) || strings.HasPrefix(ref, ".") {
		return nil, errors.New("the secret reference is not a file name")
	}
	data, err := os.ReadFile(filepath.Join(t.secretsDir, ref)) // #nosec G304 -- ref is one path element under secretsDir
	if err != nil {
		return nil, err
	}
	if !secretbox.Sealed(data) {
		return data, nil
	}
	if t.box == nil {
		return nil, fmt.Errorf("the key is sealed and %s is not set", secretbox.EnvKey)
	}
	return t.box.Open(secretbox.RegistryFilePlace(connectionSecretsDir, ref), string(data))
}
