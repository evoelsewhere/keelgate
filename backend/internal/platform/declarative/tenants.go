// Package declarative holds the contract between the config command and the services
// that own declarative resources: the items `keelgate apply` applies, the
// endpoints a service serves for them, the refusals of API writes and the
// tenant registry services read for the authoring switch and the tenant budget.
package declarative

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"time"

	"sigs.k8s.io/yaml"
)

// APIAuthoringDisabled is the registry value that locks a tenant's API writes.
const APIAuthoringDisabled = "Disabled"

// Budget is a tenant budget declared on KeelgateTenant.
type Budget struct {
	LimitUSD float64 `json:"limitUSD"`
	// +optional
	ResetCadence string `json:"resetCadence"`
}

// Events configures a tenant's events. It is declared on KeelgateTenant.
type Events struct {
	// RetentionDays is how long the tenant's events are kept. The events
	// service's retention.defaultDays applies when it is unset.
	// +optional
	RetentionDays int `json:"retentionDays,omitempty"`
}

// tenant is one entry of the registry file the config command writes. Only the
// fields services read are decoded.
type tenant struct {
	ID           string  `json:"id"`
	Namespace    string  `json:"namespace"`
	State        string  `json:"state"`
	APIAuthoring string  `json:"apiAuthoring"`
	Budget       *Budget `json:"budget"`
	TicketLimit  float64 `json:"ticketLimitUSD"`
	Events       *Events `json:"events"`
	// StageLabelPrefix is spec.stageLabelPrefix of the tenant.
	StageLabelPrefix string `json:"stageLabelPrefix"`
	// ManagesPlatform is spec.managesPlatform of the tenant.
	ManagesPlatform bool `json:"managesPlatform"`
}

// Registry reads the tenants registry the config command writes. It re-reads
// the file when its modification time or size changes, and on every call while
// it cannot be read or parsed. Such a file, or one that disappears, keeps the
// last good contents and reports the error. An
// unset path, or a file that was never there, lists no tenants and leaves API
// authoring enabled.
type Registry struct {
	path string

	mu      sync.Mutex
	modTime time.Time
	size    int64
	tenants map[string]tenant
	err     error
}

// NewRegistry returns the registry at path.
func NewRegistry(path string) *Registry {
	return &Registry{path: path}
}

// TenantIDs returns the ids of the active tenants, in no particular order.
func (r *Registry) TenantIDs() []string {
	tenants := r.load()
	ids := make([]string, 0, len(tenants))
	for id := range tenants {
		ids = append(ids, id)
	}
	return ids
}

// Active reports whether the tenant is in the registry as an active one. A
// reader without a registry file configured knows no tenant states and reports
// every tenant as active.
func (r *Registry) Active(tenantID string) bool {
	if r.path == "" {
		return true
	}
	_, ok := r.load()[tenantID]
	return ok
}

// TenantForNamespace returns the id of the active tenant whose resources are
// declared in the namespace ns. It reports false for an unknown namespace, for
// an unloaded registry, and when more than one tenant names the namespace.
func (r *Registry) TenantForNamespace(ns string) (string, bool) {
	if ns == "" {
		return "", false
	}
	owner, n := "", 0
	for id, t := range r.load() {
		if t.Namespace == ns {
			owner = id
			n++
		}
	}
	if n != 1 {
		return "", false
	}
	return owner, true
}

// APIAuthoringEnabled reports whether the API may write the tenant's
// declarable items. A tenant missing from the registry keeps the default. An
// unreadable registry with no last good contents refuses writes.
func (r *Registry) APIAuthoringEnabled(tenantID string) bool {
	tenants, err := r.read()
	if err != nil && tenants == nil {
		return false
	}
	return tenants[tenantID].APIAuthoring != APIAuthoringDisabled
}

// ManagesPlatform reports whether the tenant's file says that it manages the platform.
func (r *Registry) ManagesPlatform(tenantID string) bool {
	return r.load()[tenantID].ManagesPlatform
}

// TenantBudget returns the budget declared on the tenant's KeelgateTenant.
func (r *Registry) TenantBudget(tenantID string) (Budget, bool) {
	b := r.load()[tenantID].Budget
	if b == nil {
		return Budget{}, false
	}
	return *b, true
}

// TicketLimit returns what the runs of one ticket may cost together, as the tenant's KeelgateTenant declares it.
func (r *Registry) TicketLimit(tenantID string) (limitUSD float64, declared bool) {
	limitUSD = r.load()[tenantID].TicketLimit
	return limitUSD, limitUSD != 0
}

// StageLabelPrefix returns what the tenant's KeelgateTenant declares that stage labels start with, "" when it declares nothing.
func (r *Registry) StageLabelPrefix(tenantID string) string {
	return r.load()[tenantID].StageLabelPrefix
}

// EventRetentionDays returns the retention of every active tenant that sets one.
func (r *Registry) EventRetentionDays() map[string]int {
	out := map[string]int{}
	for id, t := range r.load() {
		if t.Events != nil && t.Events.RetentionDays > 0 {
			out[id] = t.Events.RetentionDays
		}
	}
	return out
}

// Loaded reports whether the registry holds contents from a good read.
func (r *Registry) Loaded() bool {
	tenants, _ := r.read()
	return tenants != nil
}

// Err reports why the registry file cannot be read or parsed, or nil.
func (r *Registry) Err() error {
	_, err := r.read()
	return err
}

// load returns the active tenants by id.
func (r *Registry) load() map[string]tenant {
	tenants, _ := r.read()
	return tenants
}

func (r *Registry) read() (map[string]tenant, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.path == "" {
		return nil, nil
	}
	info, err := os.Stat(r.path)
	// A registry that was never there leaves every tenant at its defaults. One
	// that disappears keeps its last good contents.
	if errors.Is(err, fs.ErrNotExist) && r.tenants == nil {
		return nil, nil
	}
	if err != nil {
		return r.tenants, fmt.Errorf("stat tenant registry: %w", err)
	}
	// A file that failed is read again on the next call: a read can fail once and leave no trace on the file.
	if r.err == nil && !r.modTime.IsZero() && info.ModTime().Equal(r.modTime) && info.Size() == r.size {
		return r.tenants, nil
	}
	r.modTime, r.size = info.ModTime(), info.Size()
	tenants, err := parseRegistry(r.path)
	if err != nil {
		r.err = err
		return r.tenants, err
	}
	r.tenants, r.err = tenants, nil
	return tenants, nil
}

// parseRegistry returns the active tenants in the file at path, by id.
func parseRegistry(path string) (map[string]tenant, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read tenant registry: %w", err)
	}
	var file struct {
		Tenants []tenant `json:"tenants"`
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse tenant registry %s: %w", path, err)
	}
	tenants := make(map[string]tenant, len(file.Tenants))
	for _, t := range file.Tenants {
		if t.ID != "" && t.State == "active" {
			tenants[t.ID] = t
		}
	}
	return tenants, nil
}
