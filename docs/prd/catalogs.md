# Catalogs: Skills and Plugins - Product Requirements Document

**Status:** Approved  
**Created:** 2026-12-23  
**Last Updated:** 2026-12-23  
**Owner:** khuonghung  
**Stakeholders:** Tenant admins, platform engineers, agent authors

---

## Executive Summary

The console shows a skill as what it is, a folder with scripts, references and assets, and it takes in whole plugins: their skills, commands, agents, rules, hooks and servers. Each part says what it does in Claude Code, Codex and OpenCode before someone gives it to an agent. "Skills" becomes "Catalogs" in the console, with Skills, Plugins, Bundles and Sources inside it.

This changes one decision of [Skill Import and Upload](skill-import-and-upload.md): running the other parts of a plugin is no longer a non-goal.

---

## Problem Statement

### Current State

Skills are imported from the marketplaces of Claude Code, Codex, Cursor and Copilot, from GitHub repositories and by upload. A plugin becomes a bundle of its skills. Everything else in it is listed as "not imported".

### User Pain Points

*   **A skill looks like one file.** Its page shows `SKILL.md` as the content and the rest as a list of names in a side card. Nobody sees that a skill has 80 fonts, 12 scripts and a reference guide.
*   **Files are missing, without a word at the agent.** Files that are not text, and text files over 128 KiB, are dropped at import. In `anthropics/skills`, the marketplace most people try first, that is 173 of 479 files: every font of `canvas-design` and every schema that the Word, Excel and PowerPoint skills validate against.
*   **Half a plugin is not the plugin.** Of the 57 plugins kept in `anthropics/claude-plugins-official`, 14 have commands, 10 agents, 8 hooks and 15 servers. A plugin whose value is a command arrives empty, or cannot be imported at all.
*   **118 plugins of `github/awesome-copilot` import nothing.** They name files that live at the root of the repository.
*   **The name is wrong.** "Skills" does not say that there are plugins, bundles and sources.

---

## Goals and Objectives

### Primary Goals

1.  Every file of a skill reaches a run, with its folders, bytes and executable bit, and the console shows the same tree.
2.  A plugin is one item with all its parts. An agent gets each part its harness can use.
3.  Before anyone assigns a plugin, the console says which harness uses which part, what the plugin wants to run, and what an admin accepted.
4.  A plugin gives an agent no access that the agent does not already have.

### Factory Value

*   **Agent effectiveness:** Published plugins work as their authors wrote them.
*   **Repeatability:** One catalog item gives Claude Code, Codex and OpenCode the same commands, agents and rules.
*   **Factory management:** Every program from outside has a person who read and accepted it.

### Success Metrics

*   A skill with binary assets and nested folders arrives in a run of each harness with the same files and modes as its source.
*   A person can say from the plugin's page alone what an OpenCode agent will not get.

### Non-Goals

*   Editing skills or plugins in the console, and publishing them.
*   Language servers, output styles, themes, status lines, monitors, ChatGPT apps and Copilot extensions. They are shown with the reason.
*   Running a plugin's program outside a run's sandbox, for any reason.
*   Hooks for Codex and OpenCode in this release.
*   Other catalogs than GitHub repositories and uploads.

---

## User Stories

### US-001: See what a skill holds

**As an** agent author,  
**I want to** open a skill and see all of it,  
**So that** I know what my agent gets.

**Acceptance Criteria:**

- [ ] The page shows the folder tree with sizes, and marks scripts.
- [ ] Selecting a file shows it: Markdown as text with headings, code with line numbers and colors, images as images. A binary or very large file says so and can be downloaded with the skill.
- [ ] The page lists what the frontmatter sets, in the author's keys.
- [ ] The page lists the files that `SKILL.md` refers to, and marks a reference to a file that is not there.
- [ ] A file that was left out is named with the reason.

### US-002: See what a plugin holds

**As a** tenant admin,  
**I want to** see every part of a plugin and what it means here,  
**So that** I do not assign something that does nothing, or does too much.

**Acceptance Criteria:**

- [ ] The page shows the manifest's name, version, author, license and source, and every part in its own section.
- [ ] A table shows for each kind of part whether Claude Code, Codex and OpenCode use it. A "no" has a reason in plain words.
- [ ] Hooks and local servers show the exact command, and the files it runs can be opened from there.
- [ ] A remote server shows its address and the credentials it wants, by name only.

### US-003: Import a plugin

**As a** tenant admin,  
**I want to** import a plugin with its parts,  
**So that** my agents get what the author published.

**Acceptance Criteria:**

- [ ] The preview shows the same structure as the plugin's page, before anything is saved.
- [ ] A plugin without skills can be imported. When no harness uses any of its parts, the preview says so and no bundle is made of it.
- [ ] A plugin of `github/awesome-copilot` that names files at the root of the repository gets those files.
- [ ] An upload of a plugin folder or ZIP file works the same way.

### US-004: Accept what a plugin runs

**As a** tenant admin,  
**I want to** read a hook or a local server and accept it,  
**So that** no program from outside runs because someone clicked "Import".

**Acceptance Criteria:**

- [ ] Nothing that a plugin runs by itself is on after an import.
- [ ] I accept each hook and each local server on its own, and can take it back.
- [ ] The page shows who accepted it and when.
- [ ] A change to any file of the plugin ends the acceptance. The page says so.

### US-005: Connect a remote server

**As a** tenant admin,  
**I want to** connect a plugin's MCP server from the plugin's page,  
**So that** agents use its tools under the usual grants.

**Acceptance Criteria:**

- [ ] The page shows for each server the address, what it asks for, and whether it is connected. When it cannot be, it says why.
- [ ] **Connect** opens the usual form with everything filled in but the secrets. I can test before I save.
- [ ] Afterwards the page leads to the server and to granting its tools to an agent.
- [ ] When an update changes a server's address or headers, the page asks me to review it. Until then nothing changes for agents.
- [ ] Assigning the plugin gives no agent a tool of the server. That takes a tool grant, as before.

### US-009: Fill in a plugin's options

**As a** tenant admin,  
**I want to** fill in what a plugin asks for,  
**So that** it works with our account and our addresses.

**Acceptance Criteria:**

- [ ] The page shows each option with its title and description, and a field for its type.
- [ ] A wrong value is refused with the reason.
- [ ] A secret option is entered only in the form of an MCP server and is stored with its credentials.
- [ ] A part that needs an empty option stays off and says which one.

### US-006: Give a plugin to an agent

**As an** agent author,  
**I want to** put plugins in a bundle beside skills,  
**So that** an agent gets both.

**Acceptance Criteria:**

- [ ] A bundle holds skills, plugins, or both. A plugin in a bundle is whole and follows its accepted updates.
- [ ] Existing bundles keep their skills and their assignments.
- [ ] While I choose bundles for an agent, the console names the parts that the agent's harness will not use, and the programs that wait for an admin.
- [ ] A command and an agent of a plugin can be tagged in a message, like a skill.
- [ ] A run shows the plugins it started with, and for each part whether it was delivered.

### US-007: Find it under the new name

**As a** user of the console,  
**I want to** find skills and plugins under "Catalogs",  
**So that** the name says what is there.

**Acceptance Criteria:**

- [ ] The sidebar, the page titles, the breadcrumbs and the links say "Catalogs", with Skills, Plugins, Bundles and Sources inside it.
- [ ] Every old address under `/skills` leads to the new one.
- [ ] The page of models in Model Gateway is called "Model catalog", so the two cannot be mixed up.

### US-008: Use what a repository brings

**As an** agent author,  
**I want to** let an agent use the skills, commands and agents of the repository it works on,  
**So that** it works the way that team works, whichever harness it runs.

**Acceptance Criteria:**

- [ ] An agent has the setting "Use what the repository brings", which says what that includes and what it does not. The organization has a default.
- [ ] A run from a GitHub trigger, or with a tagged repository, has the repository's skills, commands, agents and rules in its first turn, under the repository's name.
- [ ] A repository that is cloned later is announced to the agent, for all formats and for packages below the root.
- [ ] Hooks, servers and settings of a repository never run or apply.
- [ ] The run's page shows catalog items and repository items apart, each with its source and commit, and what was left out and why.
- [ ] From there I can import the repository in Catalogs.

---

## Scope

### In Scope

*   The plugin formats of Claude Code, Codex, Cursor and Copilot, and the shared Agent Plugins format.
*   Delivery to the three harnesses, with their own plugin and command mechanisms and names.
*   Text parts of repositories on GitHub that a run works on.
*   `SkillBundle` files can name plugins of an imported source.

### Out of Scope

*   Gemini CLI extensions, Kiro powers and other formats that no harness here runs. Their skills are found when they use `SKILL.md`.
*   Plugins from a `SkillMarketplace` file. It still serves skills only.

---

## Requirements

### Security

*   **Who is this agent?** Unchanged. A plugin has no identity. What it runs is the agent's run.
*   **What can it access?** A plugin's program runs only in the run's sandbox, where the agent's own commands run, and its traffic passes the same proxy and policy. A plugin's part never adds a scope, a grant, an environment or a network target.
*   **How does it connect?** A remote server is reached through the tool gateway. Credentials are never read from a plugin. The console shows their names.
*   A repository of a run is not reviewed by anyone here. Only its texts are used, from its default branch, and only when the agent can read it.
*   Accepting a program needs `skills:write` and is an event with the person, the plugin and the digest.
*   Nothing of a plugin runs in skills-service, in the console or in the agent container.

### Compatibility

*   API paths, scope names, event types and resource kinds of skills and bundles stay.
*   An imported plugin from before this release keeps working as skills. Its other parts come with the next import or update.

### Limits

*   A file is up to 4 MiB, a plugin up to 2,000 files and 16 MiB, and a run starts with up to 32 MiB of catalog files. The preview says which limit an item is over.

---

## Risks and Mitigations

| Risk | Mitigation |
| --- | --- |
| An accepted hook does harm. | It has what the agent has: the sandbox, the proxy and the policy. It cannot reach the agent container, another run or a credential. |
| A plugin changes after an admin accepted it. | External sources stay at the accepted version, and any changed file ends the acceptance of its programs. |
| A plugin's text tells an agent to do harm. | As for skills: the version is fixed, changes are shown, and policy limits every action. |
| People expect a hook to work with Codex. | The page, the bundle and the agent's settings say that it does not. |
| Names of parts collide. | The first one in bundle order keeps its name, and a later one gets the plugin's name in front. The run says so. |

---

## Open Questions

None.
