# policy-freshness Specification

## Purpose

Defines how soon a new grant counts at the gateways and the enforcement proxy, which decide on a copy of the policy, and how often they may ask the policy service for a newer one.

## Requirements

### Requirement: A new grant counts at once

An enforcement point SHALL NOT refuse a request for a missing grant on the basis of a policy bundle that was last confirmed more than one second ago, unless the policy service cannot confirm it in time.

#### Scenario: First run of a new agent
- **WHEN** a run starts right after its agent was created
- **THEN** its session sees the agent's MCP tools, and its model call is accepted

#### Scenario: New personal access token
- **WHEN** a person uses a personal access token right after its creation
- **THEN** a call within its scopes is accepted

#### Scenario: Token with a new scope
- **WHEN** a person is granted a scope and creates a personal access token with it at once
- **THEN** the token is created

#### Scenario: No such grant
- **WHEN** a request needs a scope that nobody granted
- **THEN** it is refused

### Requirement: Refusals do not load the policy service

An enforcement point SHALL ask the policy service for one tenant at most once per second because of refusals. A failed attempt MUST count.

#### Scenario: Many refused requests
- **WHEN** 100 requests of a tenant are refused within one second
- **THEN** the policy service gets at most one request for them, and at most one more in the next second

#### Scenario: Policy service away
- **WHEN** the policy service does not answer
- **THEN** the request is refused after at most 2 seconds, and an error is logged

### Requirement: An unchanged bundle is not downloaded again

An enforcement point SHALL send the revision of its bundle with each poll, and keep the bundle when the answer is 304.

#### Scenario: Poll without a change
- **WHEN** an enforcement point polls and no grant, role or route changed
- **THEN** the answer has no body, and nothing is compiled
