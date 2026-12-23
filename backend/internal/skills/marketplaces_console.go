package skills

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/marketplace"
)

// consoleRefreshInterval is how often the registry reads the console
// Marketplaces, which picks up writes made by another replica.
const consoleRefreshInterval = 30 * time.Second

// consoleLister lists every tenant's console Marketplaces, oldest first.
type consoleLister interface {
	AllMarketplaces(ctx context.Context) ([]ConsoleMarketplace, error)
}

// repositoryTokenMinter mints a token from an integration's connection.
type repositoryTokenMinter interface {
	MintRepositoryToken(ctx context.Context, tenantID, connection string, repo *egressgateway.Repository, permissions map[string]string) (egressgateway.Token, error)
}

// integrationEntry is the part of an integrations.json element this service
// reads. `keelgate apply` renders the file.
type integrationEntry struct {
	TenantID   string `json:"tenant_id"`
	Name       string `json:"name"`
	Provider   string `json:"provider"`
	Connection string `json:"connection"`
	APIURL     string `json:"api_url"`
}

// ConsoleSources is what the registry needs to serve console Marketplaces.
type ConsoleSources struct {
	Store consoleLister
	// IntegrationsPath is the integrations.json file.
	IntegrationsPath string
	// GitHubAPI is the API the crawler reads. An integration with another API
	// cannot back a Marketplace.
	GitHubAPI string
	Minter    repositoryTokenMinter
}

type consoleState struct {
	ConsoleSources
	integrations *integrations.Registry[integrationEntry]
	// refreshMu runs refreshes one at a time, so the newest rows are the ones served.
	refreshMu sync.Mutex
}

// UseConsole adds the console Marketplaces to the registry and reads them. It
// is called once, before the registry is shared.
func (r *Registry) UseConsole(ctx context.Context, sources ConsoleSources) error {
	r.console = &consoleState{
		ConsoleSources: sources,
		integrations:   integrations.NewRegistry[integrationEntry](sources.IntegrationsPath, nil),
	}
	return r.Refresh(ctx)
}

// Refresh reads the console Marketplaces again. A failed read keeps the
// Marketplaces already served.
func (r *Registry) Refresh(ctx context.Context) error {
	if r.console == nil {
		return nil
	}
	r.console.refreshMu.Lock()
	defer r.console.refreshMu.Unlock()
	rows, err := r.console.Store.AllMarketplaces(ctx)
	if err != nil {
		r.logger.Error(ctx, "failed to read console skill marketplaces", logging.Field{Key: "error", Value: err.Error()})
		return fmt.Errorf("read console marketplaces: %w", err)
	}
	r.mu.RLock()
	previous := r.added
	r.mu.RUnlock()
	next := map[string][]*Marketplace{}
	for _, row := range rows {
		m := r.Candidate(row)
		for _, old := range previous[row.TenantID] {
			// An unchanged Marketplace keeps its cached token.
			if old.Marketplace == m.Marketplace && old.integration == m.integration && old.connection == m.connection {
				m = old
				break
			}
		}
		next[row.TenantID] = append(next[row.TenantID], m)
	}
	r.mu.Lock()
	r.added = next
	r.mu.Unlock()
	return nil
}

// RunConsole refreshes the console Marketplaces until ctx ends.
func (r *Registry) RunConsole(ctx context.Context) {
	ticker := time.NewTicker(consoleRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Refresh logs its own failure.
			_ = r.Refresh(ctx)
		}
	}
}

// GitHubConnection returns the connection of the tenant's GitHub integration,
// when it can back a console Marketplace.
func (r *Registry) GitHubConnection(tenantID, name string) (string, bool) {
	if r.console == nil {
		return "", false
	}
	// A failed read keeps the last good entries.
	entries, _ := r.console.integrations.Entries()
	for _, e := range entries {
		if e.TenantID == tenantID && e.Name == name && e.Provider == "github" && e.Connection != "" &&
			(e.APIURL == "" || strings.TrimRight(e.APIURL, "/") == strings.TrimRight(r.console.GitHubAPI, "/")) {
			return e.Connection, true
		}
	}
	return "", false
}

// Candidate builds the Marketplace a console row describes. Without its
// integration it has no credential, so browsing it fails closed.
func (r *Registry) Candidate(row ConsoleMarketplace) *Marketplace {
	m := &Marketplace{
		TenantID:    row.TenantID,
		Marketplace: marketplace.Marketplace{Slug: row.Slug, Origin: row.Origin, Owner: row.Owner, Repo: row.Repo, Ref: row.Ref},
		integration: row.Integration,
	}
	if connection, ok := r.GitHubConnection(row.TenantID, row.Integration); ok {
		m.connection = connection
		m.tokens = &integrationTokens{
			minter: r.console.Minter, tenantID: row.TenantID, connection: connection,
			repo: egressgateway.Repository{Owner: row.Owner, Name: row.Repo}, now: time.Now,
		}
	}
	return m
}

// integrationTokens gets and caches a Marketplace's token from the egress
// gateway, which holds the App's private key.
type integrationTokens struct {
	minter     repositoryTokenMinter
	tenantID   string
	connection string
	repo       egressgateway.Repository
	now        func() time.Time

	mu    sync.Mutex
	token egressgateway.Token
}

// Token returns a token that reads only this repository. A repository outside
// the installation gets a metadata:read token, which reads public
// repositories only.
func (p *integrationTokens) Token(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token.Token != "" && p.now().Before(p.token.ExpiresAt.Add(-refreshBefore)) {
		return p.token.Token, nil
	}
	tok, err := p.minter.MintRepositoryToken(ctx, p.tenantID, p.connection, &p.repo, map[string]string{"contents": "read"})
	if errors.Is(err, egressgateway.ErrRefused) {
		tok, err = p.minter.MintRepositoryToken(ctx, p.tenantID, p.connection, nil, map[string]string{"metadata": "read"})
	}
	// An outage may pass, so a cached commit stays served through it.
	if errors.Is(err, egressgateway.ErrUnavailable) {
		return "", fmt.Errorf("mint integration token: %w: %w", ghclient.ErrUnavailable, err)
	}
	if err != nil {
		return "", fmt.Errorf("mint integration token: %w: %w", ErrCredentialUnavailable, err)
	}
	p.token = tok
	return tok.Token, nil
}
