# sign-in Specification

## Purpose

How the portal pages outside the app shell look and behave: sign-in, the auth callback, the tenant choice and the consent page of the MCP authorization. A person can tell who asks for access, what went wrong and what to do next, on any screen width.

## Requirements

### Requirement: Fits every width

Every sign-in and consent page SHALL be readable without sideways scrolling from 320 px.

#### Scenario: Consent on a phone

- **WHEN** the consent page opens at 375 px with a long email, server address and scopes
- **THEN** nothing is cut or covered, and both decisions are reachable by scrolling down

### Requirement: Understand the consent

The consent page SHALL name the client, the account and tenant it will act as, the tools it will be able to call, and how long the access lasts, before the decision.

#### Scenario: Some tools not granted

- **WHEN** the person holds one of two tools
- **THEN** the page lists the one tool, and says that one more is not available to the person

#### Scenario: Nothing to grant

- **WHEN** the person holds none of the tools
- **THEN** the page says that the client would get no tool, and "Allow access" is not the primary action

#### Scenario: Deny

- **WHEN** the person chooses "Cancel"
- **THEN** the client is refused as today

### Requirement: Say what failed

A failed sign-in or tenant switch SHALL say what happened and offer the step that can solve it.

#### Scenario: Unknown organisation

- **WHEN** no organisation matches the email's domain
- **THEN** the message is tied to the field, says so, and keeps the email

#### Scenario: Switch refused

- **WHEN** the switch to a tenant is refused
- **THEN** the page says that the person is still signed in to the previous tenant, when that is the case, and offers to go back to it
