# identity-tenant-sign-in Specification

## Purpose

Defines how the identity provider of each tenant is loaded, what happens when it cannot be reached, and which roles a person gets from it.

## Requirements

### Requirement: A provider that is down affects only its tenant

The identity service SHALL start and serve all other tenants when the provider of one tenant cannot be reached. It MUST answer sign-in requests for that tenant with 503, and try its provider again every 15 seconds.

#### Scenario: Start with one provider down
- **WHEN** the service starts while the provider of `globex` does not answer
- **THEN** people of `acme` can sign in, and a sign-in for `globex` answers 503

#### Scenario: The provider recovers
- **WHEN** the provider of `globex` answers again and no file has changed
- **THEN** people of `globex` can sign in within 30 seconds

#### Scenario: The issuer changed
- **WHEN** a tenant's issuer changes to one that does not answer
- **THEN** the old issuer is no longer accepted for that tenant

### Requirement: The newest files win

The identity service SHALL end on the newest tenant file and the newest client secrets after any number of changes.

#### Scenario: Both files change together
- **WHEN** a tenant and its client secret are added at the same time and the provider answers slowly
- **THEN** the service uses the new secret

### Requirement: One group is one role

The identity service SHALL give a person a role only when the provider sent exactly that name. It MUST leave out a role or group whose name holds a comma, and log a warning.

#### Scenario: Group with a comma
- **WHEN** the provider sends the groups `book club,platform-admin` and `engineers`
- **THEN** the person has the role `engineers` and no other
