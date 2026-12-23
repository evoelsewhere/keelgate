package agents

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/check"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// The connections, MCP servers and OAuth clients that are added, changed and
// deleted in the console. See
// docs/adr/2026-12-23-console-connections-tools-and-clients.md.

const (
	// fieldCredential is the sealed field of a connection's credential.
	fieldCredential = "credential"
	// headerFieldPrefix starts the sealed field of an MCP credential header.
	headerFieldPrefix = "header-"

	// defaultReintrospectSeconds is how often a console server's tools are read
	// again when the request does not say.
	defaultReintrospectSeconds = 900
	maxReintrospectSeconds     = 24 * 60 * 60

	// reservedMCPServerName is the platform's own MCP server.
	reservedMCPServerName = "keelgate"

	maxAddressLength  = 2048
	maxCACertLength   = 32 << 10
	maxRedirectURIs   = 20
	maxClientIDLength = 128
)

var (
	// ErrResourceNotFound is a name the tenant has no item of.
	ErrResourceNotFound = errors.New("not found")
	// ErrResourceVersion refuses a change made from an older read.
	ErrResourceVersion = errors.New("changed since you read it; load it again")

	errCredentialRequired = errors.New("enter the credential again: it would be sent to a new place")
	errClientIDTaken      = errors.New("this client id is taken")

	hostPattern     = regexp.MustCompile(`^[a-z0-9]([-a-z0-9_]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9_]*[a-z0-9])?)*(:[0-9]{1,5})?$`)
	clientIDPattern = regexp.MustCompile(`^[!-~]+$`)
)

// consoleItemStore is what the console items need of the rows.
type consoleItemStore interface {
	ListResources(ctx context.Context, tenantID, kind string) ([]consoleResource, error)
	TenantResources(ctx context.Context, tenantID string) ([]consoleResource, error)
	ResourcesOfKind(ctx context.Context, kind string) ([]consoleResource, error)
	GetResource(ctx context.Context, tenantID, kind, name string) (consoleResource, error)
	ListSetups(ctx context.Context, tenantID string) ([]integrationSetup, error)
	CreateResource(ctx context.Context, tenantID, kind string, build func(context.Context) (consoleResource, error)) (consoleResource, error)
	UpdateResource(ctx context.Context, tenantID, kind, name string, version int64,
		decide func(context.Context, consoleResource) (consoleResource, []string, error)) (consoleResource, error)
	DeleteResource(ctx context.Context, tenantID, kind, name string) error
}

// agentVisibility keeps of agents those the caller may read.
type agentVisibility interface {
	filterAgentTypes(ctx context.Context, ats []AgentType) ([]AgentType, error)
}

// ConsoleItemsConfig is what the console items work with beside the rows.
type ConsoleItemsConfig struct {
	// The registry files whose names, hosts and client ids an item must not take.
	IntegrationsPath, ConnectionsPath, MCPServersPath, OAuthClientsPath string
	// AllowPrivateEndpoints is the operator's KEELGATE_ENDPOINTS_ALLOW_PRIVATE.
	// Without it an MCP server's address must use https.
	AllowPrivateEndpoints bool
}

// ConsoleItems serves the tenant's connections, MCP servers and OAuth clients,
// those of files and those of the console, and writes the console's.
type ConsoleItems struct {
	store   consoleItemStore
	box     *secretbox.Box
	tenants authoringSwitch
	agents  agentVisibility
	catalog *ConnectionCatalog
	files   integrationFiles
	cfg     ConsoleItemsConfig
}

// NewConsoleItems returns the service. catalog reads connections.json.
func NewConsoleItems(store consoleItemStore, box *secretbox.Box, tenants authoringSwitch, visibility agentVisibility,
	catalog *ConnectionCatalog, cfg ConsoleItemsConfig,
) *ConsoleItems {
	return &ConsoleItems{
		store: store, box: box, tenants: tenants, agents: visibility, catalog: catalog, cfg: cfg,
		files: integrationFiles{Integrations: cfg.IntegrationsPath, Connections: cfg.ConnectionsPath, MCPServers: cfg.MCPServersPath},
	}
}

// APIAuthoring reports whether the tenant's items can be written through the API.
func (s *ConsoleItems) APIAuthoring(tenantID string) bool {
	return s.tenants.APIAuthoringEnabled(tenantID)
}

func (s *ConsoleItems) writable(tenantID string) error {
	if !s.APIAuthoring(tenantID) {
		return declarative.ErrAPIAuthoringDisabled
	}
	return nil
}

// authorable refuses a write in a locked tenant, to an item of a file and to a
// part of an integration.
func (s *ConsoleItems) authorable(ctx context.Context, tenantID, kind, name string) error {
	if err := s.writable(tenantID); err != nil {
		return err
	}
	path := map[string]string{v1.KindConnection: s.cfg.ConnectionsPath, v1.KindMCPServer: s.cfg.MCPServersPath, v1.KindOAuthClient: s.cfg.OAuthClientsPath}[kind]
	entries, err := readRegistryItems(path)
	if err != nil {
		return err
	}
	for _, e := range entries {
		// A platform-wide MCP server has no tenant.
		if e.Name != name || e.TenantID != tenantID && (kind != v1.KindMCPServer || e.TenantID != "") {
			continue
		}
		if e.Origin != declarative.OriginConsole {
			return declarative.ErrManagedByResource
		}
	}
	_, err = s.store.GetResource(ctx, tenantID, kind, name)
	if errors.Is(err, ErrResourceNotFound) && kind != v1.KindOAuthClient {
		if _, igErr := s.store.GetResource(ctx, tenantID, v1.KindIntegration, name); igErr == nil {
			return conflictf("%q is part of an integration: change it on the integration", name)
		}
	}
	return err
}

// rowHoldsName refuses a name that a console integration, connection or MCP server holds.
func rowHoldsName(rows []consoleResource, name string) error {
	what := map[string]string{v1.KindIntegration: "an integration", v1.KindConnection: "a connection", v1.KindMCPServer: "an MCP server"}
	for _, r := range rows {
		if w, ok := what[r.Kind]; ok && r.Name == name {
			return conflictf("the name %q is already used by %s of this tenant", name, w)
		}
	}
	return nil
}

// checkName refuses a name that another integration, connection or MCP server
// of the tenant holds, or a setup of an integration. It runs under the lock.
func (s *ConsoleItems) checkName(ctx context.Context, tenantID, name string) error {
	rows, err := s.store.TenantResources(ctx, tenantID)
	if err != nil {
		return err
	}
	if err = rowHoldsName(rows, name); err != nil {
		return err
	}
	setups, err := s.store.ListSetups(ctx, tenantID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(setups, func(st integrationSetup) bool { return st.Name == name }) {
		return conflictf("the name %q is used by a setup that is not finished", name)
	}
	return s.files.checkNameFree(tenantID, name)
}

func specOf[T any](r consoleResource) (T, error) {
	var spec T
	if err := json.Unmarshal(r.Spec, &spec); err != nil {
		return spec, fmt.Errorf("decode the spec of console %s %q: %w", r.Kind, r.Name, err)
	}
	return spec, nil
}

func (s *ConsoleItems) seal(kind, tenantID, name, field string, value []byte) (string, error) {
	sealed, err := s.box.Seal(secretbox.ConsoleCredentialPlace(kind, tenantID, name, field), value)
	if err != nil {
		return "", fmt.Errorf("seal the %s of %s %q: %w", field, kind, name, err)
	}
	return sealed, nil
}

// credentialValue checks one credential as the reconciler does. No message holds it.
func credentialValue(what string, value secretbox.Secret) ([]byte, error) {
	v, problem := check.Credential([]byte(value.Reveal()))
	if problem != "" {
		return nil, invalidf("%s %s", what, problem)
	}
	return v, nil
}

func encodeSpec(kind, name string, spec any) (json.RawMessage, error) {
	raw, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("encode the spec of %s %q: %w", kind, name, err)
	}
	return raw, nil
}

func newConsoleResource(tenantID, principalID, kind, name string, spec json.RawMessage, sealed map[string]string) consoleResource {
	return consoleResource{
		ID: uuid.NewString(), TenantID: tenantID, Kind: kind, Name: name, Spec: spec, Sealed: sealed,
		CreatedBy: principalID, UpdatedBy: principalID,
	}
}

// ─── Connections ─────────────────────────────────────────────────────────────

// ConnectionConfig is the settings of an apikey connection.
type ConnectionConfig struct {
	Headers        []platformconns.APIKeyHeader `json:"headers,omitempty"`
	PlaceholderEnv string                       `json:"placeholder_env,omitempty"`
	GitBasicUser   string                       `json:"git_basic_user,omitempty"`
}

// declared is the config as a Connection resource holds it, or nil for none.
func (c *ConnectionConfig) declared() (json.RawMessage, error) {
	if c == nil {
		return nil, nil
	}
	out := map[string]any{}
	if c.Headers != nil {
		out["headers"] = c.Headers
	}
	if c.PlaceholderEnv != "" {
		out["placeholderEnv"] = c.PlaceholderEnv
	}
	if c.GitBasicUser != "" {
		out["gitBasicUser"] = c.GitBasicUser
	}
	if len(out) == 0 {
		return nil, nil
	}
	return json.Marshal(out)
}

// configView reads the config of a stored connection.
func configView(raw json.RawMessage) *ConnectionConfig {
	var c struct {
		Headers        []platformconns.APIKeyHeader `json:"headers"`
		PlaceholderEnv string                       `json:"placeholderEnv"`
		GitBasicUser   string                       `json:"gitBasicUser"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &c) != nil {
		return nil
	}
	return &ConnectionConfig{Headers: c.Headers, PlaceholderEnv: c.PlaceholderEnv, GitBasicUser: c.GitBasicUser}
}

// ConnectionCreate is a new connection.
type ConnectionCreate struct {
	Name       string            `json:"name"`
	Adapter    string            `json:"adapter"`
	BaseHost   string            `json:"base_host"`
	CACert     string            `json:"ca_cert"`
	Config     *ConnectionConfig `json:"config"`
	Credential secretbox.Secret  `json:"credential"`
}

// ConnectionChange changes a connection. A field that is absent stays.
type ConnectionChange struct {
	Version    int64             `json:"version"`
	Adapter    string            `json:"adapter"`
	BaseHost   *string           `json:"base_host"`
	CACert     *string           `json:"ca_cert"`
	Config     *ConnectionConfig `json:"config"`
	Credential secretbox.Secret  `json:"credential"`
}

func normalizeBaseHost(host string) string { return strings.ToLower(strings.TrimSpace(host)) }

// validateConnection applies the rules of the reconciler, and those of an
// address a person typed.
func validateConnection(name string, spec v1.ConnectionSpec) error {
	if spec.Adapter != platformconns.AdapterAPIKey && spec.Adapter != platformconns.AdapterKubernetesBearer {
		return invalidf("adapter must be apikey or kubernetes")
	}
	resource := v1.Connection{ObjectMeta: v1.ObjectMeta{Name: name}, Spec: spec}
	if err := resource.Validate(); err != nil {
		return invalidf("%s", err.Error())
	}
	if problem := check.Connection(spec, false); problem != "" {
		return invalidf("%s", problem)
	}
	if len(spec.BaseHost) > 260 || !hostPattern.MatchString(spec.BaseHost) || !validPort(spec.BaseHost) {
		return invalidf("base_host must be a host name, with a port when it is not 443, and no scheme or path")
	}
	if spec.Adapter != platformconns.AdapterAPIKey && len(spec.Config) > 0 {
		return invalidf("config is for apikey connections only")
	}
	if spec.CACert != "" && (len(spec.CACert) > maxCACertLength || !x509.NewCertPool().AppendCertsFromPEM([]byte(spec.CACert))) {
		return invalidf("ca_cert must be certificates in PEM form, at most %d bytes", maxCACertLength)
	}
	return nil
}

func validPort(host string) bool {
	_, port, found := strings.Cut(host, ":")
	if !found {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535
}

// checkConnectionFree refuses a connection the egress gateway could not tell
// from another of the tenant: a declared one, a console one, or that of a
// console integration. self is the connection that is being changed.
func (s *ConsoleItems) checkConnectionFree(ctx context.Context, tenantID, self string, spec v1.ConnectionSpec) error {
	rows, err := s.store.TenantResources(ctx, tenantID)
	if err != nil {
		return err
	}
	return checkConnectionFree(s.cfg.ConnectionsPath, rows, tenantID, self, spec)
}

func checkConnectionFree(connectionsPath string, rows []consoleResource, tenantID, self string, spec v1.ConnectionSpec) error {
	refuse := func(name string) error {
		return conflictf("conflicts with the connection %q: the egress gateway cannot tell them apart", name)
	}
	declared, err := readDeclaredItems(connectionsPath)
	if err != nil {
		return err
	}
	for _, e := range declared {
		other := v1.ConnectionSpec{Adapter: e.Adapter, BaseHost: e.BaseHost, Config: e.Config}
		if e.TenantID == tenantID && check.ConnectionsConflict(spec, other) {
			return refuse(e.Name)
		}
	}
	for _, r := range rows {
		var other v1.ConnectionSpec
		switch r.Kind {
		case v1.KindConnection:
			if r.Name == self {
				continue
			}
			if other, err = specOf[v1.ConnectionSpec](r); err != nil {
				return err
			}
		case v1.KindIntegration:
			ig, igErr := specOf[v1.IntegrationSpec](r)
			if igErr != nil {
				return igErr
			}
			var projects bool
			if other, projects = projectedConnection(ig); !projects {
				continue
			}
		default:
			continue
		}
		if check.ConnectionsConflict(spec, other) {
			return refuse(r.Name)
		}
	}
	return nil
}

// projectedConnection is what tells the connection of an integration apart. It
// reports false for an integration whose connection serves no host.
func projectedConnection(spec v1.IntegrationSpec) (v1.ConnectionSpec, bool) {
	def, ok := integrations.ByProvider(spec.Provider)
	if !ok || def.Credentials == nil {
		return v1.ConnectionSpec{}, false
	}
	c := def.Credentials.Connection(check.ContractSpec("", "", spec))
	if c.BaseHost == "" {
		return v1.ConnectionSpec{}, false
	}
	out := v1.ConnectionSpec{Adapter: c.Adapter, BaseHost: c.BaseHost}
	out.Config, _ = json.Marshal(c.Config) // strings, numbers and string maps only
	if u, err := url.Parse(spec.Endpoints.API); spec.GitHub != nil && err == nil && u.Host != "" {
		out.BaseHost = u.Host
	}
	return out, true
}

// CreateConnection adds a connection.
func (s *ConsoleItems) CreateConnection(ctx context.Context, tenantID, principalID string, req ConnectionCreate) (ConnectionItem, error) {
	var none ConnectionItem
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	config, err := req.Config.declared()
	if err != nil {
		return none, err
	}
	spec := v1.ConnectionSpec{
		Adapter: req.Adapter, BaseHost: normalizeBaseHost(req.BaseHost), CACert: strings.TrimSpace(req.CACert), Config: config,
		SecretRef: consoleSecretName, SecretKey: fieldCredential,
	}
	if err = validateConnection(req.Name, spec); err != nil {
		return none, err
	}
	credential, err := credentialValue("credential", req.Credential)
	if err != nil {
		return none, err
	}
	raw, err := encodeSpec(v1.KindConnection, req.Name, spec)
	if err != nil {
		return none, err
	}
	sealed, err := s.seal(v1.KindConnection, tenantID, req.Name, fieldCredential, credential)
	if err != nil {
		return none, err
	}
	_, err = s.store.CreateResource(ctx, tenantID, v1.KindConnection, func(ctx context.Context) (consoleResource, error) {
		var r consoleResource
		if nameErr := s.checkName(ctx, tenantID, req.Name); nameErr != nil {
			return r, nameErr
		}
		if hostErr := s.checkConnectionFree(ctx, tenantID, "", spec); hostErr != nil {
			return r, hostErr
		}
		return newConsoleResource(tenantID, principalID, v1.KindConnection, req.Name, raw, map[string]string{fieldCredential: sealed}), nil
	})
	if err != nil {
		return none, err
	}
	return s.connection(ctx, tenantID, req.Name)
}

// UpdateConnection changes a console connection. A new host needs the credential again.
func (s *ConsoleItems) UpdateConnection(ctx context.Context, tenantID, principalID, name string, req ConnectionChange) (ConnectionItem, error) {
	var none ConnectionItem
	if err := s.authorable(ctx, tenantID, v1.KindConnection, name); err != nil {
		return none, err
	}
	if req.Version <= 0 {
		return none, invalidf("version is required")
	}
	var credential []byte
	if req.Credential.Reveal() != "" {
		var err error
		if credential, err = credentialValue("credential", req.Credential); err != nil {
			return none, err
		}
	}
	_, err := s.store.UpdateResource(ctx, tenantID, v1.KindConnection, name, req.Version,
		func(ctx context.Context, before consoleResource) (consoleResource, []string, error) {
			return s.changeConnection(ctx, before, principalID, req, credential)
		})
	if err != nil {
		return none, err
	}
	return s.connection(ctx, tenantID, name)
}

// changeConnection is the row UpdateConnection writes. credential is nil to
// keep the stored one. It runs under the tenant's lock.
func (s *ConsoleItems) changeConnection(ctx context.Context, before consoleResource, principalID string, req ConnectionChange, credential []byte,
) (consoleResource, []string, error) {
	spec, err := specOf[v1.ConnectionSpec](before)
	if err != nil {
		return before, nil, err
	}
	changed, err := applyConnectionChange(&spec, req)
	if err != nil {
		return before, nil, err
	}
	moved := slices.Contains(changed, "base_host")
	if moved && credential == nil {
		return before, nil, errCredentialRequired
	}
	if err = validateConnection(before.Name, spec); err != nil {
		return before, nil, err
	}
	if moved || slices.Contains(changed, "config") {
		if err = s.checkConnectionFree(ctx, before.TenantID, before.Name, spec); err != nil {
			return before, nil, err
		}
	}
	after := before
	after.UpdatedBy = principalID
	if after.Spec, err = encodeSpec(v1.KindConnection, before.Name, spec); err != nil {
		return before, nil, err
	}
	if credential != nil {
		after.Sealed = maps.Clone(before.Sealed)
		if after.Sealed[fieldCredential], err = s.seal(v1.KindConnection, before.TenantID, before.Name, fieldCredential, credential); err != nil {
			return before, nil, err
		}
		changed = append(changed, changedCredential)
	}
	return after, changed, nil
}

// applyConnectionChange makes spec what was asked and names the fields that changed.
func applyConnectionChange(spec *v1.ConnectionSpec, req ConnectionChange) ([]string, error) {
	if req.Adapter != "" && req.Adapter != spec.Adapter {
		return nil, invalidf("the adapter of a connection cannot change: delete it and add another")
	}
	var changed []string
	if req.BaseHost != nil && normalizeBaseHost(*req.BaseHost) != spec.BaseHost {
		spec.BaseHost, changed = normalizeBaseHost(*req.BaseHost), append(changed, "base_host")
	}
	if req.CACert != nil && strings.TrimSpace(*req.CACert) != spec.CACert {
		spec.CACert, changed = strings.TrimSpace(*req.CACert), append(changed, "ca_cert")
	}
	if req.Config != nil {
		config, err := req.Config.declared()
		if err != nil {
			return nil, err
		}
		if !jsonEqual(config, spec.Config) {
			spec.Config, changed = config, append(changed, "config")
		}
	}
	return changed, nil
}

// jsonEqual compares two JSON texts by value. Postgres reorders what it stores.
func jsonEqual(a, b []byte) bool {
	canonical := func(raw []byte) string {
		var v any
		if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
			return ""
		}
		out, _ := json.Marshal(v) // map keys marshal sorted
		return string(out)
	}
	return canonical(a) == canonical(b)
}

// ─── MCP servers ─────────────────────────────────────────────────────────────

// MCPAuthHeader is one credential header. Value is write only.
type MCPAuthHeader struct {
	Name   string           `json:"name"`
	Prefix string           `json:"prefix"`
	Value  secretbox.Secret `json:"value"`
}

// MCPServerCreate is a new MCP server.
type MCPServerCreate struct {
	Name                        string               `json:"name"`
	DisplayName                 string               `json:"display_name"`
	Endpoint                    string               `json:"endpoint"`
	AuthHeaders                 []MCPAuthHeader      `json:"auth_headers"`
	Headers                     []v1.MCPServerHeader `json:"headers"`
	ReintrospectIntervalSeconds *int                 `json:"reintrospect_interval_seconds"`
}

// MCPServerChange changes an MCP server. A field that is absent stays. A list
// that is present replaces the stored one.
type MCPServerChange struct {
	Version                     int64                 `json:"version"`
	DisplayName                 *string               `json:"display_name"`
	Endpoint                    *string               `json:"endpoint"`
	AuthHeaders                 *[]MCPAuthHeader      `json:"auth_headers"`
	Headers                     *[]v1.MCPServerHeader `json:"headers"`
	ReintrospectIntervalSeconds *int                  `json:"reintrospect_interval_seconds"`
}

func headerField(name string) string { return headerFieldPrefix + strings.ToLower(name) }

func authHeader(name, prefix string) v1.MCPServerAuthHeader {
	return v1.MCPServerAuthHeader{Name: name, Prefix: prefix, SecretRef: v1.MCPServerSecretRef{Name: consoleSecretName, Key: headerField(name)}}
}

// destination is where a request to the address goes: its scheme, host and port.
func destination(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "443"
		if u.Scheme == "http" {
			port = "80"
		}
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

func (s *ConsoleItems) validateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	switch {
	case err != nil || len(endpoint) > maxAddressLength || u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http":
		return invalidf("endpoint must be an https URL")
	case u.Scheme == "http" && !s.cfg.AllowPrivateEndpoints:
		return invalidf("endpoint must use https")
	case u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(endpoint, "#"):
		return invalidf("endpoint must not carry a user, a password, a query or a fragment")
	}
	return nil
}

// validateAuthHeaders applies what the reconciler does not: a header once, and
// a prefix that can be sent.
func validateAuthHeaders(headers []v1.MCPServerAuthHeader) error {
	seen := map[string]bool{}
	for _, h := range headers {
		if seen[strings.ToLower(h.Name)] {
			return invalidf("the header %q is listed twice", h.Name)
		}
		seen[strings.ToLower(h.Name)] = true
		if len(h.Prefix) > platformconns.MaxHeaderPrefixLength || !platformconns.IsHeaderValue([]byte(h.Prefix)) {
			return invalidf("the prefix of %q is over %d characters or contains a control character", h.Name, platformconns.MaxHeaderPrefixLength)
		}
	}
	return nil
}

// validateMCPServer applies the rules of the reconciler, and those of an
// address and headers a person typed.
func (s *ConsoleItems) validateMCPServer(name string, spec v1.MCPServerSpec) error {
	if name == reservedMCPServerName {
		return invalidf("the name %q is the platform's own MCP server", name)
	}
	if err := s.validateEndpoint(spec.Endpoint); err != nil {
		return err
	}
	resource := v1.MCPServer{ObjectMeta: v1.ObjectMeta{Name: name}, Spec: spec}
	if err := resource.Validate(); err != nil {
		return invalidf("%s", err.Error())
	}
	if problem := check.MCPServer(spec, check.Server{}); problem != "" {
		return invalidf("%s", problem)
	}
	if err := validateAuthHeaders(headersOf(spec.Auth)); err != nil {
		return err
	}
	if len(spec.DisplayName) > maxDisplayName || strings.IndexFunc(spec.DisplayName, unicode.IsControl) >= 0 {
		return invalidf("display_name must be at most %d characters with no control character", maxDisplayName)
	}
	if spec.ReintrospectIntervalSeconds > maxReintrospectSeconds {
		return invalidf("reintrospect_interval_seconds must be at most %d", maxReintrospectSeconds)
	}
	return nil
}

// authHeaders makes the spec's credential headers of the request's. A header
// with no value keeps the stored credential of its name when keep holds it.
func (s *ConsoleItems) authHeaders(tenantID, name string, req []MCPAuthHeader, keep map[string]string,
) (auth *v1.MCPServerAuth, sealed map[string]string, entered bool, err error) {
	sealed = map[string]string{}
	if len(req) == 0 {
		return nil, sealed, false, nil
	}
	if len(req) > platformconns.MaxAPIKeyHeaders {
		return nil, nil, false, invalidf("at most %d credential headers", platformconns.MaxAPIKeyHeaders)
	}
	auth = &v1.MCPServerAuth{}
	for _, h := range req {
		auth.Headers = append(auth.Headers, authHeader(h.Name, h.Prefix))
		field := headerField(h.Name)
		if h.Value.Reveal() == "" {
			old, ok := keep[field]
			if !ok {
				return nil, nil, false, errCredentialRequired
			}
			sealed[field] = old
			continue
		}
		// The name is checked before it is part of a place or a message.
		if len(h.Name) > platformconns.MaxHeaderNameLength || !platformconns.IsHeaderName(h.Name) {
			return nil, nil, false, invalidf("a header name must be at most %d letters, digits and hyphens", platformconns.MaxHeaderNameLength)
		}
		value, valueErr := credentialValue("the value of "+h.Name, h.Value)
		if valueErr != nil {
			return nil, nil, false, valueErr
		}
		if sealed[field], err = s.seal(v1.KindMCPServer, tenantID, name, field, value); err != nil {
			return nil, nil, false, err
		}
		entered = true
	}
	return auth, sealed, entered, nil
}

// CreateMCPServer adds an MCP server.
func (s *ConsoleItems) CreateMCPServer(ctx context.Context, tenantID, principalID string, req MCPServerCreate) (MCPServerItem, error) {
	var none MCPServerItem
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	auth, sealed, _, err := s.authHeaders(tenantID, req.Name, req.AuthHeaders, nil)
	if errors.Is(err, errCredentialRequired) {
		return none, invalidf("every credential header needs a value")
	}
	if err != nil {
		return none, err
	}
	interval := defaultReintrospectSeconds
	if req.ReintrospectIntervalSeconds != nil {
		interval = *req.ReintrospectIntervalSeconds
	}
	spec := v1.MCPServerSpec{
		DisplayName: strings.TrimSpace(req.DisplayName), Endpoint: strings.TrimSpace(req.Endpoint),
		ReintrospectIntervalSeconds: interval, Auth: auth, Headers: req.Headers,
	}
	if err = s.validateMCPServer(req.Name, spec); err != nil {
		return none, err
	}
	raw, err := encodeSpec(v1.KindMCPServer, req.Name, spec)
	if err != nil {
		return none, err
	}
	_, err = s.store.CreateResource(ctx, tenantID, v1.KindMCPServer, func(ctx context.Context) (consoleResource, error) {
		if nameErr := s.checkName(ctx, tenantID, req.Name); nameErr != nil {
			return consoleResource{}, nameErr
		}
		return newConsoleResource(tenantID, principalID, v1.KindMCPServer, req.Name, raw, sealed), nil
	})
	if err != nil {
		return none, err
	}
	return s.mcpServer(ctx, tenantID, req.Name)
}

// UpdateMCPServer changes a console MCP server. A stored credential header
// stays only while the scheme, host and port of the address stay.
func (s *ConsoleItems) UpdateMCPServer(ctx context.Context, tenantID, principalID, name string, req MCPServerChange) (MCPServerItem, error) {
	var none MCPServerItem
	if err := s.authorable(ctx, tenantID, v1.KindMCPServer, name); err != nil {
		return none, err
	}
	if req.Version <= 0 {
		return none, invalidf("version is required")
	}
	_, err := s.store.UpdateResource(ctx, tenantID, v1.KindMCPServer, name, req.Version,
		func(_ context.Context, before consoleResource) (consoleResource, []string, error) {
			return s.changeMCPServer(before, principalID, req)
		})
	if err != nil {
		return none, err
	}
	return s.mcpServer(ctx, tenantID, name)
}

// applyMCPServerChange makes spec what was asked, the credential headers
// aside, and names the fields that changed. moved reports another scheme, host
// or port.
func applyMCPServerChange(spec *v1.MCPServerSpec, req MCPServerChange) (changed []string, moved bool) {
	if req.DisplayName != nil && strings.TrimSpace(*req.DisplayName) != spec.DisplayName {
		spec.DisplayName, changed = strings.TrimSpace(*req.DisplayName), append(changed, "display_name")
	}
	if req.Endpoint != nil && strings.TrimSpace(*req.Endpoint) != spec.Endpoint {
		endpoint := strings.TrimSpace(*req.Endpoint)
		moved = destination(endpoint) != destination(spec.Endpoint)
		spec.Endpoint, changed = endpoint, append(changed, "endpoint")
	}
	if req.ReintrospectIntervalSeconds != nil && *req.ReintrospectIntervalSeconds != spec.ReintrospectIntervalSeconds {
		spec.ReintrospectIntervalSeconds, changed = *req.ReintrospectIntervalSeconds, append(changed, "reintrospect_interval_seconds")
	}
	if req.Headers != nil && !slices.Equal(*req.Headers, spec.Headers) {
		spec.Headers, changed = *req.Headers, append(changed, "headers")
	}
	return changed, moved
}

func (s *ConsoleItems) changeMCPServer(before consoleResource, principalID string, req MCPServerChange) (consoleResource, []string, error) {
	spec, err := specOf[v1.MCPServerSpec](before)
	if err != nil {
		return before, nil, err
	}
	changed, moved := applyMCPServerChange(&spec, req)
	after := before
	after.UpdatedBy = principalID
	keep := before.Sealed
	if moved {
		keep = nil
	}
	switch {
	case req.AuthHeaders != nil:
		auth, sealed, entered, authErr := s.authHeaders(before.TenantID, before.Name, *req.AuthHeaders, keep)
		if authErr != nil {
			return before, nil, authErr
		}
		if !slices.Equal(headersOf(auth), headersOf(spec.Auth)) {
			changed = append(changed, "auth_headers")
		}
		if entered {
			changed = append(changed, changedCredential)
		}
		spec.Auth, after.Sealed = auth, sealed
	case moved && spec.Auth != nil:
		return before, nil, errCredentialRequired
	}
	if err = s.validateMCPServer(before.Name, spec); err != nil {
		return before, nil, err
	}
	if after.Spec, err = encodeSpec(v1.KindMCPServer, before.Name, spec); err != nil {
		return before, nil, err
	}
	return after, changed, nil
}

func headersOf(auth *v1.MCPServerAuth) []v1.MCPServerAuthHeader {
	if auth == nil {
		return nil
	}
	return auth.Headers
}

// ─── OAuth clients ───────────────────────────────────────────────────────────

// OAuthClientCreate is a new OAuth client. A client has no secret.
type OAuthClientCreate struct {
	Name         string   `json:"name"`
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

// OAuthClientChange changes an OAuth client. A field that is absent stays.
type OAuthClientChange struct {
	Version      int64    `json:"version"`
	ClientID     string   `json:"client_id"`
	ClientName   *string  `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

func validateOAuthClient(name string, spec v1.OAuthClientSpec) error {
	resource := v1.OAuthClient{ObjectMeta: v1.ObjectMeta{Name: name}, Spec: spec}
	if err := resource.Validate(); err != nil {
		return invalidf("%s", err.Error())
	}
	if len(spec.ClientID) > maxClientIDLength || !clientIDPattern.MatchString(spec.ClientID) {
		return invalidf("client_id must be at most %d printable characters with no space", maxClientIDLength)
	}
	if len(spec.ClientName) > maxDisplayName || strings.IndexFunc(spec.ClientName, unicode.IsControl) >= 0 {
		return invalidf("client_name must be at most %d characters with no control character", maxDisplayName)
	}
	if len(spec.RedirectURIs) > maxRedirectURIs {
		return invalidf("at most %d redirect URIs", maxRedirectURIs)
	}
	for i, raw := range spec.RedirectURIs {
		u, err := url.Parse(raw)
		if err != nil || len(raw) > maxAddressLength || !check.RedirectURI(raw) || u.User != nil || strings.Contains(raw, "#") {
			return invalidf("a redirect URI must be https, or http on a loopback host, with no user and no fragment")
		}
		if slices.Contains(spec.RedirectURIs[:i], raw) {
			return invalidf("a redirect URI is listed twice")
		}
	}
	return nil
}

// checkClientFree refuses a client id that any client of the install holds, and
// a name a declared client of the tenant holds. It runs under the lock.
func (s *ConsoleItems) checkClientFree(ctx context.Context, tenantID, name, clientID string) error {
	declared, err := readDeclaredItems(s.cfg.OAuthClientsPath)
	if err != nil {
		return err
	}
	for _, e := range declared {
		if e.ClientID == clientID {
			return errClientIDTaken
		}
		if e.TenantID == tenantID && e.Name == name {
			return conflictf("the name %q is already used by an OAuth client of this tenant", name)
		}
	}
	rows, err := s.store.ResourcesOfKind(ctx, v1.KindOAuthClient)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.TenantID == tenantID && r.Name == name {
			return conflictf("the name %q is already used by an OAuth client of this tenant", name)
		}
		spec, specErr := specOf[v1.OAuthClientSpec](r)
		if specErr != nil {
			return specErr
		}
		if spec.ClientID == clientID {
			return errClientIDTaken
		}
	}
	return nil
}

// CreateOAuthClient adds an OAuth client.
func (s *ConsoleItems) CreateOAuthClient(ctx context.Context, tenantID, principalID string, req OAuthClientCreate) (OAuthClientItem, error) {
	var none OAuthClientItem
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	spec := v1.OAuthClientSpec{ClientID: req.ClientID, ClientName: strings.TrimSpace(req.ClientName), RedirectURIs: req.RedirectURIs}
	if err := validateOAuthClient(req.Name, spec); err != nil {
		return none, err
	}
	raw, err := encodeSpec(v1.KindOAuthClient, req.Name, spec)
	if err != nil {
		return none, err
	}
	_, err = s.store.CreateResource(ctx, tenantID, v1.KindOAuthClient, func(ctx context.Context) (consoleResource, error) {
		if freeErr := s.checkClientFree(ctx, tenantID, req.Name, spec.ClientID); freeErr != nil {
			return consoleResource{}, freeErr
		}
		return newConsoleResource(tenantID, principalID, v1.KindOAuthClient, req.Name, raw, map[string]string{}), nil
	})
	if err != nil {
		return none, err
	}
	return s.oauthClient(ctx, tenantID, req.Name)
}

// UpdateOAuthClient changes the name on the consent page and the redirect URIs.
func (s *ConsoleItems) UpdateOAuthClient(ctx context.Context, tenantID, principalID, name string, req OAuthClientChange) (OAuthClientItem, error) {
	var none OAuthClientItem
	if err := s.authorable(ctx, tenantID, v1.KindOAuthClient, name); err != nil {
		return none, err
	}
	if req.Version <= 0 {
		return none, invalidf("version is required")
	}
	_, err := s.store.UpdateResource(ctx, tenantID, v1.KindOAuthClient, name, req.Version,
		func(_ context.Context, before consoleResource) (consoleResource, []string, error) {
			spec, err := specOf[v1.OAuthClientSpec](before)
			if err != nil {
				return before, nil, err
			}
			if req.ClientID != "" && req.ClientID != spec.ClientID {
				return before, nil, invalidf("the client id cannot change: delete the client and add another")
			}
			var changed []string
			if req.ClientName != nil && strings.TrimSpace(*req.ClientName) != spec.ClientName {
				spec.ClientName, changed = strings.TrimSpace(*req.ClientName), append(changed, "client_name")
			}
			if req.RedirectURIs != nil && !slices.Equal(req.RedirectURIs, spec.RedirectURIs) {
				spec.RedirectURIs, changed = req.RedirectURIs, append(changed, "redirect_uris")
			}
			if err = validateOAuthClient(name, spec); err != nil {
				return before, nil, err
			}
			after := before
			after.UpdatedBy = principalID
			after.Spec, err = encodeSpec(v1.KindOAuthClient, name, spec)
			return after, changed, err
		})
	if err != nil {
		return none, err
	}
	return s.oauthClient(ctx, tenantID, name)
}

// ─── Deleting ────────────────────────────────────────────────────────────────

// ItemInUse refuses a delete. It names the agents the caller may read and
// counts the others.
type ItemInUse struct {
	Agents []UsingAgent `json:"agents"`
	Others int          `json:"others"`
}

// UsingAgent names one agent that uses an item.
type UsingAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func (e *ItemInUse) Error() string { return "agents use it: detach it from them first" }

// Delete deletes a console item of kind and its credentials.
func (s *ConsoleItems) Delete(ctx context.Context, tenantID, kind, name string) error {
	if err := s.authorable(ctx, tenantID, kind, name); err != nil {
		return err
	}
	err := s.store.DeleteResource(ctx, tenantID, kind, name)
	var used *inUseError
	if !errors.As(err, &used) {
		return err
	}
	total := len(used.Agents)
	visible, err := s.agents.filterAgentTypes(ctx, used.Agents)
	if err != nil {
		return err
	}
	out := &ItemInUse{Agents: []UsingAgent{}, Others: total - len(visible)}
	for _, at := range visible {
		out.Agents = append(out.Agents, UsingAgent{ID: at.ID, Name: at.Name, Slug: at.Slug})
	}
	return out
}
