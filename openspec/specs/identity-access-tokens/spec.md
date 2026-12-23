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

### Requirement: An administrator can revoke any token of the tenant

`DELETE /identity/admin/tokens/{id}` SHALL revoke a token of the caller's tenant, whoever owns it, for a caller with `platform:grants:write`, by the same steps and with the same answers as the owner's revocation. The revocation event MUST name the administrator as its actor. A token of another tenant, or a revoked one, is 404. A personal access token and a delegated run are refused. In the console, the detail of an API key's grant offers the action.

#### Scenario: A person leaves
- **WHEN** an administrator revokes the token of a person who left
- **THEN** the token and its delegations are blocked, its grant is gone and the answer is 204

#### Scenario: Without the scope
- **WHEN** a caller without `platform:grants:write` calls the route
- **THEN** the answer is 403

### Requirement: Revoking the token itself revokes it

`POST /identity/revoke` SHALL revoke the access token, refresh token or personal access token it is given, whichever `token_type_hint` of the two says (RFC 7009). With a personal access token it SHALL do what the owner's revocation does, with the token's holder as the actor of the event.

#### Scenario: The wrong hint
- **WHEN** a personal access token is sent with `token_type_hint=refresh_token`
- **THEN** it is revoked all the same

#### Scenario: A leaked token is revoked by its value
- **WHEN** a personal access token is sent to the revocation endpoint
- **THEN** the token and its delegations are blocked, its grant is gone and the owner's list shows it as revoked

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

### Requirement: A personal access token works on every service

Every service SHALL accept a personal access token as it was issued, with its `keelgate_` prefix, and without the prefix. What the token may do MUST depend on its own scopes, not on the scopes or roles of its owner.

#### Scenario: Token on the agents service
- **WHEN** a personal access token with `agents:types:read` is sent with its prefix to list the agents
- **THEN** the answer is 200 with the agents

#### Scenario: Scope not in the token
- **WHEN** the same token is used to read the grants of the tenant, and its owner may read them
- **THEN** the answer is 403

#### Scenario: Token in the header of the Anthropic SDK
- **WHEN** a token with a model scope is sent with its prefix in `x-api-key` to the model gateway
- **THEN** the call is accepted

#### Scenario: Prefix in front of something else
- **WHEN** a request carries the prefix and no valid token behind it
- **THEN** the answer is 401

### Requirement: A personal access token does not manage its owner's account

The identity service SHALL refuse a personal access token with 403 on the routes for tokens, preferences, account links, MCP sign-in and the listing and revoking of delegations, whatever its scopes. It SHALL accept the token on the routes of the tenant directory. A user's profile, that of the owner included, MUST need `identity:users:read` in the token.

#### Scenario: Token creates a token
- **WHEN** a personal access token is used to create, change, list or revoke a token
- **THEN** the answer is 403

#### Scenario: Token and its owner's delegations
- **WHEN** a personal access token is used to list or revoke delegations
- **THEN** the answer is 403

#### Scenario: Token reads the directory
- **WHEN** a personal access token with `identity:users:read` lists the users of its tenant
- **THEN** the answer is 200 with the users

#### Scenario: Token without the scope reads its owner
- **WHEN** a personal access token without `identity:users:read` reads the profile of its owner
- **THEN** the answer is 403
