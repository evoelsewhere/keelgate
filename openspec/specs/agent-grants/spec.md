# agent-grants Specification

## Purpose

Defines how the grant of an agent in the policy service follows the configuration of the agent, from its creation to its deletion, and what happens while the policy service is away.

## Requirements

### Requirement: An edit takes effect or fails

An edit that changes what an agent can access SHALL be saved only when the agent's grant was written. A failed edit MUST answer an error and leave the saved configuration unchanged.

#### Scenario: The policy service is away
- **WHEN** an admin removes a tool from an agent and the policy service does not answer
- **THEN** the edit answers 503 and the agent still shows the tool

#### Scenario: The old grant cannot be deleted
- **WHEN** the new grant was created and the delete of the old one fails
- **THEN** the edit answers an error

#### Scenario: An edit without an effect on access
- **WHEN** an admin renames an agent while the policy service is away
- **THEN** the edit is saved

### Requirement: Edits of one agent do not undo each other

The platform SHALL apply each edit of an agent to the configuration that the edit before it saved. Fields that an edit does not name MUST keep their value.

#### Scenario: Two edits at once
- **WHEN** one person renames an agent while another removes one of its tools
- **THEN** the agent has the new name and not the tool, and its grant does not hold the tool

#### Scenario: Two edits in a row
- **WHEN** two edits change the tools of an agent shortly after each other
- **THEN** the grant holds the tools of the second edit

### Requirement: The grant is corrected without an edit

The platform SHALL compare the grant of every active agent with its configuration at least every two minutes, and correct it.

#### Scenario: An environment changed while the policy service was away
- **WHEN** the policy service answers again
- **THEN** the grants of the agents that use the environment follow the change, without an edit or a restart

#### Scenario: A connection is declared later
- **WHEN** a connection that an agent already names is registered, or its address changes
- **THEN** the agent can reach the connection's host within two minutes

#### Scenario: Nothing differs
- **WHEN** the grant matches the configuration
- **THEN** the pass writes nothing and records no event

### Requirement: An interrupted creation is finished

The platform SHALL finish the creation of an agent that a restart interrupted. It MUST NOT delete such an agent because a service is still starting.

#### Scenario: Restart during the creation
- **WHEN** keelgate-agents restarts while an agent is being provisioned
- **THEN** the agent becomes active after the restart

### Requirement: A deleted agent holds no grant

The platform SHALL NOT write a grant for an agent that is being deleted or was deleted.

#### Scenario: An edit during the deletion
- **WHEN** an agent is edited while it is being deleted
- **THEN** the edit answers 409 and the agent has no grant

#### Scenario: A creation that ends during the deletion
- **WHEN** an agent is deleted while it is still being provisioned
- **THEN** no grant exists for it after the deletion
