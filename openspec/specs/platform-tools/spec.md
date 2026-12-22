# platform-tools Specification

## Purpose

Defines how the tools of the platform's own MCP server turn their arguments into requests to the platform's APIs.

## Requirements

### Requirement: An empty list clears, an omitted one does not

An update tool SHALL send an empty list to the API as an empty list. It MUST NOT send a field that the caller left out.

#### Scenario: Take all tools away
- **WHEN** `agents.update` is called with an empty `mcp_tools` list
- **THEN** the agent has no tools

#### Scenario: Change only the name
- **WHEN** `agents.update` is called with a name only
- **THEN** the tools, connectors and scopes of the agent stay

### Requirement: A role keeps its budget

`policy.roles.upsert` SHALL keep the budget of an existing role unless the call sets one or asks to remove it.

#### Scenario: New scopes for a role with a budget
- **WHEN** the tool changes the scopes of a role that has a budget, and names no budget
- **THEN** the role has the new scopes and the same budget

#### Scenario: Remove the budget
- **WHEN** the tool is called with `remove_budget`
- **THEN** the role has no budget

#### Scenario: The budget may not be removed
- **WHEN** the caller may edit roles but not budgets, and calls the tool with `remove_budget`
- **THEN** the call fails and nothing is saved

#### Scenario: The role cannot be saved after its budget was removed
- **WHEN** the budget is removed and the write of the role fails
- **THEN** the error says that the budget is already removed

### Requirement: Every grant and role can be read

The tools that list grants and roles SHALL let the caller read the entries after the first page.

#### Scenario: More than one page of grants
- **WHEN** a tenant has 150 grants, and the tool is called with an offset of 100
- **THEN** it returns the last 50

### Requirement: The model tools name their defaults

The tools that create and update a virtual model SHALL say that the model and each route are off unless `enabled` is true.

#### Scenario: An assistant reads the tool
- **WHEN** a client lists the tools
- **THEN** the descriptions of `enabled` on the model and on a route state the default
