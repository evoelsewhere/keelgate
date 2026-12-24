# Trigger Routers and Decision Providers

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** [Trigger Routing PRD](../prd/trigger-routing.md), Amendment 1.  
**Amends:** [Trigger Routing](2026-10-19-trigger-routing.md), [Console Setup](2026-12-23-console-setup.md) and [StartRun Idempotent on Trigger Delivery](2026-11-08-start-run-idempotent-on-delivery.md).

---

## Context

A routed trigger works only for webhook and platform event triggers, and only through a decision model that an `InferenceProvider` file registers. The console's provider API already accepts `systemone` in `apis`, but it cannot list `decisionModels` and the form offers neither.

The present routing has weaknesses that several runs per delivery would make worse:

- The decision is recorded after the run starts. A dispatcher that dies in between asks the model again. keelgate-agents returns the first run for the same delivery, so the record can name an agent that never ran.
- A dispatcher that dies after recording an outcome records it again, and the run counts twice against the trigger's limit.
- The decision call and the run start share one dispatch timeout.

**What can it access?** A routed trigger's grant keeps the same shape: run and type read scopes for each candidate, `inference:invoke` and the use scope of its router model. **Who is this agent?** The router call travels under the trigger's own token, or under the caller's token for a preview. **How does it connect?** keelgate-triggers gains one more east-west call, to `/v1/chat/completions` of the inference gateway, which it already reaches.

---

## Considered Options

### Which router a model is

*   **Option A (rejected):** The client sends the kind and the server stores it. A wrong value would send a chat model to the decision route on every delivery.
*   **Option B (chosen):** keelgate-triggers reads the model's capability from the gateway and stores the kind. A kind the client sends is only checked.

### How a language model answers

*   **Option A (rejected):** A forced tool call. The router has no tools, and a forced call conflicts with reasoning on some providers.
*   **Option B (chosen):** A JSON schema response format, and when the gateway refuses the request, the same question without it. The answer is parsed strictly either way.

### Resuming after a crash

*   **Option A (rejected):** Ask the router again and rely on keelgate-agents to return earlier runs. A second answer can name other agents.
*   **Option B (chosen):** Record the choice before any run starts, then start each chosen agent and record its result. A resumed dispatch reads the choice and does only what is missing.

---

## Decision

### 1. Decision providers in the console

1. `POST /v1/catalog/providers` and `PUT /v1/catalog/providers/{name}` accept `decision_models`, the ids served on `systemone` that the endpoint does not mark. It needs `systemone` in `apis`, as in the resource. The list and the provider events carry it.
2. The connection test of a compatible endpoint takes `apis` as optional. A test that names none answers with what it found: it lists `GET <baseURL>/models`, reads `architecture.output_modalities` from `GET <baseURL>/models?output_modalities=decisions`, and posts an empty JSON object to `chat/completions`, `responses`, `embeddings` and `systemone`. An endpoint answers 400 or 422 to an empty body where it serves the route, and that costs nothing. Any other status does not count. The result has `apis` and `decision_models` beside the model count. It carries nothing else of an upstream answer. The address guard, the scopes and `catalog.apiAuthoring` apply as before.
3. TypeSafe and OpenRouter are entries of the console that fill in the address and the APIs of the `compatible` preset. The gateway gains no preset.
4. Offering a decision model is the existing virtual model step.

### 2. The target of a trigger

`target_kind` stays `agent` or `routed`. A routed trigger's routing object gains two fields:

| Field | Values | Meaning |
| --- | --- | --- |
| `router` | `decision`, `chat` | How the model is asked. Stored as `trigger_routes.router_kind`. Existing rows are `decision`. |
| `multiple` | boolean, default `false` | The router may choose up to 3 agents for one delivery. |

On create, and on an update that changes the model, keelgate-triggers lists the caller's models of each capability through `GET /v1/models?capability=`. A model with `decision` is a decision router, one with `chat` a chat router, and any other is refused. A `router` in the request that differs is refused. A caller who may not list models can still create a decision router, as before this change, and cannot create a chat router. An unchanged model keeps its stored kind, unless the request names another one: the capability is then read again, which is how a trigger follows a model that changed its kind.

A `Trigger` resource has no caller to list models with. It states `spec.routing.router`, `decision` when unset. A wrong value fails every router call, and deliveries take the fallback.

A model removed or changed later is not tracked. The gateway refuses the call, and the delivery takes the fallback. With no fallback the refusal counts toward auto-pause.

### 3. Every trigger kind

Scheduled and manual triggers accept `routed`. They have no subject to join, so `join_runs` is off and `join_key` is refused for them. Webhook and event triggers keep joining.

### 4. The language model router

The call is `POST /v1/chat/completions` with the trigger's token. Policy, budget, usage and attribution are those of any chat call.

*   The system message holds the instructions. The user message holds the questions of `routing-v2` with their opaque option ids, then the rendered prompt as the `message` field of a JSON object. The delivery's values stay inside the `<delivery-data>` block. The message is data: the worst it can do is pick another agent the author listed.
*   The answer is one JSON object: for each question a `choice`, a `confidence` of `high`, `medium` or `low`, and a short `reason`. With `multiple`, the agent answer is a list of at most 3 such objects, which may be empty. No tools and no memory are sent.
*   The first request carries the JSON schema as `response_format`, `reasoning_effort: low` and a token limit. A 400 or 422 repeats it once without the three, for a model that takes none of them.
*   An answer is parsed strictly: one JSON object, optionally in one code fence, with no unknown field and only listed ids. A malformed answer is asked again once, and then the delivery takes the fallback.
*   The router has its own limit of 60 seconds, apart from the trigger's dispatch timeout, which now bounds only the run starts and joins. The two together stay below the 15 minutes after which another worker takes a claimed fire back. The runs start under a token minted after the router answered.
*   The worker dispatches each trigger's fires in order, and triggers beside each other. A slow router delays its own trigger only.
*   `strict` accepts `high`, `balanced` accepts `high` and `medium`, `loose` accepts all three. The reason is cut to 300 bytes, loses control and text direction characters, and is shown as plain text. A malformed answer is never quoted in an error. A caller without `events:read` does not get the reasons of an event delivery.

### 5. Several agents

*   A decision router gets one `noul` question for each candidate in one call. Candidates at or above the preset's probability are chosen, the most probable first, at most 3. A chat router returns a list. No candidate above the threshold takes the fallback.
*   `multiple` and joining exclude each other: `join_runs` is stored off and `join_key` is refused. A delivery that may reach several agents starts new runs only.
*   Such a trigger needs `max_parallel` of 3 or more. The queue claims its fire only when 3 runs fit, so it never passes the limit. `refuse` counts it as 3.
*   Each started run is one outcome row of the delivery. Feedback, run links and `max_parallel` count runs. The trigger's statistics count deliveries, so one delivery that starts three runs is one started delivery.
*   An agent that fails to start is recorded and the others still start. The delivery counts toward auto-pause only when none started, and then once.

### 6. Choose first, then start

`trigger_routing_decisions` is written before the first run starts, with a `candidates` array that holds the answer for each candidate. Each start or join then updates its entry. A dispatch of a delivery that already has a decision does not ask the router again. A decision of the previous version with a run on it was carried out already and is only recorded. It starts the chosen agents that have no run, and records no outcome twice.

keelgate-agents keys a run on tenant, trigger, delivery and agent type, so that one delivery can start several agents and each only once.

A crash between a join's message and its record sends the message again. Messages have no idempotency key, and this change does not add one.

### 7. Try it

`POST /api/v1/triggers/routing/preview` takes a `routing` object, the trigger's kind and prompt template, and either a `delivery_id` or a `text`. It needs `triggers:write`, `can_run` on every candidate, `inference:invoke` and the model's use scope, and it calls the model with the caller's token. A stored delivery also needs `triggers:read`, and `events:read` when it came from an event, because an answer can quote it. It asks only which agents fit, starts nothing and records nothing. The gateway records the usage.

```json
{
  "kind": "webhook",
  "prompt_template": "A comment on {{ repository.full_name }}: {{ comment.body }}",
  "routing": {"candidates": ["at_reviewer", "at_coder"], "model": "openai/gpt-5-mini", "confidence": "balanced"},
  "text": "please review this change"
}
```

```json
{
  "router": "chat",
  "model": "openai/gpt-5-mini",
  "outcome": "new_run",
  "candidates": [
    {"agent_type_id": "at_reviewer", "chosen": true, "level": "high", "reason": "It asks for a review."},
    {"agent_type_id": "at_coder", "chosen": false}
  ]
}
```

---

## Consequences

### Positive

*   A tenant can route with the models it already has, from the console.
*   A crashed dispatch repeats neither the model call nor a started agent.

### Negative

*   A language model router costs more per delivery, and its confidence is its own estimate.
*   A trigger that starts several agents waits until 3 slots are free.
*   A declared trigger states its router kind, which nothing checks until the first delivery.
*   The unique key of runs changes, which needs a migration of keelgate-agents.

---

## Amendment 1 (2026-12-24): Change the target

### Context

The target of a trigger was fixed at creation. A person who wanted a model to choose had to build a second trigger with the same filters, senders and prompt, turn the first one off and lose its history. The console could not even change the candidates of a routed trigger, though the API could.

### Options

*   **Keep the target fixed** and offer a copy of the trigger. The history and the join keys stay behind, and two triggers can fire on one event in between.
*   **Change it in place.** Chosen.

### Decision

`PATCH /api/v1/triggers/{id}` changes the target. `agent_type_id` replaces the agent, `routing` replaces the routing object, and `target_kind` switches between them. A switch names the new target in the same request, so a trigger never has half a target. The kind of a trigger and its source stay fixed.

*   The caller needs `can_run` on every agent the trigger has and every agent it gets, and the router model's scopes when it becomes routed.
*   The trigger's grant is replaced by one of exactly the new target's scopes, and the old one is revoked once the row is stored, as for a change of candidates.
*   The next delivery and the ones still waiting go to the new target. Runs that started are left alone.
*   Decisions already recorded stay in the history. A trigger that is routed again can join a run by a key an earlier decision recorded.
*   A trigger from a file takes its target from the file. The API refuses to change it.

The Configuration tab has a **Target** section with the fields of the wizard's step.

### Consequences

*   A dispatcher that dies after it started some of a router's agents, just before the target becomes one agent, starts that agent too on the retry.

---

## Related Decisions

*   [Trigger Routing](2026-10-19-trigger-routing.md)
*   [Decision Models and the System One API](2026-10-10-systemone-decision-models.md)
*   [Console Setup](2026-12-23-console-setup.md)
*   [StartRun Idempotent on Trigger Delivery](2026-11-08-start-run-idempotent-on-delivery.md)
