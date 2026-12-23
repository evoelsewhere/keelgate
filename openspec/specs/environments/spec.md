# environments Specification

## Purpose

How a person sees what a sandbox environment can reach, chooses its image, reviews its access and deletes it knowing what that affects.

## Requirements

### Requirement: See what an environment can reach

Each environment SHALL show the hosts and connections it opens, and SHALL say "Any host" when every host is allowed.

#### Scenario: Wildcard

- **WHEN** an environment allows the host `*`
- **THEN** its row reads "Any host" with a warning mark

#### Scenario: Many hosts

- **WHEN** an environment allows eight hosts
- **THEN** the row names the first and says "+7", and the full list is one step away

### Requirement: Choose an image on any screen

The wizard SHALL let a person find and choose an image at 375 px with its name, description and warning readable.

#### Scenario: Image with a warning

- **WHEN** an image runs as root
- **THEN** its option says so in words before it is chosen

### Requirement: Review access

The last step SHALL state in words what agents in the environment can reach.

#### Scenario: Nothing allowed

- **WHEN** no host and no connection is chosen
- **THEN** the review says that agents cannot reach anything outside the sandbox

### Requirement: Delete with its effect known

Deleting an environment SHALL ask for confirmation and name the environment.

#### Scenario: Refused

- **WHEN** the platform refuses because agents use it
- **THEN** the dialog stays open and shows the reason
