package apply

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	// Each integration package registers its Definition.
	_ "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/atlassian"
	_ "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
	_ "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/gitlab"
	_ "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/plane"
	_ "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/slack"
)

// integration is an Integration resource expanded into the children it
// projects: a TriggerSource, a Connection and an MCPServer of its own name.
type integration struct {
	res  *manifest.Resource
	spec *v1.Integration
	def  integrations.Definition
	// problem is why the Integration projects nothing new, or "".
	problem string
	// last is the entry of the last apply, set when the problem is only a missing Secret. The Integration then stays in
	// service: its children are derived, and each keeps what it had (see lastapply.go).
	last *integrationEntry
	// children are the derived resources, in apply order.
	triggerSource *manifest.Resource
	connection    *manifest.Resource
	mcpServer     *manifest.Resource
	// hidden leaves the Integration out of the registry: the other writer holds its name.
	hidden bool
	// secrets are the Secret values the registry files need.
	botToken, clientSecret []byte
}

// expandIntegrations expands every Integration of the set. A derived child
// carries its owner's name. A child whose name another resource holds is a
// problem of the Integration: it never adopts.
func (r *Reconciler) expandIntegrations(set *manifest.Set, rn *run) []*integration {
	var out []*integration
	for _, res := range set.OfKind(v1.KindIntegration) {
		if !r.tenantActive(set, res) {
			continue
		}
		if rn.files.holdsName(res.Tenant, res.Name) {
			out = append(out, &integration{res: res, spec: res.Typed.(*v1.Integration), hidden: true,
				problem: fmt.Sprintf("The name %q is taken by an item %s.", res.Name, rn.otherSide())})
			continue
		}
		ig := r.expand(set, res)
		rn.checkAgainstOther(ig)
		out = append(out, ig)
	}
	return out
}

func (r *Reconciler) expand(set *manifest.Set, res *manifest.Resource) *integration {
	ig := &integration{res: res, spec: res.Typed.(*v1.Integration)}
	def, ok := integrations.ByProvider(ig.spec.Spec.Provider)
	if !ok {
		ig.problem = fmt.Sprintf("Provider %q is not an integration.", ig.spec.Spec.Provider)
		return ig
	}
	ig.def = def
	spec := ig.contractSpec(r.opts.PlatformMCP[ig.spec.Spec.Provider])
	if err := def.Validator.Validate(spec); err != nil {
		ig.problem = strings.TrimPrefix(err.Error(), integrations.ErrInvalid.Error()+": ") + "."
		return ig
	}
	if msg := endpointProblem(ig.spec.Spec.Endpoints); msg != "" {
		ig.problem = msg
		return ig
	}
	spec.DisplayName = cmp.Or(spec.DisplayName, def.Validator.Account(spec))
	if res.Unreadable {
		ig.problem = unreadableMessage
		return ig
	}

	want := ig.children(def, spec)
	withdrawn := false
	for _, ref := range ig.secretRefs(def, spec, want.mcpServer) {
		msg, missing := checkSecret(set, res, ref)
		ig.problem = cmp.Or(ig.problem, msg)
		withdrawn = withdrawn || msg != "" && !missing
	}
	if ig.problem != "" {
		if withdrawn {
			return ig
		}
		if ig.last = r.lastIntegration(res); ig.last == nil {
			return ig
		}
	}
	ig.botToken, ig.clientSecret = readSecretKey(set, res, ig.botTokenRef()), nil
	if al := ig.spec.Spec.AccountLinking; al != nil {
		ig.clientSecret = readSecretKey(set, res, &al.ClientSecretRef)
	}

	derive := func(kind string, typed any, spec map[string]any) *manifest.Resource {
		return &manifest.Resource{
			Kind: kind, Name: res.Name, Namespace: res.Namespace, Tenant: res.Tenant,
			Annotations: repositoryAnnotation(res), Typed: typed, Spec: spec, File: res.File, Owner: res.Name,
			ID: res.ID, Secrets: res.Secrets,
		}
	}
	for _, c := range []struct {
		kind string
		have bool
		set  func()
	}{
		{v1.KindTriggerSource, want.triggerSource != nil, func() {
			ig.triggerSource = derive(v1.KindTriggerSource, &v1.TriggerSource{
				TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindTriggerSource}, ObjectMeta: v1.ObjectMeta{Name: res.Name, Namespace: res.Namespace},
				Spec: *want.triggerSource}, toMap(want.triggerSource))
		}},
		{v1.KindConnection, want.connection != nil, func() {
			ig.connection = derive(v1.KindConnection, &v1.Connection{
				TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindConnection}, ObjectMeta: v1.ObjectMeta{Name: res.Name, Namespace: res.Namespace},
				Spec: *want.connection}, toMap(want.connection))
		}},
		{v1.KindMCPServer, want.mcpServer != nil, func() {
			ig.mcpServer = derive(v1.KindMCPServer, &v1.MCPServer{
				TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindMCPServer}, ObjectMeta: v1.ObjectMeta{Name: res.Name, Namespace: res.Namespace},
				Spec: *want.mcpServer}, toMap(want.mcpServer))
		}},
	} {
		if !c.have {
			continue
		}
		if other := set.Get(manifest.Key{Kind: c.kind, Namespace: res.Namespace, Name: res.Name}); other != nil {
			ig.problem = fmt.Sprintf("%s %q exists and does not belong to this integration.", c.kind, res.Name)
			ig.last = nil
			ig.triggerSource, ig.connection, ig.mcpServer = nil, nil, nil
			return ig
		}
		c.set()
	}
	return ig
}

func toMap(v any) map[string]any {
	raw, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func repositoryAnnotation(res *manifest.Resource) map[string]string {
	if repo := res.Repository(); repo != "" {
		return map[string]string{"keelgate.evoelsewhere.asia/repository": repo}
	}
	return nil
}

// endpointProblem explains the first declared endpoint that is not an https URL to a public host name, or returns "".
func endpointProblem(e v1.IntegrationEndpoints) string {
	err := integrations.ValidateEndpoints(integrations.Endpoints{API: e.API, OAuthAuthorize: e.OAuthAuthorize, OAuthToken: e.OAuthToken, MCP: e.MCP})
	if err == nil {
		return ""
	}
	return strings.TrimPrefix(err.Error(), integrations.ErrInvalid.Error()+": ") + "."
}

// integrationChildren are the child specs an Integration projects. A nil spec
// means no child of that kind.
type integrationChildren struct {
	triggerSource *v1.TriggerSourceSpec
	connection    *v1.ConnectionSpec
	mcpServer     *v1.MCPServerSpec
}

func (ig *integration) children(def integrations.Definition, spec integrations.Spec) integrationChildren {
	var out integrationChildren
	if def.Events != nil {
		out.triggerSource = triggerSourceSpec(def.Events, spec)
	}
	if c := connectionOf(def, spec); c.Adapter != "" {
		config, _ := json.Marshal(c.Config) // strings, numbers and string maps only
		out.connection = &v1.ConnectionSpec{
			Adapter: c.Adapter, BaseHost: c.BaseHost,
			SecretRef: c.Secret.Name, SecretKey: c.Secret.Key,
			Config: config,
		}
	}
	tools := ig.spec.Spec.Tools
	if def.Tools == nil || (tools != nil && tools.Enabled != nil && !*tools.Enabled) {
		return out
	}
	if endpoint := cmp.Or(spec.Endpoints.MCP, def.Tools.DefaultEndpoint(spec)); endpoint != "" {
		name, description := def.Tools.Server(spec)
		out.mcpServer = &v1.MCPServerSpec{DisplayName: name, Description: description, Endpoint: endpoint}
		switch {
		case def.Tools.MintsFromConnection() && out.connection != nil:
			// The projected Connection carries the Integration's name.
			out.mcpServer.Auth = &v1.MCPServerAuth{Connection: ig.res.Name}
		case tools != nil && tools.Auth != nil && len(tools.Auth.Headers) > 0:
			out.mcpServer.Auth = &v1.MCPServerAuth{Headers: tools.Auth.Headers}
		case spec.Endpoints.MCP == "" && def.Tools.DefaultCredential(spec) != nil:
			ref := def.Tools.DefaultCredential(spec)
			out.mcpServer.Auth = &v1.MCPServerAuth{Headers: []v1.MCPServerAuthHeader{{
				Name: "Authorization", Prefix: "Bearer ", SecretRef: v1.MCPServerSecretRef{Name: ref.Name, Key: ref.Key},
			}}}
		}
		out.mcpServer.Headers = staticHeaders(def.Tools.StaticHeaders(spec), out.mcpServer.Auth)
	}
	return out
}

func connectionOf(def integrations.Definition, spec integrations.Spec) integrations.ConnectionSpec {
	if def.Credentials == nil {
		return integrations.ConnectionSpec{}
	}
	return def.Credentials.Connection(spec)
}

func triggerSourceSpec(events integrations.Events, spec integrations.Spec) *v1.TriggerSourceSpec {
	ref := events.SigningSecret(spec)
	ts := &v1.TriggerSourceSpec{
		Provider:         events.TriggerProvider(),
		SigningSecretRef: v1.SecretKeyRef{Name: ref.Name, Key: ref.Key},
		Enabled:          true,
	}
	if c, ok := events.(integrations.SourceConfigurer); ok {
		config, _ := json.Marshal(c.SourceConfig(spec)) // strings only
		ts.Config = &v1.RawExtension{Raw: config}
	}
	return ts
}

// staticHeaders converts the definition's static headers. A header that the
// declared credential also sets is left out: the credential is the one sent.
func staticHeaders(headers []integrations.Header, auth *v1.MCPServerAuth) []v1.MCPServerHeader {
	var out []v1.MCPServerHeader
	for _, h := range headers {
		if auth != nil && slices.ContainsFunc(auth.Headers, func(a v1.MCPServerAuthHeader) bool { return strings.EqualFold(a.Name, h.Name) }) {
			continue
		}
		out = append(out, v1.MCPServerHeader{Name: h.Name, Value: h.Value})
	}
	return out
}

// secretRef is one Secret key an Integration needs.
type secretRef struct {
	// what names the credential in a problem, such as "Signing secret".
	what      string
	name, key string
}

// secretRefs lists every Secret key the Integration and its children read.
func (ig *integration) secretRefs(def integrations.Definition, spec integrations.Spec, mcp *v1.MCPServerSpec) []secretRef {
	var refs []secretRef
	if def.Events != nil {
		ref := def.Events.SigningSecret(spec)
		refs = append(refs, secretRef{what: "Signing secret", name: ref.Name, key: ref.Key})
	}
	// A missing bot token is reported as the bot token, ahead of the connection that carries it.
	if sl := ig.spec.Spec.Slack; sl != nil && sl.BotTokenRef != nil {
		refs = append(refs, secretRef{what: "Bot token", name: sl.BotTokenRef.Name, key: sl.BotTokenRef.Key})
	}
	if c := connectionOf(def, spec); c.Adapter != "" {
		refs = append(refs, secretRef{what: "Connection credential", name: c.Secret.Name, key: c.Secret.Key})
	}
	if al := ig.spec.Spec.AccountLinking; al != nil {
		refs = append(refs, secretRef{what: "Client secret", name: al.ClientSecretRef.Name, key: al.ClientSecretRef.Key})
	}
	if mcp != nil && mcp.Auth != nil {
		for _, h := range mcp.Auth.Headers {
			refs = append(refs, secretRef{what: "Tool credential", name: h.SecretRef.Name, key: h.SecretRef.Key})
		}
	}
	return refs
}

// lastIntegration returns the working entry the last apply wrote for the Integration, or nil.
func (r *Reconciler) lastIntegration(res *manifest.Resource) *integrationEntry {
	for _, e := range readLast[[]integrationEntry](&run{r: r}, pathJoin(IntegrationsDir, IntegrationsFile)) {
		if e.TenantID == res.Tenant && e.Name == res.Name && e.UID == res.UID() && e.Fault == nil {
			return &e
		}
	}
	return nil
}

// checkSecret reports a referenced Secret that is missing, lacks the label that
// offers it, or lacks the key. It returns "" when the Secret is usable. missing
// is false for a Secret whose label was taken off.
func checkSecret(set *manifest.Set, res *manifest.Resource, ref secretRef) (problem string, missing bool) {
	data, labeled, ok := set.SecretDataOf(res, ref.name)
	switch {
	case !ok:
		return fmt.Sprintf("%s: Secret %s does not exist.", ref.what, ref.name), true
	case !labeled:
		return fmt.Sprintf("%s: Secret %s has no label %s=true.", ref.what, ref.name, manifest.SecretLabel), false
	case len(data[ref.key]) == 0:
		return fmt.Sprintf("%s: Secret %s has no key %s.", ref.what, ref.name, ref.key), true
	}
	return "", false
}

// readSecretKey returns the value of a labeled Secret key, or nil.
func readSecretKey(set *manifest.Set, res *manifest.Resource, ref *v1.SecretKeyRef) []byte {
	if ref == nil {
		return nil
	}
	data, labeled, ok := set.SecretDataOf(res, ref.Name)
	if !ok || !labeled {
		return nil
	}
	return data[ref.Key]
}

// botTokenRef is the Secret key identity reads people's names and memberships
// with: the Slack bot token, the Plane workspace API token, the GitLab service
// account token or the Atlassian service account key. The Plane, GitLab and
// Atlassian credentials reach identity only with account linking on.
func (ig *integration) botTokenRef() *v1.SecretKeyRef {
	s := ig.spec.Spec
	switch {
	case s.Slack != nil:
		return s.Slack.BotTokenRef
	case s.Plane != nil && s.AccountLinking != nil:
		return &s.Plane.APITokenRef
	case s.GitLab != nil && s.AccountLinking != nil:
		return &s.GitLab.TokenRef
	case s.Atlassian != nil && s.AccountLinking != nil:
		return &s.Atlassian.APIKeyRef
	}
	return nil
}

// contractSpec is the part of the resource a Definition reads. platformMCP is
// the endpoint of the MCP server keelgate runs for the provider, or "".
func (ig *integration) contractSpec(platformMCP string) integrations.Spec {
	s := ig.spec.Spec
	spec := integrations.Spec{
		Name:          ig.res.Name,
		Namespace:     ig.res.Namespace,
		DisplayName:   s.DisplayName,
		EmailMatching: s.AccountLinking != nil && s.AccountLinking.EmailMatching,
		Endpoints: integrations.Endpoints{
			API: s.Endpoints.API, OAuthAuthorize: s.Endpoints.OAuthAuthorize,
			OAuthToken: s.Endpoints.OAuthToken, MCP: s.Endpoints.MCP,
		},
		PlatformMCP: platformMCP,
	}
	ref := func(r v1.SecretKeyRef) integrations.SecretKeyRef {
		return integrations.SecretKeyRef{Name: r.Name, Key: r.Key}
	}
	if gh := s.GitHub; gh != nil {
		spec.GitHub = &integrations.GitHubSpec{
			AppID: gh.AppID, InstallationID: gh.InstallationID, Owner: gh.Owner,
			PrivateKeyRef: ref(gh.PrivateKeyRef), WebhookSecretRef: ref(gh.WebhookSecretRef),
			Permissions: gh.Permissions,
		}
	}
	if sl := s.Slack; sl != nil {
		spec.Slack = &integrations.SlackSpec{TeamID: sl.TeamID, SigningSecretRef: ref(sl.SigningSecretRef)}
		if sl.BotTokenRef != nil {
			bot := ref(*sl.BotTokenRef)
			spec.Slack.BotTokenRef = &bot
		}
	}
	if p := s.Plane; p != nil {
		spec.Plane = &integrations.PlaneSpec{
			WorkspaceSlug: p.WorkspaceSlug, APITokenRef: ref(p.APITokenRef), WebhookSecretRef: ref(p.WebhookSecretRef),
		}
	}
	if g := s.GitLab; g != nil {
		spec.GitLab = &integrations.GitLabSpec{
			Group: g.Group, TokenRef: ref(g.TokenRef), WebhookSecretRef: ref(g.WebhookSecretRef),
			MCPToolsets: g.MCPToolsets,
		}
	}
	if a := s.Atlassian; a != nil {
		spec.Atlassian = &integrations.AtlassianSpec{
			Site: a.Site, CloudID: a.CloudID, APIKeyRef: ref(a.APIKeyRef), WebhookSecretRef: ref(a.WebhookSecretRef),
		}
	}
	return spec
}

// providesSource reports whether an Integration of the provider projects a
// TriggerSource of it, so a standalone one must not exist.
func providesSource(provider string) bool {
	for _, d := range integrations.All() {
		if d.Events != nil && d.Events.TriggerProvider() == provider {
			return true
		}
	}
	return false
}

// integrationOnlyAdapters are Connection adapters that exist only as the child
// of an Integration.
func integrationOnlyAdapter(adapter string) bool {
	return adapter == "github_app" || adapter == "slack_bot"
}

// unreadableMessage is what a console integration says when one of its credentials does not open.
const unreadableMessage = "The credential cannot be read. Enter it again."

// checkAgainstOther refuses an Integration that cannot stand beside the items of
// the other writer. What is in the files already stays.
func (rn *run) checkAgainstOther(ig *integration) {
	if ig.problem != "" {
		return
	}
	switch {
	case rn.console() && ig.mcpServer != nil && usesHeaders(ig.mcpServer):
		// The tool gateway reads header credentials as they are, and holds no key to open a sealed one.
		ig.problem = "An integration added in the console cannot send a tool credential. Declare it in a file."
	case ig.connection != nil:
		spec := ig.connection.Typed.(*v1.Connection).Spec
		if other := rn.files.conflictingConnection(ig.res.Tenant, &spec); other != "" {
			ig.problem = fmt.Sprintf("Connection %q, %s, already serves this account.", other, rn.otherSide())
		}
	}
	if ig.problem != "" {
		ig.last, ig.triggerSource, ig.connection, ig.mcpServer = nil, nil, nil, nil
	}
}

func usesHeaders(res *manifest.Resource) bool {
	auth := res.Typed.(*v1.MCPServer).Spec.Auth
	return auth != nil && len(auth.Headers) > 0
}
