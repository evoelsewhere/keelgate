# agents-setup Specification

## Purpose

How a person creates and configures an agent: safe from losing work, only real controls, a review before creating, and plain text for those who may only read.

## Requirements

### Requirement: Unsaved changes are safe

The Configure dialog SHALL say when there are unsaved changes, and SHALL ask before it drops them.

#### Scenario: Close with changes

- **WHEN** a person closes the dialog with unsaved changes
- **THEN** the console asks whether to save, discard or keep editing

#### Scenario: Save fails

- **WHEN** saving fails
- **THEN** the dialog stays open with the reason and the values

### Requirement: Sections are not steps

The Configure dialog SHALL list its sections as places to go in any order, mark the current one, and mark a section with an error.

#### Scenario: Error in another section

- **WHEN** a save is refused because of a value in Guardrails while Identity is open
- **THEN** the list marks Guardrails and the message leads there

### Requirement: Only real controls

The forms SHALL show only limits that the platform enforces.

#### Scenario: Guardrails

- **WHEN** a person opens Guardrails
- **THEN** every control shown changes how the agent runs

### Requirement: Review before creating

The builder's last step SHALL state the agent's identity, its access and its connections in words, with a way back to each step.

#### Scenario: No tools chosen

- **WHEN** the agent has no tools
- **THEN** the review says that it cannot call any tool

### Requirement: Read-only configuration

A person who may not edit SHALL be able to read every section.

#### Scenario: Managed in git

- **WHEN** the agent is authored in a repository
- **THEN** the dialog names the repository first, values are shown as text, and no save control is present
