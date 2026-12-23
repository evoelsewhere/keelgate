# model-gateway-keys Specification

## Purpose

How a person manages API keys, reads why a request failed and sets up a coding tool to use the gateway.

## Requirements

### Requirement: Key list

The API keys page SHALL list each key's name, status, permissions, requests, last use and expiry, and SHALL say when an active key expires within 14 days.

#### Scenario: Key about to expire

- **WHEN** a key expires in 5 days
- **THEN** its status reads "Expires in 5 days"

#### Scenario: Revoke

- **WHEN** a person chooses "Revoke key"
- **THEN** the console names the key, says that it cannot be undone, and asks for confirmation

### Requirement: Read a failed request

The Logs page SHALL show the result of each request in words, and the request's dialog SHALL start with the result and the error.

#### Scenario: Provider error

- **WHEN** a person opens a request that failed at the provider
- **THEN** the dialog first says what failed, with the error code and message

### Requirement: Log columns fit

At 1280 px the default log columns SHALL show the model and key names in full for names of up to 28 characters.

#### Scenario: More detail

- **WHEN** a person turns on "Provider model" in the columns menu
- **THEN** the column appears and stays after a reload

### Requirement: Set up a tool

The Setup page SHALL lead a person from creating a key to a configured tool, with every command ready to copy.

#### Scenario: No permission to create keys

- **WHEN** the person may not create keys
- **THEN** the first step says who can, and the other steps stay readable
