# declared-apply Specification

## Purpose

Defines what a run of `keelgate apply` cleans up, what it keeps when something is missing, and what it reports.

## Requirements

### Requirement: A removed tenant is cleaned up completely

A run SHALL delete the declared items of a tenant that the directory no longer declares. It MUST repeat this in later runs until every item is gone, and it MUST delete the tenant's network last.

#### Scenario: A service is away

- **WHEN** a tenant is removed and one service does not answer
- **THEN** the run exits with 1 and the tenant keeps its network
- **AND** the next run, with the service back, deletes the rest

#### Scenario: A delete is refused for now

- **WHEN** a service refuses to delete an item because it is in use
- **THEN** the run reports a deferred delete, and a later run deletes the item

#### Scenario: Prune was off

- **WHEN** a tenant is removed, a run uses `--prune=false` and a later run prunes
- **THEN** the later run deletes the tenant's items

#### Scenario: The tenant was suspended before

- **WHEN** a tenant is suspended, a service is away during that run, and the tenant is then removed
- **THEN** the run after the removal deletes the rest

#### Scenario: The tenant comes back

- **WHEN** a removed tenant is declared again before its clean-up is complete
- **THEN** its declared items stay

### Requirement: A missing client secret does not end sign-in

A run SHALL keep the OIDC client secret of the last apply when the Secret or its key is missing and the tenant's issuer and client id are unchanged. It MUST report the problem and exit with 1.

#### Scenario: The secrets directory is not mounted

- **WHEN** a run finds no Secret for a confidential tenant that worked before
- **THEN** people can still sign in, and the run names the tenant and the Secret

#### Scenario: The identity provider changed

- **WHEN** the Secret is missing and the issuer or the client id is another one
- **THEN** the old secret is not kept

### Requirement: A client secret has no trailing line break

A run SHALL remove one line break from the end of an OIDC client secret.

#### Scenario: The file was written by an editor

- **WHEN** the Secret file holds the secret and a line break
- **THEN** the identity service receives the secret without it

### Requirement: An integration keeps its webhook address

The integration registry SHALL name the webhook address of an integration's source for as long as the source is declared.

#### Scenario: The triggers service is away

- **WHEN** a run gets no answer from the triggers service
- **THEN** the integration keeps the address of the last apply, and the run exits with 1

### Requirement: A role names a declared tenant

A directory in which a `PolicyRole` names a tenant that it does not declare SHALL fail to load. The error MUST name the file, the role and the tenant.

#### Scenario: The tenant name has a typing error

- **WHEN** `spec.tenant` names no `KeelgateTenant` of the directory
- **THEN** nothing is applied, and `keelgate-config validate` reports the same error

#### Scenario: The tenant is suspended

- **WHEN** `spec.tenant` names a tenant with `active: false`
- **THEN** the directory loads, and the role is treated like the tenant's other resources

### Requirement: A failed removal of account links is reported

A run SHALL report a failed removal of account links as an error with the tenant's id, and exit with 1.

#### Scenario: The identity service is away

- **WHEN** the removal fails for one tenant
- **THEN** the run still handles the other tenants, reports the error and exits with 1
