# trigger-deliveries Specification

## Purpose

Defines when an inbound delivery is acknowledged, what is stored together with it, when a queued fire may be dropped, and which replays of a delivery are allowed.

## Requirements

### Requirement: An acknowledged delivery is stored with its fires

The platform SHALL store a webhook delivery, the outcome of each trigger that heard it and every fire it queues as one unit. It MUST answer 2xx only after that unit is stored. When it cannot be stored, the platform MUST answer 500 and keep no part of it, so the sender's retry is handled as a first arrival.

#### Scenario: The delivery matches a trigger
- **WHEN** a signed delivery that matches one trigger arrives
- **THEN** the delivery and one waiting fire are stored, and the sender gets 202

#### Scenario: The database fails during the fan-out
- **WHEN** storing the fires of a delivery fails
- **THEN** the sender gets 500, and the delivery is not in the history

#### Scenario: The sender retries after the failure
- **WHEN** the sender sends the same delivery again after a 500
- **THEN** the sender gets 202, and the matching trigger fires once, whether or not it ignores repeats

#### Scenario: One trigger's fire cannot be stored
- **WHEN** a delivery matches two triggers and only one of the two fires is refused by the database
- **THEN** the delivery is stored, one fire waits, and the other trigger's outcome is `dropped` with the reason

#### Scenario: A repeat of a handled delivery
- **WHEN** the sender repeats a delivery that was stored
- **THEN** the sender gets 200 with the status `duplicate`, and only triggers that do not ignore repeats fire again

#### Scenario: Nothing listens
- **WHEN** a signed delivery arrives that no trigger listens for
- **THEN** the delivery is stored with no fire, and the sender gets 202

### Requirement: A manual fire is recorded and admitted as one unit

The platform SHALL store a manual fire's delivery together with the fire it queues or the outcome that refuses it. When they cannot be stored, it MUST answer with an error and keep neither.

#### Scenario: The fire cannot be queued
- **WHEN** a manual trigger is fired and its fire cannot be stored
- **THEN** the caller gets an error and the trigger has no new delivery

### Requirement: A payload may hold any JSON text

The platform SHALL queue a fire whatever characters the payload's strings hold. It MUST remove NUL characters from the values it stores.

#### Scenario: A NUL character in a field
- **WHEN** a delivery whose comment holds an escaped NUL character matches a trigger
- **THEN** the fire is queued, and the prompt holds the comment without that character

### Requirement: A waiting fire is dropped only for a reason of its trigger

The platform SHALL drop a waiting fire only when its trigger was deleted or disabled, lost its source, or displaced the fire. It MUST keep the fire waiting when the trigger cannot be read.

#### Scenario: The trigger cannot be read for a moment
- **WHEN** a worker takes a fire and reading its trigger fails
- **THEN** the fire has no outcome yet, and a later attempt starts its run

#### Scenario: The trigger was deleted
- **WHEN** a worker takes a fire whose trigger does not exist
- **THEN** the fire leaves the queue with the outcome `dropped`

### Requirement: Only a person's replays count toward the replay limit

The platform SHALL allow 10 replays of a delivery. A repeat that the sender sent MUST NOT count.

#### Scenario: The sender retried many times
- **WHEN** a sender repeated a delivery 10 times and a person replays it
- **THEN** the replay is recorded and fanned out

#### Scenario: The limit is reached
- **WHEN** a person replays a delivery for the eleventh time
- **THEN** the platform answers 400 and records nothing
