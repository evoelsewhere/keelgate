# Console: Platform Settings

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** Part 8 of [Console Administration](../prd/console-administration.md) (US-006). A platform admin changes the product name, the theme, how long events are kept and the sizes of environments in the console.  
**Supersedes in part:** [White-labelling Theme](2026-10-12-white-labelling-theme.md), the non-goal of runtime theme changes and the rule that a theme changes only on redeploy.

---

## Context

The four values are files that a service reads once when it starts:

| Value | File | Read by |
| --- | --- | --- |
| Product name | `internal.platform.brand.yaml` | The egress gateway, keelgate-agents, keelgate-triggers and keelgate-mcp. Session managers get it as an environment variable. |
| Theme | `/etc/keelgate/theme/theme.yaml` | The frontend, which checks it with the validator of Hades and does not serve with a wrong one. The theme has a product name of its own. |
| Days that events are kept | `cmd.keelgate-events.yaml` | keelgate-events, for tenants that set none |
| Default and largest size of an environment | `cmd.keelgate-agents.yaml` | keelgate-agents |

What exists to build on: identity answers before anyone has signed in. `config-sync` reads the items of the console and writes files to the registry volume, and the services read those files again when they change ([Console Setup](2026-12-23-console-setup.md)). Tenants come from `KeelgateTenant` files. An install can have several, and each has its own admins.

### Goals

*   A saved value is used by every service within a minute, without a restart.
*   A value in a file wins and is shown as such.
*   A wrong theme cannot lock people out of the page where they would correct it.

### Non-Goals

*   A theme or a name per tenant.
*   Other settings of a service. Addresses, limits of the machine and secrets stay with the operator.
*   Uploading a logo or a font. A theme names them by address, as before. Added later by the amendment of 2026-12-23 in [White-labelling Theme](2026-10-12-white-labelling-theme.md#uploaded-files).

---

## Considered Options

### Decision 1: Where the values are kept

*   **Option A (chosen):** In identity. The sign-in page needs the theme before anyone signs in, and identity is the service that answers there. `config-sync` reads identity as one more source.
*   **Option B (rejected):** In `console_resources` of keelgate-agents. Its rows belong to a tenant, and these values belong to the install.
*   **Option C (rejected):** Each value in the service that uses it. The product name has five readers.

### Decision 2: How the services get them

*   **Option A (chosen):** A file `platform.json` in the registry volume, written by `config-sync`.
*   **Option B (rejected):** Each service asks identity. That is a new dependency for four services, and a new failure when they start.

### Decision 3: Who checks a theme

*   **Option A (chosen):** The server side of the console, with the validator of Hades, before it sends the theme to identity and again when it loads it. Identity checks only the size and that it is text.
*   **Option B (rejected):** A second validator in Go. The theme ADR decided that the rules exist once.

---

## Decision

### 1. Storage and API

Identity gains the table `platform_settings` with one row for each setting: key, value, version, who changed it and when. The keys are `product_name`, `theme`, `event_retention_days` and `environment_sizes`. A setting without a row has its default.

| Route | Does |
| --- | --- |
| `GET /platform-settings` | Each setting with its value, its default, where the value comes from (`default`, `console` or `file`), its version, and who changed it when |
| `PUT /platform-settings/{key}` | Saves a value for the version the person saw |
| `DELETE /platform-settings/{key}` | Goes back to the default |
| `GET /appearance` | The product name and the theme with a hash, for everyone, without sign-in |

Reading needs `platform:settings:read` and changing `platform:settings:write`, both new and held by `platform-admin`. The values hold for every tenant, so the tenant of the token must also be the one that manages the platform: the only tenant of the install, or with several the one whose `KeelgateTenant` file sets `managesPlatform: true`. `keelgate apply` refuses the field in two files. With several tenants and no such file, nobody can change the values in the console, and the page says which field to set.

Bounds: a product name has the length and characters of the theme contract. Events are kept 1 to 3,650 days. A size has the bounds of an environment, and the largest is at least the default. A theme is at most the size that the theme loader allows.

Every change is an event, `platform.setting.updated.v1` or `platform.setting.reset.v1`, with the key and the old and new value. For a theme it has the hashes only.

### 2. Values in files

A value that the operator sets in a file wins. The template of the bundle no longer sets the product name, so that the default comes from the code and a value in the file is a decision of the operator.

Every service mounts the same volume of rendered files. Identity reads from it whether the three modules set the product name, the event days or the sizes. It returns those values in `GET /platform-settings` and refuses `PUT` and `DELETE` for them with `managed_by_file`. The bundle's own files must not set them, and a test holds that.

For the theme, the mounted directory wins as a whole. The frontend knows whether it is mounted and tells the settings page.

### 3. The way to the services

`config-sync` writes `platform.json` with the product name, the event days and the sizes to the registry volume.

`keelgate-mcp` answers agents, and the registry volume holds secret files. It gets the file from a volume of its own, `platform-settings`, which holds nothing else and which `config-sync` writes beside the registry copy.

*   `brand.Load` returns a `Brand` that follows the file. Components already ask it for the name each time, so they do not change. A component that keeps the name from its start is changed to ask.
*   A session manager gets the name when its container starts. A new name reaches it with the next container.
*   keelgate-events reads the days at each run of its cleaner. A shorter time deletes events at the next run, so the console says how many days are lost before it saves.
*   keelgate-agents reads the sizes when an environment is saved and when one is listed. A smaller largest size does not change environments that exist. It refuses the next save of one that is over it, as today after a changed file.
*   A missing or broken `platform.json` leaves a service with the last values it read, or with the file and the default when it starts.

### 4. The theme in the frontend

The frontend asks identity for the appearance at most every 10 seconds and keeps the last good answer. It loads the theme again only when the hash differs.

*   A theme that no longer passes the validator, for example after an upgrade, is not used. The console shows the default, and the settings page shows the errors. The rule of the theme ADR, to not serve at all, stays for a mounted theme, since there the deployment is what is wrong.
*   `/settings/platform?theme=default` always draws with the default theme, so that a page that cannot be read can be repaired. The sign-in page links to nothing special: the address is in the guide and in the message after saving.
*   A new theme is seen first by the person who saves it. The page shows a preview with the values of the form, and "Save" is only possible for a theme that passed. Contrast warnings are shown and do not stop the person.

### 5. Console

**Settings > Platform** has one section for each value, with the default, who changed it last and "Restore default". The theme can be pasted, chosen as a file and downloaded. The form for the common fields (product name, accent colour, logo addresses) writes into the same document. Since 2026-12-23 the form is an editor with palettes, uploads and a live preview, and the validator runs in the browser as the person types ([White-labelling Theme](2026-10-12-white-labelling-theme.md#uploaded-files)).

---

## Consequences

### Positive

*   None of the four needs the server or a restart.
*   The sign-in page shows the brand as well.

### Negative

*   A page may show the old name for up to a minute in one part and the new one in another.
*   Identity has one more public route. It returns only what the sign-in page shows anyway.

### Risks

*   **A theme is an attack on the sign-in page.** It can name addresses for images and fonts, which see the address of each visitor. Only admins of the tenant that manages the platform can change it, the change is an event, and the validator allows no script and no free CSS.
*   **Events are deleted too early.** The dialog names the number of days, and a tenant with a value of its own is not affected.

---

## Validation

*   A name is saved in the browser, and a new run, a Slack answer and the sign-in page show it without a restart.
*   A theme with an error is refused with the validator's message. A stored theme that is made invalid shows the default, and the settings page opens.
*   A value in the operator's file is shown as read-only, and the API refuses a change.
*   An admin of another tenant is refused on both write routes and on reading.
*   `platform.json` is removed and broken while the services run: nothing changes.

---

## References

*   [Console Administration PRD](../prd/console-administration.md)
*   [Console Setup](2026-12-23-console-setup.md): `config-sync`.
*   [White-labelling Theme](2026-10-12-white-labelling-theme.md): the theme contract and its validator.
