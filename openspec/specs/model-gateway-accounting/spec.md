# model-gateway-accounting Specification

## Purpose

Defines which model calls are recorded and charged, what is charged when a call does not finish, and how the budget counters follow the usage log.

## Requirements

### Requirement: Every call that reached a provider is recorded

The gateway SHALL write a usage record for each call that reached a provider, and SHALL add its cost to the budget counters. It MUST do so when the client has left.

#### Scenario: The client leaves as the answer arrives
- **WHEN** a provider finishes a call and the client has closed the connection
- **THEN** the usage record holds the tokens and the cost, and the budget counters grow by that cost

#### Scenario: The provider refuses the call
- **WHEN** a provider answers with an error before any output
- **THEN** the record has the status `provider_error` and no cost

### Requirement: An unfinished stream is charged

The gateway SHALL charge a stream that ended early for the tokens received up to that point. It MUST use the provider's counts where it has them, and an estimate from the text otherwise.

#### Scenario: The provider reported the prompt
- **WHEN** a client leaves a messages stream after the provider reported 1000 prompt tokens
- **THEN** the record has the status `canceled` and 1000 prompt tokens, and the budget counters grow

#### Scenario: The provider reported nothing yet
- **WHEN** a client leaves a chat stream after 400 bytes of text and before the usage chunk
- **THEN** the record holds about 100 completion tokens and an estimate of the prompt, and the budget counters grow

#### Scenario: The provider breaks off
- **WHEN** a provider's connection fails after part of the answer
- **THEN** the record has the status `provider_error` and the tokens received

### Requirement: Budget counters follow the usage log

The gateway SHALL fill a missing budget counter from the usage log, and MUST NOT let a counter differ from the log for more than ten minutes.

#### Scenario: Redis lost its data
- **WHEN** a person has spent 500 dollars this month, the counters are lost, and the person spends 1 dollar more
- **THEN** the next budget check sees 501 dollars

#### Scenario: Redis was away
- **WHEN** 100 dollars were spent while Redis was unreachable
- **THEN** the budget check includes them at most ten minutes after Redis answers again

#### Scenario: A budget is added later
- **WHEN** an admin sets a monthly budget in the middle of the month
- **THEN** the check counts the spend since the start of the month

### Requirement: A stored provider message is valid text

The gateway SHALL store the provider's error message as valid UTF-8 without NUL characters, cut to its limit between characters.

#### Scenario: A long message
- **WHEN** a provider's message is longer than the limit and has a multi-byte character at the cut
- **THEN** the stored message ends before that character
