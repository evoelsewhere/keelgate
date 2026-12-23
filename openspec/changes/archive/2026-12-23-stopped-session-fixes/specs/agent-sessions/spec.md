# Spec Delta

## ADDED Requirements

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
