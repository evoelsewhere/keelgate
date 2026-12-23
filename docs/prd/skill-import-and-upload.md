# Skill Import and Upload - Product Requirements Document

**Status:** Approved  
**Created:** 2026-12-23  
**Last Updated:** 2026-12-23  
**Owner:** khuonghung  
**Stakeholders:** Tenant admins, platform engineers, agent authors

---

## Executive Summary

A team can add skills and bundles to keelgate in the browser: from the plugin marketplaces of Claude Code, Codex, Cursor and similar tools, from any Git repository on GitHub, or as an uploaded file. keelgate shows what it will add before it adds it, keeps the reviewed version, and says when the source has a newer one. This replaces the marketplace part of US-005 in [Console Administration](console-administration.md).

---

## Problem Statement

### Current State

Skills reach keelgate in one way. An operator writes a `SkillMarketplace` file with a GitHub App of its own and applies it on the server. keelgate then lists every folder with a `SKILL.md` in that repository. A bundle can be made in the console, one skill at a time.

### User Pain Points

*   **Public skills need a GitHub App:** Reading a public repository takes an App, an installation and a private key.
*   **Plugins lose their shape:** Marketplaces of other tools group skills into plugins. keelgate lists the skills one by one, and an admin builds the bundle again by hand. A plugin that lives in a repository of its own is not found.
*   **No way in for a file:** A skill that someone wrote on a laptop needs a repository first.
*   **Changes arrive unseen:** A marketplace that follows a branch gives every new commit to agents within minutes. For a third-party repository, nobody has read that commit.

---

## Goals and Objectives

### Primary Goals

1.  Skills are imported from the marketplaces of Claude Code, Codex and Cursor, and from any repository with skills, without a file on the server.
2.  A plugin becomes a bundle in one step.
3.  A skill, or a set of skills, is uploaded as a file.
4.  Nobody runs a third-party skill in a version that no admin of the team has accepted.

### Factory Value

*   **Agent effectiveness:** Published skills are ready for an agent in minutes.
*   **Repeatability:** Every agent with a bundle gets the same version, whichever harness it runs.
*   **Factory management:** Each skill shows its source, its version, and who accepted it.

### Success Metrics

*   An admin imports a plugin from a public marketplace and gives its bundle to an agent in under three minutes.
*   Uploading a skill folder takes one step and needs no repository.

### Non-Goals

*   Running the other parts of a plugin: hooks, commands, agents, MCP servers and language servers. They are listed as not imported. [Catalogs](catalogs.md) changed this later.
*   Editing a skill in the console.
*   Publishing skills from keelgate to a marketplace.
*   Marketplaces that exist only behind a private API.

---

## User Stories

### US-001: Import from a marketplace

**As a** tenant admin,  
**I want to** choose plugins and skills from a marketplace,  
**So that** my agents can use what is already published.

**Acceptance Criteria:**

- [ ] **Skills > Add skills** offers well-known marketplaces, an address field for any other, and an upload.
- [ ] The address field accepts `owner/repo` and a repository link, with a branch, a tag or a folder in it.
- [ ] A preview lists the plugins and skills with name and description, before anything is saved. It can be searched.
- [ ] I choose whole plugins or single skills. A chosen plugin becomes a bundle with its skills, unless I turn that off.
- [ ] For each plugin the preview names the parts that are not imported, and warns when a skill refers to them.
- [ ] A public repository needs no GitHub connection. A private one is read through a [connected GitHub integration](console-setup.md).
- [ ] An entry whose source keelgate cannot read is shown with the reason. The others can still be imported.

### US-002: Import from a repository

**As a** tenant admin,  
**I want to** add the skills of a repository that is not a marketplace,  
**So that** my team can keep its skills where it works on them.

**Acceptance Criteria:**

- [ ] The same field and the same preview are used. keelgate finds every folder with a `SKILL.md`.
- [ ] Skills that the repository keeps in several folders for several tools are listed once.

### US-003: Upload

**As a** skill author,  
**I want to** upload a skill or several,  
**So that** I can use them without a repository.

**Acceptance Criteria:**

- [ ] A folder, a `.zip` file or a `.skill` file is accepted, also by drag and drop.
- [ ] A file can hold one skill, several skills, or a plugin. With several, I can make a bundle of them in the same step.
- [ ] The preview shows each skill, its files, and what is wrong with it: a missing description, a name that is taken, a file that is too large or not text.
- [ ] Uploading a skill again replaces it after showing which files change.
- [ ] A skill shows who uploaded it and when, and can be downloaded.

### US-004: Accept updates

**As a** tenant admin,  
**I want to** see what changed before agents get a new version,  
**So that** a third-party change cannot reach a run unread.

**Acceptance Criteria:**

- [ ] An imported source stays at the version I accepted. Its page says when a newer one exists.
- [ ] The update shows added, changed and removed skills, and the changed lines of each file. I accept it or leave it.
- [ ] A source that belongs to my organization can be set to follow its branch without asking.
- [ ] A bundle made from a plugin gets the plugin's added and removed skills when I accept the update, unless someone has edited the bundle.

### US-005: Remove

**As a** tenant admin,  
**I want to** remove a source or an uploaded skill,  
**So that** agents stop getting it.

**Acceptance Criteria:**

- [ ] Before removing, the console names the bundles and agents that use it. Removing is refused while a bundle holds one of its skills.
- [ ] Runs in progress keep the skills they started with.

---

## Scope

### In Scope

*   The formats of Claude Code, Codex and Cursor marketplaces and plugins, and the Agent Skills format. Others that use one of these formats work as well.
*   Repositories on GitHub.
*   Sources declared as `SkillMarketplace` files. They are shown as before and are read-only in the console.

### Out of Scope

*   Repositories on GitLab and other hosts. They can follow with the integrations of part 6.
*   Plugins that are distributed only as an npm package or by a private API.
*   A review of skills by a model.

---

## Requirements

### Security

*   A skill is text that instructs an agent, and scripts the agent may run. The preview says so for every source outside the organization, and lists the scripts.
*   keelgate reads the files of a source and never runs them.
*   An import names one commit. What was previewed is what is saved, and what agents get.
*   Uploaded archives are read with limits on their size, the number of files and the unpacked size. Links and paths that leave the archive are refused.
*   Importing, uploading, accepting an update and removing need `skills:write`, which only `platform-admin` holds by default. Each is an event with the person, the source and the version.
*   What a run may do is not changed by a skill. Policy still decides on each action.

### Reliability

*   Uploaded skills are in the database, and so in its backup.
*   Imported skills are kept too, so that agents get them while GitHub cannot be reached, or after the source was deleted.

### Limits

*   The limits of a marketplace hold for each source and for uploads: the number of skills, the files of a skill, the size of a file, and the total for a tenant. The preview says which limit an item is over.

---

## Risks and Mitigations

| Risk | Mitigation |
| --- | --- |
| A third-party skill tells an agent to do harm. | The version is fixed, changes are shown, scripts are listed, and policy limits every action of the agent. |
| A plugin works only with its hooks or MCP server. | The preview names the parts that are missing. |
| Another tool changes its marketplace format. | An entry that is not understood is shown with the reason, and does not stop the rest. |
| Two sources hold a skill with the same name. | A skill is identified by its source and path. The preview says when a bundle would hold two of the same name. |

---

## Open Questions

None.
