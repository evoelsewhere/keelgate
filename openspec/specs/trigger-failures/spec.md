# trigger-failures Specification

## Purpose

Defines how the failures of a trigger are counted, when they pause it, and when the replay of a manual fire is accepted.

## Requirements

### Requirement: Failures are counted for every trigger

The platform SHALL count the consecutive failures of a trigger whether or not automatic pause is on. It MUST pause a trigger at the threshold only when automatic pause is on.

#### Scenario: Automatic pause is off
- **WHEN** a trigger with automatic pause turned off fails to start its run three times in a row
- **THEN** its count is 3 and it stays enabled

#### Scenario: A success in between
- **WHEN** such a trigger starts a run after three failures
- **THEN** its count is 0

#### Scenario: Automatic pause is on
- **WHEN** a trigger with automatic pause turned on reaches the threshold
- **THEN** it is paused

### Requirement: An accepted replay of a manual fire is recorded with what became of it

The platform SHALL accept the replay of a manual fire only when the fire was queued or its refusal was recorded. When neither can be stored, it MUST answer 500 and keep no delivery for the replay.

#### Scenario: The queue cannot be written
- **WHEN** a person replays a manual fire and the queue cannot be written
- **THEN** the answer is 500 and the delivery history has no new entry

#### Scenario: The trigger is paused
- **WHEN** a person replays a manual fire of an automatically paused trigger
- **THEN** the replay is accepted and recorded as `paused`
