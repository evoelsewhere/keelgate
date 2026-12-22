# agent-sessions Specification

## Purpose

Defines how the session-manager starts and ends the sessions of an instance, and how the state and the events of a session reach the platform.

## Requirements

### Requirement: Sessions of one instance do not wait for each other

The session-manager SHALL take messages, stops and closes for a session while another session starts. A start MUST end with an error when the agent is not ready within 5 minutes.

#### Scenario: Another session starts slowly
- **WHEN** one session takes 30 seconds to start and a message arrives for another session
- **THEN** the message is delivered at once

#### Scenario: The agent never becomes ready
- **WHEN** an agent process does not open its session within 5 minutes
- **THEN** the process is ended, the start fails, and the instance holds no session for the run

#### Scenario: The run is closed during its start
- **WHEN** a session is closed while it starts
- **THEN** the start stops, its process ends, and the close returns

#### Scenario: The same run is started twice
- **WHEN** a second start for a run arrives while the first is in progress
- **THEN** it waits for the first, and is refused as existing when the first succeeds

### Requirement: The end of a session ends its run

The platform SHALL accept the end of a run from its session whether the run is `active` or `idle`. It MUST accept a state report that repeats the state the run already has. It MUST refuse a report for a run that has ended in another state.

#### Scenario: The idle report was lost
- **WHEN** the report that a run is idle was lost and its session then ends after the idle timeout
- **THEN** the run is `completed`

#### Scenario: A report is repeated
- **WHEN** the session reports the same state change twice
- **THEN** both reports succeed and the change is recorded once

#### Scenario: The run was terminated
- **WHEN** a person terminated the run and its session reports that it completed
- **THEN** the report is refused and the run stays `terminated`

### Requirement: Reports survive a restart of the platform service

The session-manager SHALL repeat a state report or a recorded event that keelgate-agents could not take, in order, for up to 2 minutes. It MUST NOT repeat one that keelgate-agents refused, or an event whose request may already have been handled.

#### Scenario: keelgate-agents restarts
- **WHEN** keelgate-agents is away for 30 seconds while an agent works
- **THEN** the run's recorded events and its state are complete afterwards, in the order they happened

#### Scenario: keelgate-agents stays away
- **WHEN** keelgate-agents has been away for more than 2 minutes
- **THEN** each further report is tried once and logged when it fails, until one succeeds

#### Scenario: The report is refused
- **WHEN** keelgate-agents answers a report with a 4xx status
- **THEN** the report is not repeated

### Requirement: A closed session is not resumed

The session-manager SHALL NOT resume a session after a user stop when the session was closed. It MUST report the end of the run.

#### Scenario: The drain deadline ends during a stop
- **WHEN** an instance reaches its drain deadline while a run's turn is being stopped
- **THEN** the run ends as `failed` and no new agent process starts

### Requirement: A taken message is not lost to the idle timeout

The session-manager SHALL keep a session open when it took a message before the session closed. When the session is already closing, it MUST refuse the message as one for a session that does not exist.

#### Scenario: The idle time ends as a message arrives
- **WHEN** a session takes a message and its idle time ends at the same moment
- **THEN** the session stays open and the agent works on the message

### Requirement: The reason of a stop is the one that stopped the turn

The session manager SHALL record a stop with the reason `guardrail` only when the loop guard stopped that turn. It MUST NOT record a loop error for a turn that had already ended.

#### Scenario: The turn ended before the pause
- **WHEN** the loop guard decides to pause and no turn is in flight, and a person stops a later turn
- **THEN** the later stop is recorded as the person's, and no loop error is recorded

### Requirement: A session that cannot continue after a stop ends its run

The session manager SHALL report the end of a run as failed, with a reason a person can read, when its session ended on a stop and no session took over.

#### Scenario: The harness does not start again
- **WHEN** a turn is stopped, the harness exits and starting it again fails
- **THEN** the run ends as failed and says that the agent could not continue

#### Scenario: A stop before the harness had a session
- **WHEN** a turn is stopped before the harness opened its session, and the harness exits
- **THEN** the run ends as failed and does not stay idle
