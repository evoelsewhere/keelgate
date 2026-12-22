# tool-gateway-catalog Specification

## Purpose

Defines how the tools of MCP servers reach the catalog, what happens when one server or one tool is bad, and how large a tool call may be.

## Requirements

### Requirement: One server cannot stop the catalog

The publisher SHALL store the tools of each server on their own. When it cannot store one server's tools, it MUST keep that server's earlier tools and store those of every other server.

#### Scenario: One server's tools cannot be stored
- **WHEN** the database refuses the tools of a server of tenant `evil`
- **THEN** the new tools of tenant `acme` are in the catalog, and the server of `evil` keeps its earlier tools

### Requirement: Bad tool text is cleaned

The publisher SHALL remove NUL characters from tool descriptions and input schemas before it stores or registers them. It MUST leave out a tool whose name repeats an earlier one of the same server, holds a NUL character or is longer than 256 bytes, or whose input schema is not valid JSON, and log a warning.

#### Scenario: NUL in a description
- **WHEN** a server offers a tool whose description holds a NUL character
- **THEN** the tool is in the catalog without that character, and the scope registration succeeds

#### Scenario: Escaped NUL in a schema
- **WHEN** a tool's input schema holds `\u0000`
- **THEN** the tool is in the catalog and its schema is valid JSON without that character

#### Scenario: Repeated name
- **WHEN** a server lists the tool `search` twice
- **THEN** the catalog holds the first one, and the log has a warning that names the server and the tool

#### Scenario: Long description
- **WHEN** the description limit falls inside a character
- **THEN** the stored description ends before that character

### Requirement: A failed server is asked again

The publisher SHALL ask a server again on the retry delay when its last attempt failed. This MUST also hold for a server with no interval.

#### Scenario: Failure during a reload
- **WHEN** a server with `reintrospectIntervalSeconds: 0` answered once, and fails during a reload
- **THEN** the publisher asks it again after the retry delay, and the server is no longer degraded once it answers

### Requirement: A failing server becomes stale

The catalog SHALL keep the time of the last successful answer for the tools of a server that does not answer.

#### Scenario: Server down for longer than its freshness
- **WHEN** a server has not answered for longer than the catalog treats as fresh
- **THEN** the catalog reports the server as not healthy, and its tools stay listed

### Requirement: A tool call has a size limit

The tool gateway SHALL refuse a call to `/v1/mcp/{server}` whose body is larger than 10 MiB with status 413.

#### Scenario: Oversized call
- **WHEN** a client sends a body of 11 MiB
- **THEN** the answer is 413 and no MCP server is called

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
