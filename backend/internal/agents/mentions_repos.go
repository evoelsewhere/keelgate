package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/gitlab"
)

const (
	// repositoryCacheTTL is how long a connection's repository names are kept.
	repositoryCacheTTL = 5 * time.Minute
	// repositoryTimeout is how long the list waits for the provider.
	repositoryTimeout = 2 * time.Second
)

const repositoryNoAccess = "This agent has no access to this repository"

// repositorySource is what repository and object mentions know of the tenant's repositories.
type repositorySource struct {
	connections      *ConnectionCatalog
	integrationsPath string
	lister           connectionResourceLister
	cache            *ttlCache[[]string]
}

// gitConnection is a connection to GitHub or GitLab.
type gitConnection struct {
	name, provider, host string
	// owner is the account of a GitHub installation.
	owner string
}

func (r *repositorySource) gitConnections(ctx context.Context, tenantID string) ([]gitConnection, error) {
	entries, err := r.connections.load(ctx)
	if err != nil {
		return nil, err
	}
	gitlabs, err := r.gitlabConnectionNames(tenantID)
	if err != nil {
		return nil, err
	}
	var out []gitConnection
	for _, e := range entries {
		if e.TenantID != tenantID {
			continue
		}
		c := gitConnection{name: e.Name, host: integrations.ObjectHost(e.BaseHost)}
		switch {
		case e.Adapter == platformconns.AdapterGitHubApp:
			var cfg struct {
				Owner string `json:"owner"`
			}
			if len(e.Config) > 0 {
				if err := json.Unmarshal(e.Config, &cfg); err != nil {
					return nil, fmt.Errorf("parse connection config: %w", err)
				}
			}
			c.provider, c.owner = github.Provider, strings.ToLower(cfg.Owner)
			if c.host == "" || c.host == "api.github.com" {
				c.host = "github.com"
			}
			// Without the owner its repositories cannot be named.
			if c.owner == "" {
				continue
			}
		case slices.Contains(gitlabs, e.Name):
			c.provider = gitlab.Provider
		default:
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

// integrationEntries are the integrations of the registry file.
func (r *repositorySource) integrationEntries() ([]integrationRegistryEntry, error) {
	if r.integrationsPath == "" {
		return nil, nil
	}
	body, err := os.ReadFile(r.integrationsPath) // #nosec G304 -- operator-configured registry path
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read integrations: %w", err)
	}
	var listed []integrationRegistryEntry
	if len(body) > 0 {
		if err := json.Unmarshal(body, &listed); err != nil {
			return nil, fmt.Errorf("parse integrations: %w", err)
		}
	}
	return listed, nil
}

// gitlabConnectionNames are the connections of the tenant that a GitLab integration uses.
func (r *repositorySource) gitlabConnectionNames(tenantID string) ([]string, error) {
	listed, err := r.integrationEntries()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, i := range listed {
		if i.TenantID == tenantID && i.Provider == gitlab.Provider && i.Connection != "" {
			out = append(out, i.Connection)
		}
	}
	return out, nil
}

// reaches is the agent's connection to a's repository. ok is false when the agent has none. The provider of a
// repository address that fits both is filled in from the connection.
func (r *repositorySource) reaches(ctx context.Context, q *mentionQuery, a repoAddress) (repoAddress, bool, error) {
	conns, err := r.gitConnections(ctx, q.at.TenantID)
	if err != nil {
		return a, false, err
	}
	access, err := q.effectiveAccess(ctx)
	if err != nil {
		return a, false, err
	}
	a, reached := reachedThrough(conns, access.Connectors, a)
	return a, reached, nil
}

// reachedThrough is reaches over the tenant's connections and the agent's connectors.
func reachedThrough(conns []gitConnection, connectors []Connector, a repoAddress) (repoAddress, bool) {
	for _, c := range conns {
		if c.host != a.host || (a.provider != "" && c.provider != a.provider) {
			continue
		}
		if c.provider == github.Provider {
			owner, name, _ := strings.Cut(a.path, "/")
			if owner != c.owner || strings.Contains(name, "/") {
				continue
			}
		}
		i := slices.IndexFunc(connectors, func(x Connector) bool { return x.Connection == c.name })
		if i < 0 {
			continue
		}
		if res := connectors[i].Resources; len(res) > 0 && !slices.Contains(res, a.name()) {
			continue
		}
		a.provider = c.provider
		return a, true
	}
	if a.provider == "" {
		a.provider = github.Provider
		if slices.ContainsFunc(conns, func(c gitConnection) bool { return c.host == a.host && c.provider == gitlab.Provider }) {
			a.provider = gitlab.Provider
		}
	}
	return a, false
}

// names are the repositories of connection, kept for the caller whose token asked: the gateway checks the caller.
func (r *repositorySource) names(ctx context.Context, tenantID, connection string) ([]string, error) {
	bearer := callerBearerFromContext(ctx)
	sum := sha256.Sum256([]byte(bearer))
	key := tenantID + "\x00" + connection + "\x00" + hex.EncodeToString(sum[:])
	if names, ok := r.cache.get(key); ok {
		return names, nil
	}
	ctx, cancel := context.WithTimeout(ctx, repositoryTimeout)
	defer cancel()
	names, err := r.lister.ListConnectionResources(ctx, bearer, connection)
	// A caller with no read scope of the connection sees none of its repositories.
	if errors.Is(err, egressgateway.ErrResourcesRefused) {
		names, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.cache.put(key, names)
	return names, nil
}

// repositoryMentions are the repositories of the tenant's GitHub connections, and a pasted address of a repository
// the agent reaches. A repository's id is <provider>:<host>/<path>.
type repositoryMentions struct {
	repos *repositorySource
}

func (m *repositoryMentions) resolve(ctx context.Context, q *mentionQuery, id string) (taggedThing, error) {
	a, ok := parseMentionID(id)
	if !ok || a.kind != integrations.ObjectRepository {
		return taggedThing{}, errMentionNotFound
	}
	a, reached, err := m.repos.reaches(ctx, q, a)
	if err != nil {
		return taggedThing{}, err
	}
	t := taggedThing{name: a.path, url: a.url()}
	if !reached {
		t.unavailable = repositoryNoAccess
	}
	return t, nil
}

func (m *repositoryMentions) item(a repoAddress, reached bool) Mentionable {
	item := Mentionable{Kind: MentionRepository, ID: a.id(), Label: a.label(), Detail: a.path, URL: a.url()}
	if !reached {
		item.Unavailable = repositoryNoAccess
	}
	return item
}

func (m *repositoryMentions) list(ctx context.Context, q *mentionQuery, text string) ([]Mentionable, string, error) {
	if a, ok := parseRepoAddress(text); ok {
		if a.kind != integrations.ObjectRepository {
			return nil, "", nil
		}
		full, reached, err := m.repos.reaches(ctx, q, a)
		if err != nil {
			return nil, "", err
		}
		return []Mentionable{m.item(full, reached)}, "", nil
	}
	if m.repos.lister == nil {
		return nil, "", nil
	}
	conns, err := m.repos.gitConnections(ctx, q.at.TenantID)
	if err != nil {
		return nil, "", err
	}
	conns = slices.DeleteFunc(conns, func(c gitConnection) bool { return c.provider != github.Provider })
	found, incomplete := m.installed(ctx, q.at.TenantID, conns, text)
	access, err := q.effectiveAccess(ctx)
	if err != nil {
		return nil, "", err
	}
	var notice string
	if incomplete {
		notice = "Some repositories could not be listed"
	}
	return m.reachedFirst(conns, access.Connectors, found), notice, nil
}

// installed are the repositories of the installations of conns whose path holds text. incomplete reports that
// one installation could not be listed.
func (m *repositoryMentions) installed(ctx context.Context, tenantID string, conns []gitConnection, text string) (found []repoAddress, incomplete bool) {
	names := make([][]string, len(conns))
	errs := make([]error, len(conns))
	var wg sync.WaitGroup
	for i, c := range conns {
		wg.Go(func() { names[i], errs[i] = m.repos.names(ctx, tenantID, c.name) })
	}
	wg.Wait()

	for i, c := range conns {
		for _, name := range names[i] {
			a := repoAddress{provider: c.provider, host: c.host, path: c.owner + "/" + strings.ToLower(name), kind: integrations.ObjectRepository}
			if validRepoPath(strings.Split(a.path, "/")) && matches(text, a.path) {
				found = append(found, a)
			}
		}
	}
	return found, slices.ContainsFunc(errs, func(e error) bool { return e != nil })
}

// reachedFirst lists the repositories the agent reaches, then ones it does not.
func (m *repositoryMentions) reachedFirst(conns []gitConnection, connectors []Connector, found []repoAddress) []Mentionable {
	var reached, unreached []Mentionable
	for _, a := range found {
		if _, ok := reachedThrough(conns, connectors, a); ok {
			reached = append(reached, m.item(a, true))
		} else if len(unreached) < mentionGroupLimit {
			unreached = append(unreached, m.item(a, false))
		}
		if len(reached) == mentionGroupLimit {
			break
		}
	}
	return append(reached, unreached...)
}

// objectMentions are the issues and pull requests that runs the caller can read worked on, and a pasted address.
// An object's id is its key, such as github:github.com/acme/api#12.
type objectMentions struct {
	runs  *RunService
	store mentionStore
	repos *repositorySource
}

// held is the objects of runs the caller can read that match f.
func (m *objectMentions) held(ctx context.Context, q *mentionQuery, f mentionObjectFilter) ([]mentionObject, error) {
	scope, err := m.runs.readableRunScope(ctx, q.at.TenantID)
	if err != nil {
		return nil, err
	}
	return m.store.ListMentionObjects(ctx, q.at.TenantID, scope, f)
}

// thing is an object by its key, or by a pasted address. o is the object as a run holds it, nil for none.
func (m *objectMentions) thing(ctx context.Context, q *mentionQuery, a repoAddress, o *mentionObject) (taggedThing, repoAddress, error) {
	if o != nil && a.kind == "" {
		a.kind = o.kind
	}
	a, reached, err := m.repos.reaches(ctx, q, a)
	if err != nil {
		return taggedThing{}, a, err
	}
	t := taggedThing{what: objectWhat(a.kind), url: a.url()}
	if !reached {
		t.unavailable = repositoryNoAccess
	}
	return t, a, nil
}

func (m *objectMentions) resolve(ctx context.Context, q *mentionQuery, id string) (taggedThing, error) {
	a, parsed := parseMentionID(id)
	key := id
	if parsed {
		if a.kind == integrations.ObjectRepository {
			return taggedThing{}, errMentionNotFound
		}
		if a.provider != "" {
			key = a.id()
		}
	}
	held, err := m.held(ctx, q, mentionObjectFilter{Key: key, Limit: 1})
	if err != nil {
		return taggedThing{}, err
	}
	var o *mentionObject
	if len(held) > 0 {
		o = &held[0]
	}
	if parsed {
		t, _, err := m.thing(ctx, q, a, o)
		return t, err
	}
	// An object of another provider is known only from a run that holds it.
	if o == nil || o.url == "" {
		return taggedThing{}, errMentionNotFound
	}
	return taggedThing{what: objectWhat(o.kind), url: o.url}, nil
}

func (m *objectMentions) list(ctx context.Context, q *mentionQuery, text string) ([]Mentionable, string, error) {
	if a, ok := parseRepoAddress(text); ok {
		if a.kind == integrations.ObjectRepository {
			return nil, "", nil
		}
		t, full, err := m.thing(ctx, q, a, nil)
		if err != nil {
			return nil, "", err
		}
		return []Mentionable{{Kind: MentionObject, ID: full.id(), Label: full.label(), Detail: full.path + " · " + t.what, URL: t.url, Unavailable: t.unavailable}}, "", nil
	}
	held, err := m.held(ctx, q, mentionObjectFilter{Text: text, Limit: mentionGroupLimit})
	if err != nil {
		return nil, "", err
	}
	out := make([]Mentionable, 0, len(held))
	for _, o := range held {
		if a, ok := parseMentionID(o.key); ok && a.provider != "" {
			t, full, err := m.thing(ctx, q, a, &o)
			if err != nil {
				return nil, "", err
			}
			out = append(out, Mentionable{Kind: MentionObject, ID: o.key, Label: full.label(), Detail: full.path + " · " + t.what, URL: t.url, Unavailable: t.unavailable})
			continue
		}
		label := cleanOr(o.ref, o.label)
		if label == "" || o.url == "" {
			continue
		}
		out = append(out, Mentionable{Kind: MentionObject, ID: o.key, Label: label, Detail: objectWhat(o.kind), URL: o.url})
	}
	return out, "", nil
}
