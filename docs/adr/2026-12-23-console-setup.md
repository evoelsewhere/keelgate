# Console Setup: Providers, GitHub and the API Address

**Status:** Accepted (Amended 2026-12-23: one store for every kind the console creates, for [Console Administration](../prd/console-administration.md). Amended 2026-12-24: cloud providers, in [their own decision](2026-12-24-console-cloud-providers.md))  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** [Console Setup PRD](../prd/console-setup.md). An admin adds model providers and connects GitHub in the browser, and a person connects a coding CLI with one command.  
**Supersedes in part:** [Integrations: Contract and Projection](2026-12-01-integrations-contract-and-projection.md), Decision 3 and the first non-goal (an integration is created only as a declared resource, and the console shows it read-only), and "no write scope exists" in section 6. [CRD-Driven Inference Providers](2026-10-01-crd-inference-providers.md), "The resource is the only definition of a provider".

---

## Context

`InferenceProvider` and `Integration` can be created only from files, by `keelgate apply`. The reasons given on 2026-12-01 were that `Connection` and `MCPServer` had no write API and that an integration needs Secrets in a Kubernetes namespace, which a console path had no way to store. The runtime no longer uses Kubernetes ([Docker Runtime](2026-12-15-docker-runtime.md)), and `keelgate-triggers` already stores webhook secrets encrypted in Postgres. What is left of the old reasoning is that one piece of code should turn an integration into running configuration. This decision keeps that.

How the two kinds run today:

*   **Providers** are rows of `inference_providers`, owned by the inference gateway. The registry builds connectors from the rows and swaps them without a restart. The row names its credential, and the value is a file in the registry volume.
*   **Integrations** have no table. `keelgate apply` expands each into a trigger source, a connection and an MCP server. It sends the source to `keelgate-triggers` and writes the rest as files to the registry volume. The egress gateway, tool gateway, identity, `keelgate-agents` and `keelgate-triggers` read those files and reload them when they change. Credentials are plain files in the same volume.

### Goals

*   Providers and GitHub integrations can be created and changed through an API, with credentials encrypted at rest and never returned.
*   Files stay an equal way to declare both. Each item has one owner, and neither way changes the other's items.
*   One implementation projects an integration, whichever way it was created.
*   No service restarts on a change.

### Non-Goals

*   Providers per tenant, console creation of other kinds and other integrations (see [Console Administration](../prd/console-administration.md)), GitHub Enterprise Server through the console, moving an item between console and files, and rotation of the encryption key.

---

## Decision Drivers

*   A credential must not be readable from a database dump, a volume copy, an API, an event or a log.
*   A catalog or integration admin must not gain access to internal systems or to a stored key.
*   Readers of the registry files should not learn about a second source.
*   No service gains more access than its job needs. `keelgate-agents` can reach the container engine, so it should not also write the registry.

---

## Considered Options

### Decision 1: Where a console provider lives

*   **Option A (chosen):** In `inference_providers`, with a `source` column and an encrypted credential in the same row. The registry already builds from this table.
*   **Option B (rejected):** In a second table that the registry merges. Every read, status write and version check would exist twice.

### Decision 2: How "Anthropic" and "OpenAI" are represented

*   **Option A (chosen):** As presets of the `compatible` type. A `preset` column records the choice and fixes the address and the APIs. The provider name stays `compatible:<name>`.
*   **Option B (rejected):** As new provider types. Names, scopes, the resource schema and the pricing keys would all gain two cases for endpoints that the `compatible` connector already serves.

### Decision 3: How a console integration becomes running configuration

*   **Option A (rejected):** `keelgate-agents` stores it and writes the registry files. The service that reaches the container engine would also gain write access to the tenant registry and to every credential.
*   **Option B (rejected):** Each reader also reads the database or a new API. Five services would gain a second source and a second way to resolve conflicts.
*   **Option C (chosen):** `keelgate-agents` stores it, as a resource of the kind it would have in a file. A small service, `config-sync`, runs the existing reconciler of the config binary on the stored resources and writes the same files. Readers do not change, except that two of them can open an encrypted credential file.
*   **Option D (rejected):** `keelgate apply --watch` runs all the time over files and console items together. A file edit would take effect before anyone applies it, which changes how files work today.

### Decision 3a: How console items are stored (amendment)

[Console Administration](../prd/console-administration.md) brings every other kind of `keelgate apply` to the console: connections, MCP servers, OAuth clients, skill marketplaces, sandbox images, Graders, tenants and the other integrations.

*   **Option A (rejected):** One table for each kind. Every kind repeats the version, the sealing, the origin and the route that `config-sync` reads.
*   **Option B (chosen):** One table, `console_resources`, whose rows hold a kind, a name and the v1alpha1 spec of that kind. The API of each kind stays typed and has its own scope and checks. `config-sync` handles a new kind once the reconciler accepts it from the console.

### Decision 4: Encryption key

*   **Option A (chosen):** One key of the install, `KEELGATE_SECRETS_ENCRYPTION_KEY`, for providers and integrations. Each ciphertext is bound to the place it belongs to.
*   **Option B (rejected):** Reuse `KEELGATE_TRIGGERS_ENCRYPTION_KEY`. Its name and its holder are one service, and five other services would hold the key to the webhook secrets of every tenant.
*   **Option C (rejected):** One key per service. The integration credentials cross three services, so the operator would manage several keys and still share one.

### Decision 5: How GitHub is connected

*   **Option A (chosen):** The GitHub App manifest flow. The person confirms a prepared App on GitHub, and keelgate exchanges a one-time code for its credentials.
*   **Option B (rejected):** A form for the values of an App made by hand. This is the work the feature removes. It stays possible with a file.
*   **Option C (rejected):** One App that keelgate publishes for every install. Its private key would have to be in every install, or a hosted service would have to sign for them.

### Decision 6: The public API address

*   **Option A (chosen):** A setting of the install, `KEELGATE_API_HOST`, which is `api.<host>` when unset. The ingress, the trusted hosts, the services and the console all take it from there.
*   **Option B (rejected):** A field in the console. A new address also needs DNS, a certificate and an ingress that accepts it, which only the operator can provide. A field that changed only the printed text would print commands that fail.

---

## Decision

### Overview

```
 browser ── Catalog ────────► inference-gateway ──► inference_providers (source, sealed key)
                                     └── registry rebuilds its connectors, no restart

 browser ── Integrations ───► keelgate-agents ────► console_resources (sealed credentials)
              ▲   │                                         ▲
   returns    │   ▼ creates App, chooses repositories       │ polls, SYSTEM principal "config"
            github.com                                 config-sync ──► keelgate-triggers (source)
                                                            │
                 files ── keelgate apply ──► registry volume ◄┘ connections, MCP servers, integrations
                                                  │
                      egress-gateway, tool-gateway, identity, agents, triggers (as today)
```

### 1. Sealed credentials

A new package `backend/internal/platform/secretbox` seals and opens credentials with AES-256-GCM.

```go
// Box seals credentials with the key of the install.
type Box struct{ /* aead */ }

// Load reads KEELGATE_SECRETS_ENCRYPTION_KEY: base64, 32 bytes, no fallback.
func Load() (*Box, error)

// Seal encrypts plaintext for one place. Open with another place fails.
func (b *Box) Seal(place string, plaintext []byte) (string, error)
func (b *Box) Open(place, sealed string) ([]byte, error)

// Sealed reports whether data is a sealed value: it starts with "keelgate-sealed:v1:".
func Sealed(data []byte) bool
```

*   `place` is the additional authenticated data: `inference-provider/<name>/api-key`, `console-resource/<kind>/<tenant>/<name>/<field>`, `integration-setup/<id>/<field>` or `registry/<directory>/<file>`. A ciphertext copied to another row or file does not open.
*   The inference gateway, `keelgate-agents`, `config-sync`, the egress gateway and identity hold the key. `keelgate apply` does not need it. Compose refuses to start without it, as it does for the triggers key. `make setup` and the deployment guide generate it.
*   A credential that does not open marks its item as failing with the reason "The credential cannot be read. Enter it again." Other items are not affected.
*   A credential type in Go has `String`, `GoString`, `LogValue` and `MarshalJSON` methods that return `[redacted]`. Request bodies that carry one are never logged.
*   `internal/triggers/crypto.go` stays as it is.

### 2. Provider storage

```sql
ALTER TABLE inference_providers
  ADD COLUMN source TEXT NOT NULL DEFAULT 'declared' CHECK (source IN ('declared', 'api')),
  ADD COLUMN preset TEXT NOT NULL DEFAULT '' CHECK (preset IN ('', 'anthropic', 'openai', 'compatible')),
  ADD COLUMN enabled BOOLEAN NOT NULL DEFAULT true,
  ADD COLUMN sealed_api_key TEXT NOT NULL DEFAULT '',
  ADD COLUMN credential_updated_at TIMESTAMPTZ,
  ADD COLUMN created_by TEXT NOT NULL DEFAULT '',
  ADD COLUMN updated_by TEXT NOT NULL DEFAULT '';
```

*   The source values are the ones `virtual_models` and `webhook_sources` use.
*   The declared `Applier` lists and deletes only `declared` rows, so a prune cannot remove a console provider. An apply whose name a console row holds returns `NameConflict`. The API refuses a name that any row holds with 409.
*   The name follows the rules of `metadata.name` and cannot change, because routes and usage records refer to it.
*   The registry reads the API key from the row for an `api` provider and from the file for a `declared` one. It loads no connector for a disabled provider. The store's version already covers a change of any row, so every replica reloads as it does today.

### 3. Provider API

All routes are under `/v1/catalog`, which already needs `platform:catalog:read` or `platform:catalog:write`. `catalog.apiAuthoring: false` refuses the writes, as it does for virtual models.

| Route | Does |
| --- | --- |
| `GET /providers` | Lists providers. Gains `source`, `preset`, `enabled`, `apis`, `credential_updated_at`, and `api_authoring` for the whole list. |
| `POST /providers` | Creates one. |
| `PUT /providers/{name}` | Changes the display name, the enabled state, the listed models and, for `compatible`, the address and the APIs. Takes `version` and answers 409 when another change came first. |
| `PUT /providers/{name}/credential` | Replaces the API key. |
| `DELETE /providers/{name}` | Deletes one. 409 with the names of the virtual models that route to it. |
| `POST /providers/test` | Tests a type, address and key that are not saved. |
| `POST /providers/{name}/test` | Tests a saved provider, with the stored key or with a new one from the request. |

```json
{ "name": "anthropic", "preset": "anthropic", "display_name": "Anthropic", "api_key": "…" }
```

*   Presets: `anthropic` is `https://api.anthropic.com/v1` with `messages`. `openai` is `https://api.openai.com/v1` with `chatCompletions`, `responses` and `embeddings`. A request that sets an address for a preset is refused.
*   A change of the address must carry `api_key`. Otherwise a person could point a stored key at their own server and read it there. For the same reason a test with the stored key takes no address.

**Test connection** requests the model list, because that costs nothing. It has 15 seconds and answers 200 with one of these results: `ok` with the number of models, `key_refused`, `unreachable`, `address_refused`, `no_model_list` or `unexpected_answer` with the status code. It never returns or logs the body of the upstream answer. When there is no model list, the admin enters model ids by hand. The console asks for a test before saving and lets the admin save without one.

**Addresses.** Every connection of an `api` provider, for tests and for traffic, uses a dialer that checks the resolved address in the way declared integration endpoints are checked (`integrations.CheckAddress`): only public addresses, checked on the socket, with no redirect to another host. The console accepts `https` only. `KEELGATE_PROVIDERS_ALLOW_PRIVATE=true` also allows `http` and private ranges, for a model server on the operator's network. Loopback, link-local and the addresses of keelgate's own networks stay refused. Declared providers are not restricted, as today.

### 4. Offering models

A caller uses a provider through virtual models, so a provider alone offers nothing. After saving, the console lists the discovered models and creates one virtual model per chosen model with the existing `POST /virtual-models`: family and name from the model id, one route to the new provider. A name that exists is not changed. The console says so and links to it.

Each discovered model carries the APIs it can be called with, and the console derives the CLIs from them:

| Provider serves | Claude Code | Codex | OpenCode |
| --- | --- | --- | --- |
| `messages` (Anthropic) | Yes | Yes, translated | Yes, translated |
| `chatCompletions`, `responses` (OpenAI) | No | Yes | Yes |
| All three (such as OpenRouter) | Yes | Yes | Yes |

The gateway translates OpenAI requests to Messages and not the other way.

**Prices.** The price sync keeps rows for Bedrock, Vertex AI and Azure only. It gains the `anthropic` and `openai` rows of the same source. A provider with one of those presets resolves a price from its vendor's rows when it has none of its own. A model without a price is marked in the list, because its use does not count against budgets.

### 5. Integration storage and API

`keelgate-agents` owns two tables:

```sql
CREATE TABLE console_resources (
  id UUID PRIMARY KEY,                -- for an Integration also the id of its webhook source
  tenant_id TEXT NOT NULL,
  kind TEXT NOT NULL,                 -- a v1alpha1 kind; this decision writes Integration only
  name TEXT NOT NULL,
  spec JSONB NOT NULL,                -- the v1alpha1 spec of the kind, with its secret references
  details JSONB NOT NULL,             -- what the API of the kind keeps and the spec has no field for: the GitHub App's slug, owner type and client id
  sealed_credentials JSONB NOT NULL,  -- field name -> sealed value
  version BIGINT NOT NULL DEFAULT 1,
  credential_updated_at TIMESTAMPTZ NOT NULL,
  created_by TEXT NOT NULL,
  updated_by TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, kind, name)
);

CREATE TABLE integration_setups (
  id UUID PRIMARY KEY,                -- becomes console_resources.id    
  tenant_id TEXT NOT NULL,
  principal_id TEXT NOT NULL,
  name TEXT NOT NULL,
  organization TEXT NOT NULL,         -- "" for the person's own account
  state_hash TEXT NOT NULL,           -- SHA-256; cleared when the code is exchanged
  app JSONB,                          -- app id, slug, owner, client id
  sealed_credentials JSONB,
  expires_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name)
);
```

| Route | Scope | Does |
| --- | --- | --- |
| `GET /api/v1/integrations` and `/{name}` | read | Gains `source` and, while `config-sync` has not projected the item, the state `connecting`. |
| `POST /api/v1/integrations/github/setups` | write | Starts a setup. Returns the GitHub address, the manifest and the state. |
| `GET /api/v1/integrations/setups` | write | Lists the tenant's unfinished setups. |
| `POST /api/v1/integrations/github/setups/exchange` | write | Takes `state` and `code`. Returns the installation address. |
| `POST /api/v1/integrations/github/setups/{id}/finish` | write | Finds the installation and creates the integration. |
| `DELETE /api/v1/integrations/setups/{id}` | write | Cancels a setup and deletes its credentials. |
| `PUT /api/v1/integrations/{name}` | write | Changes the display name, tools, feedback and account linking. |
| `PUT /api/v1/integrations/{name}/credentials` | write | Replaces the private key or the webhook secret with one made on GitHub. A private key is checked against GitHub first. |
| `DELETE /api/v1/integrations/{name}` | write | Disconnects. |

*   `platform:integrations:write` is new. No built-in role except `platform-admin` holds it.
*   A tenant with `apiAuthoring: Disabled` refuses the writes, as for agents.
*   A name that a declared integration, connection or MCP server holds in `integrations.json`, `connections.json` or `servers.json` is refused with 409. So is a GitHub owner that another integration of the tenant already has.

### 6. GitHub App manifest flow

1.  The person enters a name and chooses an organization or their own account. `keelgate-agents` stores a setup that is valid for one hour and returns a random 256-bit `state`.
2.  The browser posts the manifest to `https://github.com/organizations/<org>/settings/apps/new?state=…`, or to `https://github.com/settings/apps/new?state=…`. GitHub shows the App, and the person confirms it.
3.  GitHub returns to `https://<host>/integrations/github/created?code=…&state=…`. The console sends both to the exchange route. `keelgate-agents` checks that the state is known, unused and not expired, and belongs to the same person and tenant. It marks the state as used and calls `POST /app-manifests/{code}/conversions`. The answer holds the App ID, the private key, the webhook secret and the OAuth client. They are sealed at once.
4.  The browser goes to the App's installation page, where the person chooses repositories. The setup is now valid for seven days, because an organization owner may have to approve the installation.
5.  GitHub returns to `https://<host>/integrations/github/installed/<setup id>`, the App's setup URL. GitHub documents that the `installation_id` in this address can be forged, so keelgate does not read it. It asks `GET /app/installations` with a token signed by the App's own key. The App is private to its owner, so it has at most one installation. None means that approval is pending, and the page offers to check again.
6.  keelgate checks that the installation's account is the App's owner and creates the integration.

The manifest:

```json
{
  "name": "keelgate-example-org",
  "url": "https://<host>",
  "public": false,
  "redirect_url": "https://<host>/integrations/github/created",
  "setup_url": "https://<host>/integrations/github/installed/<setup id>",
  "callback_urls": ["https://<host>/api/integration-links/callback"],
  "hook_attributes": { "url": "https://<api host>/api/v1/webhooks/<setup id>" },
  "default_permissions": {
    "metadata": "read", "contents": "write", "pull_requests": "write", "issues": "write",
    "statuses": "write", "checks": "read", "actions": "read"
  },
  "default_events": [
    "push", "issues", "issue_comment", "pull_request",
    "pull_request_review", "pull_request_review_comment", "workflow_run"
  ]
}
```

*   The webhook address must be known before the App exists, so the setup id is also the id of the webhook source. `declarative.Item` gains an optional `id`, which `keelgate-triggers` uses when it creates the source.
*   The console lists the permissions before the person leaves for GitHub. The person can change repositories and permissions on GitHub at any time.
*   Both return addresses are console pages behind sign-in. The session cookie is `SameSite=Lax`, so it is sent on the return. The content of the pages comes from keelgate only, and the `code` and `state` are removed from the address after use.
*   The GitHub addresses are fixed in the configuration of `keelgate-agents`. A request cannot change them. A test install points them at a stand-in.
*   Disconnecting deletes the row and its credentials and withdraws the projection. The App stays on GitHub, where its key no longer matches anything. The console links to the App's settings page.

### 7. config-sync

`config-sync` is a service of the Compose bundle that runs the config binary as `keelgate sync-console`, with the `config` component credential, the registry volume and the encryption key. It has no route to the engine and no published port.

1.  It asks `GET /internal/console-resources` of `keelgate-agents` every 2 seconds, with the last version as a condition. The route admits only the `config` principal. It returns sealed credentials.
2.  On a change, and every 5 minutes, it builds a manifest set from the active tenants of `tenants.yaml` and the returned resources, and runs the same reconciler as `keelgate apply`, limited to the kinds the console creates. Today that is `Integration`.
3.  It sends the trigger source with its opened webhook secret to `keelgate-triggers`. It writes the connection key and the client secret to the registry sealed for their file.

**Two writers of one volume.** `keelgate apply` and `config-sync` write the same files.

*   Every entry of `connections.json`, `servers.json` and `integrations.json`, and every trigger source, carries its origin. A console item has a resource UID with the prefix `console:`, and an entry has `"origin": "console"`.
*   Each writer holds an exclusive lock on one file of the volume for its run, replaces its own entries, and copies the other's unchanged. `keelgate apply` does not delete sealed files, and `config-sync` deletes no others.
*   The prune of `keelgate apply` skips items with the console prefix, and its account link sweep keeps console integrations. `config-sync` prunes console items only.
*   When a tenant is suspended or leaves the registry, also through an apply of an empty directory, `config-sync` withdraws its console integrations from the registry. Their webhook sources stay in `keelgate-triggers`, so the triggers made on them stay linked, and `keelgate-triggers` starts nothing for a tenant that is not in the registry: a delivery is answered as one to an unknown source and is not stored, and cron and manual fires are refused. The rows and their credentials stay in the database, so the integrations return with the tenant. Console providers are platform-wide and are not affected. A tenant comes from a file or, since [first setup](2026-12-23-console-first-setup-and-organizations.md), from the console.
*   An item that exists keeps its name. `keelgate apply` refuses a declared integration, connection or MCP server whose name a console item holds and says so. When both appear at once, the one that is already in the files stays.

**Readers.** The connection secret resolver of the egress gateway and the integration registry of identity open a file that starts with the sealed prefix and read any other file as today. The MCP server of a GitHub integration uses a token minted by the egress gateway, so the tool gateway needs no key.

The shared reader of `integrations.json` (`integrations.Registry`) keeps the error of one failed read until the file changes again. It will read the file again on the next request, so that a new integration does not stay broken after a read that failed once.

### 8. Events

| Type | Recorded by |
| --- | --- |
| `inference.provider.created.v1`, `.updated.v1`, `.deleted.v1` | inference gateway |
| `agents.integration.created.v1`, `.updated.v1`, `.deleted.v1` | `keelgate-agents` |

Each is written in the transaction of the change, with the person as actor and the changed fields. The payload has no credential. A rotation is an update whose changed field is `credential_updated_at`. Providers belong to the platform, so their events are recorded in the tenant of the person who made the change.

### 9. Public API address

*   `KEELGATE_API_HOST` in `.env` names the API host, without a scheme and without a path. Unset, it is `api.<KEELGATE_HOST>`. It must differ from `KEELGATE_HOST`, because both serve paths under `/api`.
*   HAProxy sends a request to the services when its host is that name or begins with `api.`. The trusted hosts of identity and the tool gateway, the base address of event types and the webhook address take the setting from the rendered configuration.
*   Identity takes the console's address from its configuration for the OAuth metadata. It no longer removes `api.` from the request's host.
*   The console receives the address from its server at run time. `gatewayBaseUrlFromWindow`, `ingestHostFromWindow` and `mcpGatewayHost` are replaced by one source.

### 10. CLI setup

The Setup page creates a personal access token with the existing API and builds one command in the browser. The key is not stored and is gone when the page is left.

*   The token gets `inference:invoke`, `inference:list` and the use scope of the chosen model, and expires after 90 days unless the person chooses otherwise. A person who lacks one of the scopes sees which.
*   The command writes the settings that each CLI documents: environment variables in the shell profile or the Windows user environment for Claude Code, a provider in `config.toml` for Codex, and a file named by `OPENCODE_CONFIG` for OpenCode. What it writes stands between two marker lines, so that running it again replaces it. When a setting of the same name exists outside the markers, it changes nothing and prints what to add.
*   The page then asks `GET /v1/usage/stats`, which counts requests per token, until the first request has arrived.

---

## Implementation

Each pull request passes the checks and is usable on its own.

1.  **Model providers.** `secretbox`, the encryption key in Compose, `make setup` and the guide, the migration, the API, the address check, the price rows, the events, and the Providers page with its form.
2.  **GitHub.** The two tables, the routes and scope, the manifest flow, `config-sync`, the origin of registry entries, the sealed files in the egress gateway and identity, the events, and the Integrations pages.
3.  **CLI setup and API address.** The setting and every place that uses the address, and the Setup page.

The changes of the bug and design work that is under way in the same files (`declared-apply-fixes`, `integrations-redesign`, `model-gateway-models-redesign`, `model-gateway-keys-redesign`) land first.

An install that is upgraded must set `KEELGATE_SECRETS_ENCRYPTION_KEY` once, before it starts. The upgrade guide has the command.

---

## Validation

*   Tests search every API response, event, log line and registry file of a run for the test credentials and find none in clear text.
*   Tests cover the address check against loopback, link-local, private and platform addresses, a name that resolves to one, and a redirect to one.
*   Tests cover an apply and a sync in both orders and at the same time, and a prune with console items present.
*   Tests cover an apply of an empty directory with console items present, the return of the tenant, and a registry read that fails once.
*   The manifest flow is tested against a stand-in for GitHub: a reused, expired and foreign state, a forged `installation_id`, and an installation that waits for approval.
*   A browser test on a new install adds a provider, connects GitHub and completes a Claude Code run without a shell on the server. It uses stand-ins for the model and for GitHub. A run with real accounts is a manual check by the owner of those accounts.

---

## Consequences

### Positive

*   An install reaches its first agent run from the browser.
*   Console credentials are encrypted in the database and in the registry volume. Declared ones stay files that the operator protects.
*   The projection of an integration stays in one place, and the readers of the registry keep one source.
*   Anthropic and OpenAI models have prices, so their use counts against budgets.

### Negative

*   The bundle gains one service, and five services hold the encryption key. Whoever reads one of their environments and a copy of the data can read the console credentials.
*   Losing the encryption key loses every console credential.
*   A provider made by an admin of one tenant serves every tenant, and so does a change to it. This is already so for virtual models, and `platform:catalog:write` stays a permission for platform admins.
*   Two writers share the registry volume. The lock depends on both running on one host, which the Docker runtime already requires.
*   The App registration stays on GitHub after a disconnect.
*   The install command holds a key and can stay in the shell history.
*   A console integration is not in the configuration repository. A tenant that wants every change reviewed sets `apiAuthoring: Disabled`.

### Neutral

*   The resource schemas of `InferenceProvider` and `Integration` do not change.
*   The other kinds of [Console Administration](../prd/console-administration.md) use the same storage and `config-sync` later. Each needs its own API, form and checks, and an ADR where it brings a new decision, such as the first setup of an install.

---

## Related Decisions

*   [Integrations: Contract and Projection](2026-12-01-integrations-contract-and-projection.md): the projection that `config-sync` runs, and the read-only console that this decision replaces.
*   [CRD-Driven Inference Providers](2026-10-01-crd-inference-providers.md): the provider types, the registry and the discovery.
*   [Declarative Resources](2026-10-24-declarative-resources.md): the source mark, the name conflict rule and `apiAuthoring`.
*   [Docker Runtime](2026-12-15-docker-runtime.md): the registry volume, the config binary and its principal.
*   [Integration Account Links and Run Attribution](2026-12-01-integration-account-links-and-run-attribution.md): the OAuth client and the link sweep.
*   [Event Spine](2026-11-06-event-spine.md): event types and their payloads.
