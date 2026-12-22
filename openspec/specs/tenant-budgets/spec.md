# tenant-budgets Specification

## Purpose

Defines how the gateway keeps the spend of a person who belongs to more than one tenant apart when it checks a budget.

## Requirements

### Requirement: Spend is held to its tenant

The gateway SHALL check a budget against the spend of the same tenant only. This MUST hold for the principal that makes the call, for the person it acts for, and for the spend shown per role and grant.

#### Scenario: One person in two tenants
- **WHEN** a person has spent 500 USD in one tenant and nothing in another
- **THEN** a budget of 100 USD in the second tenant allows their call there

#### Scenario: An agent acts for the person
- **WHEN** an agent acts for that person in the second tenant
- **THEN** its cost counts against the person's budget in the second tenant only
