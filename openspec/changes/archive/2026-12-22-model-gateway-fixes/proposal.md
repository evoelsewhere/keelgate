# Proposal

## Why

The model gateway routes every model call, records what it cost and holds it to a budget. A review found thirteen defects in these paths. Each was proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A stream that the client leaves is free. | The provider reported 1000 prompt tokens, then the client left. The usage record has 0 tokens and cost 0, and no budget counter moved. A stream that fails midway has the same result. |
| 2 | A finished call is not recorded when the client leaves at the end. | The provider answered with 2000 tokens. No usage record was written, because the write used the request's canceled context. |
| 3 | A lost budget counter restarts near zero. | The usage log says 501 dollars, the budget check sees 1. The first increment creates the missing key, so it is never filled from the log. |
| 4 | Spend during a Redis outage never reaches the counter. | The log says 601 dollars, the check sees 501 for the rest of the period. |
| 5 | A stream never falls back to the next route. | The first route answered 503 and a healthy second route was not called. The connectors report the failure on the stream, after routing is over. |
| 6 | The `lowest_cost` strategy ignores prices. | A model priced at 10 dollars was called before one priced at 1. The routes carry no price, so all of them compare equal and the priority decides. |
| 7 | Retries go on after the client has left. | The client left during the first call. The gateway made three more over 2 seconds. |
| 8 | One failed database read removes every provider. | The router got an empty provider list and kept it until the database answered. A gateway that starts during an outage may never load its providers. |
| 9 | The gateway may route by an older catalog. | Two admins wrote at once and the older snapshot was stored last. A client that hangs up after the commit also leaves the old catalog in place. |
| 10 | A disabled model answers 503. | The body says `routing_failed`, so clients retry a call that cannot work. |
| 11 | A chat request for an Anthropic model loses fields. | `developer` messages, `max_completion_tokens`, `stop`, `top_p` and `tool_choice: none` never reach the provider. A `developer` message often holds the rules the model must follow. |
| 12 | Chat streams differ from what the client asked for. | A client that did not ask for usage gets a last chunk with no choices, which breaks code that reads `choices[0]`. A `refusal` is dropped, so the user sees an empty answer. |
| 13 | A long provider error is cut inside a character. | The stored message ends in half a character. |

Defects 1 to 4 let an agent spend past its budget. An agent that hangs up before the last chunk pays nothing at all.

The change touches **what can it access**: a budget is a limit on what an agent may do, and it must hold.

## What Changes

- Every call that reached a provider is recorded and charged, whoever hung up.
- Budget counters are filled from the usage log, at least every ten minutes.
- A stream falls back to the next route until its first event arrives.
- `lowest_cost` compares the current prices. A route without a known price comes last.
- The gateway stops retrying when the client has left.
- The gateway keeps its providers and its catalog through a failed read, and always ends on the newest catalog.
- A disabled model answers 400 with `invalid_request`.
- The chat conversion and the chat stream keep the fields named above.

## Capabilities

### New Capabilities
- `model-gateway-accounting`: which calls are recorded and charged, and how the budget counters follow the usage log.
- `model-gateway-routing`: how a call finds its route, and what the client gets back.

### Modified Capabilities

None.

## Impact

- `backend/internal/inferencegw`: service, router, budget counter, catalog store, chat handlers.
- `backend/internal/inferencegw/providers/convert` and `providers/registry`, `backend/cmd/inference-gateway`.
- Amendments to `docs/adr/2026-04-01-inference-gateway-architecture.md`, `docs/adr/2026-04-17-virtual-model-catalog-and-platform-routing.md`, `docs/adr/2026-06-10-budget-model-redesign.md` and `docs/adr/2026-06-10-hierarchical-budget-enforcement.md`.
- No schema change. The portal reads no changed field. A disabled model's error code changes for API clients.

## Out of Scope

- Holding a budget while Redis is away. The gateway lets calls through then, as the budget ADR decides.
- Reserving the cost of a call before it starts. Parallel calls can still pass a limit together.
- Fields of the chat API that Anthropic has no counterpart for.
