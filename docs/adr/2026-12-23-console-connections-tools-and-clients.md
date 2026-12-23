# Console Connections, MCP Servers and OAuth Clients

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** Part 5 of [Console Administration](../prd/console-administration.md) (US-004). Connections, MCP servers and OAuth clients can be created, tested, changed and deleted in the console.

---

## Context

All three are declared in files today. `keelgate apply` checks them and writes `connections.json`, `servers.json` and `oauth-clients.json` to the registry volume, where the egress gateway, the tool gateway and identity read them. The console lists connections and MCP servers and does not show OAuth clients.

[Console Setup](2026-12-23-console-setup.md) brought what this part builds on: the table `console_resources`, the `config-sync` service that projects its rows with the reconciler of `keelgate apply`, the origin of each registry entry, and registry files whose credentials are sealed.

Three things are missing:

*   `config-sync` projects integrations only.
*   The tool gateway holds no key, so it cannot open a sealed credential. A console integration whose tools need a credential header is refused for that reason.
*   A connection to an MCP server on a declared address is not checked against private addresses unless an integration declares it. That is right for a file on the server and wrong for an address typed into a form.

This decision touches *How does it connect?*. *Who is this agent?* and *What can it access?* do not change: an agent still needs `connections:<name>:…` or `mcp:<server>:<tool>:use`.

### Goals

*   Each of the three kinds has a form, a write scope and events.
*   "Test connection" lists the tools of an MCP server before it is saved.
*   An item that an agent uses cannot be deleted.

### Non-Goals

*   MCP servers for every tenant, and `callerIdentity: forward`. Both stay file only, because they send a person's token to the server or change every organization at once.
*   Adapters that belong to an integration (`github_app`, `slack_bot`).
*   A test for a connection. An API has no common request that proves a credential without doing something.

---

## Decision

### 1. Storage and API

The rows live in `console_resources` with the kinds `Connection`, `MCPServer` and `OAuthClient`, and the spec has the form of the declared resource. `keelgate-agents` owns the routes, because it owns the table and knows the agents that use an item.

| Route | Scope |
| --- | --- |
| `GET`, `POST /api/v1/connections`, `PATCH`, `DELETE /api/v1/connections/{name}` | `platform:connections:read`, `platform:connections:write` |
| `GET`, `POST /api/v1/mcp-servers`, `PATCH`, `DELETE /api/v1/mcp-servers/{name}` | `platform:mcp-servers:read`, `platform:mcp-servers:write` |
| `GET`, `POST /api/v1/oauth-clients`, `PATCH`, `DELETE /api/v1/oauth-clients/{name}` | `platform:oauth-clients:read`, `platform:oauth-clients:write` |

*   A list has the items of files and of the console, each with `managed_by`, and never a credential. An item of a file answers a change with 409 `managed_by_resource`.
*   A write carries the version of the row, as for integrations. A credential is write only. It must be entered again when the host or address it is sent to changes, so that a stored credential never goes to a new place.
*   Only `platform-admin` holds the write scopes by default. A tenant with `apiAuthoring: Disabled` refuses the writes.
*   The checks are those of the reconciler, moved to one package that both call, so that a form refuses what the projection would refuse.
*   The name of a connection or MCP server is taken when any item of the tenant holds it, an integration included. A `client_id` is unique in the whole install, because identity looks it up without a tenant. The answer to a taken one does not say who holds it.

### 2. What a form can set

*   **Connection:** the kinds `apikey` (headers with a prefix, the sandbox variable, the Git user) and `kubernetes`. The host, the certificate authority and the credential. A host that conflicts with another connection of the tenant is refused with its name.
*   **MCP server:** the display name, the address, up to the allowed number of credential headers and of plain headers, and how often its tools are read again.
*   **OAuth client:** the client id, the name on the consent page, and the redirect addresses, which are https or loopback and match exactly. It has no secret.

### 3. Projection

`config-sync` projects the three kinds with the existing functions. `oauth-clients.json` gets the origin and the merge that the other files have. Credentials are written sealed for their file.

The tool gateway, in both of its services, gets `KEELGATE_SECRETS_ENCRYPTION_KEY` and opens a sealed file. This removes the limit on console integrations with a credential header.

### 4. Addresses

A console MCP server is reached through the guard that console model providers use: the check runs on the address the socket connects to, private addresses pass only when the operator allows them, and a redirect to another host is refused. The operator's setting is `KEELGATE_ENDPOINTS_ALLOW_PRIVATE`. `KEELGATE_PROVIDERS_ALLOW_PRIVATE`, which came with part 1 and has not been released, is renamed to it, so that one setting covers every address typed into the console.

The egress gateway refuses loopback, link-local and its own networks for every connection, and allows other private addresses, which a declared cluster connection needs. A console connection also needs the setting for those.

### 5. Test connection

`POST /v1/mcp/servers/test` on the tool gateway takes the address and headers of the form, connects with the guard, runs `initialize` and `tools/list` with a limit of 10 seconds, and returns the names and descriptions of the tools, or one of a few fixed reasons. It stores nothing and never repeats what the server said in an error, since that can hold the credential.

For a saved server the request names it instead of carrying its headers. The tool gateway then uses the registry entry, with the saved address. The route needs `platform:mcp-servers:write`.

### 6. Deleting

A delete is refused with 409 `in_use` while a live agent attaches the connection or holds a scope on a tool of the server. The answer names the agents the person may see and counts the others. The check and the delete run in one transaction that locks the tenant's agent rows it read, so an agent saved at the same moment is not left with a missing item.

An OAuth client has no agent. Deleting it says that people signed in through it stay signed in until their token expires.

### 7. Events

`agents.connection.*`, `agents.mcp_server.*` and `agents.oauth_client.*`, each `created`, `updated` and `deleted` in version 1, written in the transaction of the change with the changed fields and no credential.

### 8. Console

*   Connections and MCP Gateway get an add button, and their detail pages get edit, replace credential and delete.
*   OAuth clients are a tab named "Applications" on the Policy page, beside Grants and Roles: like them, it says who may act for a person. The sidebar does not change.

---

## Alternatives

*   **Tables in the service that reads each kind.** The egress gateway and the tool gateway are proxies without an authoring API, and each would need its own store, events and merge with the files. One table and one projection already exist.
*   **The test in `keelgate-agents`.** It would need a second MCP client with the same address rules. The tool gateway has the client that will make the real calls, so its answer is the true one.
*   **Warn on delete and go on.** An agent would fail at its next run with no sign of the cause. The PRD asks for a refusal.

---

## Implementation

1.  The checks in one package, the store and routes for the three kinds, the scopes and events.
2.  `config-sync` for the three kinds, the sealed files in the tool gateway, the guard and the setting.
3.  The test route.
4.  The console.

---

## Validation

*   Tests search responses, events, logs and registry files for the credentials, as in Console Setup.
*   Tests cover both writers for each of the three files, in both orders.
*   Tests cover the address check for a console MCP server at the test and at a real call, and a credential that is not sent after the address changed.
*   Postgres tests cover a delete held by an agent and one that races with an agent's save.
*   The browser test adds an MCP server and a connection, runs an agent that uses both, and is refused the delete.

---

## Consequences

### Positive

*   Teams add tools and access without a file on the server.
*   Forms and files share one set of checks.

### Negative

*   Two more services hold the encryption key.
*   `keelgate-agents` answers for resources that other services use. It holds their definition only, never a call to them.

### Neutral

*   The declared resources do not change, and global MCP servers stay in files.

---

## Related Decisions

*   [Console Setup](2026-12-23-console-setup.md): the storage, `config-sync` and the sealed files.
*   [MCP Server Static Credentials](2026-10-22-mcp-server-static-credentials.md): how the tool gateway sends a credential.
*   [OAuth2 Web Redirect Clients](2026-07-28-oauth2-web-redirect-clients.md): the rules for a client and its addresses.
