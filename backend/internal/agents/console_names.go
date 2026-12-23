package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	githubintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
)

// The names and GitHub owners that are taken, as the registry files and the
// console rows show them. A write checks them so that a console integration
// never claims what another item of the tenant holds.

// integrationFiles are the registry files of the integrations, connections and MCP servers.
type integrationFiles struct {
	Integrations, Connections, MCPServers string
}

// registryItem is what the checks read of an element of any of the three files.
type registryItem struct {
	TenantID string `json:"tenant_id"`
	Name     string `json:"name"`
	// integrations.json
	Provider       string `json:"provider"`
	Connection     string `json:"connection"`
	AccountLinking *struct {
		ExternalAccount string `json:"external_account"`
	} `json:"account_linking"`
	// connections.json
	Config json.RawMessage `json:"config"`
}

// readRegistryItems reads one registry file. A file that is not there holds
// nothing; a file that cannot be read or parsed is an error, so that a check
// never passes because it saw nothing.
func readRegistryItems(path string) ([]registryItem, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read registry %q: %w", path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	var items []registryItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("parse registry %q: %w", path, err)
	}
	return items, nil
}

// checkNameFree refuses a name that an integration, connection or MCP server of
// the tenant holds in the registry files, or a platform-wide MCP server holds.
func (f integrationFiles) checkNameFree(tenantID, name string) error {
	for _, file := range []struct {
		path, what string
		global     bool
	}{
		{f.Integrations, "an integration", false},
		{f.Connections, "a connection", false},
		{f.MCPServers, "an MCP server", true},
	} {
		items, err := readRegistryItems(file.path)
		if err != nil {
			return err
		}
		for _, it := range items {
			if it.Name != name {
				continue
			}
			if it.TenantID == tenantID {
				return conflictf("the name %q is already used by %s of this tenant", name, file.what)
			}
			if file.global && it.TenantID == "" {
				return conflictf("the name %q is already used by a platform-wide MCP server", name)
			}
		}
	}
	return nil
}

// checkOwnerFree refuses a GitHub owner that another GitHub integration of the
// tenant has: one in the registry files, or one of rows.
func (f integrationFiles) checkOwnerFree(tenantID, owner string, rows []consoleResource) error {
	taken := func(name string) error {
		return conflictf("the GitHub account %q is already connected by the integration %q", owner, name)
	}
	for _, r := range rows {
		var spec v1.IntegrationSpec
		if err := json.Unmarshal(r.Spec, &spec); err != nil {
			return fmt.Errorf("decode the spec of console integration %s: %w", r.ID, err)
		}
		if spec.GitHub != nil && equalOwner(spec.GitHub.Owner, owner) {
			return taken(r.Name)
		}
	}
	declared, err := f.declaredOwners(tenantID)
	if err != nil {
		return err
	}
	for name, owners := range declared {
		if slices.ContainsFunc(owners, func(o string) bool { return equalOwner(o, owner) }) {
			return taken(name)
		}
	}
	return nil
}

// declaredOwners maps each GitHub integration of the tenant in the registry
// files to the accounts it names.
func (f integrationFiles) declaredOwners(tenantID string) (map[string][]string, error) {
	entries, err := readRegistryItems(f.Integrations)
	if err != nil {
		return nil, err
	}
	connections, err := readRegistryItems(f.Connections)
	if err != nil {
		return nil, err
	}
	owners := map[string]string{}
	for _, c := range connections {
		var config struct {
			Owner string `json:"owner"`
		}
		if c.TenantID != tenantID || len(c.Config) == 0 {
			continue
		}
		if err := json.Unmarshal(c.Config, &config); err != nil {
			return nil, fmt.Errorf("parse the config of connection %q: %w", c.Name, err)
		}
		owners[c.Name] = config.Owner
	}
	out := map[string][]string{}
	for _, e := range entries {
		if e.TenantID != tenantID || e.Provider != githubintegration.Provider {
			continue
		}
		// An integration with no account linking names its owner only on its connection.
		out[e.Name] = []string{owners[e.Connection]}
		if e.AccountLinking != nil {
			out[e.Name] = append(out[e.Name], e.AccountLinking.ExternalAccount)
		}
	}
	return out, nil
}
