package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	)

// memConsoleStore is ConsoleStore in memory. The Postgres tests run the same flows on the real one.
type memConsoleStore struct {
	mu        sync.Mutex
	finishing sync.Mutex
	resources []consoleResource
	setups    []integrationSetup
	events    []string
	// users are the agents that use an item, by its name.
	users map[string][]AgentType
}

var _ consoleIntegrationStore = (*memConsoleStore)(nil)
var _ consoleIntegrationStore = (*ConsoleStore)(nil)
var _ consoleItemStore = (*memConsoleStore)(nil)
var _ consoleItemStore = (*ConsoleStore)(nil)

func (m *memConsoleStore) ListResources(_ context.Context, tenantID, kind string) ([]consoleResource, error) {
	return m.list(func(r consoleResource) bool { return r.TenantID == tenantID && r.Kind == kind }), nil
}

func (m *memConsoleStore) ResourcesOfKind(_ context.Context, kind string) ([]consoleResource, error) {
	return m.list(func(r consoleResource) bool { return r.Kind == kind }), nil
}

func (m *memConsoleStore) GetResource(_ context.Context, tenantID, kind, name string) (consoleResource, error) {
	rows := m.list(func(r consoleResource) bool { return r.TenantID == tenantID && r.Kind == kind && r.Name == name })
	if len(rows) == 0 {
		return consoleResource{}, ErrResourceNotFound
	}
	return rows[0], nil
}

// writing serializes the writes, as the tenant's lock does.
func (m *memConsoleStore) CreateResource(ctx context.Context, _, _ string,
	build func(context.Context) (consoleResource, error),
) (consoleResource, error) {
	m.finishing.Lock()
	defer m.finishing.Unlock()
	r, err := build(ctx)
	if err != nil {
		return consoleResource{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	r.Version, r.CreatedAt, r.UpdatedAt, r.CredentialUpdatedAt = 1, now, now, now
	m.resources = append(m.resources, r)
	m.record(changeCreated, r, nil)
	return r, nil
}

func (m *memConsoleStore) UpdateResource(ctx context.Context, tenantID, kind, name string, version int64,
	decide func(context.Context, consoleResource) (consoleResource, []string, error),
) (consoleResource, error) {
	m.finishing.Lock()
	defer m.finishing.Unlock()
	before, err := m.GetResource(ctx, tenantID, kind, name)
	if err != nil {
		return consoleResource{}, err
	}
	if version != before.Version {
		return consoleResource{}, ErrResourceVersion
	}
	after, changed, err := decide(ctx, before)
	if err != nil || len(changed) == 0 {
		return before, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	after.Version, after.UpdatedAt = before.Version+1, time.Now().UTC()
	if slices.Contains(changed, changedCredential) {
		after.CredentialUpdatedAt = after.UpdatedAt
	}
	i := slices.IndexFunc(m.resources, func(r consoleResource) bool { return r.ID == before.ID })
	m.resources[i] = after
	m.record(changeUpdated, after, changed)
	return after, nil
}

func (m *memConsoleStore) DeleteResource(ctx context.Context, tenantID, kind, name string) error {
	before, err := m.GetResource(ctx, tenantID, kind, name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if users := m.users[name]; len(users) > 0 {
		return &inUseError{Agents: slices.Clone(users)}
	}
	m.resources = slices.DeleteFunc(m.resources, func(r consoleResource) bool { return r.ID == before.ID })
	m.record(changeDeleted, before, nil)
	return nil
}

func (m *memConsoleStore) record(change int, r consoleResource, changed []string) {
	e := resourceEvent(change, r, changed)
	raw, _ := json.Marshal(e)
	m.events = append(m.events, string(raw))
}

func (m *memConsoleStore) list(keep func(consoleResource) bool) []consoleResource {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []consoleResource
	for _, r := range m.resources {
		if keep(r) {
			r.Sealed = maps.Clone(r.Sealed)
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b consoleResource) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func (m *memConsoleStore) AllResources(context.Context) ([]consoleResource, error) {
	return m.list(func(consoleResource) bool { return true }), nil
}

func (m *memConsoleStore) TenantResources(_ context.Context, tenantID string) ([]consoleResource, error) {
	return m.list(func(r consoleResource) bool { return r.TenantID == tenantID }), nil
}

func (m *memConsoleStore) ListIntegrations(_ context.Context, tenantID string) ([]consoleResource, error) {
	return m.list(func(r consoleResource) bool { return r.TenantID == tenantID }), nil
}

func (m *memConsoleStore) one(keep func(consoleResource) bool) (consoleResource, error) {
	if out := m.list(keep); len(out) > 0 {
		return out[0], nil
	}
	return consoleResource{}, ErrIntegrationNotFound
}

func (m *memConsoleStore) GetIntegration(_ context.Context, tenantID, name string) (consoleResource, error) {
	return m.one(func(r consoleResource) bool { return r.TenantID == tenantID && r.Name == name })
}

func (m *memConsoleStore) IntegrationByID(_ context.Context, tenantID, id string) (consoleResource, error) {
	return m.one(func(r consoleResource) bool { return r.TenantID == tenantID && r.ID == id })
}

func (m *memConsoleStore) DeleteExpiredSetups(_ context.Context, tenantID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setups = slices.DeleteFunc(m.setups, func(s integrationSetup) bool {
		return !s.ExpiresAt.After(time.Now()) && (tenantID == "" || s.TenantID == tenantID)
	})
	return nil
}

// find returns the index of a live setup, or -1. The caller holds mu.
func (m *memConsoleStore) find(keep func(integrationSetup) bool) int {
	return slices.IndexFunc(m.setups, func(s integrationSetup) bool { return s.ExpiresAt.After(time.Now()) && keep(s) })
}

func (m *memConsoleStore) ListSetups(_ context.Context, tenantID string) ([]integrationSetup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []integrationSetup
	for _, s := range m.setups {
		if s.TenantID == tenantID && s.ExpiresAt.After(time.Now()) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memConsoleStore) GetSetup(_ context.Context, tenantID, id string) (integrationSetup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.find(func(s integrationSetup) bool { return s.TenantID == tenantID && s.ID == id }); i >= 0 {
		return m.setups[i], nil
	}
	return integrationSetup{}, ErrSetupNotFound
}

func (m *memConsoleStore) InsertSetup(_ context.Context, st integrationSetup) (integrationSetup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(m.setups, func(s integrationSetup) bool { return s.TenantID == st.TenantID && s.Name == st.Name }) {
		return integrationSetup{}, errSetupNameTaken
	}
	st.CreatedAt = time.Now().UTC()
	m.setups = append(m.setups, st)
	return st, nil
}

func (m *memConsoleStore) ClaimSetup(_ context.Context, stateHash, tenantID, principalID string) (integrationSetup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.find(func(s integrationSetup) bool {
		return stateHash != "" && s.StateHash == stateHash && s.TenantID == tenantID && s.PrincipalID == principalID
	})
	if i < 0 {
		return integrationSetup{}, ErrSetupNotFound
	}
	m.setups[i].StateHash = ""
	return m.setups[i], nil
}

func (m *memConsoleStore) CompleteSetup(_ context.Context, tenantID, id string, app consoleApp, sealed map[string]string, expires time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.setups, func(s integrationSetup) bool { return s.TenantID == tenantID && s.ID == id })
	if i < 0 {
		return ErrSetupNotFound
	}
	m.setups[i].App, m.setups[i].Sealed, m.setups[i].ExpiresAt = &app, sealed, expires
	return nil
}

func (m *memConsoleStore) DeleteSetup(_ context.Context, tenantID, id, principalID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.find(func(s integrationSetup) bool {
		return s.TenantID == tenantID && s.ID == id && (s.App != nil || s.PrincipalID == principalID)
	})
	if i < 0 {
		return ErrSetupNotFound
	}
	m.setups = slices.Delete(m.setups, i, i+1)
	return nil
}

func (m *memConsoleStore) CreateFromSetup(ctx context.Context, tenantID, id string,
	build func(ctx context.Context, st integrationSetup, others []consoleResource) (consoleResource, error),
) (consoleResource, error) {
	m.finishing.Lock()
	defer m.finishing.Unlock()
	st, err := m.GetSetup(ctx, tenantID, id)
	if err != nil {
		return consoleResource{}, err
	}
	others, _ := m.ListIntegrations(ctx, tenantID)
	r, err := build(ctx, st, others)
	if err != nil {
		return consoleResource{}, err
	}
	if _, err = m.GetIntegration(ctx, tenantID, r.Name); err == nil {
		return consoleResource{}, errResourceNameTaken
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	r.Version, r.CreatedAt, r.UpdatedAt, r.CredentialUpdatedAt = 1, now, now, now
	m.resources = append(m.resources, r)
	m.setups = slices.DeleteFunc(m.setups, func(s integrationSetup) bool { return s.ID == id })
	m.record(changeCreated, r, nil)
	return r, nil
}

func (m *memConsoleStore) UpdateIntegration(ctx context.Context, tenantID, name string, version int64,
	decide func(consoleResource) (consoleResource, []string, error),
) (consoleResource, error) {
	before, err := m.GetIntegration(ctx, tenantID, name)
	if err != nil {
		return consoleResource{}, err
	}
	if version != before.Version {
		return consoleResource{}, ErrIntegrationVersion
	}
	after, changed, err := decide(before)
	if err != nil || len(changed) == 0 {
		return before, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	after.Version, after.UpdatedAt = before.Version+1, time.Now().UTC()
	if slices.Contains(changed, changedCredential) {
		after.CredentialUpdatedAt = after.UpdatedAt
	}
	i := slices.IndexFunc(m.resources, func(r consoleResource) bool { return r.ID == before.ID })
	if i < 0 {
		return consoleResource{}, ErrIntegrationNotFound
	}
	m.resources[i] = after
	m.record(changeUpdated, after, changed)
	return after, nil
}

func (m *memConsoleStore) DeleteIntegration(ctx context.Context, tenantID, name string) error {
	before, err := m.GetIntegration(ctx, tenantID, name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resources = slices.DeleteFunc(m.resources, func(r consoleResource) bool { return r.ID == before.ID })
	m.record(changeDeleted, before, nil)
	return nil
}

// dump is everything the store holds, as a database dump would show it.
func (m *memConsoleStore) dump() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, _ := json.Marshal(m.resources)
	setups, _ := json.Marshal(m.setups)
	return fmt.Sprintf("%s\n%s\n%s", rows, setups, strings.Join(m.events, "\n"))
}
