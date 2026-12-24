package architecture

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/keelgatemcp"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The management MCP server offers what the APIs offer. A new route needs a tool, or a reason here not to have one.

// routedPackages are the packages whose routes people and agents call, with the path their routes are served under. A
// file has its own entry where it differs from its package.
var routedPackages = map[string]string{
	"agents":                          "",
	"egressgw":                        "/api/v1",
	"identity":                        "/api/v1/identity",
	"inferencegw":                     "/v1",
	"inferencegw/handlers_catalog.go": "/v1/catalog",
	"keelgateevents":                  "",
	"policygw":                        "/v1/policy",
	"policyservice/api":               "/api/v1/policy",
	"skills":                          "/v1",
	"skills/bundles_handlers.go":      "/v1",
	"toolgateway":                     "/v1",
	"triggers":                        "/api/v1",
}

// Why a route has no tool.
const (
	takesCredential = "it takes a credential, and the text of a tool call reaches a model and a transcript"
	humanDecision   = "a person decides it after reading, in the console"
	browserFlow     = "it is a step of a sign-in or a form in the browser"
	consoleOnly     = "only the console needs it"
	servesModels    = "it serves model calls, not management"
	servesMCP       = "it is the MCP gateway itself"
	stream          = "it is a stream; the list tools page"
	platformOnly    = "only a component of the platform may call it"
	covered         = "another tool does the same"
)

var routesWithoutTool = map[string]string{
	"POST /api/v1/connections":                                    takesCredential,
	"PUT /api/v1/integrations/{name}/credentials":                 takesCredential,
	"POST /v1/catalog/providers":                                  takesCredential,
	"POST /v1/catalog/providers/test":                             takesCredential,
	"PUT /v1/catalog/providers/{name}/credential":                 takesCredential,
	"POST /api/v1/identity/tokens":                                "it returns a long-lived credential, which an agent must not mint",
	"PUT /v1/plugins/{source}/{name}/programs":                    humanDecision,
	"PUT /v1/plugins/{source}/{name}/servers/{server}":            humanDecision,
	"GET /api/v1/repository-imports/{id}":                         covered,
	"GET /api/v1/repository-imports/branches":                     consoleOnly,
	"POST /api/v1/repository-imports":                             humanDecision,
	"POST /api/v1/repository-imports/preview":                     humanDecision,
	"POST /api/v1/repository-imports/{id}/apply":                  humanDecision,
	"PATCH /api/v1/repository-imports/{id}":                       humanDecision,
	"DELETE /api/v1/repository-imports/{id}":                      humanDecision,
	"GET /api/v1/integrations/setups":                             browserFlow,
	"DELETE /api/v1/integrations/setups/{id}":                     browserFlow,
	"POST /api/v1/integrations/github/setups":                     browserFlow,
	"POST /api/v1/integrations/github/setups/exchange":            browserFlow,
	"POST /api/v1/integrations/github/setups/{id}/finish":         browserFlow,
	"POST /api/v1/integrations/{provider}/setups":                 browserFlow,
	"POST /api/v1/integrations/{provider}/setups/{id}/finish":     browserFlow,
	"POST /api/v1/identity/integration-links/callback":            browserFlow,
	"POST /api/v1/identity/integration-links/{integration}/start": browserFlow,
	"GET /api/v1/identity/tenants/discover":                       browserFlow,
	"GET /api/v1/identity/oauth/clients/{id}":                     browserFlow,
	"POST /api/v1/identity/device":                                browserFlow,
	"POST /api/v1/identity/session":                               browserFlow,
	"POST /api/v1/identity/oauth/code":                            browserFlow,
	"POST /api/v1/identity/oauth/register":                        browserFlow,
	"POST /api/v1/identity/oauth/token":                           browserFlow,
	"POST /api/v1/identity/revoke":                                browserFlow,
	"GET /api/v1/agent-type-drafts":                               consoleOnly,
	"POST /api/v1/agent-type-drafts":                              consoleOnly,
	"GET /api/v1/agent-type-drafts/{id}":                          consoleOnly,
	"PATCH /api/v1/agent-type-drafts/{id}":                        consoleOnly,
	"DELETE /api/v1/agent-type-drafts/{id}":                       consoleOnly,
	"POST /api/v1/agent-types/effective-access":                   consoleOnly,
	"GET /api/v1/agent-types/{id}/mentionables":                   consoleOnly,
	"GET /api/v1/identity/preferences":                            consoleOnly,
	"PUT /api/v1/identity/preferences":                            consoleOnly,
	"DELETE /api/v1/identity/preferences":                         consoleOnly,
	"GET /api/v1/identity/users/names":                            consoleOnly,
	"GET /api/v1/identity/appearance":                             consoleOnly,
	"GET /api/v1/identity/theme-assets/{name}":                    consoleOnly,
	"POST /api/v1/identity/platform-settings/theme-assets":        "it takes the bytes of a file",
	"POST /v1/skill-uploads":                                      "it takes the bytes of a file",
	"GET /v1/skill-sources/{slug}/archive/{path...}":              "it returns the bytes of a file",
	"POST /api/v1/sandbox-services/check":                         covered,
	"GET /v1/policy/scopes":                                       covered,
	"GET /v1/budgets/runs/{runID}":                                platformOnly,
	"POST /v1/policy/check":                                       platformOnly,
	"POST /v1/policy/query":                                       platformOnly,
	"POST /api/v1/policy/routes/register":                         platformOnly,
	"GET /api/v1/policy/bundles/{tenant_id}":                      platformOnly,
	"GET /api/v1/policy/bundles/gateway":                          platformOnly,
	"POST /api/v1/identity/delegation":                            "a run gets its delegation when a person starts it",
	"GET /api/v1/identity/delegation/run/{run_id}":                platformOnly,
	"POST /api/v1/identity/exchange/component":                    platformOnly,
	"POST /api/v1/identity/exchange/instance":                     platformOnly,
	"POST /api/v1/webhooks/{sourceID}":                            "outside systems call it",
	"POST /v1/chat/completions":                                   servesModels,
	"POST /v1/messages":                                           servesModels,
	"POST /v1/embeddings":                                         servesModels,
	"POST /v1/responses":                                          servesModels,
	"POST /v1/systemone":                                          servesModels,
	"POST /v1/mcp/{server}":                                       servesMCP,
	"GET /api/v1/runs/stream":                                     stream,
	"GET /v1/events/stream":                                       stream,
}

type testProduct struct{}

func (testProduct) ProductName() string { return "Test" }

// connectTools returns a client session of the server over backends.
func connectTools(t *testing.T, backends keelgatemcp.Backends) (*sdk.ClientSession, []*sdk.Tool) {
	t.Helper()
	ctx := context.Background()
	here, there := sdk.NewInMemoryTransports()
	srv := keelgatemcp.NewServer(backends, keelgatejson.NewClient(logging.NewLogger()), testProduct{})
	if _, err := srv.Connect(ctx, there, nil); err != nil {
		t.Fatal(err)
	}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, here, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	var tools []*sdk.Tool
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		tools = append(tools, tool)
	}
	return session, tools
}

func TestEveryRouteHasAToolOrAReason(t *testing.T) {
	routes := apiRoutes(t)
	called := map[string]bool{}
	for _, request := range toolRequests(t) {
		if route := matchRoute(routes, request); route != "" {
			called[route] = true
		} else {
			t.Errorf("a tool calls %s, which no service serves", request)
		}
	}
	for _, route := range routes {
		_, excused := routesWithoutTool[route]
		switch {
		case called[route] && excused:
			t.Errorf("%s has a tool, so it needs no reason not to", route)
		case !called[route] && !excused:
			t.Errorf("%s has no MCP tool. Add one in internal/keelgatemcp, or a reason in routesWithoutTool", route)
		}
	}
	for route := range routesWithoutTool {
		if !slices.Contains(routes, route) {
			t.Errorf("routesWithoutTool names %s, which no service serves", route)
		}
	}
}

// apiRoutes reads the routes from the calls that register them, without the internal ones.
func apiRoutes(t *testing.T) []string {
	t.Helper()
	pattern := regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE) (/.*)$`)
	found := map[string]bool{}
	for _, dir := range slices.Sorted(maps.Keys(routedPackages)) {
		if strings.HasSuffix(dir, ".go") {
			continue
		}
		files, err := filepath.Glob(filepath.Join("../../internal", dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no files in %s: %v", dir, err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			prefix := routedPackages[dir]
			if own, ok := routedPackages[dir+"/"+filepath.Base(name)]; ok {
				prefix = own
			}
			src, err := os.ReadFile(name) //#nosec G304 -- a source file of this repository
			if err != nil {
				t.Fatal(err)
			}
			file, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) < 2 {
					return true
				}
				fn, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !strings.HasPrefix(fn.Sel.Name, "Handle") {
					return true
				}
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				text, _ := strconv.Unquote(lit.Value)
				m := pattern.FindStringSubmatch(text)
				if m == nil || strings.HasPrefix(m[2], "/internal/") || strings.Contains(m[2], "/.well-known/") || m[2] == "/health" {
					return true
				}
				found[m[1]+" "+prefix+m[2]] = true
				return true
			})
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// matchRoute returns the route a mux would choose: the one with the fewest placeholders.
func matchRoute(routes []string, request string) string {
	best, fewest := "", 0
	for _, route := range routes {
		re := regexp.MustCompile(`\\\{[^/]*?\\\}`).ReplaceAllString(regexp.QuoteMeta(route), `[^/]+`)
		if n := strings.Count(route, "{"); regexp.MustCompile(`^`+re+`$`).MatchString(request) && (best == "" || n < fewest) {
			best, fewest = route, n
		}
	}
	return best
}

// toolRequests calls every tool with every argument, and as otherCalls says, and returns the requests the APIs got.
func toolRequests(t *testing.T) []string {
	t.Helper()
	var mu sync.Mutex
	seen := map[string]bool{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.Method+" "+r.URL.EscapedPath()] = true
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"agent_types":[{"id":"x","slug":"x","state":"active"}],"software":[],"events":[]}`))
	}))
	defer api.Close()
	session, tools := connectTools(t, keelgatemcp.Backends{
		Agents: api.URL, Policy: api.URL, Inference: api.URL, Identity: api.URL, Triggers: api.URL, ToolGateway: api.URL,
		Events: api.URL, Skills: api.URL, Egress: api.URL, Authorizer: api.URL,
	})
	for _, tool := range tools {
		all, _ := sample(schemaOf(t, tool), true).(map[string]any)
		calls := []map[string]any{all}
		for _, change := range otherCalls[tool.Name] {
			args, _ := sample(schemaOf(t, tool), false).(map[string]any)
			maps.Copy(args, change)
			calls = append(calls, args)
		}
		for _, args := range calls {
			if _, err := session.CallTool(context.Background(), &sdk.CallToolParams{Name: tool.Name, Arguments: args}); err != nil {
				t.Errorf("%s: %v", tool.Name, err)
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// otherCalls are what else to call of a tool: one that takes either of two arguments, or refuses the sample. The
// arguments are added to the required ones.
var otherCalls = map[string][]map[string]any{
	"agents.get":                  {{"agent_type_id": "x"}},
	"agents.list":                 {{}},
	"agents.sandbox_images.check": {{"image": "x"}},
	"analytics.agents":            {{}},
	"catalogs.import.plugin":      {{}},
	"catalogs.uploads.delete":     {{"kind": "plugin"}},
	"events.get":                  {{"id": "0f8fad5b-d9cb-469f-a165-70867728950e"}},
	"events.types":                {{}, {"type": "agents.run.failed.v1"}},
	"policy.roles.upsert":         {{"remove_budget": true}},
	"runs.start":                  {{"agent_type_id": "x"}},
	"runs.stats":                  {{}},
	"triggers.create":             {{"agent_type_id": "x"}},
}

type schema struct {
	Type       any               `json:"type"`
	Properties map[string]schema `json:"properties"`
	Required   []string          `json:"required"`
	Items      *schema           `json:"items"`
	Enum       []any             `json:"enum"`
}

func schemaOf(t *testing.T, tool *sdk.Tool) schema {
	t.Helper()
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var s schema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// sample is a value the schema accepts.
func sample(s schema, every bool) any {
	if len(s.Enum) > 0 {
		return s.Enum[0]
	}
	kind, _ := s.Type.(string)
	if kinds, ok := s.Type.([]any); ok {
		for _, k := range kinds {
			if k != "null" {
				kind, _ = k.(string)
			}
		}
	}
	switch kind {
	case "object":
		out := map[string]any{}
		for name, p := range s.Properties {
			if every || slices.Contains(s.Required, name) {
				out[name] = sample(p, every)
			}
		}
		return out
	case "array":
		if s.Items == nil {
			return []any{}
		}
		return []any{sample(*s.Items, every)}
	case "integer", "number":
		return 1
	case "boolean":
		return true
	}
	return "x"
}

// writeTools names the API's body of each tool that writes, and the fields the tool leaves out on purpose.
var writeTools = map[string]struct {
	file, body string
	leftOut    []string
}{
	"agents.create": {"agents/service.go", "CreateAgentTypeRequest", []string{
		"tenant_id", // from the caller's token
		"budget",    // policy.grants.set_budget
	}},
	"agents.update": {"agents/service.go", "UpdateAgentTypeRequest", []string{
		"budget",
		"identity_mode", // it cannot change
	}},
	"agents.environments.create":     {file: "agents/environments.go", body: "EnvironmentRequest"},
	"agents.environments.replace":    {file: "agents/environments.go", body: "EnvironmentRequest"},
	"agents.environments.suggest":    {"agents/suggestions.go", "SuggestionRequest", []string{"files"}},
	"agents.sandbox_images.create":   {"agents/sandbox_images_console.go", "ImageRequest", []string{"username", "password", "version"}},
	"agents.sandbox_images.update":   {"agents/sandbox_images_console.go", "ImageRequest", []string{"username", "password"}},
	"agents.sandbox_services.create": {"agents/team_services.go", "TeamServiceRequest", []string{"username", "password", "version"}},
	"agents.sandbox_services.update": {"agents/team_services.go", "TeamServiceRequest", []string{"username", "password"}},
	"graders.create":                 {"agents/graders_console.go", "GraderBody", []string{"revision"}},
	"graders.replace":                {file: "agents/graders_console.go", body: "GraderBody"},
	"integrations.update":            {file: "agents/console_setup.go", body: "IntegrationUpdate"},
	"connections.update":             {"agents/console_items.go", "ConnectionChange", []string{"credential", "adapter"}},
	"mcp_servers.create":             {"agents/console_items.go", "MCPServerCreate", []string{"auth_headers"}},
	"mcp_servers.update":             {"agents/console_items.go", "MCPServerChange", []string{"auth_headers"}},
	"mcp_servers.test":               {"toolgateway/test_controller.go", "testRequest", []string{"auth_headers"}},
	"oauth_clients.create":           {file: "agents/console_items.go", body: "OAuthClientCreate"},
	"oauth_clients.update":           {file: "agents/console_items.go", body: "OAuthClientChange"},
	"models.providers.update":        {"inferencegw/handlers_providers.go", "providerUpdateRequest", []string{"api_key", "aws_key", "service_account_key"}},
	"models.virtual.create":          {file: "inferencegw/handlers_catalog.go", body: "virtualModelRequest"},
	"models.virtual.update":          {file: "inferencegw/handlers_catalog.go", body: "virtualModelRequest"},
	"catalogs.bundles.create":        {file: "skills/bundles.go", body: "CreateBundleRequest"},
	"catalogs.bundles.update":        {file: "skills/bundles.go", body: "UpdateBundleRequest"},
	"catalogs.sources.update":        {file: "skills/sources_manage.go", body: "UpdateSourceRequest"},
	"catalogs.import.preview":        {file: "skills/sources_views.go", body: "CreateDraftRequest"},
	"catalogs.import.accept":         {"skills/sources_accept.go", "AcceptRequest", []string{"origin"}},
	"triggers.create":                {file: "triggers/models.go", body: "CreateTriggerRequest"},
	"triggers.update":                {file: "triggers/models.go", body: "UpdateTriggerRequest"},
	"triggers.sources.create":        {"triggers/models.go", "CreateSourceRequest", []string{"signing_secret"}},
	"triggers.sources.update":        {"triggers/models.go", "UpdateSourceRequest", []string{"signing_secret"}},
	"triggers.routing.preview":       {file: "triggers/service_preview.go", body: "PreviewRoutingRequest"},
	"policy.simulate":                {file: "policygw/models.go", body: "CheckSimulateRequest"},
}

// A tool that cannot name a field of the API's body hides it, and one that replaces a thing in full loses it.
func TestWriteToolsNameEveryField(t *testing.T) {
	_, tools := connectTools(t, keelgatemcp.Backends{})
	for _, name := range slices.Sorted(maps.Keys(writeTools)) {
		want := writeTools[name]
		i := slices.IndexFunc(tools, func(tool *sdk.Tool) bool { return tool.Name == name })
		if i < 0 {
			t.Errorf("no tool %s", name)
			continue
		}
		properties := schemaOf(t, tools[i]).Properties
		for _, field := range jsonFields(t, want.file, want.body) {
			_, has := properties[field]
			if left := slices.Contains(want.leftOut, field); has == left {
				t.Errorf("%s: %s of %s: the tool has it is %t, and it is left out on purpose is %t", name, field, want.body, has, left)
			}
		}
	}
}

// jsonFields reads the JSON names of a struct from its source, since many are not exported.
func jsonFields(t *testing.T, file, name string) []string {
	t.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), filepath.Join("../../internal", file), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var fields []string
	ast.Inspect(parsed, func(n ast.Node) bool {
		spec, ok := n.(*ast.TypeSpec)
		if !ok || spec.Name.Name != name {
			return true
		}
		if body, ok := spec.Type.(*ast.StructType); ok {
			for _, f := range body.Fields.List {
				if f.Tag == nil {
					if embedded, ok := f.Type.(*ast.Ident); ok && len(f.Names) == 0 {
						fields = append(fields, jsonFields(t, file, embedded.Name)...)
					}
					continue
				}
				tag, _ := strconv.Unquote(f.Tag.Value)
				if field, _, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ","); field != "" && field != "-" {
					fields = append(fields, field)
				}
			}
		}
		return false
	})
	if len(fields) == 0 {
		t.Fatalf("%s has no struct %s", file, name)
	}
	return fields
}
