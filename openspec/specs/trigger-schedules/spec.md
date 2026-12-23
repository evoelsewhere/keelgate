# trigger-schedules Specification

## Purpose

Defines which minutes of a schedule start a run, which are recorded as missed, and what a trigger that catches up fires after the platform was down.

## Requirements

### Requirement: A due minute fires or leaves a record

For every minute in which a schedule was due during the last hour, the platform SHALL hold one delivery. A minute that did not fire MUST be recorded as `missed`, or fired when the trigger catches up. This holds for a schedule that is due every minute too.

#### Scenario: The platform was down
- **WHEN** the platform comes back after 30 minutes and a trigger is due every 5 minutes
- **THEN** each due minute of the downtime has a `missed` delivery and no run started for it

#### Scenario: A schedule that is due every minute
- **WHEN** the platform comes back after 30 minutes and a trigger is due every minute
- **THEN** each minute of the downtime has a `missed` delivery, and the current minute fires

#### Scenario: The trigger catches up
- **WHEN** the same happens to a trigger with `catch_up` on
- **THEN** the missed minutes fire before the current one

#### Scenario: Storing a tick fails
- **WHEN** a trigger is due and its fire cannot be stored
- **THEN** the minute has no delivery, and the next pass records it as `missed` or fires it when the trigger catches up

### Requirement: A scheduled fire is dated on the schedule's clock

The date and time fields of a scheduled fire SHALL be those of the due minute in the schedule's time zone, the time with its offset.

#### Scenario: A time zone ahead of UTC
- **WHEN** a schedule due at 06:00 in Asia/Ho_Chi_Minh fires on 28 July
- **THEN** `var.date` is 28 July and `var.datetime` is 06:00 with the offset `+07:00`

### Requirement: Daylight saving neither doubles nor drops a fire at a set time

A schedule that names hours of the day SHALL fire once for a time that the autumn change repeats, and at the first moment after the gap for the times that the spring change skips. A schedule whose hour field is `*` or `*/n`, or lists every hour, SHALL fire in each hour that passes.

#### Scenario: The autumn change
- **WHEN** a schedule is due at 01:30 in America/New_York and the clock shows 01:30 twice
- **THEN** it fires the first time only

#### Scenario: The spring change
- **WHEN** a schedule is due at 02:30 in America/New_York and the clock skips from 02:00 to 03:00
- **THEN** it fires at 03:00

#### Scenario: An hourly schedule
- **WHEN** a schedule is due at minute 30 of every hour
- **THEN** it fires in each hour that passes on both days

### Requirement: A suspended organization's schedules are skipped

The platform SHALL record a delivery with the status `skipped` for each due minute of a schedule whose organization is suspended. It MUST NOT fire that minute later, catch-up or not.

#### Scenario: The organization is active again
- **WHEN** a trigger with `catch_up` on was due while its organization was suspended, and the organization is active again
- **THEN** the minutes of the suspension have `skipped` deliveries and start no run

### Requirement: A schedule has no missed minutes from before its last change

The platform SHALL NOT record or fire a minute that lies before the trigger was created or last changed.

#### Scenario: A new schedule
- **WHEN** a trigger that is due every 5 minutes is created with `catch_up` on
- **THEN** it has no delivery and no run until its first due minute

#### Scenario: A schedule that was turned on again
- **WHEN** a trigger that was disabled for an hour is enabled
- **THEN** the minutes in which it was disabled are neither recorded nor fired
