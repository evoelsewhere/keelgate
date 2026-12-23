# Reasoning Effort

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** A person cannot choose how much a Claude model thinks, in the coding tools or for an agent

---

## Context

Model APIs take a reasoning effort, and each names it differently:

| API | Field | Values |
| --- | --- | --- |
| Anthropic Messages | `output_config.effort`, with `thinking: {type: adaptive}` | `low`, `medium`, `high`, `xhigh`, `max` |
| OpenAI Chat Completions | `reasoning_effort` | `none`, `minimal`, `low`, `medium`, `high`, `xhigh` |
| OpenAI Responses | `reasoning.effort` | as Chat Completions |

keelgate gets in the way in three places:

1.  **The gateway drops it.** The translations between the APIs carry neither field. Codex and OpenCode with a Claude model on Bedrock or Vertex, and Codex with a Chat Completions provider, always run at the model's default.
2.  **The coding tools do not offer it.** They decide from the model's name what it can do, and a gateway's name such as `anthropic/claude-opus-4-7` is not always one they know. The configuration the Setup page gives says nothing about it.
3.  **An agent has no setting for it.** Neither the console nor a declared `Agent` has one.

This decision touches *How does it connect?* only. Effort changes what a call costs, which budgets already hold.

---

## Decision

### 1. One vocabulary

`low`, `medium`, `high`, `xhigh`, `max`. The gateway knows for each model which of them it takes, and `GET /v1/models` lists them in `reasoning_efforts`, lowest first. A model without the field takes none.

The levels come from the model catalog that prices are read from, which says for each model whether it reasons and which levels beyond `high` it takes. For Claude models a rule on family and version in code comes first, because a new model is used before the catalog has it. A virtual model takes the levels that all its enabled routes take.

### 2. The gateway translates

*   A request that stays in its own API passes through unchanged.
*   A translated request carries the effort into the field of the other API. `minimal` becomes `low` for Anthropic, `max` becomes the highest level for OpenAI, and `none` sends no effort.
*   A level above what the model takes becomes its highest one. A model that takes no effort gets no field, where the provider would answer 400.
*   To Anthropic, an effort also sets `thinking: {type: adaptive}` on the models that take it and do not think by default. Models that only take a token budget get no thinking field.
*   Clamping happens only in translated requests. A client that speaks the provider's own API gets the provider's own error.

### 3. An agent has an effort

*   `reasoning_effort` on the agent, optional. Empty means the model's default. A declared `Agent` has `spec.model.reasoningEffort`.
*   The API refuses a value outside the vocabulary. It does not ask the gateway whether the chosen model takes the level, as it does not for the model itself: the console offers only the levels of the model, and the gateway lowers one that is too high when it translates.
*   It becomes part of the run's recorded configuration, so an old run shows what it ran with.
*   Each harness gets it in its own way: `CLAUDE_CODE_EFFORT_LEVEL` for Claude Code, `model_reasoning_effort` for Codex, and the model's `reasoningEffort` option for OpenCode.
*   The console shows a choice under the model, with the levels of that model and "Model default". It is not shown for a model without levels. Changing the model to one that does not take the chosen level resets it to the default, and says so.

### 4. The coding tools

The Setup command and the manual snippets write what lets the tool offer the levels of the chosen model:

*   **Claude Code:** `CLAUDE_CODE_ALWAYS_ENABLE_EFFORT=1`, so `/effort` works whatever the model is called.
*   **Codex:** the settings that make Codex send reasoning for a model it does not know, and a starting effort.
*   **OpenCode:** one variant for each level.

---

## Alternatives

*   **Send the model's bare name to the tools**, such as `claude-opus-4-7`. A name without its provider is ambiguous when two providers serve the model, and it does nothing for models that are not Claude.
*   **A token budget as the setting.** Newer Claude models refuse it, and OpenAI has none.
*   **Only levels all providers share.** `low`, `medium` and `high` would hide the levels people buy the larger models for.

---

## Validation

*   A table test of the levels for each Claude family and version, and for catalog entries with and without reasoning.
*   For each translation, a request with every level against a model that takes it, one that takes fewer and one that takes none.
*   For each harness, the environment or file it starts with, and a run against a recording server that shows the effort in the request it sends.

---

## Consequences

### Positive

*   Effort works the same for every provider, in every tool and for agents.

### Negative

*   The rule for Claude models needs a look when a family changes what it takes. An unknown newer version is treated as the newest known one.

---

## Related Decisions

*   [Console Setup](2026-12-23-console-setup.md): the Setup page and the providers.
*   [Virtual Model Catalog](2026-04-17-virtual-model-catalog-and-platform-routing.md): models and their routes.
