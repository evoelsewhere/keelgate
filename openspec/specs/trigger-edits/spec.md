# trigger-edits Specification

## Purpose

Defines what happens when a trigger or a webhook source is edited by several requests at the same time.

## Requirements

### Requirement: An edit keeps the edits of others

The triggers service SHALL change only what a request names. A value that another request stored in the meantime MUST stay.

#### Scenario: A rename and a new filter at once
- **WHEN** one request renames a trigger while another adds a filter
- **THEN** the trigger has the new name and the filter

#### Scenario: A new secret while the source is turned off
- **WHEN** one request rotates the secret of a source while another turns the source off
- **THEN** the source is off, and only the new secret is accepted when it is on again

### Requirement: An edit that cannot land says so

The triggers service SHALL answer 409 when an edit met a changed row three times. It MUST leave the row as it is.

#### Scenario: Constant changes
- **WHEN** the row changes during each of the three attempts
- **THEN** the answer is 409, and nothing of the request is stored

### Requirement: The target of a trigger can change

An edit SHALL be able to give a trigger another agent, let a router choose among candidate agents, or go back to one agent. The new target MUST be complete in one request, and the trigger's grant MUST hold exactly the new target's scopes afterwards.

#### Scenario: From one agent to a router
- **WHEN** a person who may run every agent involved and use the model picks a language model and two candidates, and saves
- **THEN** the next event goes to the router, and the trigger keeps its endpoint, filters, prompt and history

#### Scenario: Back to one agent
- **WHEN** a routed trigger gets one agent
- **THEN** its routing settings are gone and its grant covers that agent only

#### Scenario: Half a target
- **WHEN** an edit asks for routing without candidates and a model
- **THEN** it is refused and the trigger is unchanged

#### Scenario: An agent the caller may not run
- **WHEN** the trigger starts, or would start, an agent the caller may not run
- **THEN** the edit is refused, and the console shows the target without fields
