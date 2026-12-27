package agents

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// What the run's repositories bring.
// Only repositories known before the start are read, and only with what the
// agent can already read, so a repository never widens the agent's access.

const (
	// maxRunRepositories bounds the repositories read for one run.
	maxRunRepositories = 3
	// repositoriesBudget leaves the start attempt time to create the session.
	repositoriesBudget = 15 * time.Second
	// repositoryUnavailable is why a run starts without what a repository holds.
	repositoryUnavailable = "repository_unavailable"
	contentsPermission    = "contents:"
)

// repositoryResolver reads what repositories hold. The skills-service client implements it.
type repositoryResolver interface {
	ResolveRepositories(ctx context.Context, reader skillsclient.RepositoryReader, harness string, repositories []skillsclient.RepositoryRef) (skillsclient.RunSkills, error)
}

type repositoryContent struct {
	resolver repositoryResolver
	repos    *repositorySource
	// host is GitHub's web host.
	host string
}

// SetRepositoryContent starts runs with what their repositories hold. gitHubWebURL is GitHub's web address.
func (s *RunService) SetRepositoryContent(r repositoryResolver, connections *ConnectionCatalog, integrationsPath, gitHubWebURL string) {
	s.repositories = &repositoryContent{resolver: r, host: gitHubHost(gitHubWebURL),
		repos: &repositorySource{connections: connections, integrationsPath: integrationsPath}}
}

// gitHubHost is the host of GitHub's web address, github.com without one.
func gitHubHost(webURL string) string {
	if u, err := url.Parse(webURL); err == nil && u.Host != "" {
		return integrations.ObjectHost(u.Host)
	}
	return "github.com"
}

// runRepositories are the repositories a run is started for, each with the
// integration the agent may read it with.
func (s *RunService) runRepositories(ctx context.Context, at AgentType, run Run, access *EffectiveAccess) []skillsclient.RepositoryRef {
	if s.repositories == nil || !at.repositoryContentOn() {
		return nil
	}
	out := s.knownRepositories(ctx, run)
	// A delegated run may read what its delegator may, and nothing here checks
	// that person's access to a repository. It gets public ones only, and the
	// rest once the agent clones them through the gateway, which does check.
	if len(out) > 0 && !at.IsDelegated() {
		s.setIntegrations(ctx, at.TenantID, access, out)
	}
	return out
}

// knownRepositories are the repositories the run knows before it starts, at most
// maxRunRepositories: those of its own sources, then those its first message
// tags. Whether its agent may read them is not checked.
func (s *RunService) knownRepositories(ctx context.Context, run Run) []skillsclient.RepositoryRef {
	c := s.repositories
	var out []skillsclient.RepositoryRef
	add := func(address string) {
		owner, repo, ok := c.parse(address)
		if ok && len(out) < maxRunRepositories &&
			!slices.ContainsFunc(out, func(r skillsclient.RepositoryRef) bool { return r.Owner == owner && r.Repo == repo }) {
			out = append(out, skillsclient.RepositoryRef{Owner: owner, Repo: repo})
		}
	}
	for _, src := range run.Sources {
		if namesRepository(src) {
			add(src.URL)
		}
	}
	for _, m := range s.firstMessageMentions(ctx, run.ID) {
		if m.Kind == MentionRepository {
			add(m.URL)
		}
	}
	return out
}

// namesRepository reports a source that says which repository the run is for.
// An observed, inferred or inherited source is not what it was started for.
func namesRepository(src RunSource) bool {
	if src.Origin != "" && src.Origin != RunSourceDirect {
		return false
	}
	return src.Kind == RunSourceRepository || src.Kind == RunSourcePullRequest || src.Kind == RunSourceIssue ||
		strings.Contains(src.URL, "/commit/")
}

// parse reads the owner and name of an https address on GitHub's host.
func (c *repositoryContent) parse(address string) (owner, repo string, ok bool) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return "", "", false
	}
	// skills-service reads owner/name on this host, so an address of another one names a different repository.
	if integrations.ObjectHost(u.Host) != c.host {
		return "", "", false
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segments) < 2 {
		return "", "", false
	}
	owner, repo = strings.ToLower(segments[0]), strings.ToLower(strings.TrimSuffix(segments[1], ".git"))
	return owner, repo, validRepoPath([]string{owner, repo})
}

// firstMessageMentions are the tags of the run's first message.
func (s *RunService) firstMessageMentions(ctx context.Context, runID string) []Mention {
	events, err := s.repo.ListRunEvents(ctx, runID, 0)
	if err != nil {
		s.logger.Warn(ctx, "failed to read the run's first message; its tagged repositories are not read",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
		return nil
	}
	i := slices.IndexFunc(events, func(e RunEvent) bool { return e.EventType == eventHumanMessage })
	if i < 0 {
		return nil
	}
	var message humanMessagePayload
	if json.Unmarshal(events[i].Payload, &message) != nil {
		return nil
	}
	return message.Mentions
}

// setIntegrations names, per repository, the GitHub integration of a connection
// that covers its owner and that the agent may read contents through. Without
// one the integration stays empty and only a public repository is read.
func (s *RunService) setIntegrations(ctx context.Context, tenantID string, access *EffectiveAccess, refs []skillsclient.RepositoryRef) {
	c := s.repositories
	connectors := []Connector{}
	if access != nil {
		for _, x := range access.Connectors {
			if slices.ContainsFunc(x.Actions, func(a string) bool { return strings.HasPrefix(a, contentsPermission) }) {
				connectors = append(connectors, x)
			}
		}
	}
	conns, err := c.repos.gitConnections(ctx, tenantID)
	if err == nil {
		var names map[string]string
		names, err = c.integrationNames(tenantID)
		for i := range refs {
			for _, conn := range conns {
				if conn.provider != github.Provider || names[conn.name] == "" {
					continue
				}
				a := repoAddress{provider: github.Provider, host: c.host, path: refs[i].Owner + "/" + refs[i].Repo}
				if _, ok := reachedThrough([]gitConnection{conn}, connectors, a); ok {
					refs[i].Integration = names[conn.name]
					break
				}
			}
		}
	}
	if err != nil {
		s.logger.Warn(ctx, "failed to read the GitHub integrations; only public repositories are read",
			logging.Field{Key: "tenant_id", Value: tenantID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

// integrationNames are the tenant's GitHub integrations by connection.
func (c *repositoryContent) integrationNames(tenantID string) (map[string]string, error) {
	entries, err := c.repos.integrationEntries()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.TenantID == tenantID && e.Provider == github.Provider && e.Connection != "" {
			out[e.Connection] = e.Name
		}
	}
	return out, nil
}

// addRepositoryPlugins reads refs and puts what they hold after the catalog's
// plugins. A repository that cannot be read is recorded as a plugin that was
// not delivered, and the run starts without it.
func (s *RunService) addRepositoryPlugins(ctx context.Context, at AgentType, runID string, resolved *skillsclient.RunSkills, refs []skillsclient.RepositoryRef) {
	if len(refs) == 0 || s.repositories == nil {
		return
	}
	readCtx, cancel := context.WithTimeout(ctx, repositoriesBudget)
	defer cancel()
	reader := skillsclient.RepositoryReader{TenantID: at.TenantID, Agent: token.AgentPrincipalID(at.TenantID, at.Slug), RunID: runID}
	got, err := s.repositories.resolver.ResolveRepositories(readCtx, reader, string(at.Framework), refs)
	if err != nil {
		s.logger.Warn(ctx, "repository content could not be read, the run starts without it",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
		for _, ref := range refs {
			resolved.Plugins = append(resolved.Plugins, skillsclient.RunPlugin{
				Source: "repository", Name: ref.Owner + "-" + ref.Repo, Origin: sessionmanager.OriginRepository,
				Repository: ref.Owner + "/" + ref.Repo, Bundles: []string{}, Parts: []skillsclient.RunPart{}, Error: repositoryUnavailable,
			})
		}
		return
	}
	names := map[string]bool{}
	for _, p := range resolved.Plugins {
		if p.Error == "" {
			names[sessionmanager.PluginFolder(p.Name)] = true
		}
	}
	for _, p := range got.Plugins {
		p.Origin = sessionmanager.OriginRepository
		if p.Bundles == nil {
			p.Bundles = []string{}
		}
		// The catalog keeps a name both hold.
		if p.Error == "" && names[sessionmanager.PluginFolder(p.Name)] {
			renamed := strings.ReplaceAll(p.Repository, "/", "-")
			for i, skill := range got.Skills {
				if pluginRef(skill) == (skillsclient.PluginRef{Source: p.Source, Name: p.Name}) {
					got.Skills[i].Plugin = renamed
				}
			}
			p.Name = renamed
		}
		names[sessionmanager.PluginFolder(p.Name)] = true
		resolved.Plugins = append(resolved.Plugins, p)
	}
	resolved.Skills = append(resolved.Skills, got.Skills...)
}
