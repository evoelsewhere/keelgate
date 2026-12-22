# policy-role-writes Specification

## Purpose

Defines what a write of a role's scopes does with the budget that the role already has.

## Requirements

### Requirement: A role write without a budget keeps the budget

The policy service SHALL keep the stored budget when `PUT /policy/roles` names none. It MUST NOT ask for `platform:budgets:write` for such a write, and it MUST answer with the stored budget.

#### Scenario: Scope edit by a role editor
- **WHEN** a person who holds `platform:roles:write` and not `platform:budgets:write` saves new scopes for a role with a budget of 50 dollars and names no budget
- **THEN** the scopes change, the budget stays, and the answer holds the budget of 50 dollars

#### Scenario: Changed budget
- **WHEN** the same person sends a budget of 500 dollars
- **THEN** the answer is 403 and nothing changes
