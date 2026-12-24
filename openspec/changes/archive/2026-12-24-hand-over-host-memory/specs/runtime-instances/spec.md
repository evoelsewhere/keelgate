## ADDED Requirements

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
