# runtime-instances Specification

## Purpose

Defines when the platform removes the containers it created for a run, an agent and a tenant, how it recovers from an engine that fails for a while, and which containers every tenant network holds.

## Requirements

### Requirement: A sandbox ends with its run

The platform SHALL remove the sandbox of a run that ended or was deleted, with its volume, its address and its registry row. It MUST do so even when the sandbox appears after the run ended or an earlier removal failed.

#### Scenario: The run ends while its sandbox starts
- **WHEN** a run completes before its sandbox serves
- **THEN** the sandbox is removed within two minutes

#### Scenario: The removal fails
- **WHEN** the engine refuses the removal of an ended run's sandbox
- **THEN** a later pass removes it

#### Scenario: The container is already gone
- **WHEN** an ended run has a registry row for a sandbox whose container no longer exists
- **THEN** the row is removed, and its address is free

#### Scenario: A run that waits for a message
- **WHEN** a run is idle and has a sandbox
- **THEN** the sandbox stays

### Requirement: A failed removal is tried again

The platform SHALL keep trying to remove an instance that it decided to remove. An instance MUST NOT be removed twice at the same time.

#### Scenario: The engine fails for a moment
- **WHEN** the engine is unreachable while an agent instance is being removed
- **THEN** the instance is removed once the engine answers, without a restart of keelgate-agents

#### Scenario: A long drain
- **WHEN** an instance takes minutes to end its runs
- **THEN** later passes leave it alone until the removal ends

### Requirement: A pool holds only instances that can become ready

The platform SHALL replace a pool instance that failed to start.

#### Scenario: The engine goes away during a start
- **WHEN** a pool instance does not get ready and cannot be removed at once
- **THEN** the next passes remove it and create another one

### Requirement: Every tenant network holds the control containers

The platform SHALL keep keelgate-agents and the enforcement proxy attached to each tenant network at their fixed addresses.

#### Scenario: The proxy is recreated
- **WHEN** the proxy's container is replaced while keelgate-agents runs
- **THEN** the new container is attached to every tenant network within 30 seconds, under the same aliases

#### Scenario: The proxy does not exist
- **WHEN** the proxy's container is missing
- **THEN** the pass logs it and goes on with its other work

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

### Requirement: Finished trigger runs give way

When a run or a sandbox waits for host memory that agents without a run do not hold, the platform SHALL complete idle trigger runs before their idle timeout, the longest idle first, and no more than are needed. A run a person wrote to, and a run whose trigger sets an idle timeout, MUST keep their timeout.

#### Scenario: Two triggers in a row on a small host
- **WHEN** a trigger run has ended its turn and holds the only sandbox the host has room for, and another trigger fires
- **THEN** the first run completes within seconds, and the second gets its container and its sandbox

#### Scenario: Memory to spare
- **WHEN** no request waits for memory
- **THEN** an idle trigger run keeps its sandbox until its idle timeout

### Requirement: Waiting for memory is not a failure

A run that waits for host memory SHALL stay pending until it fits. A sandbox that waits SHALL be asked for again within the provisioning budget, and the run SHALL say that it waits. A container that would not fit an empty host MUST be refused instead.

#### Scenario: Another run is at work
- **WHEN** a run waits longer than the start budget because an active run holds the memory
- **THEN** it stays pending, and starts once the other run ends
