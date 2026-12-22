# model-change Specification

## Purpose

Defines what a change of an agent's model means for the runs that are open at that moment.

## Requirements

### Requirement: An open run keeps its model

The platform SHALL allow a run to call the model its session started with until the run ends, also after the model of the agent was changed.

#### Scenario: The model changes during a run
- **WHEN** a person changes an agent's model while a run is open
- **THEN** the next model call of that run is allowed
- **AND** a new run uses the new model

### Requirement: The old model leaves with the last run that uses it

The platform SHALL remove the scope of an earlier model from the agent's grant after the last open run that uses it ended. It MUST do so without a further edit.

#### Scenario: The run ends
- **WHEN** the last run with the old model ended
- **THEN** within two minutes the agent's grant holds only the new model

#### Scenario: No run is open
- **WHEN** a person changes the model of an agent without open runs
- **THEN** the grant holds only the new model at once

### Requirement: Named scopes are kept as they are

The platform SHALL NOT add a model to an agent whose inference scopes an administrator named.

#### Scenario: Explicit scopes
- **WHEN** an edit sets the inference scopes of an agent with an open run on another model
- **THEN** the grant holds exactly the named inference scopes
