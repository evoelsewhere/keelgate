# Catalogs: Skills and Plugins

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** [Catalogs PRD](../prd/catalogs.md)

---

## Context

[Skill Import and Upload](2026-12-23-skill-import-and-upload.md) stores the skills of a plugin and lists its other parts as left out. [Skill Bundles](2026-11-26-skill-bundles.md) delivers skills to a run. The PRD asks for whole skills, whole plugins, and a plain statement of what each harness uses.

### What skills and plugins hold

Counted on 2026-12-23 in the default branches:

| Repository | Skills | With more than `SKILL.md` | Files dropped today | Plugins kept in it |
| --- | --- | --- | --- | --- |
| `anthropics/skills` | 20 | 18 | 173 of 479 | Its catalog groups the skills |
| `anthropics/claude-plugins-official` | 62 | 37 | 0, and 1 over the size limit | 57: 21 with skills, 14 commands, 10 agents, 8 hooks, 15 servers, 12 language servers |
| `openai/plugins` | 571 | 544 | 167 of 4,732 | 67: 51 with skills, 34 servers, 36 ChatGPT apps, 6 commands, 12 agents, 1 hooks |
| `cursor/plugins` | 186 | 21 | 659 of 1,377 | 422: 394 servers, 28 with skills, 9 agents, 4 rules, 3 hooks |
| `github/awesome-copilot` | 506 | 209 | 56 of 1,649 | 118: all name files at the root of the repository |

Of the servers, 430 are remote and 21 are local programs.

### Where files get lost

Traced from a repository to the harness:

1.  `isTextPath` drops every file whose extension is not on a list, and any content that is not UTF-8, in the crawler, the archive reader and the upload.
2.  `bytesPerFile` is 128 KiB.
3.  `POST /internal/v1/blobs` carries contents as JSON strings, which would damage bytes that are not UTF-8.
4.  A folder upload from a browser has no file modes, so a script loses its executable bit.
5.  A plugin's skill that uses `${CLAUDE_PLUGIN_ROOT}` finds nothing there.
6.  Codex lists skills to the model by name alone, unless `features.omit_skill_descriptions` is off. The files arrive, but the model cannot tell what a skill is for.

Folders, text files and modes from Git arrive intact. The announcer in `sandbox-exec` reads only the skills of a repository in the workspace and is not part of this path.

### What the harnesses load

Tested with the pinned versions (Claude Code 2.1.355 with claude-agent-acp 0.119.1, Codex 0.179.0 with codex-acp 2.16.2, OpenCode 1.19.6) against a model that records requests:

| Part | Claude Code | Codex | OpenCode |
| --- | --- | --- | --- |
| A command | A skill with `disable-model-invocation`, called as `/name` with arguments | A skill, called as `$name` | The `command` key of the config, called as `/name` |
| An agent | The `agents` option of the session | `[agents.<name>]` in `config.toml` with a file | The `agent` key of the config |
| A local MCP server | Declared at session start | Declared in `config.toml` | Declared at session start |
| Hooks | From managed settings, also with `allowManagedHooksOnly`. The exec form starts one binary without a shell, which Landlock allows | Off through `hooks = false` | Only as JavaScript that runs inside the harness |

A hook that the workspace's own settings declared did not run in that test. With `disableAllHooks`, as today, none does.

OpenCode replaces `{env:NAME}` and `{file:path}` anywhere in the text of its config, before it reads the JSON. A command from a plugin could take the run token that way. An opening brace written as `\u007b` is not replaced.

### Goals

*   One form for a plugin of any format, and one table that says what each harness uses.
*   A plugin's program has the same confinement as a command the agent types.

### Non-Goals

*   The native plugin loaders of the harnesses. See decision 2.

---

## Considered Options

### Decision 1: Where plugins live

*   **Option A (chosen):** In skills-service, as the plugin rows that a source already has, now with their files and components. One import, one update check, one store of blobs.
*   **Option B (rejected):** A new service or a second set of tables. Every import would write to two places.

### Decision 2: How parts reach a harness

*   **Option A (chosen):** keelgate reads the parts and gives each harness its own form: a skill folder, an option, a config entry. The plugin's files lie beside them, read-only.
*   **Option B (rejected):** Hand the plugin folder to the harness (`--plugin-dir`, a Codex marketplace). The harness would then start hooks, servers, language servers and monitors on its own, in the agent container, and each new kind of part in a later version would be on by default. OpenCode has no such loader for these formats.

### Decision 3: Where hooks run

*   **Option A (chosen):** Claude Code starts one platform binary for every hook event. It finds the accepted hooks of the run and runs their commands in the run's sandbox.
*   **Option B (rejected):** Write the plugin's hooks into the settings. They would run in the agent container, which holds the run token and can reach the platform's services.
*   **Option C (rejected):** Leave hooks out everywhere. Claude Code can do it safely, and most published hooks are for it.

### Decision 4: How local MCP servers run

*   **Option A (chosen):** A platform binary stands in for the server in every harness. It starts the program in the sandbox on first use and passes messages.
*   **Option B (rejected):** A container per server. It needs an image, a lifecycle and a network identity for something the agent can already start by hand.

### Decision 5: What a bundle holds

*   **Option A (chosen):** Skills and plugins, side by side. A plugin in a bundle is whole.
*   **Option B (rejected):** Assign plugins to agents directly. That is a second scope, a second list on every agent and a second path at run start.

---

## Decision

### 1. The model

A catalog item is a skill or a plugin. A plugin has a manifest, files and components. A component has a kind, a name that is unique within its kind, a description, the file it comes from, and a definition:

| Kind | Read from | Definition |
| --- | --- | --- |
| `skill` | As in the import ADR | The skill, stored as before |
| `command` | `commands/**/*.md`, `prompts/`, manifest key `commands` | Argument hint, tools, body |
| `agent` | `agents/*.md`, manifest key `agents` | Tools, model, body |
| `rule` | `rules/*.mdc` and `.md`, manifest key `rules` | Always on, or file patterns |
| `hook` | `hooks/hooks.json`, `hooks.json`, manifest key `hooks` | Event, matcher, command, timeout, format |
| `mcp_server` | `.mcp.json`, `mcp.json`, manifest key `mcpServers` | `stdio` with command, arguments and environment, or `http` with address and headers |
| `lsp_server`, `output_style`, `app`, `extension`, `theme`, `monitor`, `other` | Their files or keys | Name only |

A header or environment value that has a placeholder, or whose name reads like a credential, is not stored in the definition. Only its name is.

The formats differ in the place of the manifest, in what a manifest key replaces, and in the spelling of hook events. `source.ReadPlugin` maps them, with the rules of the import ADR for skills applied to each kind. A plugin of `github/awesome-copilot` that names files under `extensions` gets them from the root of the repository, at the paths that its build gives them.

### 2. What each harness uses

This table is code (`internal/skills/support.go`). The API returns it for each component, with the reason for a "no", and run start uses the same function.

| Kind | Claude Code | Codex | OpenCode |
| --- | --- | --- | --- |
| Skill | Yes | Yes | Yes |
| Command | Yes, `/name` | Yes, `$name` | Yes, `/name` |
| Agent | Yes | Yes, tool limits do not apply | Yes, tool limits do not apply |
| Rule | Yes, as instructions | Yes, as instructions | Yes, as instructions |
| Hook, Claude Code or Codex format, type `command`, no `if` | Once accepted | No | No |
| Other hooks | No | No | No |
| Remote MCP server | Through the tool gateway | Through the tool gateway | Through the tool gateway |
| Local MCP server | Once accepted | Once accepted | Once accepted |
| Every other kind | No | No | No |

A plugin agent runs on the run's model. The `model` of its file names a model of the author's subscription, which the run may not use. `permissionMode`, `hooks` and `mcpServers` in an agent's frontmatter are ignored.

### 3. Storage

`skill_source_plugins` gains the manifest's fields, the format, `components` and the files that were left out. New tables:

*   `skill_source_plugin_files`: source, plugin, file, blob, size, mode. All files of the plugin, those of its skills included. Blobs are shared with skills, and are deleted when neither refers to them.
*   `skill_plugin_programs`: source, plugin, component, digest, and who accepted it when.

`skill_bundles` gains `plugins`, a list of source and plugin.

A file is stored whatever its type. A flag says when it is not text. `bytesPerFile` becomes 4 MiB and `runSkillBytes` 32 MiB. A plugin holds up to 2,000 files and 16 MiB. The blob API answers text as before and other contents in base64 under a second key.

The first read of a repository keeps text only, to find the catalog. The contents of the chosen plugins and skill folders are then read in full.

A folder upload has no modes. A file whose content starts with `#!` is executable then.

### 4. Bundles

A bundle holds up to 50 skills and 20 plugins, and at least one item. A plugin brings its current skills and its other parts, and follows accepted updates.

An import now makes a bundle that holds the plugin. A bundle that an earlier import made keeps its list of skills and still follows the plugin's skills. Someone can add the plugin to it.

Removing a source is refused while a bundle holds one of its plugins, as for skills.

`SkillBundle` gains `plugins`, a list of `source` and `name`, and `skills` may then be empty. A `SkillMarketplace` still serves skills only: it follows its branch without anyone accepting a version, so nothing in it could be accepted once.

The scopes stay: `skills:read`, `skills:write`, `skills:bundles:write` and `skills:bundle:<slug>:use`. Putting an item in a bundle needs `skills:bundles:write`. Accepting a program needs `skills:write`.

### 5. Accepting programs

A program is a hook or a local MCP server. Its digest is a SHA-256 over its definition and over path, blob and mode of every file of the plugin, because a command can run any of them.

An acceptance holds the digest. It is valid while the digest is the same, so any change to the plugin ends it. The person who accepts sends the digests they saw, and a different one is refused. An import and an update can accept programs in the same step, from the preview that shows them. A source that follows its branch never accepts a program by itself.

Accepting and taking back are the event `skills.plugin.updated.v1`, with the plugin, the programs and their digest.

### 6. Delivery to a run

keelgate-agents sends the agent's harness with its bundles. skills-service answers with the skills, as today, and with the plugins: the files, the components that the harness uses, and accepted programs. The record of the run keeps for each part whether it was delivered and why not. Skill files, plugin files and the check of `skills:bundle:<slug>:use` go through the same blob request.

session-manager writes below the run's config folder, which the agent can only read:

| Path | Holds | Seen by the sandbox |
| --- | --- | --- |
| `skills/.claude/skills/<name>/` | Skills, as today, and for Claude Code and Codex each command as a skill that the model does not call by itself | Yes |
| `skills/plugins/<plugin>/` | The files of the plugin | Yes |
| `plugins.json` | The hooks and local servers of the run | No |

In the text of a delivered skill, command or agent, `${CLAUDE_PLUGIN_ROOT}` and the names the other tools use for it become the plugin's folder. A plugin's skill ends with a line that names this folder.

Text that goes into OpenCode's config has its opening braces escaped, so that nothing in it is replaced. Codex gets skill descriptions in its list.

Commands, agents and servers keep their own names. When a name is taken in the run or by the harness, the plugin's name goes in front.

### 7. Hooks

The managed settings of the image change from "no hooks" to "managed hooks only", and list one hook for each supported event: `keelgate-shell plugin-hook`. Hooks from the workspace, from skills and from agents stay off, as before.

The binary reads `plugins.json`, picks the hooks whose event and matcher fit, and runs each command in the sandbox with the event on standard input, `CLAUDE_PLUGIN_ROOT` set, and the hook's timeout. It passes on exit code 2, a block, a denial, changed input and added context, and nothing else. Without a sandbox it does nothing: the agent cannot run commands then either. `SessionStart` hooks therefore run after the sandbox has started, before the next event is answered. A `Stop` hook that blocks ten times in a row is no longer asked.

`sandbox-exec` gains `Attach`, an exec with standard input, for hooks and servers. It has the token check of `Execute`.

The agent could make the binary read another file by changing its own environment. It would then run a command of its choice in its own sandbox, which it can do anyway.

### 8. Local MCP servers

Each accepted server is declared to the harness as `keelgate-runtime-mcp plugin-server <name>`. It offers two tools, `list_tools` and `call_tool`. The first use starts the program in the sandbox. Before there is a sandbox, both answer that the agent has to provision one. Two fixed tools work in every harness, also in those that read the tool list only once.

`${NAME}` in a definition is filled from the environment of the sandbox. A server that needs a credential gets one only when that environment has it.

These calls do not pass the tool gateway and have no tool scopes. The program can do what a command of the agent can do: its requests leave through the proxy, which decides on each one and adds credentials.

### 9. Remote MCP servers

The console opens its form for MCP servers with the name and the address of the component. An admin enters credentials there. The tool gateway reads the tools, and an agent gets them by tool grant. The plugin's page compares addresses to say that a server exists. No part of this is automatic, and an address on the local machine is not offered.

### 10. API

New routes of skills-service, beside the existing ones:

| Route | Does | Scope |
| --- | --- | --- |
| `GET /v1/plugins` | Lists the tenant's plugins | `skills:read` |
| `GET /v1/plugins/{source}/{name}` | A plugin with its components, files and bundles | `skills:read` |
| `GET /v1/plugins/{source}/{name}/file?path=` | One file | `skills:read` |
| `PUT /v1/plugins/{source}/{name}/programs` | Accepts programs or takes them back | `skills:write` |

A skill's answer gains its frontmatter, its references and its plugins. A file's answer says whether it is text, an image or binary. Image bytes come in base64 inside JSON, so no address of the console serves a file from a plugin with a type of its own.

### 11. Console

The pages move from `/skills` to `/catalogs`, and the old addresses redirect. The API paths of the console's server stay. The Model Gateway page "Catalog" becomes "Model catalog".

---

## Validation

*   Recorded plugins of each format, cut to a few files, give the expected components.
*   A skill with folders, a script with its mode and a binary file is written to the run folder byte for byte, for each harness.
*   A changed byte in any file of a plugin ends the acceptance of its programs. A run after that gets the plugin without them.
*   An unaccepted hook or server is in the run record as not accepted and is in no file of the run.
*   The hook binary runs nothing without a sandbox, passes a denial on, and drops other fields.
*   With the pinned Claude Code under Landlock, a hook of the workspace does not run and a managed one does.
*   A user of another tenant, and a bundle that does not hold the plugin, get no plugin file.

---

## Consequences

### Positive

*   A catalog item is whole, in the console and in a run.
*   One plugin serves three harnesses, whatever tool it was written for.
*   No program from a plugin runs outside a sandbox.

### Negative

*   keelgate follows four plugin formats, and a new kind of part does nothing until it is added here.
*   Claude Code starts one small process for each hook event of every run.
*   A local server's tools are one step further away for the model than native ones.
*   Image and font files make the database larger. The limit for a tenant bounds it.

### Neutral

*   Hooks for Codex can follow. Its hooks have the same format, and it starts them through a shell that is already the platform's binary.

---

## Related Decisions

*   [Skill Import and Upload](2026-12-23-skill-import-and-upload.md): reading sources, previews, updates. Its lists of text file types and of parts left out are replaced here.
*   [Skill Bundles](2026-11-26-skill-bundles.md): bundles and the delivery to a run.
*   [Sandbox Exec Trust Boundary](2026-09-18-sandbox-exec-trust-boundary.md): why commands run in the sandbox only.
*   [Per-Session Home Isolation](2026-06-04-per-session-home-isolation.md): Landlock and what a harness may start.
*   [Console Connections, MCP Servers and OAuth Clients](2026-12-23-console-connections-tools-and-clients.md): the form for MCP servers.
