# text-input Specification

## Purpose

Defines how the APIs of the control plane treat text that the database cannot store, in a request body and in a URL.

## Requirements

### Requirement: A NUL character does not lose data

The control plane SHALL remove NUL characters from the JSON of a request and handle the rest of it as usual.

#### Scenario: A tool prints a binary file
- **WHEN** the result of a tool call holds a NUL character
- **THEN** the run's transcript records the result without that character

#### Scenario: A person sends one in a message
- **WHEN** a message holds a NUL character
- **THEN** the message is recorded and delivered without it

#### Scenario: Text that only looks like the escape
- **WHEN** a text holds a backslash followed by `u0000`
- **THEN** the text is stored unchanged

### Requirement: A broken character does not lose data

The control plane SHALL replace half a surrogate pair and bytes that are not UTF-8 in the JSON of a request with U+FFFD, and handle the rest of it as usual. A valid pair and a text that only looks like an escape MUST stay as they are.

#### Scenario: A tool cuts its output inside an emoji
- **WHEN** the result of a tool call ends with the first half of an emoji
- **THEN** the run's transcript records the result, with U+FFFD in its place

### Requirement: A URL holds valid text

The control plane SHALL answer 400 to a request whose path or query holds a NUL character or bytes that are not UTF-8.

#### Scenario: A search with a NUL
- **WHEN** a client calls `GET /api/v1/runs?q=a%00b`
- **THEN** the answer is 400 and no query runs

#### Scenario: A search in another language
- **WHEN** a client searches for text with accents or emoji
- **THEN** the search runs as usual

### Requirement: Forwarded requests stay as they are

The gateways SHALL pass the body of a model, tool or outbound request on without removing characters.

#### Scenario: A prompt with a NUL
- **WHEN** a prompt to a model holds the escape of a NUL character
- **THEN** the provider gets the prompt unchanged
