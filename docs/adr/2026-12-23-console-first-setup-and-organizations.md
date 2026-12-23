# Console: First Setup and Organizations

**Status:** Deprecated on 2026-12-23, before it was released. Organizations and their sign-in stay in `KeelgateTenant` files, applied with `keelgate apply`. The other parts of the [PRD](../prd/console-administration.md) go on.  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** [Console Administration PRD](../prd/console-administration.md), US-001 and US-002

---

## Context

A new install has no organization, so nobody can sign in until an operator writes a `KeelgateTenant` file and runs `keelgate apply`. A person is an admin only when their identity provider puts them in a group called `platform-admin`.

[Console Setup](2026-12-23-console-setup.md) stores console items in a database, and `config-sync` writes them to the registry volume that every service reads. An organization fits that path except in one way: it has to be created before anyone can sign in.

### Facts that shape the decision

*   Sign-in in the browser is the authorization code flow with PKCE. The browser redeems the code, and identity verifies the ID token. No part of it sends a client secret, so an organization needs an issuer and a public client. `clientSecretRef` exists in the file and is not used by it.
*   Identity reads `tenants.yaml` again when it changes, without a restart.
*   Identity takes the `roles` and `groups` claims as role names. The policy service gives the reserved role `platform-admin` every scope, in the organization of the token.
*   `keelgate apply` treats its directory as complete. It removes every tenant that no file declares, with its network.

### Goals

*   An operator reaches the first sign-in with one command on the server and a browser.
*   Nobody who only reaches the web page can take over a new install.
*   A wrong change of the sign-in details can be undone without a file.

### Non-Goals

*   Passwords or accounts that keelgate stores.
*   Creating the application in the identity provider.
*   Confidential clients in the browser flow.

---

## Considered Options

### Decision 1: Who may set up a new install

*   **Option A (chosen):** A one-time code that a command on the server prints. Whoever can run it can already run `keelgate apply`, so it gives no new power.
*   **Option B (rejected):** The first person who opens the page. Anyone who finds the address first becomes its admin.
*   **Option C (rejected):** A code in `.env`. It never expires and stays in a file.

### Decision 2: Where console organizations are stored

*   **Option A (chosen):** In identity's database. Identity owns sign-in, has to test the details before they are saved, and serves the setup before any session exists. `config-sync` reads organizations from identity and the other kinds from `keelgate-agents`, in the same form.
*   **Option B (rejected):** In `console_resources` of `keelgate-agents`. Its API needs a signed-in person, and identity would call another service to let anyone sign in.

### Decision 3: How a person becomes an admin

*   **Option A (chosen):** The organization lists its admins: groups of the identity provider and single people. Identity adds the role `platform-admin` when it issues a token for one of them.
*   **Option B (rejected):** A grant with every scope for the first person. The list of scopes grows with every release, and the grant would not.
*   **Option C (rejected):** Ask for a group called `platform-admin`. This is the problem that is reported.

### Decision 4: Who manages other organizations

*   **Option A (chosen):** Admins of the home organization, which is the first one set up. Admins of every other organization manage only their own.
*   **Option B (rejected):** Every `platform-admin`. The role is held per organization, so the admin of one could change the sign-in of another and enter it.

---

## Decision

### 1. Storage

Identity gains three tables:

```sql
CREATE TABLE console_tenants (
  id TEXT PRIMARY KEY,                 -- the organization's name in metadata.name form; never reused
  spec JSONB NOT NULL,                 -- the v1alpha1 KeelgateTenantSpec
  home BOOLEAN NOT NULL DEFAULT false,
  version BIGINT NOT NULL DEFAULT 1,
  created_by TEXT NOT NULL,
  updated_by TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  removed_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX console_tenants_home_key ON console_tenants (home) WHERE home;

CREATE TABLE setup_codes (
  id UUID PRIMARY KEY,
  digest TEXT NOT NULL,                -- SHA-256 of the code
  tenant_id TEXT NOT NULL,             -- "" for the first setup, else the organization to repair
  expires_at TIMESTAMPTZ NOT NULL,
  used_at TIMESTAMPTZ,
  session_digest TEXT NOT NULL DEFAULT '',
  session_expires_at TIMESTAMPTZ
);

CREATE TABLE sign_in_tests (
  id UUID PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  settings JSONB NOT NULL,             -- the details under test
  base_version BIGINT NOT NULL,        -- 0 for a new organization
  nonce TEXT NOT NULL,
  started_by TEXT NOT NULL,            -- "setup:<code id>" or the principal
  expires_at TIMESTAMPTZ NOT NULL
);
```

`KeelgateTenantSpec` gains `admins`, for files too:

```yaml
admins:
  groups: [engineering-leads]
  people: [{issuer: https://login.example.com, subject: 00u1abcd}]
```

### 2. The setup code

`keelgate setup-code` prints a code of 20 characters from an alphabet without look-alikes, about 100 bits. `keelgate setup-code --organization <name>` prints one that repairs the sign-in of that organization. The command calls identity as the `config` principal. Identity stores the digest and answers with the code once.

*   A code is valid for one hour and works once. A new code replaces an unused one for the same purpose.
*   A first-setup code is given out and accepted only while the install has no organization, declared or created in the console. That is checked again in the transaction that creates the first one.
*   Entering a code returns a setup session of one hour. The console keeps it in an `HttpOnly`, `SameSite=Lax`, encrypted cookie, apart from the sign-in session. It opens the routes of section 3 and nothing else.
*   After 10 wrong codes in 10 minutes, identity refuses every code for 10 minutes. The limit is one for the whole install, because the address of a caller can be changed. 100 bits cannot be guessed, so the limit protects the logs and the database more than the code.

### 3. Test before save

The details are saved only after a sign-in with them worked. The first setup, a change by an admin and a repair use the same steps:

1.  The console sends the issuer, the client ID, the scopes, the email domains and the claim binding. Identity checks the issuer's address, reads its discovery document and stores a test with a random `nonce`, valid for 15 minutes.
2.  The browser signs in at the provider with those details and the nonce. It returns to `/auth/callback`, the address that is already registered for sign-in. The console knows from the state that this is a test.
3.  The console sends the ID token to identity. Identity verifies the signature, the audience, the expiry and the nonce against the test, and checks that the person's email domain and claims would lead to this organization. Every failure has its own message, such as "The provider sent no email address. Add the `email` scope."
4.  For the first setup and for a repair, the person who signed in becomes an admin. An admin's change must leave that admin an admin.
5.  Identity saves the organization when `base_version` is still current, and deletes the test.

`POST /session` accepts the same ID token once the organization is live, so the first admin is signed in without a second round trip. The console waits for that and shows it as "Starting".

The address of the issuer must be public and `https`. `KEELGATE_SIGN_IN_ALLOW_PRIVATE=true` allows private addresses for a provider on the operator's network. Loopback and link-local stay refused. Issuers in files are not restricted, as today.

### 4. Routes

| Route of identity | Needs | Does |
| --- | --- | --- |
| `GET /setup` | nothing | `{"needed": true}` while the install has no organization. It says nothing else. |
| `POST /setup/session` | a code | Starts a setup session. |
| `POST /setup/sign-in-tests`, `POST /setup/sign-in-tests/{id}/finish` | a setup session | Section 3 for the first setup or a repair. |
| `GET /organizations`, `GET /organizations/{id}` | `platform:organizations:read` | Own organization, or all for an admin of the home organization. |
| `POST /organizations` | `platform:organizations:write`, home | Adds one, suspended until its sign-in test has worked. |
| `PUT /organizations/{id}` | `platform:organizations:write` | Display name, admins, event retention, `apiAuthoring`. |
| `POST /organizations/{id}/sign-in-tests`, `.../finish` | `platform:organizations:write` | Changes the sign-in details. |
| `POST /organizations/{id}/suspend`, `/resume` | home | Not for the home organization. |
| `DELETE /organizations/{id}` | home | Only when suspended, with its name in the body. |
| `POST /internal/setup-codes` | `config` principal | Section 2. |
| `GET /internal/console-resources` | `config` principal | The form of Console Setup, with the kind `KeelgateTenant`. |

An organization from a file is listed and read-only. A name that a file holds is refused.

### 5. Admins

Identity adds `platform-admin` to the roles of a person whose issuer and subject, or one of whose groups, is in `admins` of the organization. It does this whenever it issues a token, also on a refresh, and the session keeps only what the provider sent. A removed admin therefore loses the role with the next token, after 15 minutes at most. A group that is itself called `platform-admin` keeps working.

People are matched by issuer and subject and not by email, because an email address can be given to someone else.

### 6. config-sync

*   It reads organizations from identity and the other kinds from `keelgate-agents`. A failure of one leaves its items as they are.
*   `tenants.yaml` entries carry `origin`, and the merge rules of Console Setup hold: each writer replaces its own entries.
*   `keelgate apply` does not count a console organization as removed, and does not remove its network. `config-sync` creates and removes the networks of console organizations.
*   With `apply` of an empty directory, the console organizations stay.

### 7. Removing an organization

A removed organization leaves the registry, so nobody can sign in to it, its API keys stop working, and its containers and network are deleted. Its records stay in the database. The console says so. The name stays reserved, so that a new organization never receives the records of an old one.

### 8. The console

*   While `GET /setup` says that it is needed, every page without a session leads to `/setup`. The page says how to print the code. After an organization exists, `/setup` leads to the sign-in page, which links to it for a repair.
*   The first setup shows the redirect address to register, asks for the name and the sign-in details, runs the test, and then offers the next steps: model provider, GitHub, first agent. Each can be skipped. The home page shows the open steps until they are done or dismissed.
*   Organizations and sign-in live under Settings.

### 9. Events

`identity.setup.code_created.v1`, `identity.setup.code_used.v1`, `identity.organization.created.v1`, `.updated.v1`, `.suspended.v1`, `.resumed.v1` and `.removed.v1`. An event belongs to an organization, so events of the first setup are recorded in the one it creates. A wrong code is logged and counted, without the code.

---

## Validation

*   Two people finish the first setup at once: one organization exists, and the other person gets a clear refusal.
*   A code that is used, expired, replaced, for another purpose, or entered after an organization exists is refused with the same message.
*   A test with another nonce, audience, issuer or email domain does not save anything.
*   The admin of a second organization cannot read or change another one.
*   `keelgate apply` of an empty directory, and of a directory with other tenants, leaves console organizations and their networks.
*   Without any file, a browser test goes from `make up` without the example tenant to the first signed-in admin.

---

## Consequences

### Positive

*   A new install needs no declared file.
*   Admins no longer depend on a group with a fixed name.
*   A broken sign-in is repaired with one command.

### Negative

*   Identity serves routes without a session until the first organization exists. The code protects them.
*   A person who can run a container of the bundle can make themselves an admin. They could before, with a file.
*   Two services hold console items, and `config-sync` reads both.
*   Records of a removed organization stay until someone deletes them from the database.

### Neutral

*   `clientSecretRef` stays in the file format and is still not used by browser sign-in.

---

## Related Decisions

*   [Console Setup](2026-12-23-console-setup.md): `config-sync`, the merge rules and the address check.
*   [Declarative Resources](2026-10-24-declarative-resources.md): the origin of an item and the name conflict rule.
*   [Tenant Claim Binding](2026-10-26-tenant-claim-binding-and-shared-email-domains.md): how a person is bound to an organization.
*   [Home Realm Discovery](2026-04-01-home-realm-discovery-and-email-based-tenant-routing.md): how sign-in finds the organization.
