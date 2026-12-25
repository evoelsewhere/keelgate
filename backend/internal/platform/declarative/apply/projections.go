package apply

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/check"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/marketplace"
)

// Directories and files the projections write under OutDir. Each one holds
// what one service reads.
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

var secretRefSanitize = regexp.MustCompile(`[^-_a-zA-Z0-9]`)
var dotRun = regexp.MustCompile(`\.{2,}`)

// project renders every file the services read for the kinds they hold no
// Applier for: connections, MCP servers, OAuth clients, skill marketplaces,
// integrations and the secrets they name. A resource that cannot be served is
// reported Refused, as the operator marked it Invalid. A console run writes the
// kinds the console creates and no other.
func (rn *run) project() {
	if rn.r.opts.OutDir == "" {
		return
	}
	files := []func() error{
		rn.projectConnections, rn.projectMCPServers, rn.projectOAuthClients,
		rn.projectMarketplaces, rn.projectIntegrations, rn.projectProviderSecrets,
	}
	if rn.console() {
		files = []func() error{rn.projectConnections, rn.projectMCPServers, rn.projectOAuthClients, rn.projectIntegrations}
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
	TenantID        string            `json:"tenant_id"`
	Name            string            `json:"name"`
	Adapter         string            `json:"adapter"`
	BaseHost        string            `json:"base_host"`
	SecretRef       string            `json:"secret_ref"`
	CommentTokenRef string            `json:"comment_token_ref,omitempty"`
	Config          json.RawMessage   `json:"config,omitempty"`
	CACert          string            `json:"ca_cert,omitempty"`
	Integration     string            `json:"integration,omitempty"`
	Provider        string            `json:"provider,omitempty"`
	Namespace       string            `json:"namespace,omitempty"`
	EndpointPins    map[string]string `json:"endpoint_pins,omitempty"`
	Origin          string            `json:"origin,omitempty"`
}

// connectionSecretRef is the flat file name a connection's secret material is
// stored under: sanitize(tenant).sanitize(name).key. Dots inside a segment are
// replaced so the pair maps to one ref and cannot collide across tenants.
func connectionSecretRef(tenant, name string) string {
	ref := secretRefSanitize.ReplaceAllString(tenant, "_") + "." + secretRefSanitize.ReplaceAllString(name, "_") + ".key"
	return dotRun.ReplaceAllString(ref, ".")
}

// commentTokenSecretRef is the flat file name of a connection's comment token.
// Its extra segment keeps it apart from every connectionSecretRef.
func commentTokenSecretRef(tenant, name string) string {
	return strings.TrimSuffix(connectionSecretRef(tenant, name), ".key") + ".comment.key"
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
		if problem := rn.connectionProblem(res, kept); problem != "" {
			rn.refuse(res, "%s", problem)
			continue
		}
		kept = append(kept, res)
		if entry, material, ok := rn.serveConnection(res, last); ok {
			maps.Copy(secrets, material)
			entries = append(entries, entry)
		}
	}
	key := func(e connectionEntry) (string, string) { return e.TenantID, e.Name }
	if err := writeList(rn, v1.KindConnection, pathJoin(ConnectionsDir, ConnectionsFile), entries, key, false); err != nil {
		return err
	}
	return rn.writeSet(ConnectionSecretsDir, secrets)
}

// connectionProblem says why a connection cannot be served beside the kept ones, or "".
func (rn *run) connectionProblem(res *manifest.Resource, kept []*manifest.Resource) string {
	conn := res.Typed.(*v1.Connection)
	// The name and the hosts of a connection an Integration derives are not checked against the other side.
	if res.Owner == "" {
		if rn.files.holdsName(res.Tenant, res.Name) {
			return fmt.Sprintf("The name %q is taken by an item %s.", res.Name, rn.otherSide())
		}
		if other := rn.files.conflictingConnection(res.Tenant, &conn.Spec); other != "" {
			return fmt.Sprintf("conflicts with connection %q, %s: the egress gateway cannot tell them apart", other, rn.otherSide())
		}
	}
	if problem := usable(res, check.Connection(conn.Spec, res.Owner != "")); problem != "" {
		return problem
	}
	if other := firstConflict(res, kept); other != nil {
		return fmt.Sprintf("conflicts with connection %q: the egress gateway cannot tell them apart", other.Name)
	}
	return ""
}

// serveConnection renders the entry of a connection and its credentials by file name, and reports the outcome. A
// connection without a usable Secret keeps the credential of the last apply while its entry is unchanged. ok is
// false when it is refused.
func (rn *run) serveConnection(res *manifest.Resource, last []connectionEntry) (entry connectionEntry, material map[string][]byte, ok bool) {
	conn := res.Typed.(*v1.Connection)
	ref := connectionSecretRef(res.Tenant, res.Name)
	entry = connectionEntry{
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
	sources := map[string]v1.SecretKeyRef{ref: {Name: conn.Spec.SecretRef, Key: conn.Spec.SecretKey}}
	if token := conn.Spec.CommentTokenRef; token != nil {
		entry.CommentTokenRef = commentTokenSecretRef(res.Tenant, res.Name)
		sources[entry.CommentTokenRef] = *token
	}
	material = map[string][]byte{}
	var problem string
	for _, file := range slices.Sorted(maps.Keys(sources)) {
		source := sources[file]
		data, labeled, exists := rn.set.SecretDataOf(res, source.Name)
		value, found := selectSecretKey(data, source.Key)
		withdrawn := exists && !labeled && res.Owner != ""
		if withdrawn || !found {
			problem = fmt.Sprintf("Secret %q has no usable key %q.", source.Name, source.Key)
			value = rn.lastSecret(ConnectionSecretsDir, file)
			if withdrawn || len(value) == 0 || !holdsEntry(last, entry) {
				rn.refuse(res, "%s", problem)
				return connectionEntry{}, nil, false
			}
		}
		material[file] = value
	}
	if problem != "" {
		rn.keep(res, problem)
	} else {
		rn.accept(res, "")
	}
	return entry, material, true
}

// usable is the problem of a resource, or that a credential of it does not open.
func usable(res *manifest.Resource, problem string) string {
	if problem == "" && res.Unreadable {
		return unreadableMessage
	}
	return problem
}

func firstConflict(c *manifest.Resource, kept []*manifest.Resource) *manifest.Resource {
	for _, k := range kept {
		if k.Tenant == c.Tenant && check.ConnectionsConflict(c.Typed.(*v1.Connection).Spec, k.Typed.(*v1.Connection).Spec) {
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
		if problem := rn.mcpServerProblem(res); problem != "" {
			rn.refuse(res, "%s", problem)
			continue
		}
		e := rn.mcpServerEntry(res)
		creds, problem, refused := rn.mcpCredentials(res, &e)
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
	if err := writeList(rn, v1.KindMCPServer, pathJoin(MCPServersDir, MCPServersFile), entries, key, true); err != nil {
		return err
	}
	return rn.writeSet(MCPServerSecretsDir, secrets)
}

// mcpTenant is the tenant of a server, "" for a global one.
func mcpTenant(res *manifest.Resource) string {
	if res.Namespace == v1.SystemNamespace {
		return ""
	}
	return res.Tenant
}

// mcpServerProblem says why a server cannot be served, or "".
func (rn *run) mcpServerProblem(res *manifest.Resource) string {
	srv := res.Typed.(*v1.MCPServer)
	// A global server's name must be free in every tenant.
	if res.Owner == "" && rn.files.holdsName(mcpTenant(res), res.Name) {
		return fmt.Sprintf("The name %q is taken by an item %s.", res.Name, rn.otherSide())
	}
	return usable(res, check.MCPServer(srv.Spec, check.Server{
		System: res.Namespace == v1.SystemNamespace, Owner: res.Owner,
		HasConnection: func(name string) bool { return rn.has(v1.KindConnection, res.Namespace, name) },
	}))
}

// mcpServerEntry is the entry of a server without its authentication.
func (rn *run) mcpServerEntry(res *manifest.Resource) mcpEntry {
	srv := res.Typed.(*v1.MCPServer)
	e := mcpEntry{
		TenantID: mcpTenant(res), Name: res.Name, DisplayName: srv.Spec.DisplayName, Description: srv.Spec.Description,
		Endpoint: srv.Spec.Endpoint, Transport: cmp.Or(srv.Spec.Transport, v1.TransportStreamableHTTP),
		ReintrospectIntervalSeconds: srv.Spec.ReintrospectIntervalSeconds,
		CallerIdentity:              cmp.Or(srv.Spec.CallerIdentity, v1.CallerIdentityNone),
		Headers:                     srv.Spec.Headers,
		Origin:                      rn.r.opts.Origin,
	}
	if res.Owner != "" {
		e.IntegrationNamespace, e.Integration = res.Namespace, res.Owner
	}
	return e
}

// mcpCredentials adds a server's authentication to e and returns the credentials of its headers by file name.
// A header without a usable credential takes the one of the last apply. problem names the first such header.
// refused reports that one of them cannot be served that way.
func (rn *run) mcpCredentials(res *manifest.Resource, e *mcpEntry) (creds map[string][]byte, problem string, refused bool) {
	creds = map[string][]byte{}
	a := res.Typed.(*v1.MCPServer).Spec.Auth
	if a == nil {
		return creds, "", false
	}
	e.AuthConnection = a.Connection
	for _, h := range a.Headers {
		key := mcpSecretKey(res.Namespace, res.Name, h.Name)
		v, msg, missing := rn.mcpCredential(res, h.SecretRef)
		if msg != "" {
			problem = cmp.Or(problem, fmt.Sprintf("header %q: %s.", h.Name, msg))
			v = rn.lastSecret(MCPServerSecretsDir, key)
			refused = refused || !missing || len(v) == 0
		}
		creds[key] = v
		e.AuthHeaders = append(e.AuthHeaders, mcpAuthHeaderEntry{Name: h.Name, Prefix: h.Prefix, SecretKey: key})
	}
	return creds, problem, refused
}

// mcpCredential reads one MCP credential from a Secret the config offers. It returns what is wrong with it, and whether
// that is only that the Secret or its key is missing.
func (rn *run) mcpCredential(res *manifest.Resource, ref v1.MCPServerSecretRef) (value []byte, problem string, missing bool) {
	data, labeled, ok := rn.set.SecretDataOf(res, ref.Name)
	if !ok || !labeled {
		return nil, fmt.Sprintf("Secret %q not found or not offered (label %s=true)", ref.Name, manifest.SecretLabel), !ok
	}
	v, ok := data[ref.Key]
	if !ok {
		return nil, fmt.Sprintf("Secret %q has no key %q", ref.Name, ref.Key), true
	}
	v, problem = check.Credential(v)
	if problem != "" {
		return nil, fmt.Sprintf("Secret %q key %q %s", ref.Name, ref.Key, problem), false
	}
	return v, "", false
}

// ─── OAuth clients ───────────────────────────────────────────────────────────

type oauthClientEntry struct {
	TenantID     string   `json:"tenant_id"`
	Name         string   `json:"name"`
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name,omitempty"`
	RedirectURIs []string `json:"redirect_uris"`
	Origin       string   `json:"origin,omitempty"`
}

func (rn *run) projectOAuthClients() error {
	entries := []oauthClientEntry{}
	taken := rn.files.clientIDs()
	for _, res := range rn.owned(v1.KindOAuthClient) {
		oc := res.Typed.(*v1.OAuthClient)
		if bad := slices.IndexFunc(oc.Spec.RedirectURIs, func(u string) bool { return !check.RedirectURI(u) }); bad >= 0 {
			rn.refuse(res, "redirect URI %q must be https, or http on a loopback host", oc.Spec.RedirectURIs[bad])
			continue
		}
		// The identity service looks a client up by id alone, and a file wins over the console.
		if rn.console() {
			if taken[oc.Spec.ClientID] {
				rn.refuse(res, "The client id %q is taken by another client.", oc.Spec.ClientID)
				continue
			}
			taken[oc.Spec.ClientID] = true
		}
		entries = append(entries, oauthClientEntry{
			TenantID: res.Tenant, Name: res.Name, ClientID: oc.Spec.ClientID, ClientName: oc.Spec.ClientName,
			RedirectURIs: slices.Clone(oc.Spec.RedirectURIs), Origin: rn.r.opts.Origin,
		})
		rn.accept(res, "")
	}
	// Both writers order by tenant and client id, so that neither rewrites what the other wrote.
	key := func(e oauthClientEntry) (string, string) { return e.TenantID, e.ClientID }
	slices.SortFunc(entries, func(a, b oauthClientEntry) int {
		return cmp.Or(cmp.Compare(a.TenantID, b.TenantID), cmp.Compare(a.ClientID, b.ClientID))
	})
	return writeEntries(rn, pathJoin(OAuthClientsDir, OAuthClientsFile), entries, key, false)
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
		if !rn.r.tenantActive(rn.set, ig.res) {
			continue
		}
		switch {
		case ig.hidden:
			rn.refuse(ig.res, "%s", ig.problem)
		case ig.last != nil:
			entries = append(entries, rn.keptIntegration(ig, secrets))
		case ig.problem != "":
			entries = append(entries, rn.faultyIntegration(ig))
		default:
			entries = append(entries, rn.servedIntegration(ig, last, secrets))
		}
	}
	key := func(e integrationEntry) (string, string) { return e.TenantID, e.Name }
	if err := writeEntries(rn, pathJoin(IntegrationsDir, IntegrationsFile), entries, key, false); err != nil {
		return err
	}
	return rn.writeSet(IntegrationSecretsDir, secrets)
}

// integrationBase is the entry of an Integration before what it projects is filled in.
func (rn *run) integrationBase(ig *integration) integrationEntry {
	res := ig.res
	return integrationEntry{
		TenantID: res.Tenant, Namespace: res.Namespace, Name: res.Name, UID: res.UID(),
		Provider: ig.spec.Spec.Provider, DisplayName: ig.spec.Spec.DisplayName, Repository: res.Repository(),
		Origin: rn.r.opts.Origin,
	}
}

// keptIntegration leaves the entry and the credentials of the last apply as they are. A credential that is
// declared is still brought up to date in secrets.
func (rn *run) keptIntegration(ig *integration, secrets map[string][]byte) integrationEntry {
	for file, v := range ig.credentials() {
		if len(v) == 0 {
			v = rn.lastSecret(IntegrationSecretsDir, file)
		}
		if len(v) > 0 {
			secrets[file] = v
		}
	}
	rn.keep(ig.res, ig.problem)
	return *ig.last
}

// faultyIntegration refuses an Integration with a problem and returns the entry that says what it is.
func (rn *run) faultyIntegration(ig *integration) integrationEntry {
	e := rn.integrationBase(ig)
	e.Fault = &integrationFault{Kind: faultInvalidManifest, Reason: "Manifest is invalid", Message: ig.problem}
	switch {
	case ig.res.Unreadable && ig.problem == unreadableMessage:
		e.Fault.Kind, e.Fault.Reason = faultFailing, "Credential cannot be read"
	case strings.Contains(ig.problem, "Secret"):
		e.Fault.Kind, e.Fault.Reason = faultNeedsSetup, "Secret is missing"
	}
	rn.refuse(ig.res, "%s", ig.problem)
	return e
}

// servedIntegration accepts an Integration and returns its entry, adding its credentials to secrets.
func (rn *run) servedIntegration(ig *integration, last []integrationEntry, secrets map[string][]byte) integrationEntry {
	e := rn.integrationBase(ig)
	rn.fillIntegration(&e, ig)
	if ig.triggerSource != nil && e.WebhookPath == "" {
		// No id from the triggers service: the address has not changed.
		e.WebhookPath = lastWebhookPath(last, ig.res)
	}
	for file, v := range ig.credentials() {
		if len(v) > 0 {
			secrets[file] = v
		}
	}
	rn.accept(ig.res, "projects "+strings.Join(ig.childNames(), ", "))
	return e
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
