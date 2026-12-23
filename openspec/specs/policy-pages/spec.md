# policy-pages Specification

## Purpose

What the policy pages of the portal show and let people do: see whether the policy is live, read and change roles and grants, look up scopes and routes, and check what someone may do.

## Requirements

### Requirement: Is the policy live

The Overview SHALL say first whether the current policy is enforced, since when, and what it means when it is not.

#### Scenario: Last good policy kept

- **WHEN** the newest bundle failed and the last good one is enforced
- **THEN** the page says that recent changes are not live yet and since when

#### Scenario: Requests refused

- **WHEN** the tenant's bundle denies every request
- **THEN** the page says that all requests are refused, as an error, before anything else

### Requirement: Explain a decision

Evaluate SHALL answer whether a principal may do something with "Allowed" or "Denied" and the reason.

#### Scenario: Denied

- **WHEN** the principal lacks the scope
- **THEN** the answer reads "Denied" and names the missing scope and the roles that hold it, when the page knows them

### Requirement: List roles and grants

Roles and Grants SHALL list name, who or what it applies to, number of scopes with the first ones, budget and age, one row each.

#### Scenario: Grant of a trigger

- **WHEN** a grant belongs to a trigger
- **THEN** its row shows the trigger's name when known and links to where it is managed, and offers no edit

#### Scenario: Reserved role

- **WHEN** a role is reserved
- **THEN** the row says so and offers no edit or delete

### Requirement: A budget needs its own permission

The portal SHALL let only a person with `platform:budgets:write` set or change the budget of a role or a grant, and SHALL say so to everyone else.

#### Scenario: Create without the budget permission

- **WHEN** a person who may create grants or roles, but not set budgets, reaches the budget step
- **THEN** its limits are switched off, the step names the missing permission, and the grant or role is created without a budget

### Requirement: Scopes stay exact

Every scope SHALL be shown in full on request and be copied exactly.

#### Scenario: Long list

- **WHEN** a role has 20 scopes
- **THEN** the row shows the first and "+n", and the dialog lists all, grouped by resource
