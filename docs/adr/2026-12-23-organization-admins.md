# Organization Admins

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** A fresh install can have nobody with any rights

---

## Context

A person gets rights from the role names in the `roles` and `groups` claims of their ID token. Only the reserved role `platform-admin` has rights before anyone has written a role or a grant. A person whose provider puts them in no group of that exact name signs in, can do nothing, and cannot be promoted in the console, because nobody may write a role yet.

Many providers have no such group, send no groups at all, or do not let the person who installs keelgate add one.

Organizations and their sign-in stay in the `KeelgateTenant` file and `keelgate apply`, so the answer belongs in that file.

This decision touches *Who is this agent?* for people only: it adds one way to get the admin role. What the role can access does not change, and neither does how anything connects.

---

## Considered Options

### Decision 1: How a person becomes the first admin

*   **Option A (chosen):** The organization file lists its admins. Whoever can edit the file can already run `keelgate apply`, so the list gives no new power.
*   **Option B (rejected):** Only document the group `platform-admin`. It does not help a provider that cannot send it.
*   **Option C (rejected):** The first person who signs in becomes the admin. Anyone who finds the address first takes the install.

### Decision 2: How a person is named

*   **Option A (chosen):** By group, by verified email or by subject. An operator knows a group or an email before the first sign-in. The subject covers a provider that sends neither.
*   **Option B (rejected):** By issuer and subject only. An operator rarely knows the subject of a person who has never signed in.
*   **Option C (rejected):** By email, verified or not. Where a provider lets people type their own address, anyone could take an admin's.

### Decision 3: When identity reads the list

*   **Option A (chosen):** When it creates a session from an ID token. A renewal copies the roles of the session, as it does for the roles the provider sent.
*   **Option B (rejected):** At every renewal. The session would have to keep which roles the list added and whether the email was verified, and a removed admin would lose the role sooner than a person removed from a group at the provider does.

---

## Decision

### 1. The field

`KeelgateTenant` gains an optional `spec.admins`:

```yaml
admins:
  groups: [engineering-leads]
  emails: [ana@example.com]
  subjects: [00u1abcd]
```

| List | Matches | Compared |
| --- | --- | --- |
| `groups` | A name in the `roles` or `groups` claim | Exactly |
| `emails` | The `email` claim, only when `email_verified` is the boolean `true` | Without case, for the letters A to Z |
| `subjects` | The `sub` claim | Exactly |

Each list has at most 50 entries, and each entry at most 255 characters. An entry is not empty, holds no comma, has no space at either end and is listed once. `keelgate apply` refuses a file that breaks a rule. Roles travel as one comma-separated text, which is why no name may hold a comma.

Only the letters A to Z are folded, so that no other character, such as the Kelvin sign, passes for one of them.

`keelgate apply` writes the lists into the tenants registry, which identity reads again when it changes, without a restart.

### 2. The role

Identity adds `platform-admin` to the roles of the person when it creates a session from an ID token that a list of the tenant matches. These are all the places that do so:

| Sign-in | What happens |
| --- | --- |
| Browser (`oidc_id_token`) | The list of the tenant the person signs in to is read |
| Device flow | The same |
| Tenant switch | The same, for the target tenant, from the new ID token |
| Renewal (`refresh_token`) | The roles of the session are copied. No list is read |
| MCP client consent and its renewals | The roles of the signed-in person are copied |

Only the tenant that the token is bound to counts, and only while that tenant has the issuer that signed the token. An admin of one tenant is not an admin of another, also when both share an issuer and a client.

A group that is itself called `platform-admin` keeps working, with or without `admins`. A token cannot gain the role in any other way.

Identity logs the sign-in of a listed admin with the tenant, the principal ID and which list matched. Emails are not put in spans, logs or events by this decision.

### 3. Removing an admin

A removed admin loses the role at their next sign-in from an ID token, which is when a person removed from a group at the provider loses it. Until then, renewals of a running session keep it, and so does the session of an MCP client that the person approved. A personal access token keeps the scopes it was given.

---

## Validation

*   Each list makes a person an admin at the browser sign-in, the device flow and a tenant switch, and a renewal keeps the role.
*   An unverified email, a `sub` or group of another spelling, and a list of another tenant give nothing.
*   `keelgate apply` refuses an empty entry, a comma, a long entry and a long list.

---

## Consequences

### Positive

*   A fresh install gets its first admin from the file it needs anyway.
*   An admin no longer depends on a group with a fixed name, or on any group.

### Negative

*   There are two places that can make an admin: the provider and the file.
*   A removed admin keeps the role for as long as their sessions are renewed. To end it at once, their sessions have to be revoked.
*   The tenants registry on the server now holds the emails of admins.

---

## Related Decisions

*   [Tenant Claim Binding](2026-10-26-tenant-claim-binding-and-shared-email-domains.md): which tenant a token signs in to.
*   [Tenant Switching](2026-11-04-tenant-switching.md): a switch signs in again with a new ID token.
*   [Console: First Setup and Organizations](2026-12-23-console-first-setup-and-organizations.md): deprecated. It proposed a list of admins for organizations kept in the console.
