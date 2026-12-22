# Design

## Context

Usage is recorded in `service.go`, once for each API and once more for streams. The connectors open a stream in a goroutine and return at once, so a refusal by the provider arrives as the first item of the channel.

## Decisions

### An abandoned stream is charged for what was received

The upstream call still ends when the client leaves. Reading it to the end was rejected: it pays for text that nobody reads.

The record keeps the token counts that the provider reported before the end. Anthropic reports the prompt at the start. The OpenAI APIs report everything in the last chunk, so an abandoned stream has no counts. The gateway then estimates each missing count at 4 bytes per token:

- **Prompt:** the length of all strings in the request's JSON, without `data:` URLs and base64 `data` fields.
- **Output:** the length of the text, reasoning and tool arguments received.

One helper does this for the three APIs. A count that the provider reported is never replaced. A count is estimated only when at least one event with content or usage arrived, so a refused call stays free.

The status stays `canceled` or `provider_error`. The spend counters grow by the cost, as for a finished call.

### Usage writes do not depend on the request

Every usage and counter write uses `context.WithoutCancel`, in all paths, failures included. The repository call keeps its own timeout.

### Counters are a cache of the usage log

- An increment changes a key only when it exists, in one Lua script. A missing key is filled from the log. The record is written first, so the log already holds the amount.
- A key lives ten minutes from the moment it was filled, and an increment does not extend it. An increment that was lost is therefore made good within ten minutes.
- Filling uses `SET NX`, so two requests cannot overwrite an increment made in between.

An increment between the read of the log and the `SET NX` can be lost or counted twice. Both last ten minutes at most.

The category counters are not stored in the log. They keep their 35 days and their increment.

`recordThresholds` gets the value after the increment, or the filled value.

### A stream counts as open after its first event

A helper waits for the first item of the channel inside `retryTargets`. An error there is the error of the attempt, so the retry rules of the other calls apply. Otherwise the caller gets a channel with that item first. It works on all three stream types.

The client gets its headers with the first event. A provider that refuses the call then gives a real HTTP status instead of a 200 with an error inside. While it waits, the Anthropic handler no longer sends its ping, so the wait must end when the request does. HAProxy allows an hour of silence.

### Prices are read when the route is chosen

The router gets a price lookup, the `Price` method of the pricing cache. `lowest_cost` sorts by input plus output price. A route with no known price sorts last, and the priority breaks ties. The unused cost fields of `VirtualModelRoute`, `unitCost` and `pricing()` are removed together with the zeros they put in the catalog response, if nothing else reads them. Check the portal's `routes-tab.tsx` first: when it needs the field, fill it from the same lookup.

### A failed read changes nothing

`Registry.Load` returns the error, and the router keeps what it has. `Run` compares against the version of the last load that worked, so a failed first load is repeated on the next poll.

`CatalogStore` refreshes under a mutex, and reads the snapshot inside it. `SyncForScopeRegistration` takes the same mutex. The last refresh to run then holds every committed write. The refresh after a commit uses `context.WithoutCancel` with a timeout. When it still fails, the write is stored: the API answers with success and logs the error, and the periodic scope registration, which reads the catalog again, picks it up.

### Chat conversion

- `developer` becomes a system block, in the order of the messages.
- `max_completion_tokens` wins over `max_tokens`.
- `stop` becomes `stop_sequences`.
- `top_p` is sent only without `temperature`, because newer Anthropic models refuse both.
- `tool_choice: none` becomes Anthropic's `none`.

### Chat stream

The gateway always asks the provider for usage. The handler drops a chunk that has usage and no choices unless the client asked for it, and removes `usage` from the others. The client's other stream options are kept. `sseDelta` gains `refusal`, `reasoning_content` and `reasoning`, and `sseChoice` gains `logprobs`.
