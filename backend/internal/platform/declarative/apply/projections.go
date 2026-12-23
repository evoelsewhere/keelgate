package apply

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/marketplace"
)

// Directories and files the projections write under OutDir. Each one is what a
// ConfigMap or Secret held for the service that reads it.
const (
	ConnectionsDir        = "connections"
	ConnectionsFile       = "connections.json"
	ConnectionSecretsDir  = "connection-secrets"
	MCPServersDir         = "mcp-servers"
	MCPServersFile        = "servers.json"
	MCPServerSecretsDir   = "mcp-server-secrets"
	OAuthClientsDir       = "oauth-clients"
	OAuthClientsFile      = "oauth-clients.json"
	MarketplacesDir       = "skill-marketplaces"
	MarketplaceSecretsDir = "skill-marketplace-secrets"
	IntegrationsDir       = "integrations"
	IntegrationsFile      = "integrations.json"
	IntegrationSecretsDir = "integration-secrets"
	// ProviderSecretsDir holds <secret name>/<key> files, the credentials of the
	// InferenceProviders. inference-gateway reads them.
	ProviderSecretsDir = "inference-provider-secrets"
)

// maxMCPCredentialSize bounds one MCP credential value.
const maxMCPCredentialSize = 4 << 10

// maxMCPHeaderValueLength bounds a static MCP header value.
const maxMCPHeaderValueLength = 1024

var secretRefSanitize = regexp.MustCompile(`[^-_a-zA-Z0-9]`)
var dotRun = regexp.MustCompile(`\.{2,}`)

// project renders every file the services read for the kinds they hold no
// Applier for: connections, MCP servers, OAuth clients, skill marketplaces,
// integrations and the secrets they name. A resource that cannot be served is
// reported Refused, as the operator marked it Invalid. A console run writes the
// kinds an Integration projects and no other.
func (rn *run) project() {
	if rn.r.opts.OutDir == "" {
		return
	}
	files := []func() error{
		rn.projectConnections, rn.projectMCPServers, rn.projectOAuthClients,
		rn.projectMarketplaces, rn.projectIntegrations, rn.projectProviderSecrets,
	}
	if rn.console() {
		files = []func() error{rn.projectConnections, rn.projectMCPServers, rn.projectIntegrations}
	}
	for _, f := range files {
		if err := f(); err != nil {
			rn.report.Errors = append(rn.report.Errors, err)
		}
	}
}

func (rn *run) refuse(res *manifest.Resource, format string, args ...any) {
	rn.report.Outcomes = append(rn.report.Outcomes, Outcome{
		Kind: res.Kind, Tenant: res.Tenant, Name: res.Name, Status: StatusRefused, Message: fmt.Sprintf(format, args...),
	})
}

func (rn *run) accept(res *manifest.Resource, message string) {
	rn.report.Outcomes = append(rn.report.Outcomes, Outcome{
		Kind: res.Kind, Tenant: res.Tenant, Name: res.Name, Status: StatusApplied, Message: message,
	})
}

// owned returns the resources of kind that belong to active tenants: the ones
// the set declares and the children the Integrations derive.
func (rn *run) owned(kind string) []*manifest.Resource {
	var out []*manifest.Resource
	for _, res := range rn.set.OfKind(kind) {
		if rn.r.tenantActive(rn.set, res) {
			out = append(out, res)
		}
	}
	for _, ig := range rn.igs {
		if !rn.r.tenantActive(rn.set, ig.res) {
			continue
		}
		// An integration that projects nothing has no children here.
		for _, c := range []*manifest.Resource{ig.connection, ig.mcpServer} {
			if c != nil && c.Kind == kind {
				out = append(out, c)
			}
		}
	}
	return out
}

// ─── Connections ─────────────────────────────────────────────────────────────

type connectionEntry struct {
	TenantID     string            `json:"tenant_id"`
	Name         string            `json:"name"`
	Adapter      string            `json:"adapter"`
	BaseHost     string            `json:"base_host"`
	SecretRef    string            `json:"secret_ref"`
	Config       json.RawMessage   `json:"config,omitempty"`
	CACert       string            `json:"ca_cert,omitempty"`
	Integration  string            `json:"integration,omitempty"`
	Provider     string            `json:"provider,omitempty"`
	Namespace    string            `json:"namespace,omitempty"`
	EndpointPins map[string]string `json:"endpoint_pins,omitempty"`
	Origin       string            `json:"origin,omitempty"`
}

// connectionSecretRef is the flat file name a connection's secret material is
// stored under: sanitize(tenant).sanitize(name).key. Dots inside a segment are
// replaced so the pair maps to one ref and cannot collide across tenants.
func connectionSecretRef(tenant, name string) string {
	ref := secretRefSanitize.ReplaceAllString(tenant, "_") + "." + secretRefSanitize.ReplaceAllString(name, "_") + ".key"
	return dotRun.ReplaceAllString(ref, ".")
}

// selectSecretKey picks the material from a Secret's data. With a key it must be
// present. Without one the Secret must hold exactly one key.
func selectSecretKey(data map[string][]byte, key string) ([]byte, bool) {
	if key != "" {
		v, ok := data[key]
		return v, ok && len(v) > 0
	}
	if len(data) != 1 {
		return nil, false
	}
	for _, v := range data {
		return v, len(v) > 0
	}
	return nil, false
}

func (rn *run) projectConnections() error {
	conns := rn.owned(v1.KindConnection)
	slices.SortStableFunc(conns, func(a, b *manifest.Resource) int {
		return cmp.Or(cmp.Compare(a.Tenant, b.Tenant), cmp.Compare(a.Name, b.Name))
	})
	last := readLast[[]connectionEntry](rn, pathJoin(ConnectionsDir, ConnectionsFile))
	entries := []connectionEntry{}
	secrets := map[string][]byte{}
	var kept []*manifest.Resource
	for _, res := range conns {
		conn := res.Typed.(*v1.Connection)
		if res.Owner == "" && rn.files.holdsName(res.Tenant, res.Name) {
			rn.refuse(res, "The name %q is taken by an item %s.", res.Name, rn.otherSide())
			continue
		}
		if res.Owner == "" {
			if other := rn.files.conflictingConnection(res.Tenant, &conn.Spec); other != "" {
				rn.refuse(res, "conflicts with connection %q, %s: the egress gateway cannot tell them apart", other, rn.otherSide())
				continue
			}
		}
		if problem := connectionProblem(res, conn); problem != "" {
			rn.refuse(res, "%s", problem)
			continue
		}
		if other := firstConflict(res, kept); other != nil {
			rn.refuse(res, "conflicts with connection %q: the egress gateway cannot tell them apart", other.Name)
			continue
		}
		kept = append(kept, res)
		data, labeled, ok := rn.set.SecretDataOf(res, conn.Spec.SecretRef)
		material, found := selectSecretKey(data, conn.Spec.SecretKey)
		ref := connectionSecretRef(res.Tenant, res.Name)
		entry := connectionEntry{
			TenantID: res.Tenant, Name: res.Name, Adapter: conn.Spec.Adapter, BaseHost: conn.Spec.BaseHost,
			SecretRef: ref, Config: rawConfig(conn.Spec.Config), CACert: conn.Spec.CACert, Namespace: res.Namespace,
			Origin: rn.r.opts.Origin,
		}
		if res.Owner != "" {
			entry.Integration = res.Owner
			if ig := rn.integrationNamed(res.Namespace, res.Owner); ig != nil {
				entry.Provider = ig.spec.Spec.Provider
			}
		}
		withdrawn := ok && !labeled && res.Owner != ""
		if withdrawn || !found {
			problem := fmt.Sprintf("Secret %q has no usable key %q.", conn.Spec.SecretRef, conn.Spec.SecretKey)
			material = rn.lastSecret(ConnectionSecretsDir, ref)
			if withdrawn || len(material) == 0 || !holdsEntry(last, entry) {
				rn.refuse(res, "%s", problem)
				continue
			}
			rn.keep(res, problem)
		} else {
			rn.accept(res, "")
		}
		secrets[ref] = material
		entries = append(entries, entry)
	}
	key := func(e connectionEntry) (string, string) { return e.TenantID, e.Name }
	if err := writeEntries(rn, pathJoin(ConnectionsDir, ConnectionsFile), entries, key, false); err != nil {
		return err
	}
	return rn.writeSet(ConnectionSecretsDir, secrets)
}

// connectionProblem returns what is wrong with a Connection on its own, or "".
func connectionProblem(res *manifest.Resource, conn *v1.Connection) string {
	if integrationOnlyAdapter(conn.Spec.Adapter) && res.Owner == "" {
		return fmt.Sprintf("A %s connection is part of an Integration. Declare an Integration instead.", conn.Spec.Adapter)
	}
	if err := platformconns.ValidateBaseHost(conn.Spec.Adapter, conn.Spec.BaseHost); err != nil {
		return fmt.Sprintf("invalid baseHost: %v", err)
	}
	if conn.Spec.Adapter != platformconns.AdapterAPIKey {
		return ""
	}
	cfg, err := platformconns.ParseAPIKeyConfig(conn.Spec.Config)
	if err == nil {
		err = cfg.ValidatePlaceholderEnv()
	}
	if err != nil {
		return fmt.Sprintf("apikey connections: %v", err)
	}
	return ""
}

func firstConflict(c *manifest.Resource, kept []*manifest.Resource) *manifest.Resource {
	for _, k := range kept {
		if k.Tenant == c.Tenant && manifest.ConnectionsConflict(c.Typed.(*v1.Connection), k.Typed.(*v1.Connection)) {
			return k
		}
	}
	return nil
}

func rawConfig(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage("{}")
	}
	return raw
}

func pathJoin(parts ...string) string { return strings.Join(parts, "/") }

// ─── MCP servers ─────────────────────────────────────────────────────────────

type mcpEntry struct {
	TenantID                    string               `json:"tenant_id"`
	Name                        string               `json:"name"`
	DisplayName                 string               `json:"display_name,omitempty"`
	Description                 string               `json:"description,omitempty"`
	Endpoint                    string               `json:"endpoint"`
	Transport                   string               `json:"transport"`
	ReintrospectIntervalSeconds int                  `json:"reintrospect_interval_seconds"`
	CallerIdentity              string               `json:"caller_identity"`
	AuthHeaders                 []mcpAuthHeaderEntry `json:"auth_headers,omitempty"`
	AuthConnection              string               `json:"auth_connection,omitempty"`
	Headers                     []v1.MCPServerHeader `json:"headers,omitempty"`
	IntegrationNamespace        string               `json:"integration_namespace,omitempty"`
	EndpointPins                map[string]string    `json:"endpoint_pins,omitempty"`
	Integration                 string               `json:"integration,omitempty"`
	Origin                      string               `json:"origin,omitempty"`
}

type mcpAuthHeaderEntry struct {
	Name      string `json:"name"`
	Prefix    string `json:"prefix,omitempty"`
	SecretKey string `json:"secret_key"`
}

// mcpSecretKey is the file name of one MCP credential.
func mcpSecretKey(namespace, name, header string) string {
	return namespace + "." + strings.ReplaceAll(name, ".", "_") + "." + strings.ToLower(header)
}

// keelgateMCPName is the name of keelgate's own MCP server.
const keelgateMCPName = "keelgate"

// keelgateMCPReintrospectSeconds is how often its tools are read again.
const keelgateMCPReintrospectSeconds = 900

// keelgateMCPEntry registers keelgate's own MCP server for every tenant. Its tools
// call the platform as the caller, so it forwards the caller's identity. It
// returns false when the server is off or the directory declares its own.
func (rn *run) keelgateMCPEntry() (mcpEntry, bool) {
	endpoint := rn.r.opts.KeelgateMCP
	if endpoint == "" || rn.set.Get(manifest.Key{Kind: v1.KindMCPServer, Namespace: v1.SystemNamespace, Name: keelgateMCPName}) != nil {
		return mcpEntry{}, false
	}
	return mcpEntry{
		Name: keelgateMCPName, DisplayName: "Platform MCP",
		Description: "Manage agents, models, policy and runs through governed tools.",
		Endpoint:    endpoint, Transport: v1.TransportStreamableHTTP,
		ReintrospectIntervalSeconds: keelgateMCPReintrospectSeconds, CallerIdentity: v1.CallerIdentityForward,
	}, true
}

func (rn *run) projectMCPServers() error {
	servers := rn.owned(v1.KindMCPServer)
	slices.SortStableFunc(servers, func(a, b *manifest.Resource) int {
		return cmp.Or(cmp.Compare(a.Tenant, b.Tenant), cmp.Compare(a.Name, b.Name))
	})
	entries := []mcpEntry{}
	if e, ok := rn.keelgateMCPEntry(); ok && !rn.console() {
		entries = append(entries, e)
	}
	last := readLast[[]mcpEntry](rn, pathJoin(MCPServersDir, MCPServersFile))
	secrets := map[string][]byte{}
	for _, res := range servers {
		srv := res.Typed.(*v1.MCPServer)
		// A global server's name must be free in every tenant.
		taken := res.Tenant
		if res.Namespace == v1.SystemNamespace {
			taken = ""
		}
		if res.Owner == "" && rn.files.holdsName(taken, res.Name) {
			rn.refuse(res, "The name %q is taken by an item %s.", res.Name, rn.otherSide())
			continue
		}
		if msg := rn.checkMCPServer(res, srv); msg != "" {
			rn.refuse(res, "%s", msg)
			continue
		}
		tenant := res.Tenant
		if res.Namespace == v1.SystemNamespace {
			tenant = "" // a global server
		}
		e := mcpEntry{
			TenantID: tenant, Name: res.Name, DisplayName: srv.Spec.DisplayName, Description: srv.Spec.Description,
			Endpoint: srv.Spec.Endpoint, Transport: cmp.Or(srv.Spec.Transport, v1.TransportStreamableHTTP),
			ReintrospectIntervalSeconds: srv.Spec.ReintrospectIntervalSeconds,
			CallerIdentity:              cmp.Or(srv.Spec.CallerIdentity, v1.CallerIdentityNone),
			Headers:                     srv.Spec.Headers,
			Origin:                      rn.r.opts.Origin,
		}
		if res.Owner != "" {
			e.IntegrationNamespace, e.Integration = res.Namespace, res.Owner
		}
		problem, refused := "", false
		creds := map[string][]byte{}
		if a := srv.Spec.Auth; a != nil {
			e.AuthConnection = a.Connection
			for _, h := range a.Headers {
				key := mcpSecretKey(res.Namespace, res.Name, h.Name)
				v, msg, missing := rn.mcpCredential(res.Namespace, h.SecretRef)
				if msg != "" {
					problem = cmp.Or(problem, fmt.Sprintf("header %q: %s.", h.Name, msg))
					v = rn.lastSecret(MCPServerSecretsDir, key)
					refused = refused || !missing || len(v) == 0
				}
				creds[key] = v
				e.AuthHeaders = append(e.AuthHeaders, mcpAuthHeaderEntry{Name: h.Name, Prefix: h.Prefix, SecretKey: key})
			}
		}
		switch {
		case problem == "":
			rn.accept(res, "")
		case refused || !holdsEntry(last, e):
			rn.refuse(res, "%s", problem)
			continue
		default:
			rn.keep(res, problem)
		}
		maps.Copy(secrets, creds)
		entries = append(entries, e)
	}
	key := func(e mcpEntry) (string, string) { return e.TenantID, e.Name }
	if err := writeEntries(rn, pathJoin(MCPServersDir, MCPServersFile), entries, key, true); err != nil {
		return err
	}
	// A console server has no header credential of its own, and the directory holds no sealed file.
	if rn.console() {
		return nil
	}
	return rn.writeSet(MCPServerSecretsDir, secrets)
}

// checkMCPServer returns what is wrong with an MCPServer, or "".
func (rn *run) checkMCPServer(res *manifest.Resource, srv *v1.MCPServer) string {
	s := srv.Spec
	if u, err := url.Parse(s.Endpoint); err != nil || u.User != nil || u.ForceQuery {
		return "spec.endpoint must be a URL with no userinfo and no empty query"
	}
	if u, _ := url.Parse(s.Endpoint); u != nil && u.RawQuery != "" && res.Owner == "" {
		return "spec.endpoint carries a query string, which only an Integration's server may"
	}
	if s.CallerIdentity == v1.CallerIdentityForward && res.Namespace != v1.SystemNamespace {
		return "callerIdentity: forward is valid only on global (" + v1.SystemNamespace + ") servers"
	}
	if problem := rn.checkMCPAuth(res, s); problem != "" {
		return problem
	}
	return checkMCPHeaders(s)
}

// usableHeaderName reports a header name of a valid form and length.
func usableHeaderName(name string) bool {
	return len(name) <= platformconns.MaxHeaderNameLength && platformconns.IsHeaderName(name)
}

func (rn *run) checkMCPAuth(res *manifest.Resource, s v1.MCPServerSpec) string {
	if s.Auth == nil {
		return ""
	}
	switch {
	case s.CallerIdentity == v1.CallerIdentityForward:
		return "spec.auth cannot be combined with callerIdentity: forward"
	case s.Auth.Connection != "" && len(s.Auth.Headers) > 0:
		return "spec.auth sets headers and connection: set one"
	case s.Auth.Connection != "":
		if res.Owner == "" || s.Auth.Connection != res.Owner || !rn.has(v1.KindConnection, res.Namespace, s.Auth.Connection) {
			return "spec.auth.connection is accepted only on the MCPServer an Integration projects beside that Connection"
		}
	case len(s.Auth.Headers) == 0 || len(s.Auth.Headers) > platformconns.MaxAPIKeyHeaders:
		return fmt.Sprintf("spec.auth.headers must list 1 to %d headers", platformconns.MaxAPIKeyHeaders)
	}
	for _, h := range s.Auth.Headers {
		if !usableHeaderName(h.Name) || platformconns.IsReservedHeader(h.Name) && !strings.EqualFold(h.Name, "authorization") {
			return fmt.Sprintf("spec.auth.headers: %q is not a usable header name", h.Name)
		}
	}
	return ""
}

func checkMCPHeaders(s v1.MCPServerSpec) string {
	if len(s.Headers) > platformconns.MaxAPIKeyHeaders {
		return fmt.Sprintf("spec.headers lists more than %d headers", platformconns.MaxAPIKeyHeaders)
	}
	seen := map[string]bool{"authorization": true, "cookie": true}
	if s.Auth != nil {
		for _, h := range s.Auth.Headers {
			seen[strings.ToLower(h.Name)] = true
		}
	}
	for _, h := range s.Headers {
		switch {
		case !usableHeaderName(h.Name):
			return fmt.Sprintf("spec.headers: %q must be at most %d letters, digits and hyphens", h.Name, platformconns.MaxHeaderNameLength)
		case platformconns.IsReservedHeader(h.Name):
			return fmt.Sprintf("spec.headers: %q is reserved", h.Name)
		case seen[strings.ToLower(h.Name)]:
			return fmt.Sprintf("spec.headers: %q is a credential header or is listed twice", h.Name)
		case len(h.Value) > maxMCPHeaderValueLength || !platformconns.IsHeaderValue([]byte(h.Value)):
			return fmt.Sprintf("spec.headers: the value of %q is over %d characters or contains a control character", h.Name, maxMCPHeaderValueLength)
		}
		seen[strings.ToLower(h.Name)] = true
	}
	return ""
}

// mcpCredential reads one MCP credential from a Secret the config offers. It returns what is wrong with it, and whether
// that is only that the Secret or its key is missing.
func (rn *run) mcpCredential(namespace string, ref v1.MCPServerSecretRef) (value []byte, problem string, missing bool) {
	data, labeled, ok := rn.set.SecretData(namespace, ref.Name)
	if !ok || !labeled {
		return nil, fmt.Sprintf("Secret %q not found or not offered (label %s=true)", ref.Name, manifest.SecretLabel), !ok
	}
	v, ok := data[ref.Key]
	if !ok {
		return nil, fmt.Sprintf("Secret %q has no key %q", ref.Name, ref.Key), true
	}
	v = trimLineBreak(v)
	switch {
	case len(v) == 0:
		return nil, fmt.Sprintf("Secret %q key %q is empty", ref.Name, ref.Key), false
	case len(v) > maxMCPCredentialSize:
		return nil, fmt.Sprintf("Secret %q key %q is over %d bytes", ref.Name, ref.Key, maxMCPCredentialSize), false
	case !platformconns.IsHeaderValue(v):
		return nil, fmt.Sprintf("Secret %q key %q contains a control character", ref.Name, ref.Key), false
	}
	return v, "", false
}

// ─── OAuth clients ───────────────────────────────────────────────────────────

type oauthClientEntry struct {
	TenantID     string   `json:"tenant_id"`
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name,omitempty"`
	RedirectURIs []string `json:"redirect_uris"`
}

func validRedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if u.Scheme == "http" {
		switch u.Hostname() {
		case "127.0.0.1", "localhost", "::1":
		default:
			return false
		}
	}
	return true
}

func (rn *run) projectOAuthClients() error {
	entries := []oauthClientEntry{}
	for _, res := range rn.owned(v1.KindOAuthClient) {
		oc := res.Typed.(*v1.OAuthClient)
		if bad := slices.IndexFunc(oc.Spec.RedirectURIs, func(u string) bool { return !validRedirectURI(u) }); bad >= 0 {
			rn.refuse(res, "redirect URI %q must be https, or http on a loopback host", oc.Spec.RedirectURIs[bad])
			continue
		}
		entries = append(entries, oauthClientEntry{
			TenantID: res.Tenant, ClientID: oc.Spec.ClientID, ClientName: oc.Spec.ClientName,
			RedirectURIs: slices.Clone(oc.Spec.RedirectURIs),
		})
		rn.accept(res, "")
	}
	slices.SortFunc(entries, func(a, b oauthClientEntry) int { return cmp.Compare(a.ClientID, b.ClientID) })
	return rn.write(pathJoin(OAuthClientsDir, OAuthClientsFile), func() ([]byte, error) { return json.Marshal(entries) }, 0o644)
}

// ─── Skill marketplaces ──────────────────────────────────────────────────────

func (rn *run) projectMarketplaces() error {
	last := map[string][]marketplace.Marketplace{}
	for _, t := range readLast[marketplace.File](rn, pathJoin(MarketplacesDir, marketplace.FileName)).Tenants {
		last[t.ID] = t.Marketplaces
	}
	byTenant := map[string][]marketplace.Marketplace{}
	secrets := map[string][]byte{}
	for _, res := range rn.owned(v1.KindSkillMarketplace) {
		m := res.Typed.(*v1.SkillMarketplace)
		if res.Namespace == v1.SystemNamespace {
			rn.refuse(res, "Marketplaces in %s are not supported; declare it in a tenant namespace", v1.SystemNamespace)
			continue
		}
		ref := m.Spec.GitHub.App.PrivateKeySecretRef
		data, labeled, ok := rn.set.SecretData(res.Namespace, ref.Name)
		gh := m.Spec.GitHub
		dataKey := marketplace.SecretKey(res.Namespace, res.Name)
		entry := marketplace.Marketplace{
			Slug: res.Name, Origin: m.Spec.Origin, Owner: gh.Owner, Repo: gh.Repo, Ref: gh.Ref,
			AppID: gh.App.AppID, InstallationID: gh.App.InstallationID, PrivateKeySecretKey: dataKey,
		}
		key := data[ref.Key]
		if !ok || !labeled || len(bytes.TrimSpace(key)) == 0 {
			problem := fmt.Sprintf("CredentialUnavailable: Secret %q key %q is missing, empty or not offered (label %s=true).", ref.Name, ref.Key, manifest.SecretLabel)
			key = rn.lastSecret(MarketplaceSecretsDir, dataKey)
			if ok && !labeled || len(key) == 0 || !holdsEntry(last[res.Tenant], entry) {
				rn.refuse(res, "%s", problem)
				continue
			}
			rn.keep(res, problem)
		} else {
			rn.accept(res, "rendered for tenant "+res.Tenant)
		}
		secrets[dataKey] = key
		byTenant[res.Tenant] = append(byTenant[res.Tenant], entry)
	}
	file := marketplace.File{Tenants: []marketplace.Tenant{}}
	for _, id := range sortedKeys(byTenant) {
		ms := byTenant[id]
		slices.SortFunc(ms, func(a, b marketplace.Marketplace) int { return cmp.Compare(a.Slug, b.Slug) })
		file.Tenants = append(file.Tenants, marketplace.Tenant{ID: id, Marketplaces: ms})
	}
	if err := rn.write(pathJoin(MarketplacesDir, marketplace.FileName), func() ([]byte, error) { return json.Marshal(file) }, 0o644); err != nil {
		return err
	}
	return rn.writeSet(MarketplaceSecretsDir, secrets)
}

// ─── Integrations ────────────────────────────────────────────────────────────

type integrationEntry struct {
	TenantID       string                 `json:"tenant_id"`
	Namespace      string                 `json:"namespace"`
	Name           string                 `json:"name"`
	UID            string                 `json:"uid"`
	Provider       string                 `json:"provider"`
	DisplayName    string                 `json:"display_name"`
	Repository     string                 `json:"repository"`
	TriggerSource  string                 `json:"trigger_source"`
	Connection     string                 `json:"connection"`
	MCPServer      string                 `json:"mcp_server"`
	WebhookPath    string                 `json:"webhook_path"`
	EndpointPins   map[string]string      `json:"endpoint_pins"`
	ReadySince     *string                `json:"ready_since"`
	Fault          *integrationFault      `json:"fault"`
	AccountLinking *integrationAccountLnk `json:"account_linking"`
	Feedback       bool                   `json:"feedback"`
	APIURL         string                 `json:"api_url"`
	Origin         string                 `json:"origin,omitempty"`
}

type integrationFault struct {
	Kind    string `json:"kind"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type integrationAccountLnk struct {
	ClientID        string `json:"client_id"`
	EmailMatching   bool   `json:"email_matching"`
	ExternalAccount string `json:"external_account"`
	AuthorizeURL    string `json:"authorize_url"`
	TokenURL        string `json:"token_url"`
	APIURL          string `json:"api_url"`
}

const (
	faultInvalidManifest = "invalid_manifest"
	faultNeedsSetup      = "needs_setup"
	faultFailing         = "failing"
)

func (rn *run) projectIntegrations() error {
	entries := []integrationEntry{}
	secrets := map[string][]byte{}
	igs := slices.Clone(rn.igs)
	slices.SortFunc(igs, func(a, b *integration) int {
		return cmp.Or(cmp.Compare(a.res.Tenant, b.res.Tenant), cmp.Compare(a.res.Name, b.res.Name))
	})
	last := readLast[[]integrationEntry](rn, pathJoin(IntegrationsDir, IntegrationsFile))
	for _, ig := range igs {
		res := ig.res
		if !rn.r.tenantActive(rn.set, res) {
			continue
		}
		e := integrationEntry{
			TenantID: res.Tenant, Namespace: res.Namespace, Name: res.Name, UID: res.UID(),
			Provider: ig.spec.Spec.Provider, DisplayName: ig.spec.Spec.DisplayName, Repository: res.Repository(),
			Origin: rn.r.opts.Origin,
		}
		if ig.hidden {
			rn.refuse(res, "%s", ig.problem)
			continue
		}
		if ig.last != nil {
			// The entry and the credentials stay as they are. A credential that is declared is still brought up to date.
			for file, v := range ig.credentials() {
				if len(v) == 0 {
					v = rn.lastSecret(IntegrationSecretsDir, file)
				}
				if len(v) > 0 {
					secrets[file] = v
				}
			}
			entries = append(entries, *ig.last)
			rn.keep(res, ig.problem)
			continue
		}
		if ig.problem != "" {
			e.Fault = &integrationFault{Kind: faultInvalidManifest, Reason: "Manifest is invalid", Message: ig.problem}
			switch {
			case res.Unreadable && ig.problem == unreadableMessage:
				e.Fault.Kind, e.Fault.Reason = faultFailing, "Credential cannot be read"
			case strings.Contains(ig.problem, "Secret"):
				e.Fault.Kind, e.Fault.Reason = faultNeedsSetup, "Secret is missing"
			}
			entries = append(entries, e)
			rn.refuse(res, "%s", ig.problem)
			continue
		}
		rn.fillIntegration(&e, ig)
		if ig.triggerSource != nil && e.WebhookPath == "" {
			// No id from the triggers service: the address has not changed.
			e.WebhookPath = lastWebhookPath(last, res)
		}
		for file, v := range ig.credentials() {
			if len(v) > 0 {
				secrets[file] = v
			}
		}
		entries = append(entries, e)
		rn.accept(res, "projects "+strings.Join(ig.childNames(), ", "))
	}
	key := func(e integrationEntry) (string, string) { return e.TenantID, e.Name }
	if err := writeEntries(rn, pathJoin(IntegrationsDir, IntegrationsFile), entries, key, false); err != nil {
		return err
	}
	return rn.writeSet(IntegrationSecretsDir, secrets)
}

// lastWebhookPath is the webhook address the last apply wrote for the Integration, or "".
func lastWebhookPath(last []integrationEntry, res *manifest.Resource) string {
	for _, e := range last {
		if e.TenantID == res.Tenant && e.Name == res.Name && e.UID == res.UID() {
			return e.WebhookPath
		}
	}
	return ""
}

// credentials returns the integration's credentials by the file each is written to. One that is not declared is empty.
func (ig *integration) credentials() map[string][]byte {
	base := ig.res.Namespace + "." + ig.res.Name + "."
	return map[string][]byte{base + "client-secret": ig.clientSecret, base + "bot-token": ig.botToken}
}

// fillIntegration sets the entry's fields that come from the resources the integration projects and its provider.
func (rn *run) fillIntegration(e *integrationEntry, ig *integration) {
	res := ig.res
	spec := ig.contractSpec(rn.r.opts.PlatformMCP[ig.spec.Spec.Provider])
	e.DisplayName = cmp.Or(e.DisplayName, ig.def.Validator.Account(spec))
	if ig.triggerSource != nil {
		e.TriggerSource = res.Name
		if s, ok := rn.ids[ig.triggerSource.Key()]; ok && s.id != "" {
			e.WebhookPath = "/api/v1/webhooks/" + s.id
		}
	}
	if ig.connection != nil {
		e.Connection = res.Name
	}
	if ig.mcpServer != nil {
		e.MCPServer = res.Name
	}
	if ig.def.Feedback != nil {
		f := ig.spec.Spec.Feedback
		e.Feedback = f == nil || f.Enabled == nil || *f.Enabled
	}
	if ig.def.Accounts != nil {
		e.APIURL = ig.def.Accounts.OAuth(spec.Endpoints).APIURL
	}
	if al := ig.spec.Spec.AccountLinking; al != nil && ig.def.Accounts != nil {
		oauth := ig.def.Accounts.OAuth(spec.Endpoints)
		e.AccountLinking = &integrationAccountLnk{
			ClientID: al.ClientID, EmailMatching: al.EmailMatching,
			ExternalAccount: integrations.LinkAccount(ig.def, spec),
			AuthorizeURL:    oauth.AuthorizeURL, TokenURL: oauth.TokenURL, APIURL: oauth.APIURL,
		}
	}
}

func (ig *integration) childNames() []string {
	var out []string
	if ig.triggerSource != nil {
		out = append(out, "TriggerSource")
	}
	if ig.connection != nil {
		out = append(out, "Connection")
	}
	if ig.mcpServer != nil {
		out = append(out, "MCPServer")
	}
	return out
}

// ─── Inference provider secrets ──────────────────────────────────────────────

func (rn *run) projectProviderSecrets() error {
	files := map[string][]byte{}
	for _, res := range rn.set.OfKind(v1.KindInferenceProvider) {
		for _, ref := range providerSecretRefs(res) {
			data, _, ok := rn.set.SecretData(res.Namespace, ref.name)
			if !ok {
				// Without a value from the last apply the gateway reports SecretNotFound on the provider.
				if v := rn.lastSecret(ProviderSecretsDir, ref.name+"/"+ref.key); len(v) > 0 {
					files[ref.name+"/"+ref.key] = v
					rn.keptCredential(res, fmt.Sprintf("Secret %q does not exist.", ref.name))
				}
				continue
			}
			if v, has := data[ref.key]; has && len(v) > 0 {
				files[ref.name+"/"+ref.key] = v
			}
		}
	}
	return rn.writeSet(ProviderSecretsDir, files)
}

// keptCredential marks the outcome of an applied resource that runs on the credential of the last apply.
func (rn *run) keptCredential(res *manifest.Resource, problem string) {
	for i, o := range rn.report.Outcomes {
		if o.Kind == res.Kind && o.Tenant == res.Tenant && o.Name == res.Name && o.Status == StatusApplied {
			rn.report.Outcomes[i].Status, rn.report.Outcomes[i].Message = StatusPending, problem+" The credential of the last apply stays in use."
		}
	}
}

var _ = declarative.PlatformTenant
