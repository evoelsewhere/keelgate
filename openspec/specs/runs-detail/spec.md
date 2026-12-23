# runs-detail Specification

## Purpose

How the page of one run looks and behaves: what the agent is doing, what it needs from the person, how the run ended and what to do next, on a phone as well as on a wide screen.

## Requirements

### Requirement: State first

The run page SHALL show the run's state in words directly under its title, with the agent, the time and the spend.

#### Scenario: Stopped by a budget

- **WHEN** a run stopped at its budget
- **THEN** the page says which budget is spent and when it resets, and offers "Raise budget" only to people who may change it

### Requirement: Waiting for a reply

A run that waits for a message SHALL say so at the composer.

#### Scenario: Open a waiting run

- **WHEN** a person who may reply opens a waiting run
- **THEN** the composer reads "Code Reviewer is waiting for your reply"

#### Scenario: Not allowed to reply

- **WHEN** the person may not send messages to the run
- **THEN** the composer is disabled and says why

### Requirement: Room for the thread on a phone

At 375 x 812 the thread SHALL have at least 400 px of height while the composer is not in use.

#### Scenario: Scroll the thread

- **WHEN** a person scrolls into the thread on a phone
- **THEN** the header shows one title line and the state, and the full title returns at the top

### Requirement: Start again

An ended run SHALL offer "New run", which opens a new run with the same agent chosen.

#### Scenario: New run from an ended run

- **WHEN** the person activates "New run"
- **THEN** the chat page opens with that agent selected
