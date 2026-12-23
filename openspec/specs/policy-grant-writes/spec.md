# policy-grant-writes Specification

## Purpose

Defines what a caller needs to create a grant for a person, beyond the scope of the route.

## Requirements

### Requirement: A budget on a new grant needs the budget scope

The policy service SHALL refuse to create a grant that carries a budget with 403 when the caller does not hold `platform:budgets:write`, and it MUST NOT create the grant then. It MUST NOT ask for that scope when the grant carries no budget, or when the caller is a SYSTEM principal.

#### Scenario: Grant with a budget
- **WHEN** a person who holds `platform:grants:write` and not `platform:budgets:write` creates a grant with a budget of 50 dollars
- **THEN** the answer is 403, it names the missing scope, and no grant exists

#### Scenario: Grant without a budget
- **WHEN** the same person creates the grant without a budget
- **THEN** the grant is created

#### Scenario: Agent with a budget
- **WHEN** a person who does not hold `platform:budgets:write` creates an agent with a budget
- **THEN** the agent's grant is created with the budget
