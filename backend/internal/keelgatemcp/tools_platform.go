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
		"List the settings of the whole install, such as the product name, the theme, the retention of events and of run records, the sizes of "+
			"environments and the software turned off, each with its value, default and version, and when the last backup of "+
			"the install was made (null without one).",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), settings, "", nil)
		})

	forward(srv, "platform.settings.set",
		"Change one setting for every organization of the install. value has the shape platform.settings.list shows, and "+
			"version is the one it shows, so a change made in between is not lost. run_record_days deletes data for good: the "+
			"messages and events of every run that ended longer ago than that many days, 7 to 3650. 0, the default, keeps them.",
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

	forward(srv, "platform.health",
		"Tell how the platform's own services, its database and its cache answer: up, slow, not_ready, or no_answer, which "+
			"does not say that a service is down. event_relay has the events that wait for the event log and those that were "+
			"set aside, and is null when it could not be read. The answer is at most 10 seconds old.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), settings, "/service-health", nil)
		})

	pause := settings + "/run-pause"
	forward(srv, "platform.run_pause.get",
		"Tell whether new runs of the whole install are paused, why and until when, and how many runs are still at work. A run "+
			"that waits for a reply is not at work.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), pause, "", nil)
		})

	forward(srv, "platform.run_pause.set",
		"Pause new runs of the whole install, such as before a deployment. Runs at work go on, and new ones wait in the queue. "+
			"It ends by itself after `minutes`: 120 unless given, 1440 at most. Everybody can read the reason. Pausing again "+
			"replaces the reason and the end. Only a person may.",
		func(ctx context.Context, a runPauseArgs) (json.RawMessage, error) {
			if err := given("reason", a.Reason); err != nil {
				return nil, err
			}
			return jc.Put(ctx, caller(ctx), pause, "", a)
		})

	forward(srv, "platform.run_pause.end",
		"End the pause of new runs. The queue goes on at once. Only a person may.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Delete(ctx, caller(ctx), pause, "", nil)
		})

	forward(srv, "agents.defaults.get",
		"Get the defaults every agent of the tenant starts from, and stage_label_prefix, with which the labels start that name the stage of a ticket.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), defaults, "", nil)
		})

	forward(srv, "agents.defaults.set",
		"Set the defaults of the tenant's agents, and which labels name the stage of a ticket. An agent with its own setting keeps it.",
		func(ctx context.Context, a agentDefaultsArgs) (json.RawMessage, error) {
			return jc.Put(ctx, caller(ctx), defaults, "", a)
		})
}

type runPauseArgs struct {
	Reason  string `json:"reason" jsonschema:"why new runs are paused, one line, which everybody can read"`
	Minutes *int   `json:"minutes,omitempty" jsonschema:"how long from now, 1 to 1440 (default 120)"`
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
	RepositoryContent *bool   `json:"repository_content,omitempty" jsonschema:"whether runs use the skills, commands, agents and rules their repositories hold; left out, it stays as it is"`
	StageLabelPrefix  *string `json:"stage_label_prefix,omitempty" jsonschema:"what the label of an issue or pull request starts with that names its stage for runs.tickets, such as stage:; empty shows no stage, and left out, it stays as it is"`
}
