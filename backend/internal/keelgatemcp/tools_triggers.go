package keelgatemcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerTriggerTools wires the triggers domain: webhook sources, the triggers
// that fire agent runs off them, and the delivery history. Served by the
// keelgate-triggers binary (these endpoints moved out of identity; pointing them at
// b.Identity made every trigger tool 404). Reads require triggers:read, writes
// triggers:write. Creating a trigger, or editing what it runs or when, also needs the run scope for the bound agent.
func registerTriggerTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client, product string) {
	base := b.Triggers + "/api/v1"
	sources := base + "/trigger-sources"
	triggers := base + "/triggers"

	registerTriggerSourceTools(srv, sources, jc)
	registerTriggerProviderTools(srv, base+"/trigger-providers", jc)
	registerTriggerBindingTools(srv, base, triggers, b.Agents+"/api/v1/agent-types", jc, product)
	registerTriggerDeliveryTools(srv, base, jc)
}

// registerTriggerProviderTools wires each provider's schema catalog: the event
// types a trigger can listen for and the fields it can template or filter on.
func registerTriggerProviderTools(srv *sdk.Server, providers string, jc *keelgatejson.Client) {
	addTool(srv, "triggers.providers.event_types",
		"List the event types a provider (e.g. github, alertmanager, slack) sends, from its schema. category is chat for a "+
			"chat platform, whose providers share the chat events mention and direct_message, alert for a monitoring tool, whose "+
			"providers share alert.firing, alert.acknowledged and alert.resolved, and webhook otherwise. senders "+
			"is present when the provider identifies who caused an event, and senders.roles lists the roles a trigger's "+
			"sender_restriction may name, each with its label and description (empty when the provider reports no roles).",
		func(ctx context.Context, a providerArgs) (*sdk.CallToolResult, error) {
			if a.Provider == "" {
				return toolError(errors.New("provider is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), providers, "/{provider}/event-types", nil, a.Provider))
		})

	forward(srv, "triggers.providers.templates",
		"List how to connect the tools that have a template, such as Datadog, Grafana or ServiceNow. Take one before you write "+
			"a source by hand. source is what triggers.sources.create takes, and triggers are those to start from for "+
			"triggers.create, each named after what starts it: ask which ones the person wants. steps are for the person to do "+
			"in the tool: put the address of the new source for [[address]] and its secret for [[secret]] in each copy text, "+
			"and give one with a file name as that file. A step with takes_secret means that the tool makes the secret: the "+
			"person enters it on the source in the console, never in a chat with you. tried is the day the template last ran "+
			"against the real tool, and tried_with its version; without them it was written after docs alone, on the day in "+
			"checked.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), providers, "/templates", nil)
		})

	addTool(srv, "triggers.providers.fields",
		"List the fields of one provider event type, by schema path (e.g. comment.body), with descriptions and "+
			"allowed values. These paths are what prompt_template placeholders and match_condition keys name. A chat "+
			"provider lists the chat fields (text, user.id, conversation.id, thread.id, workspace.id, platform), and its "+
			"triggers can reference only those and the meta fields. An alert provider lists the fields every monitoring tool "+
			"fills (alert.title, alert.severity, alert.key), with those of the tool itself beside them.",
		func(ctx context.Context, a providerFieldsArgs) (*sdk.CallToolResult, error) {
			if a.Provider == "" || a.EventType == "" {
				return toolError(errors.New("provider and event_type are required")), nil
			}
			q := url.Values{}
			q.Set("event_type", a.EventType)
			return jsonResult(jc.Get(ctx, caller(ctx), providers, "/{provider}/fields", q, a.Provider))
		})
}

// registerTriggerSourceTools wires the webhook trigger sources (the endpoints
// that receive external events).
func registerTriggerSourceTools(srv *sdk.Server, sources string, jc *keelgatejson.Client) {
	addTool(srv, "triggers.sources.list",
		"List the trigger sources in the caller's tenant: each source's provider, category (chat, alert or webhook) and "+
			"enabled state (the signing secret is never returned). A source an integration owns has its name in "+
			"`integration`; integrations.get reads it.",
		func(ctx context.Context, _ noArgs) (*sdk.CallToolResult, error) {
			return jsonResult(jc.Get(ctx, caller(ctx), sources, "", nil))
		})

	addTool(srv, "triggers.sources.get",
		"Get a single trigger source by id, including its category (chat, alert or webhook). accepted_count and last_accepted_at "+
			"say whether its sender gets through; rejection_count and last_rejection_reason say why it does not.",
		func(ctx context.Context, a triggerIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), sources, "/{id}", nil, a.ID))
		})

	forward(srv, "triggers.sources.event_types",
		"List the event types one source sends.",
		func(ctx context.Context, a triggerIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), sources, "/{id}/event-types", nil, a.ID)
		})

	addTool(srv, "triggers.sources.create",
		"Create a webhook trigger source. Returns the source and, when the platform generates the signing secret, "+
			"that secret (shown once). provider selects the payload format: alertmanager, alert for any other "+
			"monitoring tool whose payload can be written, or generic. config holds provider-specific settings. GitHub, Slack, Plane, GitLab and Atlassian sources come from integrations"+
			" and cannot be created here.",
		func(ctx context.Context, a createSourceArgs) (*sdk.CallToolResult, error) {
			if a.Name == "" || a.Provider == "" {
				return toolError(errors.New("name and provider are required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), sources, "", a))
		})

	addTool(srv, "triggers.sources.update",
		"Update a webhook trigger source: enable/disable it, rotate its signing secret (rotate_secret=true "+
			"returns a new secret and invalidates the old one), or replace a generic source's attribution. Rotating, enabling, "+
			"disabling or changing attribution needs permission to run every agent the source's triggers start. A GitHub, Slack, Plane, GitLab or Atlassian source changes"+
			" through its integration.",
		func(ctx context.Context, a updateSourceArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			body := map[string]any{}
			if a.Enabled != nil {
				body["enabled"] = *a.Enabled
			}
			if a.RotateSecret {
				body["rotate_secret"] = true
			}
			if a.Attribution != nil {
				body["attribution"] = a.Attribution
			}
			return jsonResult(jc.Patch(ctx, caller(ctx), sources, "/{id}", body, a.ID))
		})

	addTool(srv, "triggers.sources.delete",
		"Delete a webhook trigger source by id. Its triggers stop firing. A source with "+
			"`integration` set is deleted with its integration, not here.",
		func(ctx context.Context, a triggerIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Delete(ctx, caller(ctx), sources, "/{id}", nil, a.ID))
		})
}

// registerTriggerBindingTools wires the triggers themselves (source→agent-run
// bindings).
func registerTriggerBindingTools(srv *sdk.Server, base, triggers, agentTypes string, jc *keelgatejson.Client, product string) {
	addTool(srv, "triggers.list",
		"List the triggers in the caller's tenant — each binds a source event to an agent run. stats counts what each did over window.",
		func(ctx context.Context, a listTriggersArgs) (*sdk.CallToolResult, error) {
			q := newQuery().str("agent_type_id", a.AgentTypeID).str("kind", a.Kind).str("window", a.Window).values()
			return jsonResult(jc.Get(ctx, caller(ctx), triggers, "", q))
		})

	forward(srv, "triggers.fire",
		"Fire a manual trigger now, with a value for each input it declares. The run starts moments later: follow the "+
			"delivery_id with triggers.deliveries.get. Needs the trigger's fire scope.",
		func(ctx context.Context, a fireTriggerArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/trigger-fires/{id}", map[string]any{"variables": a.Variables}, a.ID)
		})

	forward(srv, "triggers.event_types",
		"List the platform event types an event trigger can listen for.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), triggers, "/event-types", nil)
		})

	forward(srv, "triggers.routing.candidates",
		"List the agent types a routed trigger may name, with whether the caller may make each a candidate.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), triggers, "/routing/candidates", nil)
		})

	addTool(srv, "triggers.get",
		"Get a single trigger by id — its source, match condition, target agent, and prompt template.",
		func(ctx context.Context, a triggerIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), triggers, "/{id}", nil, a.ID))
		})

	addEnumTool(srv, "triggers.create",
		"Create a trigger that starts a run of the target agent (by agent_type_id or agent_slug) using prompt_template. "+
			"The caller must be allowed to run that agent. "+
			"kind picks what fires it; omitted, it is webhook. "+
			"webhook: fires when source_id delivers an event of event_type matching match_condition; source_id, name and "+
			"event_type are required. Call triggers.sources.list for source ids and triggers.providers.fields for the field "+
			"paths an event carries. A path names keys joined by dots; a key that holds a dot, a space or another sign than "+
			"a letter, digit, underscore or dash stands in quotes, e.g. data.\"incident.status\". "+
			"On an alert source (category alert) event_type is alert.firing, alert.acknowledged or alert.resolved, and every tool "+
			"fills the same fields: {{ alert.title }}, {{ alert.severity }}, {{ alert.key }}, {{ alert.url }}. "+
			"On a chat source (category chat) event_type is mention or direct_message, and the prompt, filters and coalesce key "+
			"read only the chat fields (e.g. {{ text }}, {{ user.id }}, {{ conversation.id }}, {{ thread.id }}) and the meta fields. "+
			"A webhook trigger can set coalesce so a burst of events about one subject starts one run: key is a template like "+
			"prompt_template, e.g. {{ repository.full_name }}#{{ pull_request.number }}, and window_seconds (1 to 300) is how long the "+
			"first event waits. Events with the same rendered key inside the window start one run from the newest payload; "+
			"coalesce needs overflow wait, which is the webhook default. "+
			"A trigger on alert.firing can set alert_over to follow each alert to its end: tell sends the recovery to the open run "+
			"of the alert, cancel also drops a fire that has not started, and ignore only records it. With any of them a repeat "+
			"of the alert goes to its open run and starts no second one. Set tell unless the user wants something else. "+
			"A trigger of any kind with target_kind routed has no agent_type_id: routing.candidates lists 1 to 20 agent type ids, "+
			"routing.model names a decision model (e.g. liquid/d1) or a chat model, and "+product+" asks it which agent, or on a "+
			"webhook or event trigger which open run, takes each event. routing.multiple lets it start up to 3 agents, which needs "+
			"max_parallel of 3 or more and joins no run. The caller must be able to run every candidate and hold inference:invoke "+
			"and the model's use scope. "+
			"A webhook or event trigger with target_kind message has no agent either: it posts to the Slack channel in message "+
			"and starts no run. prompt_template is then the text, and empty takes a default of the title and the link. The same "+
			"thing is said once an hour. Only a person who may post with that integration can create or change one. "+
			"scheduled: fires on a cron schedule; schedule_config (cron_expression, timezone, catch_up) is required and "+
			"source_id and event_type are not used. Check it with triggers.schedule_preview first. "+
			"manual: fires when someone runs it; source_id and event_type are not used, and manual_config.inputs declares the "+
			"values the caller supplies, which fill {{ var.key }} placeholders in prompt_template (e.g. {{ var.ticket }} for an "+
			"input named ticket). "+
			"event: fires on a platform event of event_type, e.g. agents.run.failed.v1, in this tenant; source_id is not used. "+
			"match_condition and match_contains read dotted paths in the event, e.g. data.entity.state or keelgateagent. A path "+
			"outside the event type's schema, or a match_condition value outside a field's allowed values, is refused. The "+
			"prompt gets the whole event in an untrusted data block. ignore_own_runs, on by default, skips events about runs "+
			"this trigger started or messaged, and no event trigger fires 5 or more steps down a chain of trigger-caused events. "+
			"Call agents.list for agent ids.",
		map[string][]any{"kind": triggerKinds},
		func(ctx context.Context, a createTriggerArgs) (*sdk.CallToolResult, error) {
			if err := validateCreateTrigger(&a); err != nil {
				return toolError(err), nil
			}
			if err := resolveAgentSlug(ctx, jc, agentTypes, &a); err != nil {
				return toolError(err), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), triggers, "", a))
		})

	addTool(srv, "triggers.schedule_preview",
		"Preview the next fire times of a schedule_config (cron_expression, timezone) without creating a trigger. "+
			"Returns an error for an invalid cron expression or timezone.",
		func(ctx context.Context, a schedulePreviewArgs) (*sdk.CallToolResult, error) {
			if a.ScheduleConfig == nil {
				return toolError(errors.New("schedule_config is required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), triggers, "/schedule-preview", a))
		})

	addTool(srv, "triggers.routing.preview",
		"Ask the router of a routed trigger which agents it would start for one stored delivery or for typed text. Give "+
			"delivery_id or text, not both. Nothing is started; the model call is charged to the caller.",
		func(ctx context.Context, a routingPreviewArgs) (*sdk.CallToolResult, error) {
			if a.Routing == nil {
				return toolError(errors.New("routing is required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), triggers, "/routing/preview", a))
		})

	addTool(srv, "triggers.update",
		"Update a trigger by id. Only the fields you supply are changed. schedule_config replaces a scheduled trigger's "+
			"schedule and manual_config replaces a manual trigger's inputs; coalesce replaces a webhook trigger's coalescing "+
			"and an empty object removes it; agent_type_id gives the trigger another agent; routing replaces a routed trigger's "+
			"routing object. target_kind switches a trigger between one agent and routing: routed needs routing and agent needs "+
			"agent_type_id in the same call. Deliveries still waiting go to the new target. The trigger's kind cannot be changed, and a trigger "+
			"cannot switch between a message and an agent. "+
			"Changing the target, prompt, manual inputs, schedule, event filters, sender restriction or enabled needs permission to run the trigger's agent.",
		func(ctx context.Context, a updateTriggerArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Patch(ctx, caller(ctx), triggers, "/{id}", updateTriggerBody(a), a.ID))
		})

	addTool(srv, "triggers.delete",
		"Delete a trigger by id.",
		func(ctx context.Context, a triggerIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Delete(ctx, caller(ctx), triggers, "/{id}", nil, a.ID))
		})
}

// registerTriggerDeliveryTools wires the recorded history of source events and the runs they started.
func registerTriggerDeliveryTools(srv *sdk.Server, base string, jc *keelgatejson.Client) {
	addTool(srv, "triggers.deliveries.list",
		"List recorded trigger deliveries — the history of received source events and the runs they started. "+
			"Newest first, one page at a time: pass the response's next_cursor as cursor for the next page; no next_cursor "+
			"means the last page. Optionally filter by source_id, cap the page with limit, and bound the window with "+
			"received_after (inclusive, RFC 3339). Set omit_payload to leave the full payload out of "+
			"each delivery; payload_excerpt, trigger outcomes and runs are kept. Use it for wide listings, since payloads "+
			"dominate the response size. A coalescing trigger records the key it rendered in coalesce_keys, and a fire a newer "+
			"one replaced has a superseded run whose superseded_by names the delivery that replaced it. "+
			"A delivery with redelivery_of repeats another, and its reason says why; one that still has a payload may be a "+
			"different event under an id its sender used twice. The status of each run says what one trigger made of the "+
			"delivery. dispatched, joined and sent did their work: a new run, a message to an open run, a message to people. "+
			"failed, denied and dropped did not, and error says why. The others started nothing and are no failure: filtered, "+
			"unrouted, superseded, paused, cancelled, over_limit (of the ticket or the factory), repeated, no_work, and alert_over (the "+
			"alert ended and no run had to be told). "+
			"sender_user keeps deliveries from that user id, or from the caller for me. trigger_id, agent_type_id, kind and "+
			"status narrow the list too.",
		func(ctx context.Context, a listDeliveriesArgs) (*sdk.CallToolResult, error) {
			q := url.Values{}
			if a.SourceID != "" {
				q.Set("source_id", a.SourceID)
			}
			for key, value := range map[string]string{"trigger_id": a.TriggerID, "agent_type_id": a.AgentTypeID, "kind": a.Kind, "status": a.Status} {
				if value != "" {
					q.Set(key, value)
				}
			}
			for _, id := range a.TriggerIDs {
				q.Add("trigger_id", id)
			}
			if a.SenderUser != "" {
				q.Set("sender_user", a.SenderUser)
			}
			if a.ReceivedAfter != "" {
				q.Set("received_after", a.ReceivedAfter)
			}
			if a.Cursor != "" {
				q.Set("cursor", a.Cursor)
			}
			if a.OmitPayload {
				q.Set("omit_payload", "true")
			}
			if a.Limit > 0 {
				q.Set("limit", strconv.Itoa(a.Limit))
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/trigger-deliveries", q))
		})

	forward(srv, "triggers.deliveries.get",
		"Get one delivery with its payload, what each trigger made of it and the runs it started.",
		func(ctx context.Context, a triggerIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/trigger-deliveries/{id}", nil, a.ID)
		})

	forward(srv, "triggers.deliveries.redeliver",
		"Send a stored delivery through its triggers again, or through one of them with trigger_id. It starts real runs, and needs the run scope of each agent.",
		func(ctx context.Context, a redeliverArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/trigger-deliveries/{id}/redeliver", map[string]string{"trigger_id": a.TriggerID}, a.ID)
		})

	forward(srv, "triggers.retention.get",
		"Get how many days the tenant keeps the payloads of deliveries.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/trigger-retention", nil)
		})

	forward(srv, "triggers.retention.set",
		"Set how many days the tenant keeps the payloads of deliveries, 1 to 30. A shorter time deletes older payloads.",
		func(ctx context.Context, a retentionArgs) (json.RawMessage, error) {
			return jc.Put(ctx, caller(ctx), base, "/trigger-retention", a)
		})
}

// resolveAgentSlug sets AgentTypeID from AgentSlug when only the slug is given.
// The triggers API binds by id and ignores the slug, so every kind needs the id.
func resolveAgentSlug(ctx context.Context, jc *keelgatejson.Client, agentTypes string, a *createTriggerArgs) error {
	if a.AgentTypeID != "" || a.AgentSlug == "" {
		return nil
	}
	body, err := jc.Get(ctx, caller(ctx), agentTypes, "", nil)
	if err != nil {
		return fmt.Errorf("resolve agent_slug %q: %w", a.AgentSlug, err)
	}
	var list struct {
		AgentTypes []struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		} `json:"agent_types"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return fmt.Errorf("resolve agent_slug %q: decode agent types: %w", a.AgentSlug, err)
	}
	for _, at := range list.AgentTypes {
		if at.Slug == a.AgentSlug {
			a.AgentTypeID = at.ID
			return nil
		}
	}
	return fmt.Errorf("agent_slug %q matches no agent in this tenant", a.AgentSlug)
}

// updateTriggerBody carries only the fields the caller supplied.
func updateTriggerBody(a updateTriggerArgs) map[string]any {
	body := map[string]any{}
	if a.Name != nil {
		body["name"] = *a.Name
	}
	if a.EventType != nil {
		body["event_type"] = *a.EventType
	}
	if a.MatchCondition != nil {
		body["match_condition"] = a.MatchCondition
	}
	if a.MatchContains != nil {
		body["match_contains"] = a.MatchContains
	}
	if a.PromptTemplate != nil {
		body["prompt_template"] = *a.PromptTemplate
	}
	if a.SenderRestriction != nil {
		body["sender_restriction"] = a.SenderRestriction
	}
	if a.Coalesce != nil {
		body["coalesce"] = a.Coalesce
	}
	if a.AlertOver != nil {
		body["alert_over"] = *a.AlertOver
	}
	if a.FactoryID != nil {
		body["factory_id"] = *a.FactoryID
	}
	if a.ScheduleConfig != nil {
		body["schedule_config"] = a.ScheduleConfig
	}
	if a.ManualConfig != nil {
		body["manual_config"] = a.ManualConfig
	}
	a.addTarget(body)
	if a.Enabled != nil {
		body["enabled"] = *a.Enabled
	}
	if a.MaxParallel != nil {
		body["max_parallel"] = *a.MaxParallel
	}
	if a.IgnoreOwnRuns != nil {
		body["ignore_own_runs"] = *a.IgnoreOwnRuns
	}
	a.addTo(body)
	return body
}

// validateCreateTrigger applies the per-kind required fields and defaults an
// omitted kind to webhook, so the request always names its kind to the backend.
func validateCreateTrigger(a *createTriggerArgs) error {
	if a.Name == "" {
		return errors.New("name is required")
	}
	switch a.Kind {
	case "", triggerKindWebhook:
		a.Kind = triggerKindWebhook
		if a.SourceID == "" || a.EventType == "" {
			return errors.New("source_id, name and event_type are required")
		}
	case triggerKindScheduled:
		if a.ScheduleConfig == nil {
			return errors.New("schedule_config is required for a scheduled trigger")
		}
	case triggerKindManual:
	case triggerKindEvent:
		if a.EventType == "" {
			return errors.New("event_type is required for an event trigger")
		}
	default:
		return fmt.Errorf("kind must be one of webhook, scheduled, manual or event, got %q", a.Kind)
	}
	return nil
}

// ── tool argument types ───────────────────────────────────────────────────────

const (
	triggerKindWebhook   = "webhook"
	triggerKindScheduled = "scheduled"
	triggerKindManual    = "manual"
	triggerKindEvent     = "event"
)

var triggerKinds = []any{triggerKindWebhook, triggerKindScheduled, triggerKindManual, triggerKindEvent}

type triggerIDArgs struct {
	ID string `json:"id" jsonschema:"the id"`
}

type redeliverArgs struct {
	ID        string `json:"id" jsonschema:"the delivery id"`
	TriggerID string `json:"trigger_id,omitempty" jsonschema:"replay for this trigger alone, so the others do not run again; empty for every trigger that takes the delivery now"`
}

type createSourceArgs struct {
	Name     string         `json:"name" jsonschema:"the source name"`
	Provider string         `json:"provider" jsonschema:"the webhook provider / payload format: alertmanager, alert (a monitoring tool that sends the alert document) or generic"`
	Config   map[string]any `json:"config,omitempty" jsonschema:"provider-specific configuration. An alert source takes verification and event_id as a generic source does, and status_words, which maps the words of the tool to firing, acknowledged or resolved, e.g. {\"Recovered\": \"resolved\"}. Its body is {alert: {status, key, title, severity, text, resource, url, started_at, count, tool}}. For a tool that writes its own payload, alert_fields says where that holds each of these: a template with {{ path }} placeholders, or up to five of which the first that says something counts; status, key and title are required. A generic source needs verification.method (bearer, basic, hmac_sha256, standard_webhooks or google_id_token). bearer can take verification.header and prefix for a token outside Authorization: Bearer. basic takes verification.username, with the signing secret as the password. hmac_sha256 takes verification.header, prefix, encoding (hex or base64) and an optional timestamp with header and signed_text such as {timestamp}:{body}. google_id_token, on a generic or alert source, trusts a Google service account in place of a secret, as a Pub/Sub push does: the delivery carries Authorization: Bearer with a Google ID token. It takes verification.audience, the audience the sender puts in the token, verification.service_account, its address ending in .gserviceaccount.com, and a required event_id such as {\"path\": \"message.messageId\"}. It has no signing secret: none is returned, and none can be set or rotated. An optional event_type holds one of header or path. Without event_type every delivery has the event type webhook. An optional event_id holds one of header or path and names the id of each event, so a delivery whose id was already handled is a repeat however late it comes and another id is another event; it does not apply to standard_webhooks, which already names each event by its signed webhook-id. An optional attribution block holds the run link and event summary templates: links (at most 10, each a label and an https url), actor (name, kind person, bot or system, optional url), object (label, optional url) and verbs (event type to verb). Each template is fixed text with {{ path }} placeholders into the payload"`
}

type updateSourceArgs struct {
	ID           string         `json:"id" jsonschema:"the source id"`
	Enabled      *bool          `json:"enabled,omitempty" jsonschema:"enable or disable the source"`
	RotateSecret bool           `json:"rotate_secret,omitempty" jsonschema:"rotate the platform-generated signing secret (returns a new one)"`
	Attribution  map[string]any `json:"attribution,omitempty" jsonschema:"a generic source's attribution block, replacing the stored one; an empty object removes it. It takes the keys of config.attribution on create"`
}

type createTriggerArgs struct {
	Kind              string              `json:"kind,omitempty" jsonschema:"what fires the trigger: webhook (default), scheduled, manual or event"`
	SourceID          string              `json:"source_id,omitempty" jsonschema:"the webhook source id this trigger listens on (webhook triggers only)"`
	Name              string              `json:"name" jsonschema:"the trigger name"`
	AgentTypeID       string              `json:"agent_type_id,omitempty" jsonschema:"target agent type id (or use agent_slug)"`
	AgentSlug         string              `json:"agent_slug,omitempty" jsonschema:"target agent slug (or use agent_type_id)"`
	EventType         string              `json:"event_type,omitempty" jsonschema:"the provider event type to fire on (e.g. issue_comment, see triggers.providers.event_types), or the platform event type of an event trigger (e.g. agents.run.failed.v1)"`
	MatchCondition    map[string][]string `json:"match_condition,omitempty" jsonschema:"optional filter: field path (e.g. action) to allowed values; a delivery must match every entry"`
	MatchContains     map[string][]string `json:"match_contains,omitempty" jsonschema:"optional filter: field path to substrings; the field must contain one of them, ignoring case"`
	PromptTemplate    string              `json:"prompt_template,omitempty" jsonschema:"the prompt the run starts with; {{ path }} placeholders name delivery fields (e.g. {{ comment.body }}), whose values follow in an untrusted data block; a manual trigger's inputs fill {{ var.key }} placeholders"`
	SenderRestriction *senderRestriction  `json:"sender_restriction,omitempty" jsonschema:"optional: only these senders can fire it; a sender passes when its id or any of its roles is listed"`
	Coalesce          *coalesceConfig     `json:"coalesce,omitempty" jsonschema:"optional: start one run for a burst of events with the same rendered key (webhook and event triggers only)"`
	AlertOver         string              `json:"alert_over,omitempty" jsonschema:"what a trigger on alert.firing does when the alert is over: tell, cancel or ignore; omitted, it hears only the fires and starts a run for each"`
	FactoryID         string              `json:"factory_id,omitempty" jsonschema:"the factory of a trigger with target_kind message, from factories.list; omit for General. Any other trigger is in the factory of its agents"`
	TargetKind        string              `json:"target_kind,omitempty" jsonschema:"agent (default) starts agent_type_id; routed chooses among routing.candidates for each event; message sends a message and starts nothing (webhook and event triggers only)"`
	Message           *messageConfig      `json:"message,omitempty" jsonschema:"where a trigger with target_kind message sends; prompt_template is then the text, and empty takes a default with the title and the link. Only a person may set it"`
	Routing           *routingConfig      `json:"routing,omitempty" jsonschema:"the candidates and settings of a routed trigger; required when target_kind is routed"`
	ScheduleConfig    *scheduleConfig     `json:"schedule_config,omitempty" jsonschema:"the cron schedule (scheduled triggers only; required for them)"`
	ManualConfig      *manualConfig       `json:"manual_config,omitempty" jsonschema:"the inputs the caller supplies when firing (manual triggers only)"`
	MaxParallel       *int                `json:"max_parallel,omitempty" jsonschema:"most runs of this trigger in flight at once; omitted, the platform default of 4"`
	IgnoreOwnRuns     *bool               `json:"ignore_own_runs,omitempty" jsonschema:"skip events about runs this trigger started or messaged; on by default (event triggers only)"`
	admissionArgs
}

type updateTriggerArgs struct {
	ID                string              `json:"id" jsonschema:"the trigger id"`
	Name              *string             `json:"name,omitempty" jsonschema:"new name"`
	EventType         *string             `json:"event_type,omitempty" jsonschema:"new event type"`
	MatchCondition    map[string][]string `json:"match_condition,omitempty" jsonschema:"new match condition"`
	MatchContains     map[string][]string `json:"match_contains,omitempty" jsonschema:"replaces the contains filter: field path to substrings; an empty map removes it"`
	PromptTemplate    *string             `json:"prompt_template,omitempty" jsonschema:"new prompt template"`
	SenderRestriction *senderRestriction  `json:"sender_restriction,omitempty" jsonschema:"replaces the sender restriction; ids and roles both empty removes it"`
	Coalesce          *coalesceConfig     `json:"coalesce,omitempty" jsonschema:"replaces the coalescing setting; an empty object removes it"`
	AlertOver         *string             `json:"alert_over,omitempty" jsonschema:"replaces what the trigger does when an alert is over: tell, cancel or ignore; an empty string removes it"`
	FactoryID         *string             `json:"factory_id,omitempty" jsonschema:"moves a trigger that sends a message to this factory; general for none"`
	TargetKind        *string             `json:"target_kind,omitempty" jsonschema:"agent starts agent_type_id; routed chooses among routing.candidates; a switch needs the new target in the same call"`
	AgentTypeID       *string             `json:"agent_type_id,omitempty" jsonschema:"the agent a trigger of one agent starts"`
	Routing           *routingConfig      `json:"routing,omitempty" jsonschema:"replaces a routed trigger's routing object, or the target when target_kind is routed"`
	ScheduleConfig    *scheduleConfig     `json:"schedule_config,omitempty" jsonschema:"replaces a scheduled trigger's schedule (cron_expression, timezone, catch_up)"`
	ManualConfig      *manualConfig       `json:"manual_config,omitempty" jsonschema:"replaces a manual trigger's inputs"`
	Message           *messageConfig      `json:"message,omitempty" jsonschema:"replaces where a message trigger sends. Only a person may set it"`
	Enabled           *bool               `json:"enabled,omitempty" jsonschema:"enable or disable the trigger"`
	MaxParallel       *int                `json:"max_parallel,omitempty" jsonschema:"new cap on runs of this trigger in flight at once"`
	IgnoreOwnRuns     *bool               `json:"ignore_own_runs,omitempty" jsonschema:"skip events about runs this trigger started or messaged (event triggers only)"`
	admissionArgs
}

// admissionArgs is how many deliveries a trigger takes on at once, and what happens to the rest.
type admissionArgs struct {
	Overflow         *string `json:"overflow,omitempty" jsonschema:"what happens to a fire over max_parallel: wait queues it, replace keeps only the newest waiting fire, refuse rejects it at once"`
	MaxQueueDepth    *int    `json:"max_queue_depth,omitempty" jsonschema:"fires that may wait at once"`
	TimeoutSeconds   *int    `json:"timeout_seconds,omitempty" jsonschema:"seconds the start of a run may take"`
	DedupeEnabled    *bool   `json:"dedupe_enabled,omitempty" jsonschema:"whether a delivery that arrives again is left out"`
	AutopauseEnabled *bool   `json:"autopause_enabled,omitempty" jsonschema:"whether the trigger pauses after failing again and again"`
	RunAgainOnLoss   *bool   `json:"run_again_on_loss,omitempty" jsonschema:"whether a delivery's run starts once more when the platform cut the first one off (its container or sandbox was lost); off by default, since the agent may have pushed or commented before"`
	IdleTimeoutSecs  *int    `json:"idle_timeout_secs,omitempty" jsonschema:"seconds a run the trigger starts may stay idle; 0 takes the install's"`
}

// addTarget puts the target the caller supplied into an update's body.
func (a updateTriggerArgs) addTarget(body map[string]any) {
	if a.TargetKind != nil {
		body["target_kind"] = *a.TargetKind
	}
	if a.AgentTypeID != nil {
		body["agent_type_id"] = *a.AgentTypeID
	}
	if a.Routing != nil {
		body["routing"] = a.Routing
	}
	if a.Message != nil {
		body["message"] = a.Message
	}
}

// addTo puts the settings the caller supplied into an update's body.
func (a admissionArgs) addTo(body map[string]any) {
	if a.Overflow != nil {
		body["overflow"] = *a.Overflow
	}
	for key, value := range map[string]*int{"max_queue_depth": a.MaxQueueDepth, "timeout_seconds": a.TimeoutSeconds, "idle_timeout_secs": a.IdleTimeoutSecs} {
		if value != nil {
			body[key] = *value
		}
	}
	for key, value := range map[string]*bool{"dedupe_enabled": a.DedupeEnabled, "autopause_enabled": a.AutopauseEnabled, "run_again_on_loss": a.RunAgainOnLoss} {
		if value != nil {
			body[key] = *value
		}
	}
}

type coalesceConfig struct {
	Key           string `json:"key,omitempty" jsonschema:"template over the event in the prompt_template syntax, e.g. {{ repository.full_name }}#{{ pull_request.number }}; a render that is blank after trimming does not coalesce"`
	WindowSeconds int    `json:"window_seconds,omitempty" jsonschema:"seconds the first event waits for others with the same key, 1 to 300; the window is not extended by later events"`
}

// messageConfig leaves the web address out: it is a secret, and the text of a tool call reaches a model.
type messageConfig struct {
	Channel      string `json:"channel" jsonschema:"slack; a web address can only be set in the console, since it is a secret"`
	Integration  string `json:"integration" jsonschema:"the name of the Slack integration to post with"`
	SlackChannel string `json:"slack_channel" jsonschema:"the id of the Slack channel, such as C0123ABCD; the app must be in it"`
}

type routingConfig struct {
	Candidates          []string `json:"candidates" jsonschema:"1 to 20 agent type ids a routed event may start or join"`
	Model               string   `json:"model" jsonschema:"the router model's catalog name: a decision model (e.g. liquid/d1) or a chat model"`
	Router              string   `json:"router,omitempty" jsonschema:"decision or chat; optional, derived from the model and only checked"`
	Multiple            bool     `json:"multiple,omitempty" jsonschema:"let the router start up to 3 agents for one event; off by default, joins no run and needs max_parallel of 3 or more"`
	Confidence          string   `json:"confidence,omitempty" jsonschema:"strict, balanced (default) or loose: how sure the router model must be before routing acts on its answer"`
	FallbackAgentTypeID *string  `json:"fallback_agent_type_id,omitempty" jsonschema:"the candidate that takes an event routing is unsure about; omitted, such an event starts no run. An event that surely asks for no work, such as a thank you, starts no run either way"`
	JoinRuns            *bool    `json:"join_runs,omitempty" jsonschema:"let an event join an open trigger-started run of a candidate; on by default"`
	JoinKey             string   `json:"join_key,omitempty" jsonschema:"template naming the subject, e.g. {{ repository.full_name }}#{{ issue.number }}; an event whose key matches an earlier event of this trigger joins that event's run"`
}

type scheduleConfig struct {
	CronExpression string  `json:"cron_expression" jsonschema:"standard 5-field cron expression (e.g. 0 9 * * 1-5)"`
	Timezone       string  `json:"timezone" jsonschema:"IANA timezone name (e.g. Australia/Sydney)"`
	CatchUp        bool    `json:"catch_up,omitempty" jsonschema:"run the fires missed while the platform was down, the 10 newest and up to 7 days back, or only the last one when overflow is replace; off by default"`
	Command        *string `json:"command,omitempty" jsonschema:"runs in the agent's sandbox before each run; the agent starts only when it prints something, and gets that output; exit code 0 without output is no work. Needs one agent, not a router. Only a person who may change the agent may set it. An update that leaves it out keeps it, and an empty one removes it"`
	CommandTimeout int     `json:"command_timeout_seconds,omitempty" jsonschema:"how long command may take, 1 to 600; 60 when omitted"`
}

type manualConfig struct {
	Inputs []manualInput `json:"inputs,omitempty" jsonschema:"the inputs the caller supplies when firing; each fills {{ var.<name> }} in prompt_template"`
}

type manualInput struct {
	Name        string   `json:"name" jsonschema:"the input name, used as the {{ var.name }} placeholder key"`
	Type        string   `json:"type" jsonschema:"text, number, boolean or choice"`
	Label       string   `json:"label,omitempty" jsonschema:"label shown on the input form"`
	Description string   `json:"description,omitempty" jsonschema:"help text shown on the input form"`
	Required    bool     `json:"required,omitempty" jsonschema:"the caller must supply a value"`
	Default     string   `json:"default,omitempty" jsonschema:"value used when the caller supplies none"`
	Choices     []string `json:"choices,omitempty" jsonschema:"the permitted values when type is choice"`
}

type routingPreviewArgs struct {
	Routing        *routingConfig `json:"routing" jsonschema:"the candidates and settings to try"`
	Kind           string         `json:"kind,omitempty" jsonschema:"the trigger's kind (default webhook)"`
	PromptTemplate string         `json:"prompt_template,omitempty" jsonschema:"the trigger's prompt; the router reads it filled in"`
	DeliveryID     string         `json:"delivery_id,omitempty" jsonschema:"a stored delivery, from triggers.deliveries.list"`
	Text           string         `json:"text,omitempty" jsonschema:"a typed message, at most 8 KiB"`
}

type schedulePreviewArgs struct {
	ScheduleConfig *scheduleConfig `json:"schedule_config" jsonschema:"the schedule to preview"`
}

type senderRestriction struct {
	IDs   []string `json:"ids,omitempty" jsonschema:"the provider's ids for the senders allowed to fire the trigger (a GitHub login, a Slack user id)"`
	Roles []string `json:"roles,omitempty" jsonschema:"sender roles allowed to fire the trigger, the values in senders.roles from triggers.providers.event_types. An event says a role only for the author of its issue, pull request or comment, so also list in ids anyone who acts on another person's item"`
}

type providerArgs struct {
	Provider string `json:"provider" jsonschema:"the provider (e.g. github, alertmanager, alert, slack)"`
}

type providerFieldsArgs struct {
	Provider  string `json:"provider" jsonschema:"the provider (e.g. github, alertmanager, alert, slack)"`
	EventType string `json:"event_type" jsonschema:"the provider event type (e.g. issue_comment)"`
}

type listTriggersArgs struct {
	AgentTypeID string `json:"agent_type_id,omitempty" jsonschema:"only triggers of this agent type"`
	Kind        string `json:"kind,omitempty" jsonschema:"webhook, event, scheduled or manual"`
	Window      string `json:"window,omitempty" jsonschema:"what stats count over: 24h or 7d"`
}

type fireTriggerArgs struct {
	ID        string            `json:"id" jsonschema:"the manual trigger to fire"`
	Variables map[string]string `json:"variables,omitempty" jsonschema:"a value for each input the trigger declares"`
}

type retentionArgs struct {
	PayloadDays int `json:"payload_days" jsonschema:"days, 1 to 30"`
}

type listDeliveriesArgs struct {
	TriggerID     string   `json:"trigger_id,omitempty" jsonschema:"filter deliveries by trigger id"`
	TriggerIDs    []string `json:"trigger_ids,omitempty" jsonschema:"filter deliveries by several triggers, such as those of a factory"`
	AgentTypeID   string   `json:"agent_type_id,omitempty" jsonschema:"filter deliveries by agent type id"`
	Kind          string   `json:"kind,omitempty" jsonschema:"webhook, event, scheduled or manual"`
	Status        string   `json:"status,omitempty" jsonschema:"filter deliveries by status"`
	SourceID      string   `json:"source_id,omitempty" jsonschema:"filter deliveries by source id"`
	SenderUser    string   `json:"sender_user,omitempty" jsonschema:"only deliveries from this user id, or from the caller for me (optional)"`
	Limit         int      `json:"limit,omitempty" jsonschema:"max number of deliveries to return"`
	ReceivedAfter string   `json:"received_after,omitempty" jsonschema:"only deliveries received at or after this RFC 3339 timestamp (optional)"`
	Cursor        string   `json:"cursor,omitempty" jsonschema:"the next_cursor from the previous page (optional); omit for the newest page"`
	OmitPayload   bool     `json:"omit_payload,omitempty" jsonschema:"leave the full payload out of each delivery (optional); payload_excerpt is kept"`
}
