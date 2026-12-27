package triggers

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// metaEventSummary is the reserved meta key that carries a fire's event
// summary, JSON-encoded, to the worker that starts or joins the run. Like
// metaSourceLinks it is not a catalog field.
const metaEventSummary = "meta.event_summary"

// Actor kinds and status tones, as keelgate-agents stores them.
const (
	actorPerson = "person"
	actorBot    = "bot"
	actorSystem = "system"
	toneOK      = "ok"
	toneBad     = "bad"
)

// eventSummarizer is implemented by adapters that can describe a delivery.
// doc is the document triggers read: the decoded payload, or the chat document
// for a chat adapter.
type eventSummarizer interface {
	// EventSummary returns the delivery's summary, or nil for an event type it does not describe.
	EventSummary(eventType string, doc any) *agentsclient.RunEventSummary
}

// addEventSummary records the delivery's summary in meta, when the adapter has one.
func addEventSummary(meta map[string]string, adapter SourceAdapter, eventType string, doc any) {
	es, ok := adapter.(eventSummarizer)
	if !ok || doc == nil {
		return
	}
	setEventSummary(meta, es.EventSummary(eventType, doc))
}

// setEventSummary stores e, clamped to the limits, in fields. A nil or incomplete summary stores nothing.
func setEventSummary(fields map[string]string, e *agentsclient.RunEventSummary) {
	if e == nil {
		return
	}
	clampSummary(e)
	// keelgate-agents refuses a summary without these, and a run never fails over its summary.
	if e.Actor.Name == "" || e.Verb == "" || e.Object.Label == "" {
		return
	}
	if b, err := json.Marshal(e); err == nil {
		fields[metaEventSummary] = string(b)
	}
}

// eventFromFields decodes the summary stored in a fire's fields. A missing or
// malformed value yields none: a run never fails over its summary.
func eventFromFields(fields map[string]string) *agentsclient.RunEventSummary {
	raw := fields[metaEventSummary]
	if raw == "" {
		return nil
	}
	var e agentsclient.RunEventSummary
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		return nil
	}
	return &e
}

// clampSummary cuts e to the limits keelgate-agents enforces: a long comment shortens its quote and does not fail the run.
func clampSummary(e *agentsclient.RunEventSummary) {
	for _, s := range []*string{&e.Actor.Name, &e.Verb, &e.Object.Label} {
		*s = clampRunes(*s, agentsclient.MaxEventSummaryStringRunes)
	}
	e.Quote = clampRunes(e.Quote, agentsclient.MaxEventSummaryQuoteRunes)
	// A link that would be cut is dropped: half a URL points somewhere else.
	for _, s := range []*string{&e.Actor.URL, &e.Object.URL} {
		if utf8.RuneCountInString(*s) > agentsclient.MaxEventSummaryStringRunes || (*s != "" && !agentsclient.ValidEventLink(*s)) {
			*s = ""
		}
	}
	// An id that would be cut is dropped: part of an id is another account's.
	if utf8.RuneCountInString(e.Actor.ExternalID) > agentsclient.MaxEventSummaryStringRunes {
		e.Actor.ExternalID = ""
	}
	if p := e.Preview; p != nil {
		p.Title = clampRunes(p.Title, agentsclient.MaxEventSummaryStringRunes)
		p.Facts = p.Facts[:min(len(p.Facts), agentsclient.MaxEventSummaryFacts)]
		for i := range p.Facts {
			p.Facts[i] = clampRunes(p.Facts[i], agentsclient.MaxEventSummaryStringRunes)
		}
		if p.Status != nil {
			p.Status.Label = clampRunes(p.Status.Label, agentsclient.MaxEventSummaryStringRunes)
		}
	}
}

// clampRunes cuts s to at most n runes, ending in an ellipsis when cut.
func clampRunes(s string, n int) string {
	s = cleanText(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// words turns an identifier such as review_requested into "review requested".
func words(s string) string { return strings.ReplaceAll(s, "_", " ") }

// capitalized is s with its first letter upper-cased.
func capitalized(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	if first == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(first)) + s[size:]
}

// ─── Alertmanager ────────────────────────────────────────────────────────────

// EventSummary describes a firing or a resolved notification.
func (a *alertmanagerAdapter) EventSummary(eventType string, doc any) *agentsclient.RunEventSummary {
	var verb string
	var status *agentsclient.RunEventStatus
	switch eventType {
	case "alert.firing":
		verb, status = "fired", &agentsclient.RunEventStatus{Label: "Firing", Tone: toneBad}
	case "alert.resolved":
		verb, status = "resolved", &agentsclient.RunEventStatus{Label: "Resolved", Tone: toneOK}
	default:
		return nil
	}
	name := resolvePath(doc, "commonLabels.alertname")
	if name == "" {
		name = resolvePath(doc, "alerts.0.labels.alertname")
	}
	if name == "" {
		return nil
	}
	title := resolvePath(doc, "commonAnnotations.summary")
	if title == "" {
		title = name
	}
	var facts []string
	if severity := resolvePath(doc, "commonLabels.severity"); severity != "" {
		facts = append(facts, severity)
	}
	if alerts, _ := resolveNode(doc, "alerts").([]any); len(alerts) > 1 {
		facts = append(facts, strconv.Itoa(len(alerts))+" alerts")
	}
	return &agentsclient.RunEventSummary{
		Actor:   agentsclient.RunEventActor{Name: "Alertmanager", Kind: actorSystem},
		Verb:    verb,
		Object:  agentsclient.RunEventObject{Label: name, URL: resolvePath(doc, "alerts.0.generatorURL")},
		Preview: &agentsclient.RunEventPreview{Title: title, Facts: facts, Status: status},
	}
}

// ─── Generic ─────────────────────────────────────────────────────────────────

// EventSummary renders the source's actor and object templates. The verb is the
// one mapped to the event type, else the event type itself.
func (a *genericAdapter) EventSummary(eventType string, doc any) *agentsclient.RunEventSummary {
	at := a.cfg.Attribution
	if at == nil || at.Actor == nil || at.Object == nil {
		return nil
	}
	verb := strings.TrimSpace(at.Verbs[eventType])
	if verb == "" {
		verb = eventType
	}
	return &agentsclient.RunEventSummary{
		Actor:  agentsclient.RunEventActor{Name: renderAttribution(at.Actor.Name, doc), Kind: at.Actor.Kind, URL: renderAttribution(at.Actor.URL, doc)},
		Verb:   verb,
		Object: agentsclient.RunEventObject{Label: renderAttribution(at.Object.Label, doc), URL: renderAttribution(at.Object.URL, doc)},
	}
}

// ─── Manual, scheduled and platform event fires ─────────────────────────────

// manualSummary names the person who fired the trigger and lists the inputs they gave.
func manualSummary(ctx context.Context, t Trigger, values map[string]string) *agentsclient.RunEventSummary {
	claims, ok := token.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return nil
	}
	var facts []string
	for _, k := range slices.Sorted(maps.Keys(values)) {
		if values[k] != "" {
			facts = append(facts, k+" "+values[k])
		}
	}
	kind := actorPerson
	if claims.Keelgate.PrincipalType == token.PrincipalTypeAgent {
		kind = actorBot
	}
	e := &agentsclient.RunEventSummary{
		Actor:  agentsclient.RunEventActor{Name: events.PrincipalNameOf(claims), Kind: kind},
		Verb:   "fired",
		Object: agentsclient.RunEventObject{Label: t.Name},
	}
	// Without inputs a preview would only repeat the trigger name.
	if len(facts) > 0 {
		e.Preview = &agentsclient.RunEventPreview{Title: "Inputs", Facts: facts}
	}
	return e
}

// scheduledSummary names the schedule that fired the trigger.
func scheduledSummary(t Trigger) *agentsclient.RunEventSummary {
	if t.ScheduleConfig == nil {
		return nil
	}
	var facts []string
	if tz := t.ScheduleConfig.Timezone; tz != "" {
		facts = append(facts, tz)
	}
	return &agentsclient.RunEventSummary{
		Actor:   agentsclient.RunEventActor{Name: "Schedule", Kind: actorSystem},
		Verb:    "fired",
		Object:  agentsclient.RunEventObject{Label: t.Name},
		Preview: &agentsclient.RunEventPreview{Title: t.ScheduleConfig.CronExpression, Facts: facts},
	}
}

// platformEventVerbs read "<actor> <verb> <object>" for each platform event
// type, keyed by entity and action. Any other type is "sent an event about".
var platformEventVerbs = map[string]string{
	"run.created":               "created run",
	"run.placed":                "placed run",
	"run.moved":                 "gave the front of the queue to run",
	"run.started":               "started run",
	"run.resumed":               "resumed run",
	"run.completed":             "completed run",
	"run.no_work":               "found no work for run",
	"run.failed":                "failed run",
	"run.budget_exhausted":      "ran out of budget on run",
	"run.terminated":            "terminated run",
	"run.idle":                  "finished a turn of run",
	"run.interrupted":           "interrupted run",
	"run.errored":               "hit an error in run",
	"run.guardrail_warned":      "was warned of a loop in run",
	"run.guardrail_paused":      "was paused for a loop in run",
	"run.message_received":      "sent a message to run",
	"run.summarized":            "summarized run",
	"run.linked":                "linked run",
	"sandbox.created":           "created a sandbox for",
	"sandbox.replaced":          "replaced the sandbox of",
	"sandbox.ready":             "readied the sandbox of",
	"sandbox.failed":            "failed to start the sandbox of",
	"sandbox.deleted":           "deleted the sandbox of",
	"agent.created":             "created agent",
	"agent.updated":             "updated agent",
	"agent.deleted":             "deleted agent",
	"environment.created":       "created environment",
	"factory.created":           "made factory",
	"factory.updated":           "changed factory",
	"factory.deleted":           "deleted factory",
	"environment.updated":       "updated environment",
	"environment.deleted":       "deleted environment",
	"environment.setup_cleared": "cleared the setup results of environment",
	"grader.created":            "created Grader",
	"grader.updated":            "updated Grader",
	"grader.deleted":            "deleted Grader",
	"memory.created":            "added memory",
	"memory.updated":            "changed memory",
	"sandbox_image.created":     "added sandbox image",
	"sandbox_image.updated":     "updated sandbox image",
	"sandbox_image.deleted":     "deleted sandbox image",
	"sandbox_service.created":   "added sandbox service",
	"sandbox_service.updated":   "updated sandbox service",
	"sandbox_service.deleted":   "deleted sandbox service",
	"runs.paused":               "paused new runs for",
	"runs.resumed":              "ended the pause of new runs for",
	"theme_asset.uploaded":      "uploaded theme file",
	"trigger.created":           "created trigger",
	"trigger.updated":           "updated trigger",
	"trigger.deleted":           "deleted trigger",
	"trigger.autopaused":        "paused trigger",
	"source.created":            "created source",
	"source.updated":            "updated source",
	"source.deleted":            "deleted source",
	"delivery.failed":           "failed a delivery for",
	"delivery.denied":           "denied a delivery for",
	"delivery.over_limit":       "held back at a limit a delivery for",
	"feedback.write":            "wrote feedback for",
	"grant.created":             "created grant",
	"grant.updated":             "updated grant",
	"grant.deleted":             "deleted grant",
	"role.created":              "created role",
	"role.updated":              "updated role",
	"role.deleted":              "deleted role",
	"tenant_budget.created":     "set the tenant budget",
	"tenant_budget.updated":     "changed the tenant budget",
	"tenant_budget.deleted":     "removed the tenant budget",
	"ticket_limit.created":      "set the ticket limit",
	"ticket_limit.updated":      "changed the ticket limit",
	"ticket_limit.deleted":      "removed the ticket limit",
	"bundle.created":            "created skill bundle",
	"bundle.updated":            "updated skill bundle",
	"bundle.deleted":            "deleted skill bundle",
	"source.update_available":   "found a newer version of source",
	"provider.created":          "added model provider",
	"provider.updated":          "updated model provider",
	"provider.deleted":          "deleted model provider",
	"integration.created":       "connected integration",
	"integration.updated":       "updated integration",
	"integration.deleted":       "disconnected integration",
	"connection.created":        "added connection",
	"connection.updated":        "updated connection",
	"connection.deleted":        "deleted connection",
	"mcp_server.created":        "added MCP server",
	"mcp_server.updated":        "updated MCP server",
	"mcp_server.deleted":        "deleted MCP server",
	"oauth_client.created":      "added OAuth client",
	"oauth_client.updated":      "updated OAuth client",
	"oauth_client.deleted":      "deleted OAuth client",
	"budget.exceeded":           "exceeded budget",
	"budget.threshold_crossed":  "crossed a threshold of budget",
	"resource.failed":           "failed to apply resource",
	"setting.updated":           "changed the platform setting",
	"setting.reset":             "restored the default of the platform setting",
	"delegation.issued":         "delegated to",
	"integration_link.created":  "linked an account in",
	"integration_link.removed":  "unlinked an account from",
	"pat.created":               "created token",
	"pat.updated":               "updated token",
	"pat.revoked":               "revoked token",
	"session.created":           "signed in with session",
	"tenant.switched":           "switched to tenant",
	"defaults.updated":          "updated the defaults of agents",
	"plugin.updated":            "changed the settings of plugin",
}

// linkProviders names the provider in a link event's verb: "linked a GitHub account in".
var linkProviders = map[string]string{"github": "GitHub", "slack": "Slack"}

// runStateTones gives a tone to the run states that are good or bad news. Every other state is neutral.
var runStateTones = map[string]string{"completed": toneOK, "failed": toneBad}

// platformEventSummary names the principal behind a platform event and the
// entity it changed: a run with its agent and state, or any other entity by its name.
func platformEventSummary(head eventHead, doc any) *agentsclient.RunEventSummary {
	parts := strings.Split(strings.TrimSuffix(head.Type, ".v1"), ".")
	if len(parts) < 3 {
		return nil
	}
	entity, action := parts[len(parts)-2], parts[len(parts)-1]
	kind := actorSystem
	switch head.PrincipalType {
	case events.PrincipalUser:
		kind = actorPerson
	case events.PrincipalAgent:
		kind = actorBot
	}
	name := head.PrincipalName
	if name == "" {
		name = "Platform"
	}
	verb, ok := platformEventVerbs[entity+"."+action]
	if !ok {
		verb = "sent an event about"
	}
	e := &agentsclient.RunEventSummary{
		Actor:  agentsclient.RunEventActor{Name: name, Kind: kind},
		Verb:   verb,
		Object: agentsclient.RunEventObject{Label: resolvePath(doc, "subject")},
	}
	id := resolvePath(doc, "data.entity.id")
	switch entity {
	case "run":
		short := id[:min(len(id), 8)]
		e.Object.Label = short
		e.Preview = &agentsclient.RunEventPreview{Title: resolvePath(doc, "data.entity.agent") + ", run " + short}
		if state := resolvePath(doc, "data.entity.state"); state != "" {
			e.Preview.Status = &agentsclient.RunEventStatus{Label: capitalized(words(state)), Tone: runStateTones[state]}
		}
	case "integration_link":
		// The subject ends in the outside account's id, so the integration names the link.
		e.Object.Label = resolvePath(doc, "data.entity.integration")
		if p := linkProviders[resolvePath(doc, "data.entity.provider")]; p != "" {
			e.Verb = strings.Replace(verb, "an account", "a "+p+" account", 1)
		}
	case "runs":
		// The subject is the pause itself, which its reason says better.
		e.Object.Label = resolvePath(doc, "data.entity.reason")
	case "setting":
		e.Object.Label = words(resolvePath(doc, "data.entity.key"))
	default:
		if n := resolvePath(doc, "data.entity.name"); n != "" {
			e.Object.Label = n
		}
	}
	if e.Object.Label == "" {
		e.Object.Label = id
	}
	if e.Object.Label == "" {
		return nil
	}
	return e
}
