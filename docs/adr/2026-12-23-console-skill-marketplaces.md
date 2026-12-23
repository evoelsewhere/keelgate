# Console Skill Marketplaces

**Status:** Accepted
**Date:** 2026-12-23
**Deciders:** khuonghung
**Technical Story:** [Agent Skills PRD](../prd/agent-skills.md), issue 8
**Amends:** [Agent Skills](2026-08-17-agent-skills.md). The `SkillMarketplace` resource is no longer the only way to register a Marketplace.

---

## Context

A Marketplace can be added only by a `SkillMarketplace` file followed by `keelgate apply`. A tenant administrator without access to the server cannot use skills at all, because a bundle may only name an existing Marketplace.

The console needs to add, change and delete Marketplaces. That raises three questions: where a console Marketplace is stored, how skills-service reads its repository without anyone typing a private key into a browser, and what happens when a file and the console name the same thing.

An `Integration` already holds a tenant's GitHub App. The egress gateway keeps its private key and serves an internal mint endpoint to named platform components ([Integrations: Contract and Projection](2026-12-01-integrations-contract-and-projection.md), section 8).

### Goals

- Add, change and delete a Marketplace at run time, with no file and no restart.
- Keep every token limited to one repository and to read access, and copy no private key.
- Leave declared Marketplaces exactly as they work today.

### Non-Goals

- Entering a GitHub App or private key in the console, or creating integrations there.
- Git providers other than GitHub, and Marketplaces shared between tenants.

---

## Considered Options

### Decision 1: Where a Console Marketplace Is Stored

*   **Option A (chosen):** A `skill_marketplaces` table in the skills-service database, which [Skill Bundles](2026-11-26-skill-bundles.md) added. `keelgate apply` never reads or writes it, so it cannot change or prune a console Marketplace.
*   **Option B (rejected):** Declared and console Marketplaces share the table, with a `source` column, as bundles do. Declared Marketplaces would have to move from the registry file to a service-side applier, which changes how every existing install is served for no gain here.
*   **Option C (rejected):** skills-service writes the registry file. `keelgate apply` owns that file and rewrites it.

### Decision 2: How skills-service Gets a Token

*   **Option A (chosen):** A console Marketplace names one of the tenant's GitHub integrations. skills-service asks the egress gateway's mint endpoint for a token from that integration's connection, naming the one repository. The private key stays in the egress gateway.
*   **Option B (rejected):** skills-service reads the integration's private key from the registry volume and mints itself. A second process would hold a long-lived credential.
*   **Option C (rejected):** skills-service fetches repository content through the egress proxy. The proxy serves agent traffic, and a platform service would need an agent-like identity.

### Decision 3: Who May Point a Marketplace at an Integration

A Marketplace shows a repository to everyone with `skills:read`, including private repositories the App can read.

*   **Option A (chosen):** Creating or changing one needs `skills:marketplaces:write` **and** `connection:<integration>:contents:read`, the scope that already lets a principal read repository content through that integration.
*   **Option B (rejected):** The write scope alone. It would let its holder publish any private repository the App reads.

### Decision 4: A File and the Console Name the Same Slug or Repository

*   **Option A (chosen):** The declared Marketplace wins. The console one stays stored and unchanged, is not served, and is listed with the conflict so someone can change or delete it.
*   **Option B (rejected):** `keelgate apply` refuses the resource. A console write could then block a GitOps change.

---

## Decision

Options 1A, 2A, 3A and 4A.

### Storage

`skill_marketplaces` holds `id`, `tenant_id`, `slug`, `origin`, `owner`, `repo`, `ref`, `integration` and timestamps. `(tenant_id, slug)` and `(tenant_id, lower(owner), lower(repo))` are unique. The slug cannot be changed, because bundles refer to it.

The registry in skills-service merges these rows with the registry file. It reloads them after each write and every 30 seconds, which picks up writes made by another replica.

### API

| Route | Scope |
|---|---|
| `POST /v1/marketplaces` | `skills:marketplaces:write` |
| `PATCH /v1/marketplaces/{slug}` | `skills:marketplaces:write` |
| `DELETE /v1/marketplaces/{slug}` | `skills:marketplaces:write` |

- A write checks that the App can resolve the repository and ref before it stores anything.
- A declared slug returns `409 managed_by_resource`. When a console Marketplace holds the same slug, the write applies to the console one, the only one that can be written.
- A tenant with API authoring disabled gets `403 api_authoring_disabled`.
- Deleting a Marketplace that bundles use returns `409 marketplace_in_use` with those bundles in `details`. `?confirm=true` deletes it. The bundles keep their entries, which resolve to nothing until a Marketplace with that slug exists again.
- Each write records `skills.marketplace.created.v1`, `skills.marketplace.updated.v1` or `skills.marketplace.deleted.v1` in the same transaction.

No built-in role gains the new scope. `platform-admin` holds it, and a tenant can put it in its own role.

### Tokens

The mint endpoint admits `skills-service` for `github_app` connections, with `contents: read` or `metadata: read` and nothing else. A `contents: read` request must name one repository, and the gateway refuses it when the owner is not the account the integration is installed on. skills-service then asks for `metadata: read`, which reads public repositories only, the same fallback a declared Marketplace has.

An integration that declares its own GitHub API endpoint cannot back a console Marketplace, because skills-service reads one GitHub API.

When GitHub refuses the App (a revoked key, or a suspended or removed installation), or the key cannot be read, the gateway answers `skills-service` with `403`, and the Marketplace fails closed, cached content included. A GitHub outage or rate limit stays a `500`, and the cached commit is still served. The other callers of the endpoint get `500` in both cases, as before.

---

## Consequences

### Positive

- A tenant administrator adds a Marketplace from the Skills page.
- No key is entered, copied or returned by any response.

### Negative

- skills-service now depends on the egress gateway for console Marketplaces. While it is unreachable, their cached content is served and they are not refreshed.
- A declared `SkillBundle` can name only declared Marketplaces, because `keelgate apply` checks its references against the resource files.
- Another replica serves a change up to 30 seconds late.
- A public repository outside the App's installation is read with a `metadata: read` token that is not limited to one repository. It reads no private content.

### Neutral

- A new Marketplace can take a slug that existing bundles still name, for example after a delete. Those bundles then read the new repository, so `skills:marketplaces:write` with the use of an integration decides what they give an agent.
- Removing an integration leaves its Marketplaces stored. They fail closed until the integration returns or they are moved to another one.
