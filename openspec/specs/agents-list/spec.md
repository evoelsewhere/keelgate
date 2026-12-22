# agents-list Specification

## Purpose

Defines how the Agents page shows, compares, starts and creates agents, and what it says when there are none or their figures cannot be read.

## Requirements

### Requirement: The list comes first

The Agents page SHALL show the agent list directly under the header and one figure strip. Spend analysis SHALL follow the list.

#### Scenario: Wide screen

- **WHEN** a person opens Agents at 1280 x 900
- **THEN** at least four agents are visible without scrolling

#### Scenario: Running agents

- **WHEN** a person activates the "Running now" link in the strip
- **THEN** the Runs page opens with the running filter

### Requirement: Compare agents

Each agent row SHALL show the agent's mark, name, slug, status, identity mode when delegated, running runs, and its spend for the chosen period.

#### Scenario: Sort by spend

- **WHEN** a person sorts by spend
- **THEN** the agents are ordered by their spend in the chosen period

#### Scenario: Spend unavailable

- **WHEN** the figures for the period cannot be read
- **THEN** the spend column and figure show "–", and the list still works

### Requirement: Views

The page SHALL offer a table and a card view from 1100 px, with the table first, and keep the search and the filter when the view changes. Below 1100 px it SHALL show the row list only.

#### Scenario: Search in the card view

- **WHEN** a person searches in the card view
- **THEN** only the matching agents are shown

### Requirement: Start and create

The page SHALL offer one primary action, "New agent". Starting a run of an agent SHALL be possible from its row.

#### Scenario: Agent cannot run

- **WHEN** the person may not start runs of an agent, or the agent is not healthy
- **THEN** its start control is disabled and says why

#### Scenario: Tenant managed in git

- **WHEN** the tenant's agents are authored in a repository
- **THEN** "New agent" and drafts are not offered, and the page says where to make changes

### Requirement: Nothing to show

The page SHALL hide the strip, filters and spend when no agent exists.

#### Scenario: First agent

- **WHEN** no agent exists and the person may create one
- **THEN** the page says "No agents yet" and offers "New agent" once
