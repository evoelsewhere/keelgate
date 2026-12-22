# run-event-stream Specification

## Purpose

Defines what a reader of a run's live events receives, how a reader that lost its connection continues, and when the platform ends a stream.

## Requirements

### Requirement: A stream delivers every recorded event or ends

The platform SHALL send each recorded event of a run to every open stream of that run, in the order of its sequence number. When a stream cannot take a recorded event, the platform MUST close it. It MAY leave out events that are not recorded.

#### Scenario: A slow reader
- **WHEN** a reader falls behind and a recorded event does not fit its buffer
- **THEN** the stream ends after the events it already holds

#### Scenario: The reader resumes
- **WHEN** that reader connects again with the id of the last event it got
- **THEN** it receives every recorded event after that id, once

#### Scenario: Two events at once
- **WHEN** two recorded events of a run are pushed at the same time
- **THEN** every stream receives the one with the lower sequence number first

#### Scenario: Another reader keeps up
- **WHEN** one of two readers of a run is closed for falling behind
- **THEN** the other one receives every event without a break

#### Scenario: Only text pieces do not fit
- **WHEN** a reader falls behind and only text pieces do not fit
- **THEN** the stream stays open, and the recorded text that follows is complete

### Requirement: Recorded text replaces its pieces

The platform SHALL send the recorded text of a paragraph on live and resumed streams alike. The chat page MUST show that text in place of the pieces it streamed for the paragraph.

#### Scenario: A turn without an interruption
- **WHEN** the pieces of a paragraph are followed by its recorded text
- **THEN** the page shows the paragraph once

#### Scenario: A message in the middle of a paragraph
- **WHEN** a person sends a message while text is streamed
- **THEN** the stream carries the pieces so far, their recorded text and the message, in this order

#### Scenario: A reconnect in the middle of a turn
- **WHEN** the connection is lost after some pieces and the recorded paragraph arrives after the resume
- **THEN** the page shows the whole paragraph once

#### Scenario: A reconnect during the last answer
- **WHEN** the connection is lost after "The answer" and the turn completes with "The answer is 42."
- **THEN** the page shows "The answer is 42."

### Requirement: A stream ends with the access of its reader

The platform SHALL end a stream when the reader's token expires, within one heartbeat of its revocation, and one hour after it opened. It MUST send a comment on a quiet stream every 30 seconds.

#### Scenario: The token expires
- **WHEN** the token of an open stream expires
- **THEN** the stream ends

#### Scenario: The token is revoked
- **WHEN** the token of an open stream is revoked
- **THEN** the stream ends at the next heartbeat

#### Scenario: A quiet run
- **WHEN** a run records nothing for five minutes
- **THEN** the stream stays open

### Requirement: An event type is a plain name

The platform SHALL accept a pushed event only when its type has 1 to 64 characters from `a` to `z`, `0` to `9` and `_`. It MUST answer 400 to any other and neither record nor send it.

#### Scenario: A type with a line break
- **WHEN** a session-manager pushes an event whose type holds a line break
- **THEN** it gets 400, and no stream receives anything

#### Scenario: A type the platform does not know
- **WHEN** a session-manager pushes `tool_progress`
- **THEN** the event is accepted and sent to the open streams
