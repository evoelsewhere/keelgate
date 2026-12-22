# model-gateway-models Specification

## Purpose

How a person compares model prices, copies a model id, sees which models are unavailable and keeps the catalog.

## Requirements

### Requirement: Compare prices

Model prices SHALL be shown per million tokens with the unit named once, input before output, and enough decimals to tell two prices apart.

#### Scenario: Cheap and expensive models

- **WHEN** one model costs $0.0375 and another $15 per million input tokens
- **THEN** they read "$0.0375" and "$15.00", aligned on the right

#### Scenario: Price not known

- **WHEN** a price is not known
- **THEN** the cell says "Unknown" and never "$0.00"

### Requirement: Copy a model id

A person SHALL be able to copy a model's id from its row and from its dialog.

#### Scenario: Copy from the list

- **WHEN** the person activates copy on a row
- **THEN** the full id is copied, the control confirms it, and the dialog does not open

### Requirement: Unavailable models stand out

The list SHALL name a model's status only when it cannot be called.

#### Scenario: Unavailable model

- **WHEN** a model is unavailable
- **THEN** its row says "Unavailable", and the filter for availability finds it

### Requirement: Catalog actions

The Catalog SHALL offer "New virtual model" as its primary action on the Virtual models tab, and SHALL show when prices were last synced and whether that failed.

#### Scenario: Sync failed

- **WHEN** the last price sync failed
- **THEN** the page says so with the time of the last good sync
