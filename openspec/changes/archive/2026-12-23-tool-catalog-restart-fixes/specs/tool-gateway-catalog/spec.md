# Spec Delta

## ADDED Requirements

### Requirement: A restart keeps the tools of a server that is down

The tool gateway SHALL keep the catalog rows of a listed server that has not answered since the gateway started. It MUST NOT delete rows before it has read the list of servers.

#### Scenario: A server is down during the restart
- **WHEN** the gateway restarts while a listed server does not answer
- **THEN** its tools stay in the catalog and in `tools/list`, shown as stale

#### Scenario: A server was removed while the gateway was stopped
- **WHEN** the gateway starts and a server is no longer listed
- **THEN** its rows are deleted

#### Scenario: A server answers with no tools
- **WHEN** a server answers after the restart and offers no tools
- **THEN** its rows are deleted

#### Scenario: The list of servers cannot be read
- **WHEN** the gateway starts and the list of servers was not read yet
- **THEN** the catalog stays as it is
