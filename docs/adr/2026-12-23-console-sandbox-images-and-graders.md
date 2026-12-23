# Console: Sandbox Images and Graders

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** [Console Administration PRD](../prd/console-administration.md), US-005. Skills have [their own ADR](2026-12-23-skill-import-and-upload.md).

---

## Context

`SandboxImage` and `Grader` can be written only as files. The console lists both and changes neither.

Unlike the other kinds of the console, each is read by one service, `keelgate-agents`, from its own tables `sandbox_images` and `graders`. `keelgate apply` sends the item, and the service checks it and writes the row. No file in the registry volume is involved.

*   For an image the service reads the registry, refuses an image that is not built on the base image, and pins the digest. The credentials of a private registry are used for the one download and are not kept.
*   A Grader has versions named by their content. A change of the questions or the model makes a new version and grades recent runs again. The tenant's grading principal may use exactly the models of its Graders.

### Goals

*   Both are created, checked, changed and deleted in the console.
*   Files keep working, with one owner for each item.

### Non-Goals

*   Building an image. A team builds it and pushes it to a registry.
*   Grading runs that ended before the Grader existed, beyond what a new version does today.

---

## Considered Options

*   **Option A (chosen):** The console writes the same tables through the same checks, and the row says who owns it.
*   **Option B (rejected):** Rows in `console_resources` that `config-sync` projects, as for connections. Nobody but the owning service reads them, so the detour adds a delay and a second copy.

---

## Decision

### 1. Ownership

Both tables gain `origin` (`''` for a file, `console`), a `version` for concurrent changes, and who created and changed the row. The rules are those of [Console Setup](2026-12-23-console-setup.md): `keelgate apply` neither lists, changes nor prunes a console row, and refuses a file with its name. The console refuses a name that a file holds, shows a file's item as read-only, and refuses every write in a tenant with `apiAuthoring: Disabled`.

### 2. Sandbox images

| Route | Does |
| --- | --- |
| `POST /sandbox-images` | Reads and checks the image, then saves it |
| `PATCH /sandbox-images/{name}` | Changes the description, the reference, the credentials or `warm`. A new reference is checked first |
| `POST /sandbox-images/{name}/check` | Reads the tag again and pins what it now points at |
| `DELETE /sandbox-images/{name}` | Deletes it, unless an environment uses it. The answer names the environments |

They need the new scope `platform:sandbox-images:write`, held by `platform-admin`. Reading stays as it is.

*   **A new image is saved only when it is valid.** The person is there to correct it, so a registry that cannot be read, a wrong user and a missing label are answers to the form. When a saved image is checked again and the registry cannot be read, the pinned digest stays in use.
*   **Credentials** are a user name and a password for the registry of the reference. They are encrypted with the key of the other console credentials and bound to the tenant, the name and the registry host, so another host never gets them. They are never returned. Because they are kept, `keelgate-agents` can download the image again when the host has lost it, which a file cannot offer.
*   **The registry's address** is checked like every address from the console: public only, unless the operator allows private ones, and never keelgate's own networks. The engine downloads only the digest that this check has read.
*   The page shows whether the host holds the image and, when a download has failed, why. The last failure is kept with the row.

### 3. Graders

| Route | Does |
| --- | --- |
| `POST /agent-types/{id}/graders` | Creates a Grader for the agent |
| `PUT /agent-types/{id}/graders/{name}` | Replaces its content for the version the person saw |
| `DELETE /agent-types/{id}/graders/{name}` | Deletes it with its grades, as a removed file does |

*   Who may change the agent may change its Graders. No new scope is needed. An agent of a file can have a Grader of the console, since the two are separate items.
*   **The model:** a Grader spends the tenant's budget for every run. The person must hold `inference:<family>:<name>:use` for its model, and the model must be one that can grade. The form offers only those.
*   The checks, the versions and the grading again are those of the applier. Both paths call the same functions.
*   **The grant** of the grading principal is widened before the row is written and narrowed after. When narrowing fails, the write stands and the next write or start of the service narrows it.
*   Every write publishes the events that exist: `grader.created`, `grader.updated` and `grader.deleted`, now with the person. Images gain `platform.sandbox_image.created.v1`, `updated.v1` and `deleted.v1`, without credentials.

### 4. Console

*   **Environments > Sandbox images** lists the images with their state, digest and environments. The built-in ones are shown and cannot be changed. "Add image" asks for the reference first and shows the result of the check before the name and the description. The image step of an environment links to it.
*   **The agent's Grades tab** gains "New Grader" and "Edit". A question is one block with its type, its answers and which of them pass. The form starts with one yes or no question, because most Graders need nothing else. Thresholds are under "Advanced". Before a change that makes a new version is saved, the form says that recent runs are graded again.

---

## Consequences

### Positive

*   Teams add their tools and checks without access to the server.
*   A private image comes back by itself when the host has lost it.

### Negative

*   Saving an image can take as long as its registry needs, up to 30 seconds.
*   Registry credentials are now stored for images of the console.

### Risks

*   **An image is code that agents run.** It runs in the sandbox with its limits, only the holder of the new scope can add it, and each addition is an event.
*   **A Grader costs money for every run.** The form says which model it asks, and the tenant's budget stops it as it stops an agent.

---

## Validation

*   A private image is added, removed from the host, and downloaded again at the next start of a sandbox.
*   An image that a file declares cannot be changed in the console, and an apply of an empty directory leaves console images and Graders alone.
*   Two people change one Grader: the second gets a conflict and loses nothing typed.
*   A person without the use of a model cannot name it in a Grader.
*   No response, log or event holds a registry password.

---

## References

*   [Sandbox Environments](2026-10-03-sandbox-environments.md)
*   [Graders](2026-11-19-graders.md)
*   [Console Connections, MCP Servers and OAuth Clients](2026-12-23-console-connections-tools-and-clients.md)
