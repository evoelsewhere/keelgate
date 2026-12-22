# Spec Delta

## ADDED Requirements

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
