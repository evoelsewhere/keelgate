# profile Specification

## Purpose

What the profile page shows a signed-in person: their linked accounts, permissions, API keys and this session.

## Requirements

### Requirement: Link an account

The profile SHALL say what linking an account does, show each system's state, and let the person link or unlink it.

#### Scenario: Matched by email

- **WHEN** an account was matched by email and not linked
- **THEN** the row says so and offers to link it

#### Scenario: Unlink

- **WHEN** the person activates "Unlink"
- **THEN** the console says what stops working and asks for confirmation

### Requirement: My permissions

The profile SHALL list the person's permissions by resource with the role or grant they come from.

#### Scenario: Part unavailable

- **WHEN** the permissions do not load
- **THEN** only that section says so, with "Try again"

### Requirement: My keys

The profile SHALL show the person's keys that are not revoked, with their state and expiry, and lead to the page that manages them.

#### Scenario: Expired key

- **WHEN** a key is expired
- **THEN** it reads "Expired" with the date
