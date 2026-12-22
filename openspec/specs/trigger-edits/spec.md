# trigger-edits Specification

## Purpose

Defines what happens when a trigger or a webhook source is edited by several requests at the same time.

## Requirements

### Requirement: An edit keeps the edits of others

The triggers service SHALL change only what a request names. A value that another request stored in the meantime MUST stay.

#### Scenario: A rename and a new filter at once
- **WHEN** one request renames a trigger while another adds a filter
- **THEN** the trigger has the new name and the filter

#### Scenario: A new secret while the source is turned off
- **WHEN** one request rotates the secret of a source while another turns the source off
- **THEN** the source is off, and only the new secret is accepted when it is on again

### Requirement: An edit that cannot land says so

The triggers service SHALL answer 409 when an edit met a changed row three times. It MUST leave the row as it is.

#### Scenario: Constant changes
- **WHEN** the row changes during each of the three attempts
- **THEN** the answer is 409, and nothing of the request is stored
