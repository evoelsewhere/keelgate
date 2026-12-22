# Proposal

## Why

Postgres stores no NUL character in text or JSON. JSON allows one as `\u0000`, and a URL as `%00`. Nothing between a request and the database handles it. Three defects follow. Each was proven against Postgres.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A run loses parts of its transcript. | An agent that prints a binary file produces a tool result with a NUL. Recording the event failed with `unsupported Unicode escape sequence`, and the answer was 500. The same happens to a message of the agent and to a message of a person. The transcript never gets the event, and the agent reads a different conversation than the person. |
| 2 | A NUL in a text field answers 500. | The same error reaches every field that the APIs store, such as a name, a prompt, a draft or a preference. It counts as a server error, and clients repeat the request. |
| 3 | A search with `%00` answers 500. | `GET /api/v1/runs?q=a%00b` failed with `invalid byte sequence for encoding "UTF8"`. A byte that is not UTF-8, such as `%ff`, does the same, in every filter and id of a URL. |

Webhook fields are not affected. The resolver removes the character from them already.

The change touches **who is this agent**: the record of a run is complete.

## What Changes

- The control plane removes NUL characters from the JSON it reads.
- A URL with a NUL or with text that is not UTF-8 answers 400.

## Capabilities

### New Capabilities
- `text-input`: which text the control plane's APIs accept.

### Modified Capabilities

None.

## Impact

- `backend/internal/platform/api`: `DecodeJSON`.
- `backend/internal/platform/middleware`: a check of the URL, in the chain of each service that reads Postgres.
- `backend/internal/identity`: the preferences handler, which reads its body on its own.
- No schema and no configuration change.

## Out of Scope

- Requests that the model gateway, the tool gateway and the egress gateway pass on. They stay as they are.
- Other control characters. Postgres stores them.
