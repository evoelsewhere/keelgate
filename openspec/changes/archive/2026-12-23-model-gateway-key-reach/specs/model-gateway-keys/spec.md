## MODIFIED Requirements

### Requirement: Key list

The API keys page SHALL list each key's name, status, permissions, model calls, last model call and expiry, and SHALL say when an active key expires within 14 days. It MUST NOT call a key unused because it made no model calls, since the other services keep no record of use.

#### Scenario: Key about to expire

- **WHEN** a key expires in 5 days
- **THEN** its status reads "Expires in 5 days"

#### Scenario: Key without model calls

- **WHEN** a key made no model calls
- **THEN** the page says so about model calls, and does not say that the key was never used

#### Scenario: Usage did not load

- **WHEN** the figures of the model gateway do not load
- **THEN** the keys are still listed, and their figures read "Not available"

#### Scenario: Revoke

- **WHEN** a person chooses "Revoke key"
- **THEN** the console names the key, says that it cannot be undone, and asks for confirmation
