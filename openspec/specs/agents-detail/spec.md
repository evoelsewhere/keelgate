# agents-detail Specification

## Purpose

What the page of one agent shows: its identity and state, how its runs did in a period, what it may access, and its runs, grades and triggers.

## Requirements

### Requirement: Identity once

The agent page SHALL show the agent's name, mark, status, slug, model, runtime and identity mode in the header, and SHALL NOT repeat them in the Overview.

#### Scenario: Copy the slug

- **WHEN** a person activates copy on the slug
- **THEN** the slug is copied and the control confirms it

### Requirement: Overview order

The Overview SHALL show the figures for the chosen period in one strip, then the newest runs, what the agent may access, its spend, its run durations and its instructions.

#### Scenario: Wide screen

- **WHEN** a person opens the Overview at 1280 x 900
- **THEN** the first run and the agent's access are visible without scrolling

#### Scenario: No access to usage

- **WHEN** the person may not read usage
- **THEN** tokens, spend and the spend card are absent, and the rest of the page is complete

#### Scenario: Part of the figures fails

- **WHEN** the run figures load and the usage figures do not
- **THEN** the usage figures show "–" with "Did not load", and the run figures show

### Requirement: Access

The Overview SHALL list the scopes granted to the agent, grouped by what they open, and say so when there are none.

#### Scenario: Agent without scopes

- **WHEN** an agent has no scopes
- **THEN** the card says "This agent has no access yet"

### Requirement: Tabs on small screens

Every tab SHALL be usable at 375 px: no title, control or run title is covered or cut without an ellipsis.

#### Scenario: Instructions on a phone

- **WHEN** a person opens the Overview at 375 px
- **THEN** the instructions title and its controls do not overlap

### Requirement: One primary action

"Start run" SHALL be the only primary action of the page, and be disabled with a reason when the agent cannot run.

#### Scenario: Provisioning

- **WHEN** the agent is provisioning
- **THEN** "Start run" is disabled and says that the agent is not ready
