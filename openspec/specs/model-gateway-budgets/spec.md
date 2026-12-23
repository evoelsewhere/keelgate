# model-gateway-budgets Specification

## Purpose

The Budgets page: who is blocked or near a limit, spend against each limit, and changing a budget.

## Requirements

### Requirement: Who is blocked

The Budgets page SHALL show how many principals are blocked and how many are near their limit, and activating a figure SHALL limit the list to them.

#### Scenario: Open the blocked principals

- **WHEN** one principal is blocked and the person activates "Blocked"
- **THEN** the list holds that principal, with the limit that blocks it

#### Scenario: Tenant cap reached

- **WHEN** the tenant cap is reached
- **THEN** the page says first that requests of the whole tenant are blocked

### Requirement: Spend against limit

Each principal SHALL show its spend, its limit with the period, and the share used as a figure and a bar.

#### Scenario: No budget

- **WHEN** no limit applies to a principal
- **THEN** its row shows the spend and "No limit"

### Requirement: Change a budget

A person who may change budgets SHALL be able to edit the tenant cap and the budget of a role or grant from this page.

#### Scenario: Managed in git

- **WHEN** a budget is authored in a repository
- **THEN** its edit control is disabled and names the repository
