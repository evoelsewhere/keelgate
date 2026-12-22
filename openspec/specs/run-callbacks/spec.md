# run-callbacks Specification

## Purpose

Defines who may report on a run through the internal run callbacks (events, state, summary, sandbox and environments) and which reports are accepted, so that code in a sandbox cannot act as the platform.

## Requirements

### Requirement: Only the agent's own instance reports on a run

The platform SHALL accept an internal run callback only from an agent instance of the run's own agent and tenant. It MUST refuse a sandbox, also when the sandbox belongs to the same run. A refused callback MUST change nothing and MUST NOT return data of the run.

#### Scenario: The agent instance reports an event
- **WHEN** an agent instance of the run's agent posts an event for the run
- **THEN** the platform records the event and answers 204

#### Scenario: A sandbox of another run asks for a sandbox
- **WHEN** the sandbox of one run asks for the sandbox of another run of the same agent
- **THEN** the platform answers 403 and the response holds no endpoint and no exec token

#### Scenario: A sandbox reports on its own run
- **WHEN** a sandbox posts an event, a state or a summary for its own run
- **THEN** the platform answers 403 and the run does not change

#### Scenario: A caller with no instance kind
- **WHEN** an agent principal whose identity names no instance kind calls back
- **THEN** the platform answers 403

### Requirement: A session reports only the states it can reach

The state callback SHALL accept `idle` to `active`, `active` to `idle`, and `active` or `idle` to `completed`, `failed` or `budget_exhausted`. It MUST answer 400 to every other pair and leave the run as it is.

#### Scenario: A turn ends
- **WHEN** the agent instance reports `active` to `idle` for an active run
- **THEN** the run becomes `idle` and the platform answers 204

#### Scenario: A report would put the run back in the queue
- **WHEN** the agent instance reports `active` to `pending`
- **THEN** the platform answers 400 and the run stays `active`

#### Scenario: An unknown state
- **WHEN** the agent instance reports a state that does not exist
- **THEN** the platform answers 400 and the run stays as it was

#### Scenario: The run has moved on
- **WHEN** the agent instance reports an allowed pair whose first state is not the run's state
- **THEN** the platform answers 409 and the run stays as it was
