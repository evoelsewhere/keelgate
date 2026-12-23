# integrations Specification

## Purpose

The Integrations page and its Connections: whether each integration works, how to fix one that does not, what uses it, and what a connection allows.

## Requirements

### Requirement: Integration state

Each integration SHALL show in words whether it works, and one that needs attention SHALL come first.

#### Scenario: Missing secret

- **WHEN** an integration's trigger source has no signing secret
- **THEN** its row reads "Needs setup" with the reason, before the working ones

### Requirement: Fix a broken integration

The page of an integration that needs attention SHALL say what is wrong, what stops working because of it, and where it is fixed.

#### Scenario: Missing secret on the page

- **WHEN** a person opens that integration
- **THEN** the page first says that its triggers cannot start agents until the named secret has the named key

### Requirement: What uses an integration

The page SHALL name the integration's triggers, agents, connection and MCP server with links.

#### Scenario: Open its triggers

- **WHEN** the person activates "5 triggers"
- **THEN** the Triggers page opens with that source as the filter

### Requirement: Connection actions

A connection SHALL show its system, the number of actions it can grant and the agents that use it; its dialog SHALL list the actions grouped by resource.

#### Scenario: Connection without actions

- **WHEN** a connection declares no actions
- **THEN** it reads "No actions" and the dialog explains that agents cannot be granted anything on it
