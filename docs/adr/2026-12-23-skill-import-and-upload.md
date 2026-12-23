# Skill Import and Upload

**Status:** Accepted (Amended 2026-12-23)  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** [Skill Import and Upload PRD](../prd/skill-import-and-upload.md)

---

## Context

[Agent Skills](2026-08-17-agent-skills.md) reads each `SkillMarketplace` from one GitHub repository with a GitHub App of its own, and keeps the result in Redis. A new commit on the branch is served within minutes. [Skill Bundles](2026-11-26-skill-bundles.md) groups skills by hand.

The PRD asks for imports from the marketplaces of other tools, for uploads, and for versions that an admin has accepted.

### What the marketplaces look like

Read on 2026-12-23 from the public repositories, without signing in:

| Repository | Catalog file | Plugins | Where the plugins are |
| --- | --- | --- | --- |
| `anthropics/claude-plugins-official` | `.claude-plugin/marketplace.json` | 316 | 55 in the repository, 260 in other GitHub repositories, 1 by a command |
| `openai/plugins` (Codex) | `.agents/plugins/marketplace.json` | 65 | 62 in the repository, 3 in others |
| `cursor/plugins` | `.cursor-plugin/marketplace.json` | 421 | All in the repository. It also has a `.claude-plugin` catalog with 2. |
| `github/awesome-copilot` | `.github/plugin/marketplace.json` | 285 | 118 in the repository, 167 in others |
| `anthropics/skills` | `.claude-plugin/marketplace.json` | 5 | In the repository. Each entry lists its skills. |

Most entries in other repositories name a commit. The archives unpack to 21 to 71 MB, nearly all of it outside the skills.

The directories of claude.ai and ChatGPT, the website cursor.com/marketplace and the index of skills.sh are not repositories. They need an account or have no public index, so keelgate cannot list them. A skill they point to can be imported from its own repository.

### Goals

*   One reader for all catalog formats, which adds a format without a new flow.
*   Imported and uploaded skills reach a run on the path that exists today.

### Non-Goals

*   Plugins from npm, from an archive address, or by a command. They are listed with the reason. A command in a catalog is never run.

---

## Considered Options

### Decision 1: Where imported skills are kept

*   **Option A (chosen):** In the database of skills-service. An upload has no other copy, an accepted version must survive a deleted repository, and one place serves both.
*   **Option B (rejected):** In Redis, like declared marketplaces. Redis is a cache here and may lose everything.
*   **Option C (rejected):** An object store. The bundle has none, and the files are small text.

### Decision 2: How a public repository is read

*   **Option A (chosen):** Over GitHub's public Git and archive addresses, without a token. The commit comes from the Git reference listing and the files from the archive of that commit.
*   **Option B (rejected):** The REST API without a token. It allows 60 calls an hour for one address, and one marketplace can need hundreds.
*   **Option C (rejected):** An App for every source, as today.

### Decision 3: How stored skills are served

*   **Option A (chosen):** As another reader behind the existing crawler interface. The cache, the search, the bundles, the delivery to runs and the usage pages work without a change.
*   **Option B (rejected):** A second path next to marketplaces. Every page and the run start would ask two places.

---

## Decision

### 1. Storage

skills-service gains these tables:

*   `skill_sources`: tenant, slug, kind (`marketplace`, `repository` or `upload`), display name, origin (`internal` or `external`), owner, repository, folder, branch or tag, the name of the GitHub integration when one is used, `follow`, accepted version, newest seen commit, last check and its error, version for concurrent edits, and who created and changed it. The slug shares one namespace with declared marketplaces, and a declared one wins.
*   `skill_source_plugins`: source, plugin name, description, repository, folder and commit of the accepted version, and the parts that were not imported.
*   `skill_source_skills`: source, plugin, path, the fields of a skill that are cached today, and its files with size, mode and blob hash.
*   `skill_blobs`: tenant, Git blob hash, size and content. The same file is kept once for a tenant. A blob that no skill refers to is deleted in the transaction that drops the last reference.
*   `skill_drafts`: a preview for the person who started it. It holds the commit and the chosen source for one hour, and for an upload also its files.

`skill_bundles` gains the plugin it was made from, and whether someone has edited it since.

### 2. Reading a source

The address field accepts `owner/repo`, `owner/repo@ref`, and links to a repository, a branch, a tag or a folder on `github.com`. Any other host is refused.

keelgate resolves the reference to a commit and reads the archive of that commit as a stream, with the limits of section 5. It looks for a catalog in this order: `.claude-plugin/marketplace.json`, `.agents/plugins/marketplace.json`, `.cursor-plugin/marketplace.json`, `.github/plugin/marketplace.json`, `.plugin/marketplace.json`, `marketplace.json`. With several, the one with the most plugins is shown and the others can be chosen. Without one, a plugin manifest at the root makes the repository one plugin. Without that, every folder with a `SKILL.md` is a skill, as in a declared marketplace.

One internal form holds an entry of any format: name, description, source, skill folders and strictness. The kinds of source are:

| In the catalog | Read as |
| --- | --- |
| A path, `local`, or an object with only a `path` | A folder of the same commit |
| `github`, `url`, `git-subdir` with a GitHub address | Another repository, at its `sha`, else at the commit of its `ref` |
| `npm`, `archive`, `command`, another host, anything unknown | Shown as not supported |

A path that leaves its repository is refused. A `sha` wins over a `ref`.

The skills of a plugin are found by the rules of its format. The default folder is `skills/`. A `skills` key adds folders in the Claude Code format and replaces the default in the Cursor and Codex formats. A `SKILL.md` at the root of a plugin counts only when there is no `skills/` folder and no `skills` key. An entry whose source is the root of the marketplace, and which lists skills, has only those.

A skill needs a `name` and a `description` in its frontmatter, as today. Fields that a tool added are kept in the file and otherwise ignored.

### 3. Preview and import

1.  The preview of a marketplace comes from its catalog alone. The contents of a plugin are read when it is opened or chosen, so that a list of hundreds costs one download.
2.  For each chosen plugin the preview lists its skills with their files and scripts, and names the hooks, commands, agents, MCP servers, language servers and rules it will leave out. It warns when a skill refers to the plugin's root folder or to a file outside its own folder.
3.  The import stores the commits that were previewed. It never resolves a reference again.
4.  A plugin becomes one bundle unless the person turned that off. The bundle's slug is the plugin's name, with the source's slug in front when that name is taken.

One import takes up to 20 plugins from other repositories. Importing again from the same marketplace adds to its source.

### 4. Updates

skills-service checks the reference of each source every six hours and when a person asks. A changed catalog or commit is recorded as "update available". Nothing else happens to an external source.

The update page reads the new commit into a draft and compares it by blob hash: skills added, changed and removed, and the changed lines of each file. Accepting stores the draft in one transaction. A source with origin `internal` can have `follow`, and is then accepted without a person. `follow` is refused for `external`.

An accepted update changes the bundles made from its plugins, except edited ones. A skill that an update removes stays in the source, marked as removed, while a bundle holds it.

### 5. Uploads

`POST /v1/skill-uploads` takes a ZIP file, or the files of a folder as form parts. `.skill` is a ZIP file. The archive may hold one skill at its root or in a folder, several skills, or a plugin with a manifest.

The reader never writes to disk. It refuses absolute paths, `..`, links, devices, encrypted entries and repeated names, and it stops at 32 MiB received, 64 MiB unpacked, 5,000 entries or a ratio of 100 to 1. Folders that the packaging tools leave out, such as `__pycache__` and `node_modules`, are skipped. The limits of a marketplace hold for the rest, and a file that is not text is named as left out.

Uploaded skills belong to one source of the tenant with the slug `uploads`. Its paths are the skills' names. Uploading a name again shows the difference and replaces the skill. A skill can be downloaded as a ZIP file.

### 6. Serving

The registry of skills-service merges the sources of the database with the declared marketplaces. For a stored source, the crawler interface answers from the database: the version is a hash over the skills, and a file is read by its blob hash. Redis caches both kinds in the same way, and losing it costs a read of the database.

### 7. API and access

All routes are under `/v1` of skills-service:

| Route | Does |
| --- | --- |
| `GET /skill-sources`, `GET /skill-sources/{slug}` | Lists sources, declared ones as read-only |
| `POST /skill-drafts` | Starts a preview from an address |
| `POST /skill-uploads` | Starts a preview from files |
| `GET /skill-drafts/{id}`, `GET /skill-drafts/{id}/plugins/{name}` | Reads a preview |
| `GET /skill-drafts/{id}/plugins/{name}/file` | Reads one file of a previewed skill, from what the preview stored |
| `POST /skill-drafts/{id}/accept` | Imports the choice, or accepts an update |
| `POST /skill-sources/{slug}/check` | Looks for an update, and starts its preview |
| `PUT /skill-sources/{slug}`, `DELETE /skill-sources/{slug}` | Changes the name, the reference or `follow`, or removes it |
| `DELETE /skill-sources/uploads/skills/{name}` | Removes an uploaded skill |
| `GET /skill-sources/{slug}/archive/{path...}` | Downloads a skill |

Previews, sources and skills answer with `githubWebUrl`, the configured web address of GitHub, so that links also hold on GitHub Enterprise Server.

Reading a source needs `skills:read`. Everything else needs the new scope `skills:write`. A tenant that is locked to files refuses writes. Removing a source or skill that a bundle holds is refused with the names of the bundles.

A private repository is read with the token of a connected GitHub integration of the tenant. skills-service gets the integration from the registry volume and mints a token for that repository alone with `contents: read`. The private key of an integration made in the console is sealed, so skills-service holds `KEELGATE_SECRETS_ENCRYPTION_KEY` like the other services that open a stored credential.

Events: `skills.source.created.v1`, `.updated.v1`, `.update_available.v1` and `.deleted.v1`, with the source, the commits and the names of the skills, and never their content.

### 8. Console

The list of well-known marketplaces is part of the console and holds the repositories of the table above. **Add skills** opens one dialog with the address field, the list and the drop area. The preview and the update page are pages of their own, so that they have room for a list and a comparison.

---

## Validation

*   Tests read recorded catalogs of each format in the table, cut to a few entries, and find the skills that the tool itself would find.
*   A test imports a plugin with a pinned commit and one with a branch, moves the branch, and shows that runs get the accepted files until the update is accepted.
*   Hostile archives: traversal, links, a high ratio, too many entries, repeated names. None is read past its limit.
*   A catalog with a `command` source starts no process.
*   After Redis is emptied and GitHub cannot be reached, a run still gets its imported and uploaded skills.
*   In the browser, on a running bundle: a plugin of each of the three marketplaces is imported, its bundle is given to an agent, and the agent lists the skills.

---

## Consequences

### Positive

*   A public skill needs no GitHub App and no file on the server.
*   An agent gets only versions that someone accepted.
*   Runs do not depend on GitHub for imported skills.

### Negative

*   keelgate follows catalog formats that others change.
*   The database grows with every imported file. The limit for a tenant bounds it.
*   Someone has to accept updates of external sources.

### Neutral

*   Declared marketplaces keep their App and still follow their branch.

---

## Related Decisions

*   [Agent Skills](2026-08-17-agent-skills.md): the reader, the limits and the skill rules.
*   [Skill Bundles](2026-11-26-skill-bundles.md): bundles and the delivery to a run.
*   [Console Setup](2026-12-23-console-setup.md): GitHub integrations made in the console.
