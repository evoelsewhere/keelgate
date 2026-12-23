## Why

The console shows a skill as one file, drops files on import, and leaves out everything of a plugin but its skills. Evidence, counted and tested on 2026-12-23:

- `anthropics/skills` holds 479 files in 20 skills. 173 of them, every font and XML schema, are dropped as "not a text file".
- `POST /internal/v1/blobs` carries contents as JSON strings, which cannot hold them either.
- The 118 plugins that `github/awesome-copilot` keeps in its repository import with no skill.
- An agent on Codex 0.179 gets a list of skill names without descriptions.
- Of 57 plugins in `anthropics/claude-plugins-official`, 14 have commands, 10 agents and 8 hooks. All are "not imported".

It touches "What can it access?": a plugin can bring programs. They run only in the sandbox, once an admin accepted them. The other two questions are unchanged: the run keeps its identity, and credentials stay in the tool gateway and the proxy.

The problem, the goals and the user stories are in the [Catalogs PRD](../../../../docs/prd/catalogs.md), the decisions in the [ADR](../../../../docs/adr/2026-12-23-catalogs-skills-and-plugins.md).

## What Changes

- A skill's page shows its folder tree and every file. All files reach a run.
- A plugin is an item with a page: its commands, agents, rules, hooks and servers, and what each harness uses.
- Hooks and local servers wait for an admin, one by one.
- Bundles hold skills and plugins.
- "Skills" becomes "Catalogs" in the console, and the addresses move from `/skills` to `/catalogs`.

## Capabilities

### New Capabilities

- `catalog-plugins`: plugins, their parts, what a harness uses and what an admin accepts.
- `repository-content`: what a run uses from the repository it works on.

### Modified Capabilities

- `skills`: the content of a skill, bundles with plugins, names and addresses.

## Impact

- Code: `internal/skills`, `internal/agents`, `sessionmanager`, `sandbox-exec`, `keelgate-shell`, `keelgate-runtime-mcp`, the console.
- API: new routes under `/v1/plugins`, and new fields. No route, scope or resource kind is renamed or removed.

## Out of scope

- Hooks for Codex and OpenCode, language servers, output styles, ChatGPT apps.
- Editing skills or plugins in the console.
