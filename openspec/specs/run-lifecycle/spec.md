# run-lifecycle Specification

## Purpose

Defines how long a run may wait, be idle or be silent before the platform ends it, in which order waiting runs are tried, and what happens to a run whose message does not reach its agent.

## Requirements

### Requirement: An idle run ends on its own idle timeout

The platform SHALL leave an idle run open for the idle timeout its agent or trigger set. It MUST end an idle run on its own only when the run's instance is gone, or when the run has been idle for longer than the longest idle timeout an agent can set plus the stale window.

#### Scenario: An agent with a long idle timeout
- **WHEN** an agent has an idle timeout of 2 hours and one of its runs has been idle for 1 hour
- **THEN** the run stays `idle` and still takes a message

#### Scenario: An idle run whose session never ended it
- **WHEN** a run has been idle for more than 24 hours and 30 minutes
- **THEN** the platform sets it to `completed` and removes its sandbox

### Requirement: A run with work alive is not silent

The platform SHALL fail an active run that records no events for the silence timeout, 15 minutes by default, unless its work is known to be alive: a tool reports progress, or its instance reports subagents or background tasks in flight. When it ends a silent run it MUST close the run's session.

#### Scenario: A long background command
- **WHEN** an agent ends its turn and a background command runs for 20 minutes
- **THEN** the run stays `active`

#### Scenario: Nothing vouches for the run
- **WHEN** an active run records no event and reports no work for 15 minutes
- **THEN** the run is `failed` with `run_stalled` and its session is closed

### Requirement: A queued run waits without a time limit

The platform SHALL NOT fail a queued run because it waited for its agent's concurrency total or for memory. It MUST fail a run that was recorded and never queued once the stale window has passed.

#### Scenario: The agent is at its total
- **WHEN** a run has waited for 1 hour because its agent is at its concurrency total
- **THEN** the run is still `pending`, and it starts after another run of the agent ends

#### Scenario: The run was never queued
- **WHEN** a run was recorded but never queued, and the stale window has passed
- **THEN** the platform sets it to `failed` with the code `run_stalled`

### Requirement: A start that keeps failing ends the run

The platform SHALL count the attempts to start a run that fail for a reason a retry could cure, and MUST set the run `failed` with `start_failed` and a reason a person can act on after 10 of them. It MUST wait longer after each failure, up to 60 seconds. A wait for memory or for the agent's concurrency total MUST NOT count, and neither does an attempt that a shutdown of the platform cut short.

The creation of a session MUST have its own limit, longer than the 5 minutes its instance gives it.

#### Scenario: An instance keeps refusing for now
- **WHEN** the run's instance answers that it is unavailable on every attempt
- **THEN** the run is `failed` after 10 attempts, and its events name the step that failed

#### Scenario: A slow session
- **WHEN** a session takes 4 minutes to start
- **THEN** the run becomes `active`

#### Scenario: Full instances
- **WHEN** a run is tried 100 times while its agent has no instance with memory to spare
- **THEN** the run is still `pending`

### Requirement: A run has at most one live session

When the creation of a session fails and the platform cannot close it, the platform MUST NOT start the run on another instance while that instance is there. A request that never reached the instance, and one the instance refused, leave no session.

#### Scenario: The network fails during a start
- **WHEN** the answer to a session creation is lost and the session cannot be closed
- **THEN** the run is tried again on the same instance only, and becomes `active` or fails after 10 attempts

#### Scenario: The instance is removed
- **WHEN** the instance of such a run is gone
- **THEN** the run is started on another instance

### Requirement: Waiting runs are tried in the order they became due

The scheduler SHALL try due runs in the order of the time they became due, and runs due at the same time in the order they were created. A run that could not start MUST go behind the runs that are already due.

#### Scenario: Older runs cannot start
- **WHEN** more runs of one agent than there are free slots cannot start, and a run of another agent becomes due
- **THEN** the run of the other agent is tried within the next two rounds

#### Scenario: Nothing is held back
- **WHEN** two runs become due at the same time
- **THEN** the one created first is tried first

### Requirement: A message that does not reach the agent leaves the run usable

When the agent does not take a message sent to an idle run, the platform SHALL return an error to the sender and set the run back to `idle`. When the agent answers that it has no session for the run, the platform MUST end the run and answer 409.

#### Scenario: The agent cannot take the message now
- **WHEN** a message is sent to an idle run and its instance answers with an error
- **THEN** the sender gets an error, the run is `idle`, and a second message can be sent

#### Scenario: The answer was lost and the turn is under way
- **WHEN** a message is sent to an idle run, the answer times out and the agent's output for it has arrived
- **THEN** the sender gets an error and the run stays `active`

#### Scenario: The session has just closed
- **WHEN** a message is sent to an idle run and its instance answers that the session does not exist
- **THEN** the sender gets 409 and the run is `completed`

#### Scenario: The run was already active
- **WHEN** a message to an active run fails
- **THEN** the sender gets an error and the run stays `active`

#### Scenario: The instance is gone
- **WHEN** a message is sent to a run whose instance no longer exists
- **THEN** the sender gets 409 and the run ends as it does for a lost instance
