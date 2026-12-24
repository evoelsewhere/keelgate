package keelgatemcp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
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
		"Connect to a saved provider with its stored key and say whether it answers.",
		func(ctx context.Context, a providerNameArgs) (json.RawMessage, error) {
			if err := given("provider", a.Provider); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), catalog, "/providers/{name}/test", nil, a.Provider)
		})

	forward(srv, "models.providers.update",
		"Change a provider added in the console, in full: send every field models.providers.status shows, since a field you "+
			"omit is cleared. Its key stays and cannot be sent here. A new address needs the key again, so change it in the console.",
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
		"Enable or disable a provider model (whether it can be used as a virtual-model route target).",
		func(ctx context.Context, a setProviderEnabledArgs) (*sdk.CallToolResult, error) {
			if a.Provider == "" || a.ModelID == "" {
				return toolError(errors.New("provider and model_id are required")), nil
			}
			body := map[string]any{"enabled": a.Enabled}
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

	addTool(srv, "models.pricing.set_override",
		"Set a pricing override for a provider model. Supply at least one cost field (per 1M tokens); "+
			"omitted fields keep the default. Overrides feed cost tracking and budgets.",
		func(ctx context.Context, a setPricingOverrideArgs) (*sdk.CallToolResult, error) {
			if a.Provider == "" || a.ModelID == "" {
				return toolError(errors.New("provider and model_id are required")), nil
			}
			body := map[string]any{}
			if a.InputCostPer1M != nil {
				body["input_cost_per_1m"] = *a.InputCostPer1M
			}
			if a.OutputCostPer1M != nil {
				body["output_cost_per_1m"] = *a.OutputCostPer1M
			}
			if a.CacheReadCostPer1M != nil {
				body["cache_read_cost_per_1m"] = *a.CacheReadCostPer1M
			}
			if a.CacheWriteCostPer1M != nil {
				body["cache_write_cost_per_1m"] = *a.CacheWriteCostPer1M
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
	Enabled  bool   `json:"enabled" jsonschema:"whether to enable the provider model"`
}

type providerModelArgs struct {
	Provider string `json:"provider" jsonschema:"the provider (bedrock, vertexai, azure)"`
	ModelID  string `json:"model_id" jsonschema:"the provider model id"`
}

type setPricingOverrideArgs struct {
	Provider            string   `json:"provider" jsonschema:"the provider (bedrock, vertexai, azure)"`
	ModelID             string   `json:"model_id" jsonschema:"the provider model id"`
	InputCostPer1M      *float64 `json:"input_cost_per_1m,omitempty" jsonschema:"input token cost per 1M tokens (USD)"`
	OutputCostPer1M     *float64 `json:"output_cost_per_1m,omitempty" jsonschema:"output token cost per 1M tokens (USD)"`
	CacheReadCostPer1M  *float64 `json:"cache_read_cost_per_1m,omitempty" jsonschema:"cache-read cost per 1M tokens (USD)"`
	CacheWriteCostPer1M *float64 `json:"cache_write_cost_per_1m,omitempty" jsonschema:"cache-write cost per 1M tokens (USD)"`
}
