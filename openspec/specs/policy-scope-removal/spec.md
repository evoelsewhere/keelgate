# policy-scope-removal Specification

## Purpose

Defines what happens to the grants and roles that hold a scope when the service that declared it stops doing so.

## Requirements

### Requirement: A scope is removed with its references

The policy service SHALL remove a scope that its service no longer declares from the scope list, from all grants and from all roles of the API in one step. When any part fails, it MUST change nothing and answer the registration with an error.

#### Scenario: One write fails
- **WHEN** the scope is removed from the grants and the write to the roles fails
- **THEN** the scope is still in the scope list, in the grants and in the roles, and the registration fails

#### Scenario: The next registration
- **WHEN** the service registers again after such a failure
- **THEN** the scope is gone from the scope list, the grants and the roles

#### Scenario: The name returns
- **WHEN** a scope was removed and a service later declares the same name
- **THEN** no earlier holder has it
