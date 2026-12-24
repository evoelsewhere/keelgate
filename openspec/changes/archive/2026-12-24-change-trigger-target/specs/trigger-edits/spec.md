## ADDED Requirements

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
