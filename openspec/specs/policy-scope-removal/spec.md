# policy-scope-removal Specification

## Purpose

Defines what happens to the grants and roles that hold a scope when the service that declared it stops doing so. A role declared in a file is not edited: its file names its scopes.

## Requirements

### Requirement: A scope is removed with its references

The policy service SHALL remove a scope that its service no longer declares from the scope list, from all grants and from all roles of the API in one step. With a connection scope it MUST also remove the resource-qualified forms of it, `connection:<name>:<category>:<qualifier>:<verb>`. When any part fails, it MUST change nothing and answer the registration with an error.

#### Scenario: One write fails
- **WHEN** the scope is removed from the grants and the write to the roles fails
- **THEN** the scope is still in the scope list, in the grants and in the roles, and the registration fails

#### Scenario: A removed connection
- **WHEN** the connection `gh` is removed while a grant holds `connection:gh:contents:payments:write`
- **THEN** the grant loses that scope with the connection's own, and keeps those of a connection `gh-ent`

#### Scenario: The next registration
- **WHEN** the service registers again after such a failure
- **THEN** the scope is gone from the scope list, the grants and the roles

#### Scenario: The name returns
- **WHEN** a scope was removed and a service later declares the same name
- **THEN** no grant and no role of the API that held it before has it

#### Scenario: A declared role names the scope
- **WHEN** a scope that a declared role names was removed and a service later declares the same name
- **THEN** the declared role holds it again

### Requirement: A write during a removal does not keep the scope

The policy service SHALL NOT leave a removed scope in a grant or a role of the API that was written while the scope was removed. The write MUST either be refused as one with an unknown scope, or lose the scope with all others.

#### Scenario: The removal comes first
- **WHEN** a grant is created with a scope whose removal has started
- **THEN** the creation waits for the removal and is refused, since the scope is unknown

#### Scenario: The grant comes first
- **WHEN** a scope is removed while a grant with it is being written
- **THEN** the removal waits for the write, and the grant does not hold the scope afterwards
