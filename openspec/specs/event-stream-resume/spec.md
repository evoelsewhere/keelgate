# event-stream-resume Specification

## Purpose

Defines where an event stream continues after its connection dropped.

## Requirements

### Requirement: A reader can resume before its first event

An event stream that starts at the current end of the log SHALL send its position as an id before any event. A reader that drops and resumes with this id MUST receive every matching event since, or be told to load its state again.

#### Scenario: A drop before the first event
- **WHEN** a reader of `/v1/events/stream` drops before it received an event, an event is recorded, and the reader resumes with the last id it got
- **THEN** it receives that event

#### Scenario: The run list
- **WHEN** a reader of `/api/v1/runs/stream` drops before its first change and resumes with the last id it got
- **THEN** it receives the changes since, or `reset`

### Requirement: The run feed skips no run change

`keelgate-agents` SHALL open its feed of run events again at the position where it dropped, also when it had not received an event.

#### Scenario: The events service restarts on a quiet install
- **WHEN** the feed drops before its first event and a run changes before it is open again
- **THEN** the open run lists receive the change
