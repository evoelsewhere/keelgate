# portal-session Specification

## Purpose

Defines how the portal's server keeps the session of a person, renews it, and calls the services for the browser.

## Requirements

### Requirement: The session shows the person's name as it is

The portal SHALL keep the display name of a person unchanged, in any language.

#### Scenario: A name with accents
- **WHEN** a person named `Trần Thị Ánh` signs in
- **THEN** the session holds exactly that name

### Requirement: Requests at the same time share a renewal

The portal SHALL renew a session once for all requests that carry the same expired session. Each of them MUST be answered as if it had renewed the session itself.

#### Scenario: A tab wakes up
- **WHEN** a page sends several requests after the access token expired
- **THEN** all of them are answered, and the person stays signed in

#### Scenario: The renewal is refused
- **WHEN** the refresh token was revoked
- **THEN** pages lead to the sign-in page, and API calls answer 401

#### Scenario: The renewal fails for a moment
- **WHEN** the identity service does not answer once
- **THEN** a later request tries the renewal again

### Requirement: An API call without a session answers 401

The portal SHALL answer an API call without a valid session with 401 and the usual error body. It MUST NOT redirect it.

#### Scenario: The session ended
- **WHEN** the browser calls `/api/agents/runs` without a session
- **THEN** the answer is 401 with the code `unauthorized`

#### Scenario: A page without a session
- **WHEN** the browser opens `/agents` without a session
- **THEN** it is led to the sign-in page and back to `/agents` after it

### Requirement: An id stays an id

The portal SHALL pass an id from a request to a service as one part of the path.

#### Scenario: An id with a slash
- **WHEN** the browser asks to delete the trigger `../trigger-sources/src-1`
- **THEN** no trigger source is deleted
