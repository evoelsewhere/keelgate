package keelgatemcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerModelTools wires the models domain: the inference catalog exposed by
// the inference gateway — the runtime model list plus full management of virtual
// models, provider models, and pricing overrides. Reads require platform:catalog:read,
// writes platform:catalog:write; the inference gateway enforces the real scope.
func registerModelTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client, product string) {
	base := b.Inference + "/v1"
	catalog := base + "/catalog"

	addTool(srv, "models.list",
		"List the inference models the caller can use through "+product+", with provider and capability metadata.",
		func(ctx context.Context, a listArgs) (*sdk.CallToolResult, error) {
			return listResult(a, "data")(jc.Get(ctx, caller(ctx), base, "/models", nil))
		})

	// ── virtual models (tenant-facing model aliases with routing) ────────────────

	addTool(srv, "models.virtual.list",
		"List the virtual models (tenant-facing model aliases with routing + pricing) in the catalog.",
		func(ctx context.Context, a listArgs) (*sdk.CallToolResult, error) {
			return listResult(a, "data")(jc.Get(ctx, caller(ctx), catalog, "/virtual-models", nil))
		})

	addTool(srv, "models.virtual.get",
		"Get a single virtual model by id, including its routes and effective pricing.",
		func(ctx context.Context, a virtualModelIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), catalog, "/virtual-models/{id}", nil, a.ID))
		})

	addTool(srv, "models.virtual.create",
		"Create a virtual model. A virtual model routes a tenant-facing alias to one or more provider models "+
			"(routes), with a routing strategy. Call models.providers.list for valid provider/model_id pairs.",
		func(ctx context.Context, a virtualModelArgs) (*sdk.CallToolResult, error) {
			if a.Name == "" {
				return toolError(errors.New("name is required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), catalog, "/virtual-models", a))
		})

	addTool(srv, "models.virtual.update",
		"Update a virtual model in place (replaces its fields and routes). Fetch it first with models.virtual.get.",
		func(ctx context.Context, a updateVirtualModelArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			body := virtualModelArgs{
				Family: a.Family, Name: a.Name, DisplayName: a.DisplayName, Description: a.Description,
				Strategy: a.Strategy, Enabled: a.Enabled, Routes: a.Routes,
			}
			return jsonResult(jc.Put(ctx, caller(ctx), catalog, "/virtual-models/{id}", body, a.ID))
		})

	addTool(srv, "models.virtual.delete",
		"Delete a virtual model by id.",
		func(ctx context.Context, a virtualModelIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Delete(ctx, caller(ctx), catalog, "/virtual-models/{id}", nil, a.ID))
		})

	registerProviderModelTools(srv, catalog, jc)
	registerPricingTools(srv, catalog, jc)
}

// registerProviderModelTools wires the provider-model catalog (the upstream
// models that virtual models route to) and the providers that serve them.
func registerProviderModelTools(srv *sdk.Server, catalog string, jc *keelgatejson.Client) {
	addTool(srv, "models.providers.status",
		"List the registered inference providers: name, type, region or endpoint, credential mode, "+
			"InferenceProvider resource, status, model count and last error. "+
			"A provider is added in the console or with an InferenceProvider resource, since it needs a key; there is no "+
			"create tool.",
		func(ctx context.Context, _ noArgs) (*sdk.CallToolResult, error) {
			return jsonResult(jc.Get(ctx, caller(ctx), catalog, "/providers", nil))
		})

	addTool(srv, "models.providers.list",
		"List the provider models (the upstream models each registered provider serves, which virtual models route to), "+
			"with capabilities and pricing.",
		func(ctx context.Context, a listArgs) (*sdk.CallToolResult, error) {
			return listResult(a, "data")(jc.Get(ctx, caller(ctx), catalog, "/provider-models", nil))
		})

	forward(srv, "models.providers.test",
		"Connect to a saved provider with its stored credential and say whether it answers.",
		func(ctx context.Context, a providerNameArgs) (json.RawMessage, error) {
			if err := given("provider", a.Provider); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), catalog, "/providers/{name}/test", nil, a.Provider)
		})

	forward(srv, "models.providers.update",
		"Change a provider added in the console. enabled and version are required. display_name and models are cleared "+
			"when you omit them, so send both as models.providers.status shows them. An absent base_url, apis, bedrock, "+
			"vertexai, azure, headers or decision_models keeps its value; a block you send replaces the stored one in full, "+
			"and an empty headers list clears the headers. The credential stays and cannot be sent here. A new base_url or "+
			"Azure endpoint needs the credential again, so change it in the console.",
		func(ctx context.Context, a updateProviderArgs) (json.RawMessage, error) {
			if err := given("provider", a.Provider); err != nil {
				return nil, err
			}
			return jc.Put(ctx, caller(ctx), catalog, "/providers/{name}", a.providerSettings, a.Provider)
		})

	forward(srv, "models.providers.delete",
		"Delete a provider added in the console, with its key. Refused while a virtual model routes to it.",
		func(ctx context.Context, a providerNameArgs) (json.RawMessage, error) {
			if err := given("provider", a.Provider); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), catalog, "/providers/{name}", nil, a.Provider)
		})

	addTool(srv, "models.providers.refresh",
		"Refresh the provider-model catalog from the upstream providers (re-syncs the available models).",
		func(ctx context.Context, _ noArgs) (*sdk.CallToolResult, error) {
			return jsonResult(jc.Post(ctx, caller(ctx), catalog, "/provider-models/refresh", nil))
		})

	addTool(srv, "models.providers.set_enabled",
		"Change a provider model: enabled says whether virtual models can route to it. context_window and "+
			"max_output_tokens set its limits in tokens, 0 goes back to the known limit. What you omit stays.",
		func(ctx context.Context, a setProviderEnabledArgs) (*sdk.CallToolResult, error) {
			if a.Provider == "" || a.ModelID == "" {
				return toolError(errors.New("provider and model_id are required")), nil
			}
			body := map[string]any{}
			if a.Enabled != nil {
				body["enabled"] = *a.Enabled
			}
			for field, limit := range map[string]*int64{"context_window": a.ContextWindow, "max_output_tokens": a.MaxOutputTokens} {
				switch {
				case limit == nil:
				case *limit == 0:
					body[field] = nil
				default:
					body[field] = *limit
				}
			}
			if len(body) == 0 {
				return toolError(errors.New("give enabled, context_window or max_output_tokens")), nil
			}
			return jsonResult(jc.Put(ctx, caller(ctx), catalog, "/provider-models/{provider}/{modelID}", body, a.Provider, a.ModelID))
		})
}

// registerPricingTools wires the per-provider-model pricing overrides.
func registerPricingTools(srv *sdk.Server, catalog string, jc *keelgatejson.Client) {
	addTool(srv, "models.pricing.list",
		"List per-provider-model pricing (default rates plus any tenant overrides).",
		func(ctx context.Context, a listArgs) (*sdk.CallToolResult, error) {
			return listResult(a, "data")(jc.Get(ctx, caller(ctx), catalog, "/pricing", nil))
		})

	register(srv, &sdk.Tool{
		Name: "models.pricing.set_override",
		Description: "Change the pricing override of a provider model. Supply at least one cost field (per 1M tokens): a number " +
			"sets the price, null removes that one so the default applies again, and an omitted field keeps its price. " +
			"Overrides feed cost tracking and budgets.",
		InputSchema: pricingOverrideSchema(),
	},
		func(ctx context.Context, a setPricingOverrideArgs) (*sdk.CallToolResult, error) {
			if a.Provider == "" || a.ModelID == "" {
				return toolError(errors.New("provider and model_id are required")), nil
			}
			body := map[string]any{}
			for field, price := range map[string]optionalPrice{
				"input_cost_per_1m":       a.InputCostPer1M,
				"output_cost_per_1m":      a.OutputCostPer1M,
				"cache_read_cost_per_1m":  a.CacheReadCostPer1M,
				"cache_write_cost_per_1m": a.CacheWriteCostPer1M,
			} {
				if price.given {
					body[field] = price.value
				}
			}
			if len(body) == 0 {
				return toolError(errors.New("at least one cost field is required")), nil
			}
			return jsonResult(jc.Put(ctx, caller(ctx), catalog, "/pricing/{provider}/{modelID}/override", body, a.Provider, a.ModelID))
		})

	addTool(srv, "models.pricing.clear_override",
		"Remove the pricing override for a provider model, reverting it to the default rates.",
		func(ctx context.Context, a providerModelArgs) (*sdk.CallToolResult, error) {
			if a.Provider == "" || a.ModelID == "" {
				return toolError(errors.New("provider and model_id are required")), nil
			}
			return jsonResult(jc.Delete(ctx, caller(ctx), catalog, "/pricing/{provider}/{modelID}/override", nil, a.Provider, a.ModelID))
		})
}

// ── tool argument types ───────────────────────────────────────────────────────

type virtualModelIDArgs struct {
	ID string `json:"id" jsonschema:"the virtual model id"`
}

// routeArg is one routing target of a virtual model (a provider model to route to).
type providerNameArgs struct {
	Provider string `json:"provider" jsonschema:"the provider's resource, from models.providers.status (e.g. openrouter)"`
}

type updateProviderArgs struct {
	providerNameArgs
	providerSettings
}

type providerSettings struct {
	Version        int64    `json:"version" jsonschema:"the provider's version"`
	DisplayName    string   `json:"display_name,omitempty" jsonschema:"the provider's name for people"`
	Enabled        *bool    `json:"enabled,omitempty" jsonschema:"whether models are served from it"`
	Models         []string `json:"models,omitempty" jsonschema:"model ids to offer when the provider does not list its own"`
	BaseURL        string   `json:"base_url,omitempty" jsonschema:"the address of a compatible provider"`
	APIs           []string `json:"apis,omitempty" jsonschema:"the APIs a compatible provider serves"`
	DecisionModels []string `json:"decision_models,omitempty" jsonschema:"the model ids that are decision models"`

	Bedrock  *bedrockArg  `json:"bedrock,omitempty" jsonschema:"the settings of a bedrock provider, sent in full"`
	VertexAI *vertexAIArg `json:"vertexai,omitempty" jsonschema:"the settings of a vertexai provider, sent in full"`
	Azure    *azureArg    `json:"azure,omitempty" jsonschema:"the settings of an azure provider, sent in full"`
	// A pointer, so that an empty list is sent and clears the headers.
	Headers *[]headerArg `json:"headers,omitempty" jsonschema:"extra request headers of an anthropic, openai or compatible provider; everyone who reads the catalog sees the values, so none may be a secret"`
}

type bedrockArg struct {
	Region        string `json:"region" jsonschema:"the AWS region, such as us-east-1"`
	AssumeRoleARN string `json:"assume_role_arn,omitempty" jsonschema:"an IAM role to assume"`
	ExternalID    string `json:"external_id,omitempty" jsonschema:"the external id of the role"`
}

type vertexAIArg struct {
	ProjectID         string `json:"project_id,omitempty" jsonschema:"the Google Cloud project; omit for the one of the service account key"`
	Location          string `json:"location" jsonschema:"the location, such as us-central1"`
	AnthropicLocation string `json:"anthropic_location,omitempty" jsonschema:"the location of Claude models when it differs"`
}

type azureArg struct {
	Endpoint          string `json:"endpoint" jsonschema:"the https address of the Azure resource"`
	APIVersion        string `json:"api_version,omitempty" jsonschema:"the Azure API version"`
	AnthropicEndpoint string `json:"anthropic_endpoint,omitempty" jsonschema:"the address of Claude models when it differs"`
}

type headerArg struct {
	Name  string `json:"name" jsonschema:"the header name"`
	Value string `json:"value" jsonschema:"the header value"`
}

type routeArg struct {
	Provider string `json:"provider" jsonschema:"the provider (e.g. bedrock, vertexai, azure)"`
	ModelID  string `json:"model_id" jsonschema:"the provider model id to route to"`
	Priority int    `json:"priority,omitempty" jsonschema:"routing priority (lower = preferred)"`
	Weight   int    `json:"weight,omitempty" jsonschema:"weight for weighted strategies"`
	Enabled  bool   `json:"enabled,omitempty" jsonschema:"whether the route is enabled; off unless true"`
}

type virtualModelArgs struct {
	Family      string     `json:"family,omitempty" jsonschema:"model family grouping (e.g. claude)"`
	Name        string     `json:"name" jsonschema:"the virtual model name (the tenant-facing alias)"`
	DisplayName string     `json:"display_name,omitempty" jsonschema:"human-friendly display name"`
	Description string     `json:"description,omitempty" jsonschema:"what this model is for"`
	Strategy    string     `json:"strategy,omitempty" jsonschema:"routing strategy across routes (e.g. priority, weighted)"`
	Enabled     bool       `json:"enabled,omitempty" jsonschema:"whether the virtual model is enabled; off unless true"`
	Routes      []routeArg `json:"routes,omitempty" jsonschema:"the provider models this alias routes to"`
}

type updateVirtualModelArgs struct {
	ID          string     `json:"id" jsonschema:"the virtual model id to update"`
	Family      string     `json:"family,omitempty" jsonschema:"model family grouping (e.g. claude)"`
	Name        string     `json:"name" jsonschema:"the virtual model name (the tenant-facing alias)"`
	DisplayName string     `json:"display_name,omitempty" jsonschema:"human-friendly display name"`
	Description string     `json:"description,omitempty" jsonschema:"what this model is for"`
	Strategy    string     `json:"strategy,omitempty" jsonschema:"routing strategy across routes"`
	Enabled     bool       `json:"enabled,omitempty" jsonschema:"whether the virtual model is enabled; off unless true"`
	Routes      []routeArg `json:"routes,omitempty" jsonschema:"the provider models this alias routes to"`
}

type setProviderEnabledArgs struct {
	Provider string `json:"provider" jsonschema:"the provider (bedrock, vertexai, azure)"`
	ModelID  string `json:"model_id" jsonschema:"the provider model id"`
	Enabled  *bool  `json:"enabled,omitempty" jsonschema:"whether to enable the provider model"`

	ContextWindow   *int64 `json:"context_window,omitempty" jsonschema:"tokens a request and its answer may have together"`
	MaxOutputTokens *int64 `json:"max_output_tokens,omitempty" jsonschema:"tokens an answer may have"`
}

type providerModelArgs struct {
	Provider string `json:"provider" jsonschema:"the provider (bedrock, vertexai, azure)"`
	ModelID  string `json:"model_id" jsonschema:"the provider model id"`
}

// optionalPrice is a price argument that tells a price left out from null.
type optionalPrice struct {
	given bool
	value *float64
}

// UnmarshalJSON is called for null too, which is a given price without a value.
func (p *optionalPrice) UnmarshalJSON(b []byte) error {
	p.given = true
	return json.Unmarshal(b, &p.value)
}

func pricingOverrideSchema() *jsonschema.Schema {
	schema, err := jsonschema.For[setPricingOverrideArgs](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[optionalPrice](): {Types: []string{"null", "number"}},
	}})
	if err != nil {
		panic(fmt.Sprintf("keelgatemcp: build schema of models.pricing.set_override: %v", err))
	}
	return schema
}

type setPricingOverrideArgs struct {
	Provider            string        `json:"provider" jsonschema:"the provider (bedrock, vertexai, azure)"`
	ModelID             string        `json:"model_id" jsonschema:"the provider model id"`
	InputCostPer1M      optionalPrice `json:"input_cost_per_1m,omitzero" jsonschema:"input token cost per 1M tokens (USD)"`
	OutputCostPer1M     optionalPrice `json:"output_cost_per_1m,omitzero" jsonschema:"output token cost per 1M tokens (USD)"`
	CacheReadCostPer1M  optionalPrice `json:"cache_read_cost_per_1m,omitzero" jsonschema:"cache-read cost per 1M tokens (USD)"`
	CacheWriteCostPer1M optionalPrice `json:"cache_write_cost_per_1m,omitzero" jsonschema:"cache-write cost per 1M tokens (USD)"`
}
