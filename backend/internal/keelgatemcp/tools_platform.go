package keelgatemcp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerPlatformTools wires the settings of the install and the defaults of the tenant's agents. Identity enforces
// platform:settings:read and :write, and that the caller's organization manages the platform.
func registerPlatformTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	settings := b.Identity + "/api/v1/identity/platform-settings"
	defaults := b.Agents + "/api/v1/agent-defaults"

	forward(srv, "platform.settings.list",
		"List the settings of the whole install, such as the product name, the theme, the retention of events, the sizes of "+
			"environments and the software turned off, each with its value, default and version, and when the last backup of "+
			"the install was made (null without one).",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), settings, "", nil)
		})

	forward(srv, "platform.settings.set",
		"Change one setting for every organization of the install. value has the shape platform.settings.list shows, and "+
			"version is the one it shows, so a change made in between is not lost.",
		func(ctx context.Context, a setSettingArgs) (json.RawMessage, error) {
			if err := given("key", a.Key); err != nil {
				return nil, err
			}
			if a.Value == nil {
				return nil, errors.New("value is required")
			}
			return jc.Put(ctx, caller(ctx), settings, "/{key}", map[string]any{"value": a.Value, "version": a.Version}, a.Key)
		})

	forward(srv, "platform.settings.reset",
		"Take one setting back to its default, for every organization of the install.",
		func(ctx context.Context, a settingKeyArgs) (json.RawMessage, error) {
			if err := given("key", a.Key); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), settings, "/{key}", nil, a.Key)
		})

	forward(srv, "agents.defaults.get",
		"Get the defaults every agent of the tenant starts from.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), defaults, "", nil)
		})

	forward(srv, "agents.defaults.set",
		"Set the defaults of the tenant's agents. An agent with its own setting keeps it.",
		func(ctx context.Context, a agentDefaultsArgs) (json.RawMessage, error) {
			return jc.Put(ctx, caller(ctx), defaults, "", a)
		})
}

type settingKeyArgs struct {
	Key string `json:"key" jsonschema:"the setting's key, from platform.settings.list"`
}

type setSettingArgs struct {
	Key     string `json:"key" jsonschema:"the setting's key, from platform.settings.list"`
	Value   any    `json:"value" jsonschema:"the new value"`
	Version int64  `json:"version" jsonschema:"the setting's version, from platform.settings.list"`
}

type agentDefaultsArgs struct {
	RepositoryContent bool `json:"repository_content" jsonschema:"whether runs use the skills, commands, agents and rules their repositories hold"`
}
