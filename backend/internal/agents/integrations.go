package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/check"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// integrationStaleAfter is how long an integration's MCP server may go
// without a discovered tool before the integration is failing. The tool
// gateway reports a server as stale after the same interval.
const integrationStaleAfter = 15 * time.Minute

// The values of Integration.Source and Integration.State.
const (
	integrationDeclared   = "declared"
	integrationConsole    = "console"
	integrationConnecting = "connecting"
	integrationConnected  = "connected"
)

// ErrIntegrationNotFound is returned for a name the tenant has not declared.
var ErrIntegrationNotFound = errors.New("integration not found")

// Integration is one integration as the console reads it.
type Integration struct {
	Name           string                    `json:"name"`
	Provider       string                    `json:"provider"`
	DisplayName    string                    `json:"display_name"`
	Repository     string                    `json:"repository"`
	TriggerSource  string                    `json:"trigger_source"`
	Connection     string                    `json:"connection"`
	MCPServer      string                    `json:"mcp_server"`
	WebhookPath    string                    `json:"webhook_path"`
	AccountLinking IntegrationAccountLinking `json:"account_linking"`
	// Triggers and Agents count the triggers and agents that use the integration.
	Triggers int `json:"triggers"`
	Agents   int `json:"agents"`
	// Fault is the one problem an admin must act on. It is omitted on a working integration.
	Fault *IntegrationFault `json:"fault,omitempty"`
	// Check is the last check of a GitHub integration by using it. It is omitted before the first one and for others.
	Check *IntegrationCheck `json:"check,omitempty"`
	// Source is declared, for an integration of a file, or console.
	Source string `json:"source"`
	// State is connecting until config-sync has put a console integration into service, else connected.
	State string `json:"state"`
	// Console is set for a console integration only.
	Console *IntegrationConsole `json:"console,omitempty"`
}

// IntegrationConsole is what the console knows of an integration it created.
type IntegrationConsole struct {
	Version             int64     `json:"version"`
	CreatedBy           string    `json:"created_by"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
	CredentialUpdatedAt time.Time `json:"credential_updated_at"`
	AccountLinking      bool      `json:"account_linking"`
	Tools               bool      `json:"tools"`
	Feedback            bool      `json:"feedback"`
	SettingsURL         string    `json:"settings_url"`
	InstallationURL     string    `json:"installation_url"`
	// CommentAccount is the GitHub account that posts comments. It is omitted when the App posts them.
	CommentAccount string `json:"comment_account,omitempty"`
	// The rest is of the providers of a form, not of GitHub.
	Account  string                      `json:"account,omitempty"`
	Address  string                      `json:"address,omitempty"`
	ClientID string                      `json:"client_id,omitempty"`
	Warnings []integrations.CheckWarning `json:"warnings,omitempty"`
}

// IntegrationAccountLinking says whether people can link an account.
type IntegrationAccountLinking struct {
	Enabled       bool `json:"enabled"`
	EmailMatching bool `json:"email_matching"`
}

// IntegrationFault kinds are needs_setup, invalid_manifest, out_of_sync, failing and expiring, which works still.
type IntegrationFault struct {
	Kind    string `json:"kind"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// integrationRegistryEntry is the part of an integrations.json element this
// service reads. `keelgate apply` renders the file.
type integrationRegistryEntry struct {
	TenantID       string            `json:"tenant_id"`
	UID            string            `json:"uid"`
	Origin         string            `json:"origin"`
	Name           string            `json:"name"`
	Provider       string            `json:"provider"`
	DisplayName    string            `json:"display_name"`
	Repository     string            `json:"repository"`
	TriggerSource  string            `json:"trigger_source"`
	Connection     string            `json:"connection"`
	MCPServer      string            `json:"mcp_server"`
	WebhookPath    string            `json:"webhook_path"`
	ReadySince     *time.Time        `json:"ready_since"`
	Fault          *IntegrationFault `json:"fault"`
	AccountLinking *struct {
		EmailMatching bool `json:"email_matching"`
	} `json:"account_linking"`
}

// integrationUsage is what the tables say about one integration.
type integrationUsage struct {
	Triggers, Agents int
	// ToolsFresh reports a tool of the MCP server discovered within the stale window.
	ToolsFresh bool
}

// integrationUsageReader counts the triggers and agents that use an integration's children.
type integrationUsageReader interface {
	IntegrationUsage(ctx context.Context, tenantID, triggerSource, connection, mcpServer string, staleAfter time.Duration) (integrationUsage, error)
}

// consoleIntegrationReader reads the rows of the console integrations.
type consoleIntegrationReader interface {
	ListIntegrations(ctx context.Context, tenantID string) ([]consoleResource, error)
}

// integrationCheckReader reads what the checks of a tenant's integrations found, by the integration's UID.
type integrationCheckReader interface {
	ListIntegrationChecks(ctx context.Context, tenantID string) (map[string]*integrationCheck, error)
}

// IntegrationService serves the tenant's integrations: those of the mounted
// registry file, and the console's rows that are not in it yet.
type IntegrationService struct {
	file   *integrations.Registry[integrationRegistryEntry]
	usage  integrationUsageReader
	logger logging.Logger
	now    func() time.Time

	// console and tenants are nil on a service with no console authoring.
	console      consoleIntegrationReader
	tenants      authoringSwitch
	gitHubWebURL string
	// checks is nil on a service that checks no connection.
	checks integrationCheckReader
}

// NewIntegrationService reads the registry at path. An empty path or a missing file yields no integrations.
func NewIntegrationService(path string, usage integrationUsageReader, logger logging.Logger) *IntegrationService {
	return &IntegrationService{file: integrations.NewRegistry[integrationRegistryEntry](path, nil), usage: usage, logger: logger, now: time.Now}
}

// WithConsole adds the console's integrations. gitHubWebURL is GitHub's web address.
func (s *IntegrationService) WithConsole(console consoleIntegrationReader, tenants authoringSwitch, gitHubWebURL string) *IntegrationService {
	s.console, s.tenants, s.gitHubWebURL = console, tenants, gitHubWebURL
	return s
}

// WithChecks adds what the regular checks of the GitHub connections found.
func (s *IntegrationService) WithChecks(checks integrationCheckReader) *IntegrationService {
	s.checks = checks
	return s
}

// merged returns the tenant's integrations with their checks.
func (s *IntegrationService) merged(ctx context.Context, tenantID string) ([]mergedIntegration, error) {
	entries, rows, err := s.sources(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := merge(entries, rows)
	if s.checks == nil {
		return out, nil
	}
	checks, err := s.checks.ListIntegrationChecks(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if !out[i].connecting {
			out[i].check = checks[out[i].entry.checkUID()]
		}
	}
	return out, nil
}

// APIAuthoring reports whether the tenant's integrations can be written through the API.
func (s *IntegrationService) APIAuthoring(tenantID string) bool {
	return s.tenants != nil && s.tenants.APIAuthoringEnabled(tenantID)
}

// fromConsole reports whether the entry is one config-sync wrote.
func (e *integrationRegistryEntry) fromConsole() bool {
	return e.Origin == integrationConsole || declarative.IsConsoleUID(e.UID)
}

// declared reports whether a file declares the tenant's integration of name.
func (s *IntegrationService) declared(ctx context.Context, tenantID, name string) (bool, error) {
	entries, err := s.load(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(entries, func(e integrationRegistryEntry) bool {
		return e.TenantID == tenantID && e.Name == name && !e.fromConsole()
	}), nil
}

// List returns the tenant's integrations by name.
func (s *IntegrationService) List(ctx context.Context, tenantID string) ([]Integration, error) {
	list, err := s.merged(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := []Integration{}
	for _, m := range list {
		item, err := s.integration(ctx, tenantID, m)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

// Get returns one of the tenant's integrations, or ErrIntegrationNotFound.
func (s *IntegrationService) Get(ctx context.Context, tenantID, name string) (Integration, error) {
	list, err := s.merged(ctx, tenantID)
	if err != nil {
		return Integration{}, err
	}
	for _, m := range list {
		if m.entry.Name == name {
			return s.integration(ctx, tenantID, m)
		}
	}
	return Integration{}, ErrIntegrationNotFound
}

// sources reads the tenant's registry entries and console rows.
func (s *IntegrationService) sources(ctx context.Context, tenantID string) ([]integrationRegistryEntry, []consoleResource, error) {
	all, err := s.load(ctx)
	if err != nil {
		return nil, nil, err
	}
	var entries []integrationRegistryEntry
	for _, e := range all {
		if e.TenantID == tenantID {
			entries = append(entries, e)
		}
	}
	if s.console == nil {
		return entries, nil, nil
	}
	rows, err := s.console.ListIntegrations(ctx, tenantID)
	return entries, rows, err
}

// mergedIntegration is one integration before its counts: its registry entry,
// or one made from its row while it has none, and its row when it has one.
type mergedIntegration struct {
	entry integrationRegistryEntry
	row   *consoleResource
	// connecting is set for a row that is not in the registry yet.
	connecting bool
	// check is nil for one that is not checked.
	check *integrationCheck
}

// merge joins the registry entries and the console rows of one tenant, by
// name. A console entry with no row is being withdrawn and is left out. A
// declared entry wins over a console item of its name: it is the one in service.
func merge(entries []integrationRegistryEntry, rows []consoleResource) []mergedIntegration {
	byUID := map[string]*consoleResource{}
	for i := range rows {
		byUID[declarative.ConsoleUID(rows[i].ID)] = &rows[i]
	}
	declared := map[string]bool{}
	for _, e := range entries {
		if !e.fromConsole() {
			declared[e.Name] = true
		}
	}
	var out []mergedIntegration
	for _, e := range entries {
		if !e.fromConsole() {
			out = append(out, mergedIntegration{entry: e})
			continue
		}
		row, ok := byUID[e.UID]
		if !ok {
			continue
		}
		delete(byUID, e.UID)
		if !declared[e.Name] {
			out = append(out, mergedIntegration{entry: e, row: row})
		}
	}
	for i := range rows {
		if _, left := byUID[declarative.ConsoleUID(rows[i].ID)]; left && !declared[rows[i].Name] {
			out = append(out, mergedIntegration{row: &rows[i], connecting: true,
				entry: integrationRegistryEntry{TenantID: rows[i].TenantID, Name: rows[i].Name}})
		}
	}
	slices.SortStableFunc(out, func(a, b mergedIntegration) int { return strings.Compare(a.entry.Name, b.entry.Name) })
	return out
}

// integration is the merged item as the console reads it.
func (s *IntegrationService) integration(ctx context.Context, tenantID string, m mergedIntegration) (Integration, error) {
	if m.row == nil {
		return s.fromEntry(ctx, tenantID, m.entry, false, m.check)
	}
	var spec v1.IntegrationSpec
	if err := json.Unmarshal(m.row.Spec, &spec); err != nil {
		return Integration{}, fmt.Errorf("decode the spec of integration %q: %w", m.row.Name, err)
	}
	e := m.entry
	if m.connecting {
		e.Provider = spec.Provider
		def, _ := integrations.ByProvider(spec.Provider)
		if def.Events != nil {
			e.TriggerSource, e.WebhookPath = m.row.Name, "/api/v1/webhooks/"+m.row.ID
		}
		if def.Credentials != nil {
			e.Connection = m.row.Name
		}
		if toolsEnabled(spec) && projectsTools(spec) {
			e.MCPServer = m.row.Name
		}
	}
	// The row is what was last saved; the registry follows it.
	e.DisplayName = spec.DisplayName
	out, err := s.fromEntry(ctx, tenantID, e, m.connecting, m.check)
	if err != nil {
		return Integration{}, err
	}
	if m.connecting {
		out.State = integrationConnecting
		out.AccountLinking = IntegrationAccountLinking{Enabled: spec.AccountLinking != nil}
	}
	out.Source = integrationConsole
	out.Console = &IntegrationConsole{
		Version: m.row.Version, CreatedBy: m.row.CreatedBy, CreatedAt: m.row.CreatedAt, UpdatedAt: m.row.UpdatedAt,
		CredentialUpdatedAt: m.row.CredentialUpdatedAt, AccountLinking: spec.AccountLinking != nil,
		Tools: toolsEnabled(spec), Feedback: feedbackEnabled(spec),
	}
	if form, ok := providerForms[spec.Provider]; ok {
		out.Console.SettingsURL = form.settingsURL(m.row.Details)
		out.Console.Account, out.Console.Address = m.row.Details.Account, m.row.Details.Address
		out.Console.ClientID, out.Console.Warnings = m.row.Details.ClientID, m.row.Details.Warnings
	} else {
		out.Console.SettingsURL = appSettingsURL(s.gitHubWebURL, m.row.Details)
		out.Console.CommentAccount = m.row.Details.CommentAccount
	}
	if spec.GitHub != nil {
		out.Console.InstallationURL = installationSettingsURL(s.gitHubWebURL, m.row.Details, spec.GitHub.InstallationID)
	}
	return out, nil
}

// projectsTools reports whether the integration has an MCP server. One that
// keelgate runs counts, as config-sync knows its address.
func projectsTools(spec v1.IntegrationSpec) bool {
	def, ok := integrations.ByProvider(spec.Provider)
	if !ok || def.Tools == nil {
		return false
	}
	contract := check.ContractSpec("", "", spec)
	contract.PlatformMCP = "platform"
	return def.Tools.DefaultEndpoint(contract) != ""
}

// fromEntry adds the counts and the failing check to a registry entry.
// An integration that is connecting is not at fault. A fault of its setup comes first, then what its check found,
// which is more exact than tools that do not answer.
func (s *IntegrationService) fromEntry(ctx context.Context, tenantID string, e integrationRegistryEntry, connecting bool, check *integrationCheck) (Integration, error) {
	usage, err := s.usage.IntegrationUsage(ctx, tenantID, e.TriggerSource, e.Connection, e.MCPServer, integrationStaleAfter)
	if err != nil {
		return Integration{}, err
	}
	out := Integration{
		Name: e.Name, Provider: e.Provider, DisplayName: e.DisplayName, Repository: e.Repository,
		TriggerSource: e.TriggerSource, Connection: e.Connection, MCPServer: e.MCPServer, WebhookPath: e.WebhookPath,
		Triggers: usage.Triggers, Agents: usage.Agents, Fault: e.Fault,
		Source: integrationDeclared, State: integrationConnected,
	}
	if e.AccountLinking != nil {
		out.AccountLinking = IntegrationAccountLinking{Enabled: true, EmailMatching: e.AccountLinking.EmailMatching}
	}
	out.Check = check.shown()
	if out.Fault == nil {
		out.Fault = check.fault(s.now())
	}
	settled := e.ReadySince != nil && s.now().Sub(*e.ReadySince) > integrationStaleAfter
	if out.Fault == nil && !connecting && e.MCPServer != "" && settled && !usage.ToolsFresh {
		out.Fault = &IntegrationFault{
			Kind:    "failing",
			Reason:  "Tools are not responding",
			Message: fmt.Sprintf("MCP server %s has listed no tools in the last %d minutes.", e.MCPServer, int(integrationStaleAfter.Minutes())),
		}
	}
	return out, nil
}

func (s *IntegrationService) load(ctx context.Context) ([]integrationRegistryEntry, error) {
	entries, err := s.file.Entries()
	if errors.Is(err, os.ErrNotExist) {
		s.logger.Warn(ctx, "integration registry file does not exist", logging.Field{Key: "error", Value: err.Error()})
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// IntegrationUsage counts the triggers on the integration's source and the
// live agents that attach its connection or hold a tool scope on its MCP
// server. An empty child name matches nothing.
func (r *PostgresRepository) IntegrationUsage(ctx context.Context, tenantID, triggerSource, connection, mcpServer string, staleAfter time.Duration) (integrationUsage, error) {
	var u integrationUsage
	err := r.pool.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM triggers t JOIN webhook_sources s ON s.id = t.source_id AND s.tenant_id = t.tenant_id
		    WHERE t.tenant_id = $1 AND s.name = $2 AND s.source = 'declared'),
		  (SELECT count(*) FROM agent_types a
		    WHERE a.tenant_id = $1 AND a.deleted_at IS NULL
		      AND (($3 <> '' AND a.connectors @> jsonb_build_array(jsonb_build_object('connection', $3::text)))
		        OR ($4 <> '' AND EXISTS (SELECT 1 FROM unnest(a.mcp_tools) m
		             WHERE split_part(m, ':', 1) = 'mcp' AND split_part(m, ':', 2) = $4 AND m LIKE '%:use')))),
		  EXISTS (SELECT 1 FROM mcp_tools WHERE tenant_id = $1 AND server_slug = $4 AND discovered_at > now() - $5::interval)`,
		tenantID, triggerSource, connection, mcpServer, staleAfter).Scan(&u.Triggers, &u.Agents, &u.ToolsFresh)
	if err != nil {
		return u, fmt.Errorf("query integration usage: %w", err)
	}
	return u, nil
}
