# Register an MCP server

An MCP server exposes tools an agent can call. Registering it as an `MCPServer` places it behind the tool-gateway, the single entry point keelgate governs for MCP calls. The gateway introspects the server's tools into policy scopes that agents can be granted. The tool-gateway then checks every call against policy before it reaches the server.

An `MCPServer` belongs to one tenant, or to the platform. The tools of a platform server can be granted in every tenant. Its file sets `metadata.namespace: keelgate-system`.

GitHub's MCP server comes from a GitHub `Integration`, Slack's from a Slack `Integration` with a bot token, Plane's from a Plane `Integration`, GitLab's from a GitLab `Integration`, and Atlassian's from an Atlassian `Integration`. See [Connect GitHub, Slack, Plane, GitLab and Atlassian](integrations.md). Register every other MCP server as an `MCPServer`. The console lists a tenant's MCP servers on the **MCP servers** tab of the **Integrations** page (`/integrations?tab=mcp-servers`).

The following guide assumes keelgate is already installed. See [Deploying keelgate](deployment.md) for the install.

## Register an MCP server

You bring the MCP server. Declare it as an `MCPServer` in the [declared directory](declarative-resources.md#where-the-files-live):

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: MCPServer
metadata:
  name: tracker
spec:
  displayName: Tracker
  description: Issues and projects in the team's issue tracker.
  endpoint: http://tracker-mcp:8000/mcp
  transport: streamable-http
  reintrospectIntervalSeconds: 900
  callerIdentity: none
```

- `endpoint`: the URL of the MCP server, either an external HTTPS URL or the address of a [container on the same host](#run-the-mcp-server-on-the-same-host). It cannot contain a user name or a query string. The tool-gateway does not follow redirects from the endpoint.
- `displayName` and `description`: shown in the tool catalog.
- `transport`: `streamable-http`, the default and only supported transport.
- `reintrospectIntervalSeconds`: how often the tool-gateway re-introspects the tool surface. `0` re-introspects on registry reload only, once the server has been reached. A server the gateway has never reached is retried on a short backoff whatever this is set to.
- `callerIdentity`: `none` (the default) has the server act as itself with its own credential. `forward` passes the caller's bearer token, letting the server act as the caller against first-party keelgate APIs. For a delegated run it also passes the run's delegation token. `forward` is allowed only on a platform server. A tenant's file that sets it does not load. Every server, whatever its `callerIdentity`, receives the run an agent calls from in the `X-Keelgate-Run-Id` header.
- `auth`: static `headers` read from a Secret. See [Servers that need a credential](#servers-that-need-a-credential).
- `headers`: request headers whose values are not secret, sent on every request. See [Headers with no secret](#headers-with-no-secret).

Apply it:

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

The tool-gateway picks the server up without a restart, reads its tools and publishes a scope for each, `mcp:<server>:<tool>:use`. A server that is not accepted gets a line with the reason. The console lists the tenant's servers on the **MCP servers** tab of the **Integrations** page.

A tool's scope only lets a caller call the tool. The tool-gateway ignores `_meta["keelgate/requires"]` on tools from a tenant server, and a tenant server's tools confer no other scope.

## The keelgate MCP server

keelgate's own MCP server runs as the `mcp` service. It has tools for agents, runs, models, triggers and policy. `keelgate apply` registers it as the platform server `keelgate`, so its tools can be granted in every tenant. The tools act as the caller and never exceed the caller's access.

An MCP client connects at `https://api.<host>/v1/mcp/keelgate`.

To change its name in the catalog or its address, declare an `MCPServer` called `keelgate`. It replaces the built-in one:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: MCPServer
metadata:
  name: keelgate
  namespace: keelgate-system
spec:
  displayName: Platform tools
  description: Manage agents, models, policy and runs through governed tools.
  endpoint: http://mcp:8095/mcp
  reintrospectIntervalSeconds: 900
  callerIdentity: forward
```

To offer no such server, set `KEELGATE_CONFIG_KEELGATE_MCP` to an empty value on the `config` service in `compose.yaml`.

## Run the MCP server on the same host

A server you run yourself must be reachable from the tool-gateway. Put its container on the `keelgate-egress` network, and use its service name as the host of `endpoint`:

```yaml
# compose.yaml of the MCP server, a project of its own
services:
  tracker-mcp:
    image: <your MCP server image, serving Streamable HTTP on port 8000>
    restart: unless-stopped
    networks: [keelgate-egress]
    environment:
      TRACKER_API_TOKEN: ${TRACKER_API_TOKEN}

networks:
  keelgate-egress:
    external: true
```

- Do not publish the port on the host. The endpoint has no authentication of its own and holds the credential the server uses upstream.
- Every container on `keelgate-egress` can reach the server. Agent and sandbox containers are not on that network.
- Do not put the server on `keelgate-control`, the network of the database and the platform services.

## Servers that need a credential

Some MCP servers, such as Exa's hosted server, authenticate their client with an API key or a bearer token. The tool-gateway holds the credential and sends it on every request to the server. Agents never hold it. The value is a [Secret](declarative-resources.md#give-a-resource-a-secret) of the server's owner, named in `spec.auth.headers`. As a file:

```
/etc/keelgate/secrets/keelgate-tenant-example/exa-credentials/api-key
```

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: MCPServer
metadata:
  name: exa
spec:
  displayName: Exa
  endpoint: https://mcp.exa.ai/mcp
  auth:
    headers:
      - name: Authorization
        prefix: "Bearer "
        secretRef: {name: exa-credentials, key: api-key}
```

- `name`: the HTTP header that carries the credential, such as `Authorization` or `x-api-key`.
- `prefix`: optional text placed before the Secret value, such as `"Bearer "`.
- `secretRef`: the Secret and key that hold the value.

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

With this configuration the tool-gateway sends `Authorization: Bearer <key>` on introspection and on every tool call. Tool scopes still decide which agents and users can call each tool.

A server can list up to eight headers. A header name uses letters, digits and hyphens and is at most 64 characters long. Headers that HTTP, MCP or keelgate already set are refused, such as `Host`, `Content-Type`, `Mcp-Session-Id` and `X-Forwarded-*`. A server with `spec.auth` cannot also set `callerIdentity: forward`.

### Credentials minted from a connection

The MCP server of a GitHub integration uses a token minted from the integration's connection. The integration sets this up, and `auth.connection` is refused on a server you declare yourself. The tool-gateway asks the egress gateway for the token on each request and keeps no copy.

### Headers with no secret

`spec.headers` lists headers whose values are written in the `MCPServer` itself, such as a workspace or tenant selector the server requires:

```yaml
spec:
  endpoint: https://mcp.plane.so/http/api-key/mcp
  auth:
    headers:
      - name: Authorization
        prefix: "Bearer "
        secretRef: { name: plane-example, key: api-token }
  headers:
    - name: x-workspace-slug
      value: example
```

The tool-gateway adds these headers to every request beside the credential. Do not put a credential here. A server is refused when `spec.headers` lists `Authorization`, `Cookie`, a header that `spec.auth.headers` also sets, or a reserved header. A server lists up to eight such headers, and a value is at most 1024 characters with no control character. The MCP server of a Plane integration carries `x-workspace-slug` this way.

### Rotating a credential

Change the value in its file and run `keelgate apply` again. The tool-gateway uses the new value for the next request.

### Troubleshooting

- **Missing Secret or key:** `keelgate apply` refuses a new or changed server, and [keeps an unchanged one in service](declarative-resources.md#when-a-secret-is-missing). The line names the Secret and the key:

  ```
  Refused MCPServer example/exa: header "Authorization": Secret "exa-credentials" has no key "api-key".
  ```

- **Rejected credential:** When the server returns 401 or 403, the tool-gateway logs `reason: auth_failed` and keeps the tools from the last successful introspection.

The tool-gateway does not log the response body of a server it sends a credential to.

## Add a server in the console

A `platform-admin` can add a server of one tenant on the **MCP servers** tab, with no file and no restart.

1. Choose **Add server**. Enter the display name, the name and the address.
2. Add a **credential header** for each credential the server needs, such as `Authorization` with the prefix `Bearer `. **More settings** holds plain headers and how often the tools are read again.
3. Choose **Test connection**. It lists the server's tools, or says why the server was not reached. It stores nothing.
4. Save. The server says **Still connecting** until its tools have been read.

The server's page has **Edit**, **Replace credential** and **Delete**. A stored value is never shown. A new scheme, host or port, or a new header name, needs the value again. A test cannot combine changed fields with a stored value: it tests the saved server until you type the values again. A server that an agent holds a tool of cannot be deleted.

## Add a server through the API

A `platform-admin` can add a server of one tenant without a file, with `POST /api/v1/mcp-servers`:

```json
{"name": "exa", "display_name": "Exa", "endpoint": "https://mcp.exa.ai/mcp",
 "auth_headers": [{"name": "Authorization", "prefix": "Bearer ", "value": "..."}],
 "headers": [{"name": "x-workspace-slug", "value": "example"}],
 "reintrospect_interval_seconds": 900}
```

`PATCH /api/v1/mcp-servers/{name}` changes it and `DELETE` removes it. A change carries the `version` of the item, and a list it holds replaces the stored one. A header value is never returned. A header sent without a `value` keeps the stored one, except when the scheme, host or port of `endpoint` or the header's name changes. The address must use `https` unless `KEELGATE_ENDPOINTS_ALLOW_PRIVATE=true`. A server that a live agent holds a tool of cannot be deleted. A server of a file is read-only here, and `callerIdentity: forward` and platform-wide servers stay in files. The routes need `platform:mcp-servers:read` and `platform:mcp-servers:write`, and a tenant whose `apiAuthoring` is `Disabled` refuses the writes. An agent declared in a file cannot name a server added this way.

The tool gateway checks the address it connects to, on each connection: loopback, link-local and the addresses of keelgate's own networks are refused, a private address needs `KEELGATE_ENDPOINTS_ALLOW_PRIVATE=true`, and no redirect is followed.

### Test a server

`POST /v1/mcp/servers/test` on the tool gateway lists the tools of a server without storing anything. It needs `platform:mcp-servers:write`. Send the fields of the form, or name a saved server of your tenant to test what is saved:

```json
{"endpoint": "https://mcp.exa.ai/mcp",
 "auth_headers": [{"name": "Authorization", "prefix": "Bearer ", "value": "..."}],
 "headers": [{"name": "x-workspace-slug", "value": "example"}]}
```

```json
{"server": "exa"}
```

It answers `{"ok": true, "tools": [{"name": "...", "description": "..."}]}`, with at most 200 tools, or `{"ok": false, "reason": "..."}` within 10 seconds. The reasons are `address_refused`, `unreachable`, `tls`, `unauthorized`, `not_mcp`, `timeout` and `redirected`. The answer never repeats what the server said in an error. A server saved a moment ago is unknown until `config-sync` has put it into service.

## Reference

See [mcp tool gateway](../architecture/mcp-tool-gateway.md) for how the tool-gateway introspects, scopes, and governs tools.
