# model-gateway-routing Specification

## Purpose

Defines how the gateway chooses a route for a model call, when it tries another one, how it keeps its providers and catalog current, and what the client gets back.

## Requirements

### Requirement: A stream falls back like any other call

The gateway SHALL try the next attempt or route when a stream fails before its first event, by the rules that hold for a call without streaming. After the first event it MUST NOT change the route.

#### Scenario: The first route is down
- **WHEN** a streaming call's first route answers 503 on every attempt and the second is healthy
- **THEN** the client gets the stream of the second route

#### Scenario: Every route is down
- **WHEN** all routes of a streaming call fail before an event
- **THEN** the client gets an HTTP error status and no stream

#### Scenario: A failure after the first event
- **WHEN** a stream fails after it sent an event
- **THEN** the client gets an error event, and no other route is called

### Requirement: Retries end with the client

The gateway SHALL make no further attempt after the client has left.

#### Scenario: The client leaves during a throttled call
- **WHEN** a client closes the connection while the first attempt runs, and that attempt answers 429
- **THEN** no second attempt is made

### Requirement: Lowest cost uses the current prices

The `lowest_cost` strategy SHALL order the enabled routes by their current input plus output price. A route without a known price MUST come last. Equal prices SHALL follow the priority.

#### Scenario: Two priced routes
- **WHEN** a `lowest_cost` model has a route at 20 dollars with priority 1 and one at 2 dollars with priority 2
- **THEN** the route at 2 dollars is called first

#### Scenario: A route without a price
- **WHEN** one route has a price and the other has none
- **THEN** the priced route is called first

### Requirement: Providers and catalog survive a failed read

The gateway SHALL keep its providers and its catalog when reading them fails, and SHALL load them once the database answers. After catalog writes that overlap, it MUST route by a catalog that holds all of them.

#### Scenario: The database is away for a moment
- **WHEN** a poll for provider changes fails
- **THEN** calls still reach the providers loaded before

#### Scenario: The gateway starts without its database
- **WHEN** the first load of the providers fails and the database answers later
- **THEN** the providers are loaded without a restart

#### Scenario: Two writes at once
- **WHEN** two admins change the catalog at the same moment
- **THEN** the gateway routes by a catalog with both changes

#### Scenario: The admin's browser closes
- **WHEN** a catalog write is stored and its client has left
- **THEN** the gateway routes by the new catalog

### Requirement: A model that cannot be called is a client error

The gateway SHALL answer 400 with the code `invalid_request` for a model that is disabled or has no enabled route.

#### Scenario: A disabled model
- **WHEN** a client calls a disabled virtual model
- **THEN** it gets 400, and the message names the model

### Requirement: Chat requests keep their meaning for Anthropic models

The gateway SHALL pass `developer` messages, `max_completion_tokens`, `stop`, `top_p` and `tool_choice: none` of a chat request on to an Anthropic model. When the request has a `temperature`, `top_p` MUST be left out.

#### Scenario: A developer message
- **WHEN** a chat request has a `developer` message
- **THEN** its text is in the system prompt of the Anthropic request

#### Scenario: Limits and tools
- **WHEN** a chat request sets `max_completion_tokens` to 77, `stop` to `END` and `tool_choice` to `none`
- **THEN** the Anthropic request has `max_tokens` 77, the stop sequence `END` and the tool choice `none`

### Requirement: Chat streams hold what the client asked for

The gateway SHALL send usage in a chat stream only when the client asked for it. It SHALL pass on refusals, reasoning text and log probabilities.

#### Scenario: Usage was not requested
- **WHEN** a client streams a chat without `stream_options`
- **THEN** every chunk has at least one choice and none has usage

#### Scenario: Usage was requested
- **WHEN** a client sets `stream_options.include_usage`
- **THEN** the last chunk before `[DONE]` has the usage

#### Scenario: The model refuses
- **WHEN** a provider streams a `refusal`
- **THEN** the client gets its text
