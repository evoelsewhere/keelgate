# events Specification

## Purpose

The Events page: who did what and when, in words, in a live list that holds still while it is read.

## Requirements

### Requirement: Read who did what

Each event SHALL show when it happened, what happened in words, who caused it, and the resource with its kind.

#### Scenario: Caused by another event

- **WHEN** an event was caused by another
- **THEN** its row says so and leads to the cause

#### Scenario: Technical type

- **WHEN** a person searches for `policy.grant.updated`
- **THEN** the events of that type are found

### Requirement: Live list that holds still

The list SHALL add new events while live, and SHALL NOT move rows while the person has scrolled down or paused.

#### Scenario: New events while reading

- **WHEN** events arrive while the person has scrolled down
- **THEN** the page offers "3 new events" and does not move the rows

#### Scenario: Connection lost

- **WHEN** the live connection is lost
- **THEN** the page says that it is reconnecting and keeps the list

### Requirement: An open stream does not keep an old scope

`GET /v1/events/stream` SHALL end after 60 minutes at the latest. A client reconnects with `Last-Event-ID`, its access is checked again, and no event is lost.

#### Scenario: The scope is removed
- **WHEN** `events:read` is removed from a caller with an open stream
- **THEN** the stream ends within 60 minutes and the reconnect answers 403

### Requirement: What changed

The event dialog SHALL show changed fields with their new values in readable form, and the raw event on request.

#### Scenario: Budget changed

- **WHEN** a grant's budget changed to 60 dollars a month
- **THEN** the dialog reads "$60.00 a month" and the raw value is in the raw event
