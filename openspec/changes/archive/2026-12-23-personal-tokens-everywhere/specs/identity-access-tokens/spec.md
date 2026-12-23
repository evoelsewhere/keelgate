## ADDED Requirements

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

The identity service SHALL refuse a personal access token with 403 on the routes for tokens, preferences, account links and MCP sign-in, whatever its scopes. It SHALL accept the token on the routes of the tenant directory. A user's profile, that of the owner included, MUST need `identity:users:read` in the token.

#### Scenario: Token creates a token
- **WHEN** a personal access token is used to create, change, list or revoke a token
- **THEN** the answer is 403

#### Scenario: Token reads the directory
- **WHEN** a personal access token with `identity:users:read` lists the users of its tenant
- **THEN** the answer is 200 with the users

#### Scenario: Token without the scope reads its owner
- **WHEN** a personal access token without `identity:users:read` reads the profile of its owner
- **THEN** the answer is 403
