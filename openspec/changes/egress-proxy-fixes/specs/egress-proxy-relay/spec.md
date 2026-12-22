# Spec Delta

## Purpose

Defines how the egress proxy passes traffic, answers and credentials between a sandbox and the outside system.

## ADDED Requirements

### Requirement: An active tunnel stays open

The proxy SHALL close a tunnel for idleness only when neither direction has carried data for the idle time.

#### Scenario: Long download
- **WHEN** data flows from the outside system for longer than the idle time and the sandbox sends nothing
- **THEN** both directions stay open

#### Scenario: Silent tunnel
- **WHEN** neither side sends for the idle time
- **THEN** the proxy closes the tunnel

### Requirement: Answers without a body are framed as such

The proxy SHALL send no body and no `Transfer-Encoding` for answers to `HEAD` and for the statuses 1xx, 204 and 304. It MUST keep the `Content-Length` of an answer to `HEAD`.

#### Scenario: HEAD
- **WHEN** a sandbox sends `HEAD` and the outside system answers with `Content-Length: 1234`
- **THEN** the sandbox receives `Content-Length: 1234` and no body bytes, and the connection serves the next request

### Requirement: A new authority is used after a reload

The proxy SHALL use the certificate authority of the current connection registry for each new upstream connection.

#### Scenario: Request that spans the reload
- **WHEN** a request started before the authority of a connection changed, and finishes after it
- **THEN** the next request trusts the new authority

### Requirement: Kubernetes tokens are cleaned

The proxy SHALL remove white space around a Kubernetes token before it uses it, and SHALL refuse an empty token.

#### Scenario: Trailing line break
- **WHEN** the stored token ends in a line break
- **THEN** the upstream request carries the token without it

#### Scenario: Empty token
- **WHEN** the stored token is empty
- **THEN** the request fails with a credential error and nothing is sent upstream
