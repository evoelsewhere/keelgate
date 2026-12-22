# runs-list Specification

## Purpose

Defines how the Runs page shows what waits for a person, what is running and what failed, and how the list of runs is filtered and kept current.

## Requirements

### Requirement: Run counts filter the list

The Runs page SHALL show four figures: Waiting, Running, Failed and All runs. Each SHALL count all the runs in that state that the person may read, whatever other filters are set, and activating one SHALL filter the list to that state.

#### Scenario: Open the waiting runs

- **WHEN** three runs wait for a message and the person activates "Waiting"
- **THEN** the figure reads 3 and is pressed, the list holds only those runs, and the address keeps the filter

#### Scenario: Counts unavailable

- **WHEN** the counts cannot be read
- **THEN** each figure shows "–" and still filters the list

#### Scenario: A run changes state

- **WHEN** a listed run changes state while the page is open
- **THEN** the figures are read again within 5 seconds

### Requirement: My runs with any state

The page SHALL let a person limit the list to the runs they started, together with any state, agent, source and search.

#### Scenario: My failed runs

- **WHEN** the person selects "Mine" and "Failed"
- **THEN** the request carries both `mine=true` and the failed states

#### Scenario: Older link

- **WHEN** a person opens `/runs?quick=mine`
- **THEN** the page shows their runs in every state

### Requirement: Run rows

Each run SHALL show its state in words with its icon, its title, its agent, what it is about, who started it and when it started.

#### Scenario: Wide screen

- **WHEN** the table fits
- **THEN** status, run, agent, source, started by and started are columns with titles, and a row opens the run

#### Scenario: Phone

- **WHEN** the page is 375 px wide
- **THEN** each row leads with the title on at most two lines, followed by one line with the state, the agent and the time

### Requirement: States of the runs list

The page SHALL keep its header, figures and filters while runs load, fail or match nothing.

#### Scenario: No runs yet

- **WHEN** the person can see no run and no filter is set
- **THEN** the page says "No runs yet" and offers "Start work"

#### Scenario: First page fails

- **WHEN** the runs do not load
- **THEN** the page says "Runs did not load", offers "Try again", and keeps the filters

#### Scenario: Filters match nothing

- **WHEN** no run matches
- **THEN** the page offers "Clear filters", which also clears the search
