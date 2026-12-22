# Spec Delta

## ADDED Requirements

### Requirement: A leftover volume is removed while the service runs

The runtime SHALL remove a managed volume that no container has mounted for 30 minutes, without a restart. It MUST NOT remove a volume of a launch in progress, or one that it did not create.

#### Scenario: The engine refused the removal
- **WHEN** the volume of an ended run could not be removed with its container
- **THEN** a later repair pass removes it

#### Scenario: The container was already gone
- **WHEN** an instance is removed whose container no longer exists
- **THEN** a later repair pass removes its volume

#### Scenario: A launch in progress
- **WHEN** a repair pass runs between the creation of a volume and of its container
- **THEN** the volume stays

#### Scenario: The containers cannot be listed
- **WHEN** the engine does not list the containers
- **THEN** no volume is removed
