# identity-access-tokens Specification

## Purpose

Defines how a personal access token loses its access, when it is revoked and when its scopes change.

## Requirements

### Requirement: A success means the token is dead

The identity service SHALL report a revocation as successful only when the token is blocked, its delegations are blocked and its grant is deleted. It MUST finish these steps when the client has left.

#### Scenario: The client leaves
- **WHEN** a client asks to revoke a token and closes the connection at once
- **THEN** the token is blocked and has no grant

#### Scenario: A step fails
- **WHEN** the token cannot be blocked, or its grant cannot be deleted
- **THEN** the answer is 503, and the token is still in the list as active

#### Scenario: Repeated attempt
- **WHEN** the person revokes the token again after such a failure
- **THEN** the token and all its delegations are blocked, its grant is gone, and the answer is 204

### Requirement: A scope edit never leaves extra access

The identity service SHALL delete a token's earlier grant before it creates the new one. After any number of edits at once, the token MUST hold one grant.

#### Scenario: The earlier grant cannot be deleted
- **WHEN** the policy service does not delete the earlier grant
- **THEN** the answer is 503 and the token keeps its earlier scopes, in its list entry and in policy

#### Scenario: Two edits at once
- **WHEN** two edits of one token run at the same time and both succeed
- **THEN** the token holds one grant, with the scopes that its list entry shows

### Requirement: Every service refuses a revoked token

Every route that accepts the token of a person or a personal access token SHALL refuse a revoked one with 401, from the first request after the revocation succeeded. When the list of revoked tokens cannot be read, the request MUST be handled as if the token was not revoked, and the failure MUST be logged.

#### Scenario: A person signs out
- **WHEN** a session was revoked and its access token has not expired
- **THEN** the agents, policy, model, tool, trigger, event, skill and identity routes answer 401

#### Scenario: A personal access token is revoked
- **WHEN** a personal access token was revoked and the policy bundle still holds its grant
- **THEN** a model call with it answers 401

#### Scenario: Other sessions of the person
- **WHEN** a person signs out in one browser
- **THEN** the token of their other session is accepted

#### Scenario: The list cannot be read
- **WHEN** Redis does not answer
- **THEN** a valid token is accepted, and an error is logged
