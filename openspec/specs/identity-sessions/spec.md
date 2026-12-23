# identity-sessions Specification

## Purpose

Defines how a person's session is renewed, and what happens to it when the renewal fails.

## Requirements

### Requirement: Signing out ends every renewal of the session

The identity service SHALL keep the sessions that were renewed or switched from one sign-in in one family. Revoking an access token, or a refresh token that a renewal already replaced, MUST revoke the whole family: its sessions, refresh tokens and unexpired access tokens. A renewal running at the same time MUST NOT leave a session alive. Other sign-ins of the person are not affected.

#### Scenario: One tab renews while another signs out
- **WHEN** a tab renews the session and another signs out with the old cookie
- **THEN** the renewed refresh token is refused and the renewed access token answers 401

### Requirement: A failed renewal keeps the session

The identity service SHALL revoke the old refresh token and store the new session and its refresh token in one transaction.

#### Scenario: The write fails
- **WHEN** a renewal fails because the new session cannot be stored
- **THEN** the same refresh token works on the next attempt

#### Scenario: Two renewals at once
- **WHEN** two requests renew with the same refresh token
- **THEN** exactly one of them gets a new session
