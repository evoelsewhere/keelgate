# mcp-gateway Specification

## Purpose

What the MCP server pages of the portal show and let people do: find a server, see its health, read its tools and scopes, and build a configuration for a client.

## Requirements

### Requirement: Find a server

The list SHALL show each server's name, description, health in words, number of tools, and whether it acts as itself or for the caller.

#### Scenario: Stale server

- **WHEN** a server has not synced in time
- **THEN** its row reads "Stale" with the time of the last sync

### Requirement: Build a client configuration

A person SHALL be able to choose several servers and copy one configuration for their client.

#### Scenario: Choose two servers

- **WHEN** the person activates "Build client config" and chooses two servers
- **THEN** the page shows "2 servers chosen" and the configuration lists both

#### Scenario: Leave the mode

- **WHEN** the person cancels
- **THEN** the checkboxes and the choice are gone

### Requirement: Read the tools

A server's page SHALL list its tools by group with name and description readable without wrapping scope strings, and SHALL give each tool's scope on request.

#### Scenario: Copy a scope

- **WHEN** a person opens a tool and activates copy
- **THEN** its full scope is copied

#### Scenario: No tools

- **WHEN** a server has reported no tools
- **THEN** the page says so with the time of the last try

### Requirement: Connect a client

The page SHALL give a configuration for each supported client that can be read and copied whole at every width.

#### Scenario: Phone

- **WHEN** the page is 375 px wide
- **THEN** the code scrolls inside its block and the page does not scroll sideways
