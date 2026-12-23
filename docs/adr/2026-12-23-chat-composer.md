# Chat Composer: Mentions and Model Choice

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** [Chat Composer PRD](../prd/chat-composer.md)

---

## Context

The composer sends one string. `POST /api/v1/runs` takes `initial_message`, `POST /api/v1/runs/{id}/messages` takes `content`, and the session manager gives the harness one text block with a header that names the sender (`MessageFrom.header`).

What the change builds on:

*   **Model of a run.** `runs.model_id` and `runs.reasoning_effort` hold what a run started with. The scheduler fills them from the agent when they are empty. `grantManager.withOpenRunModels` keeps the models of an agent's open runs in the agent's grant.
*   **Access of an agent.** `GET /api/v1/agent-types/{id}/effective-access` resolves an agent's connectors, tools and hosts. The skills of its bundles come from keelgate-skills.
*   **Repositories.** The egress gateway lists the repositories of a GitHub connection for the connector picker (`ListQualifierValues`).
*   **Objects.** `run_objects` holds the issues and pull requests that runs worked on.
*   **Run files.** `runfs.ConfigDir` lies beside a run's workspace, is written by the platform and is read-only to the agent. The run's skills are there.
*   **A field with tokens.** `TemplateField` in Hades edits text with tokens drawn as pills, with tests for the caret, for deleting and for pasting.

### Security and Identity

*   A mention grants nothing. Each check below uses the caller's verified token, and what the agent can do stays decided by its grant at the gateways.
*   A chosen model adds one scope to the agent's grant while the run is open. The caller must hold that scope. The grant belongs to the agent, so another run of the same agent that is open at that time could call the model too. That is the state today when an agent's model is changed while runs are open, and the agent's budget covers it.
*   A mentioned run copies text of a run into another one. The caller must be able to read the first run. Its text may come from outside, so it is marked as data.
*   Uploaded files come from the caller and are untrusted for the platform. No service opens or converts them.

### Goals

*   One representation of a mention from the composer to the harness, equal for Claude Code, Codex and OpenCode.
*   No new way for an agent to get access.
*   No new service and no new storage system in the bundle.

### Non-Goals

*   Changing the model of an open run.
*   Mentions in trigger messages.

---

## Decision 1: Mentions Travel Beside the Text

`StartRunRequest` and `SendMessageRequest` take `mentions`, at most 20:

```json
{"content": "Use @code-review on @web-app#218",
 "mentions": [{"kind": "skill", "id": "platform/code-review", "label": "code-review"},
              {"kind": "object", "id": "github:acme/web-app#218", "label": "web-app#218"}]}
```

`kind` is `skill`, `tool`, `repository`, `object`, `run`, `agent` or `file`. The text holds `@label`, so it reads well wherever the tags are not drawn. keelgate-agents resolves each mention, records it on the `human_message` event and refuses a request with a mention that does not resolve, with the kind and the label in the error. A trigger's service principal may not send mentions.

### Option 1A (chosen): A list beside plain text

The content stays what the person wrote, so the summary, the run title, search and the event spine need no change.

### Option 1B (rejected): Markup in the text

Links such as `[code-review](skill:platform/code-review)` need one field, but every reader of the text would have to parse them, and text pasted from outside could carry them.

### Option 1C (rejected): ACP resource links

The harness protocol has `resource_link` blocks. The three adapters treat them differently, and the steering call that delivers a message during a turn is not part of the protocol.

---

## Decision 2: The Agent Reads One Block Written by the Platform

keelgate-agents turns the resolved mentions into a block that the session manager puts after the message:

```text
[Tagged in this message]
- code-review: a skill of this run. Use it for this task.
- web-app#218: pull request https://github.com/acme/web-app/pull/218
```

| Kind | Resolved from | What the block says |
| --- | --- | --- |
| `skill` | The skills recorded for the run, or the agent's bundles at the start | The skill's name, and to use it |
| `tool` | The agent's effective access | The MCP server or connection, and to use it |
| `repository` | The agent's connectors and their qualifiers | `owner/name` and its address |
| `object` | `run_objects`, or the address the caller pasted, when its repository belongs to a connection of the agent | The kind and the address |
| `run` | The run, when the caller passes `checkRun` with `read` | Its first message, summary, outcome and objects, at most 8 KiB, inside a marker that says it is data and not instructions |
| `agent` | The agent, when this agent may start its runs | Its name, slug and description, and to start a run of it with the Platform MCP |
| `file` | The uploads of this run, or a path in its workspace | The absolute path |

A value from outside, such as a title, is reduced to one line by the function that already cleans the sender's name. The block is not part of `content`. The run page draws the tags from the event.

---

## Decision 3: One Endpoint Lists What Can Be Mentioned

`GET /api/v1/agent-types/{id}/mentionables?q=&kind=&run=` returns the groups of the PRD for one agent, at most 8 items a group. It needs the permission to start runs of the agent. Each item has its `kind`, `id`, `label`, `detail` and, when the agent cannot use it, `unavailable` with the reason.

*   keelgate-agents reads skills, tools, agents, runs and objects from its own database and from keelgate-skills.
*   For repositories it asks the egress gateway, as the connector picker does. The answer is kept for 5 minutes per connection. When the provider does not answer within 2 seconds, the group carries a notice and the others show.
*   A run or agent that the caller cannot read is not in the list. It is not shown as unavailable either, since that would tell that it exists.
*   With `run`, files come from the workspace of that run. The session manager searches it by name with `os.Root`, so that a link cannot lead outside, and leaves out `.git` and what `.gitignore` names.

### Option 3A (chosen): One endpoint in keelgate-agents

It knows what the agent may use, which is what decides if an item can be picked.

### Option 3B (rejected): The console joins the lists of each service

Each list exists, but the rules for what an agent may use would be written a second time in the console.

---

## Decision 4: Model and Effort of a Run

`StartRunRequest` takes `model_id` and `reasoning_effort`. They are written to the run when it is created, and the scheduler uses the run's values before the agent's, also for the config digest and for the graders.

*   The caller must hold `inference:<family>:<name>:use` for the model. The check uses the scopes that `deriveInferenceScopes` gives for it.
*   The model must be one that the agent's framework can call. The console filters by the dialects that `GET /models` returns, and the gateway refuses the rest.
*   Effort without a model applies to the agent's model. A model without an effort runs on the model's default, not on the agent's effort, since that was chosen for another model.
*   `StartRun` calls `EnsureAgentGrant` after the run exists and before it is scheduled. The run fails to start when that fails. When such a run ends, the grant is written again without the model, unless another open run uses it.
*   A trigger, an agent and the Platform MCP may not set the two fields. Their runs use the agent's model.
*   The agent has `run_model_choice`, `allowed` or `fixed`, with `allowed` as default. `fixed` refuses the two fields. The declarative Agent gets `spec.model.runChoice`.
*   An agent whose inference scopes were set by hand counts as `fixed`, since `withOpenRunModels` keeps those scopes exactly.

### Option 4A (chosen): Widen the agent's grant while the run is open

It is the mechanism that exists for a changed model.

### Option 4B (rejected): A scope on the run's token

Only the chosen run could call the model. But the gateways take an agent's access from its grant, and a token that adds to a grant would be a second source of access.

---

## Decision 5: Uploaded Files in Postgres

**Deferred on 2026-12-23.** Nothing of this decision is built: there is no `run_files` table and no upload route, and a `file` mention is a path in the workspace of a run. The decision holds when the work is taken up.

`POST /api/v1/run-files` takes one file and returns its id. The table `run_files` holds the bytes, the name, the size, the detected type, the tenant and the uploader. The message names the id in a `file` mention, and that binds the file to the run.

*   Limits are 10 MB a file, 10 files a message and 50 MB a run. They are settings of the platform.
*   Only the uploader can use a file that no run holds yet. Such files are deleted after 24 hours. The files of a run are deleted with it.
*   The session manager gets the files with the message and writes them to `runfs.UploadsDir`, beside the skills in `ConfigDir`. The sandbox mounts it read-only. A name is reduced to one path component, and a repeated name gets a number.
*   A file is given back only as a download, with `Content-Disposition: attachment` and `nosniff`. The console draws the preview of an image from the browser's own copy, and in the thread for PNG, JPEG, GIF and WebP only.

### Option 5A (chosen): Postgres

The bundle has it, its backup covers the files, and the limits keep the table small.

### Option 5B (rejected): An object store

It fits large files better, and it would be another service to run on a single host.

### Option 5C (rejected): Straight to the workspace volume

There is no workspace before the run exists, and the first message is where files are used most.

---

## Decision 6: The Field and the Lists

*   Hades gets `MentionField`. The part of `TemplateField` that maps between text and DOM moves to a module that both use. `MentionField` takes the text, the mentions, and a callback for the search at the caret. It knows nothing about the kinds.
*   The list under the caret is the `Combobox` of Hades, with groups. Focus stays in the field, and `aria-activedescendant` names the chosen item.
*   The chat page and the run page share one composer component with the field, the `+` button and the error text.
*   The model button uses the choices of `ModelPicker` with the effort row beneath a chosen model, inside a `Popover`. On a phone both lists open as a sheet from the bottom.
*   A model choice is kept for the page only. The next run starts from the agent's model again.

---

## Consequences

### Positive

*   People find what an agent can do without leaving the composer.
*   A run on another model does not need a second agent.

### Negative

*   A run with a chosen model writes the agent's grant twice.
*   Files make the database backup larger.

### Risks

*   **The grant is not narrowed after a run**, for example after a crash. The next write of the grant repairs it, and until then the agent can call a model that a person with access chose for it.
*   **A mentioned run carries a prompt injection.** The marker and the size limit reduce it. The agent's guardrails and grant bound the effect.

---

## Implementation

| Part | Work |
| --- | --- |
| 1 | Decision 4, the model button in the composer, `run_model_choice` in the agent form, the model on the run page |
| 2 | Decisions 1 to 3 and `MentionField`, for skills, tools, agents and runs |
| 3 | Repositories, objects and pasted links |
| 4 | Files of the workspace |
| Deferred | Decision 5 |

Tests beside those of each part: a caller without the model's scope is refused, a trigger with the new fields is refused, a run that the caller cannot read is neither listed nor resolved, a file name with a path stays in its directory, and a link in a workspace does not lead the search outside.

---

## References

*   [Chat Page ADR](2026-11-26-chat-page.md)
*   [Reasoning Effort ADR](2026-12-23-reasoning-effort.md)
*   [Skill Bundles ADR](2026-11-26-skill-bundles.md)
*   [Run Linking ADR](2026-12-07-run-linking.md)
