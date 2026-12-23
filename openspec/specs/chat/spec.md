# chat Specification

## Purpose

Say what a person sees when they start and follow a conversation with an agent: which agent it is, whose rights it uses, and where to go when the run has ended.

## Requirements

### Requirement: Know the agent before starting

The chat page SHALL show the chosen agent's description and whether it acts as itself or for the person, before the run starts.

#### Scenario: Delegated agent

- **WHEN** the chosen agent acts for the person
- **THEN** the page says "Acts for you, with your access"

#### Scenario: Agent without a description

- **WHEN** the agent has no description
- **THEN** only how it acts and the link to its page are shown

### Requirement: Start a run

A person SHALL start a run with Enter or the send button, and SHALL keep their text when the start fails.

#### Scenario: Start fails

- **WHEN** the run does not start
- **THEN** the reason shows under the composer and the text stays

### Requirement: Nothing to start

The page SHALL say why no agent can be started and offer the next step the person may take.

#### Scenario: No agent, may create

- **WHEN** no agent exists and the person may create one
- **THEN** the page offers "New agent"

#### Scenario: No access

- **WHEN** the person may not create agents
- **THEN** the page says to ask an admin and offers "View agents"
