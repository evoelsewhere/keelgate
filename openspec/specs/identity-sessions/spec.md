# identity-sessions Specification

## Purpose

Defines how a person's session is renewed, and what happens to it when the renewal fails.

## Requirements

### Requirement: A failed renewal keeps the session

The identity service SHALL revoke the old refresh token and store the new session and its refresh token in one transaction.

#### Scenario: The write fails
- **WHEN** a renewal fails because the new session cannot be stored
- **THEN** the same refresh token works on the next attempt

#### Scenario: Two renewals at once
- **WHEN** two requests renew with the same refresh token
- **THEN** exactly one of them gets a new session
