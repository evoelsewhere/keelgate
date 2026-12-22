# egress-proxy-identity Specification

## Purpose

Defines how the egress proxy keeps the identity, the platform tokens and the delegations of each container that sends traffic through it.

## Requirements

### Requirement: An address change ends the old identity

The proxy SHALL NOT use an identity that was looked up before the address was removed or bound again.

#### Scenario: The address changes hands during a lookup
- **WHEN** a lookup for an address is in flight, and the address is removed and bound to a new container
- **THEN** the next request from that address is looked up again and gets the identity of the new container

### Requirement: Token fetches outlive the client

The proxy SHALL finish a token or delegation fetch when the client that started it has left. It MUST NOT count the departure as a failure.

#### Scenario: The first client hangs up
- **WHEN** a client hangs up while its container's token is fetched, and a second request of that container follows
- **THEN** the second request succeeds

### Requirement: Delegation entries are bounded

The proxy SHALL drop a delegation entry that has been idle for as long as an idle instance token, and SHALL keep at most 64 entries for each container.

#### Scenario: Invented runs
- **WHEN** a container asks for 5000 different run paths
- **THEN** the proxy holds at most 64 entries for it

#### Scenario: A day later
- **WHEN** no request has used an entry for longer than the idle time
- **THEN** the entry is gone
