# portal-request-bodies Specification

## Purpose

Defines how the portal's API routes read the body of a request.

## Requirements

### Requirement: A body that is no JSON object is refused

An API route of the portal that needs a JSON object SHALL answer 400 `bad_request` when the body does not parse or is not an object. It MUST NOT call a platform service then.

#### Scenario: A broken body
- **WHEN** a caller sends `{"name":` to a route that needs an object
- **THEN** the answer is 400 and no service is called

#### Scenario: Null
- **WHEN** a caller sends `null`
- **THEN** the answer is 400 and no service is called

### Requirement: A trigger is created with all accepted fields

The route that creates a trigger SHALL pass on every field that the triggers service accepts from a person, except the agent's slug, which the service resolves.

#### Scenario: Idle timeout
- **WHEN** a trigger is created with `idle_timeout_secs`
- **THEN** the service receives it
